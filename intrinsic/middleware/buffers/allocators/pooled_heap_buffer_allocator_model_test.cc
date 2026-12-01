// Copyright 2026 Intrinsic Innovation LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Randomized stateful model and concurrency tests for
// `PooledHeapBufferAllocator`:
//   1. Lockstep shadow-cache lifecycle check across 7 option profiles (bucket
//      rounding, LIFO reuse, LRU cap, decoupled slice retention, TTL expiry).
//   2. 6-thread cross-thread handoff and live-sleeper soak verifying payload
//      integrity, exact allocation-counter conservation, and idle drain.
//   3. Barrier-synchronized lazy-init and active/parked sleeper teardown race
//      check while peer threads drop parent buffers before surviving slices.

#include <algorithm>
#include <array>
#include <atomic>
#include <bit>
#include <cstddef>
#include <cstdint>
#include <deque>
#include <iterator>
#include <memory>
#include <optional>
#include <random>
#include <thread>
#include <utility>
#include <vector>

#include "absl/base/thread_annotations.h"
#include "absl/status/statusor.h"
#include "absl/synchronization/barrier.h"
#include "absl/synchronization/mutex.h"
#include "absl/time/time.h"
#include "gtest/gtest.h"
#include "intrinsic/middleware/buffers/allocators/pooled_heap_buffer_allocator.h"
#include "intrinsic/middleware/buffers/allocators/pooled_heap_buffer_allocator_test_peer.h"
#include "intrinsic/middleware/buffers/buffer_factory.h"
#include "intrinsic/middleware/buffers/immutable_buffer.h"
#include "intrinsic/middleware/buffers/mutable_buffer.h"
#include "internal/testing.h"

namespace intrinsic {
namespace {

using ::intrinsic::pooled_allocator_test::CheckAligned;
using ::intrinsic::pooled_allocator_test::CheckStats;
using ::intrinsic::pooled_allocator_test::MakeTestOptions;
using ::intrinsic::pooled_allocator_test::ReadManualClock;
using ::intrinsic::pooled_allocator_test::WaitUntilCachedBytesReaches;
using ::testing::AssertionResult;
using ::testing::Message;
using ::testing::Test;
using Options = PooledHeapBufferAllocator::Options;
using Peer = PooledHeapBufferAllocatorTestPeer;
using Stats = PooledHeapBufferAllocator::Stats;

// Position-dependent canary every 32B catches payload overwrites and slice
// offset shifts across all lengths (including 1B-3B and 64B sub-slices).
constexpr size_t kCanaryStride = 32;

uint8_t ExpectedCanaryByte(uint8_t tag, size_t offset) {
  return static_cast<uint8_t>(tag ^ static_cast<uint8_t>(offset * 131u + 17u));
}

void WriteCanaryBytes(uint8_t* data, size_t size, uint8_t tag) {
  if (size == 0) return;
  for (size_t off = 0; off < size; off += kCanaryStride) {
    data[off] = ExpectedCanaryByte(tag, off);
  }
  data[size - 1] = ExpectedCanaryByte(tag, size - 1);
}

void WriteCanary(MutableBuffer& buf, uint8_t tag) {
  WriteCanaryBytes(buf.data(), buf.size(), tag);
}

bool CheckCanary(const uint8_t* data, size_t size, uint8_t tag,
                 size_t view_offset, size_t canary_len) {
  if (size == 0) return true;
  const size_t first =
      (kCanaryStride - (view_offset % kCanaryStride)) % kCanaryStride;
  for (size_t i = first; i < size; i += kCanaryStride) {
    if (data[i] != ExpectedCanaryByte(tag, view_offset + i)) return false;
  }
  if (view_offset + size == canary_len &&
      data[size - 1] != ExpectedCanaryByte(tag, canary_len - 1)) {
    return false;
  }
  return true;
}

// Independent quarter-octave rounding from the header contract (not
// BucketLayout) so bucket-table regressions surface as cached_bytes mismatches.
std::optional<size_t> ExpectedBucketCapacity(size_t size, const Options& opts) {
  const size_t min_p = std::max<size_t>(opts.min_pooled_bytes, size_t{1});
  const size_t max_b = std::min(opts.max_block_bytes, opts.max_cached_bytes);
  if (opts.max_cached_bytes == 0 || opts.max_block_bytes == 0 ||
      opts.idle_ttl <= absl::ZeroDuration() || min_p > max_b || size < min_p ||
      size > max_b) {
    return std::nullopt;
  }
  const size_t base = std::max<size_t>(std::bit_floor(size), size_t{4});
  if (size <= base) return std::min(base, max_b);
  const size_t quarter = base / 4;
  const size_t steps = (size - base + quarter - 1) / quarter;
  return std::min(base + steps * quarter, max_b);
}

// Biases random sizes toward 0, sub-min, effective_min, quarter-octave edges,
// effective_max, and oversized requests.
size_t PickRandomAllocationSize(std::mt19937_64& rng, const Options& opts) {
  const size_t min_p = std::max<size_t>(opts.min_pooled_bytes, size_t{1});
  const size_t effective_max =
      std::min(opts.max_block_bytes, opts.max_cached_bytes);
  const size_t upper = effective_max > 0 ? effective_max : opts.max_block_bytes;
  if (upper == 0) return static_cast<size_t>(rng() % 512);
  const uint32_t bucket = static_cast<uint32_t>(rng() % 10);
  if (bucket == 0) return 0;
  if (bucket == 1) return min_p > 1 ? min_p - 1 : 1;
  if (bucket == 2) return min_p;
  if (bucket == 3) return upper;
  if (bucket == 4) return upper + 1 + static_cast<size_t>(rng() % 64);
  if (bucket <= 6 && upper >= min_p) {
    const size_t base =
        std::min(upper, min_p << static_cast<size_t>(rng() % 4));
    const size_t step = (base / 4) * static_cast<size_t>(rng() % 4);
    return std::min(upper, base + step);
  }
  const size_t lo = std::min(min_p, upper);
  return lo + static_cast<size_t>(rng() % ((upper - lo) + 1));
}

// == Stateful Shadow-Cache Model ==============================================

// Reference LRU/LIFO cache driven in lockstep with the pool to verify exact
// cached bytes, block count, hit/miss/uncached stats, Trim returns, and reuse.
struct ShadowCache {
  struct Block {
    size_t capacity = 0;
    absl::Duration expires_at = absl::InfiniteDuration();
    const uint8_t* ptr = nullptr;
  };

  explicit ShadowCache(const Options& options)
      : opts(options),
        bypassed(
            options.max_cached_bytes == 0 || options.max_block_bytes == 0 ||
            options.idle_ttl <= absl::ZeroDuration() ||
            std::max<size_t>(options.min_pooled_bytes, size_t{1}) >
                std::min(options.max_block_bytes, options.max_cached_bytes)),
        has_finite_ttl(options.idle_ttl != absl::InfiniteDuration()) {}

  size_t EvictExpired(absl::Duration now) {
    if (bypassed || !has_finite_ttl) return 0;
    size_t freed = 0;
    while (!lru.empty() && lru.front().expires_at <= now) {
      freed += lru.front().capacity;
      bytes -= lru.front().capacity;
      lru.pop_front();
    }
    return freed;
  }

  const uint8_t* OnAllocate(size_t size, absl::Duration now) {
    const std::optional<size_t> cap = ExpectedBucketCapacity(size, opts);
    if (!cap.has_value()) {
      ++uncached;
      return nullptr;
    }
    EvictExpired(now);
    for (auto it = lru.rbegin(); it != lru.rend(); ++it) {
      if (it->capacity != *cap) continue;
      ++hits;
      bytes -= *cap;
      const uint8_t* ptr = it->ptr;
      lru.erase(std::next(it).base());
      return ptr;
    }
    ++misses;
    return nullptr;
  }

  void OnReturn(const uint8_t* block_base, size_t block_size,
                absl::Duration now) {
    const std::optional<size_t> cap = ExpectedBucketCapacity(block_size, opts);
    if (!cap.has_value()) return;
    EvictExpired(now);
    while (!lru.empty() && bytes > opts.max_cached_bytes - *cap) {
      bytes -= lru.front().capacity;
      lru.pop_front();
    }
    const absl::Duration expires =
        has_finite_ttl ? now + opts.idle_ttl : absl::InfiniteDuration();
    lru.push_back({.capacity = *cap, .expires_at = expires, .ptr = block_base});
    bytes += *cap;
  }

  size_t OnTrimIdle(absl::Duration now) { return EvictExpired(now); }

  size_t OnTrimAll() {
    if (bypassed) return 0;
    const size_t freed = bytes;
    lru.clear();
    bytes = 0;
    return freed;
  }

  AssertionResult MatchesPool(const PooledHeapBufferAllocator& pool) const {
    return CheckStats(pool, {.cached_bytes = bytes,
                             .cached_blocks = lru.size(),
                             .bypassed = bypassed,
                             .cache_hits = hits,
                             .cache_misses = misses,
                             .uncached_allocations = uncached});
  }

  Options opts;
  bool bypassed = false;
  bool has_finite_ttl = true;
  std::deque<Block> lru;
  size_t bytes = 0;
  uint64_t hits = 0;
  uint64_t misses = 0;
  uint64_t uncached = 0;
};

// Tracks parent backing span (`block_base`, `block_size`) and `alloc_id`
// separately from view slices so orphaned slices guard full-block reuse.
struct LiveMutable {
  MutableBuffer buf;
  const uint8_t* block_base = nullptr;
  size_t block_size = 0;
  uint64_t alloc_id = 0;
  uint8_t tag = 0;
};

struct LiveReadOnly {
  ImmutableBuffer buf;
  const uint8_t* block_base = nullptr;
  size_t block_size = 0;
  size_t view_offset = 0;
  size_t canary_len = 0;
  uint64_t alloc_id = 0;
  uint8_t tag = 0;
};

template <typename T>
T PopRandom(std::vector<T>& items, std::mt19937_64& rng) {
  const size_t idx = static_cast<size_t>(rng() % items.size());
  T entry = std::move(items[idx]);
  if (idx + 1 != items.size()) {
    items[idx] = std::move(items.back());
  }
  items.pop_back();
  return entry;
}

uint8_t NextNonZeroTag(std::mt19937_64& rng) {
  // Odd nonzero tag so zero-filled memory can never pass a canary check.
  return static_cast<uint8_t>((rng() & 0xFEu) | 1u);
}

bool ByteRangesOverlap(const uint8_t* a, size_t a_len, const uint8_t* b,
                       size_t b_len) {
  if (a_len == 0 || b_len == 0) return false;
  const uintptr_t a_begin = reinterpret_cast<uintptr_t>(a);
  const uintptr_t b_begin = reinterpret_cast<uintptr_t>(b);
  return a_begin < b_begin + b_len && b_begin < a_begin + a_len;
}

// Drives randomized allocator lifecycles against `ShadowCache` on a manual
// clock (`enable_sleeper = false`).
struct StatefulModelHarness {
  StatefulModelHarness(const Options& options, uint64_t seed)
      : opts(options),
        shadow(options),
        pool(Peer::MakeUnique(options, {.monotonic_now = &ReadManualClock,
                                        .clock_context = &manual_now,
                                        .enable_sleeper = false})),
        rng(seed) {
    const int64_t ttl_ms =
        shadow.has_finite_ttl
            ? std::max<int64_t>(1, absl::ToInt64Milliseconds(options.idle_ttl))
            : 100;
    // Steps up to 1.5x TTL exercise partial, exact-boundary, and full expiry.
    max_step_ms = static_cast<uint64_t>(ttl_ms * 3 / 2 + 1);
  }

  bool IsDisjointFromLive(const uint8_t* ptr, size_t size) const {
    for (const LiveMutable& e : live_mut) {
      if (ByteRangesOverlap(ptr, size, e.block_base, e.block_size)) {
        return false;
      }
    }
    for (const LiveReadOnly& e : live_imm) {
      if (ByteRangesOverlap(ptr, size, e.block_base, e.block_size)) {
        return false;
      }
    }
    return true;
  }

  size_t CountOtherRefs(uint64_t alloc_id) const {
    size_t count = 0;
    for (const LiveReadOnly& e : live_imm) {
      if (e.alloc_id == alloc_id) ++count;
    }
    return count;
  }

  // Splits a frozen buffer into independent handles (parent, shared copy,
  // 256B-aligned slice, unaligned slice) dropped on separate future steps.
  void PushFrozenViews(ImmutableBuffer frozen, const uint8_t* block_base,
                       size_t block_size, uint64_t alloc_id, uint8_t tag) {
    const size_t len = frozen.size();
    if (rng() % 2 == 0) {
      ImmutableBuffer extra_ref = frozen;
      live_imm.push_back({.buf = std::move(extra_ref),
                          .block_base = block_base,
                          .block_size = block_size,
                          .view_offset = 0,
                          .canary_len = len,
                          .alloc_id = alloc_id,
                          .tag = tag});
    }
    if (len >= 512) {
      // 256B-aligned offset so TryUnfreeze() can reclaim this slice in place.
      ImmutableBuffer aligned_slice =
          frozen.Slice(/*offset=*/256, /*length=*/64);
      live_imm.push_back({.buf = std::move(aligned_slice),
                          .block_base = block_base,
                          .block_size = block_size,
                          .view_offset = 256,
                          .canary_len = len,
                          .alloc_id = alloc_id,
                          .tag = tag});
    }
    if (len >= 128 && rng() % 2 == 0) {
      // Unaligned offset forces UnfreezeOrCopy() to copy and return parent.
      ImmutableBuffer unaligned_slice =
          frozen.Slice(/*offset=*/64, /*length=*/64);
      live_imm.push_back({.buf = std::move(unaligned_slice),
                          .block_base = block_base,
                          .block_size = block_size,
                          .view_offset = 64,
                          .canary_len = len,
                          .alloc_id = alloc_id,
                          .tag = tag});
    }
    live_imm.push_back({.buf = std::move(frozen),
                        .block_base = block_base,
                        .block_size = block_size,
                        .view_offset = 0,
                        .canary_len = len,
                        .alloc_id = alloc_id,
                        .tag = tag});
  }

  // Allocate or CopyToImmutableBuffer across 0, tiny, bucket-edge, and big.
  void StepAllocate(int step) {
    if (live_mut.size() + live_imm.size() >= 20) return;
    const size_t size = PickRandomAllocationSize(rng, opts);
    const uint8_t tag = NextNonZeroTag(rng);
    const uint8_t* const expected_ptr = shadow.OnAllocate(size, manual_now);
    const uint64_t id = ++next_alloc_id;
    if (rng() % 5 == 0) {
      std::vector<uint8_t> src(size);
      WriteCanaryBytes(src.data(), size, tag);
      ASSERT_OK_AND_ASSIGN(ImmutableBuffer copied,
                           CopyToImmutableBuffer(src.data(), size, *pool));
      ASSERT_FALSE(copied.is_shm()) << "step=" << step;
      ASSERT_EQ(copied.size(), size) << "step=" << step;
      if (expected_ptr != nullptr) {
        EXPECT_EQ(copied.data(), expected_ptr) << "step=" << step;
      }
      ASSERT_TRUE(IsDisjointFromLive(copied.data(), size)) << "step=" << step;
      ASSERT_TRUE(CheckCanary(copied.data(), size, tag, 0, size))
          << "step=" << step;
      const uint8_t* const base = copied.data();
      PushFrozenViews(std::move(copied), base, size, id, tag);
      return;
    }
    ASSERT_OK_AND_ASSIGN(MutableBuffer allocated,
                         AllocateMutableBuffer(size, *pool));
    ASSERT_TRUE(CheckAligned(allocated, size)) << "step=" << step;
    if (expected_ptr != nullptr) {
      EXPECT_EQ(allocated.data(), expected_ptr) << "step=" << step;
    }
    ASSERT_TRUE(IsDisjointFromLive(allocated.data(), size)) << "step=" << step;
    WriteCanary(allocated, tag);
    const uint8_t* const base = allocated.data();
    live_mut.push_back({.buf = std::move(allocated),
                        .block_base = base,
                        .block_size = size,
                        .alloc_id = id,
                        .tag = tag});
  }

  // Drop a MutableBuffer and return its full parent capacity to the shadow.
  void StepDropMutable(int step) {
    if (live_mut.empty()) return;
    LiveMutable entry = PopRandom(live_mut, rng);
    ASSERT_TRUE(CheckCanary(entry.buf.data(), entry.buf.size(), entry.tag, 0,
                            entry.buf.size()))
        << "step=" << step;
    const uint8_t* const base = entry.block_base;
    const size_t block_size = entry.block_size;
    entry.buf = MutableBuffer();
    shadow.OnReturn(base, block_size, manual_now);
  }

  // Freeze a MutableBuffer into independent parent/copy/slice handles.
  void StepFreezeAndSlice(int step) {
    if (live_mut.empty()) return;
    LiveMutable entry = PopRandom(live_mut, rng);
    ASSERT_TRUE(CheckCanary(entry.buf.data(), entry.buf.size(), entry.tag, 0,
                            entry.buf.size()))
        << "step=" << step;
    ASSERT_OK_AND_ASSIGN(ImmutableBuffer frozen,
                         FreezeMutableBuffer(std::move(entry.buf)));
    PushFrozenViews(std::move(frozen), entry.block_base, entry.block_size,
                    entry.alloc_id, entry.tag);
  }

  // UnfreezeOrCopy: in-place iff unique and 256B-aligned; else allocates copy.
  void StepUnfreezeImmutable(int step) {
    if (live_imm.empty()) return;
    LiveReadOnly entry = PopRandom(live_imm, rng);
    ASSERT_TRUE(CheckCanary(entry.buf.data(), entry.buf.size(), entry.tag,
                            entry.view_offset, entry.canary_len))
        << "step=" << step;
    const size_t other_refs = CountOtherRefs(entry.alloc_id);
    const uint8_t* const orig_view = entry.buf.data();
    const size_t view_size = entry.buf.size();
    const bool aligned =
        reinterpret_cast<uintptr_t>(orig_view) % MutableBuffer::kAlignment ==
        0u;
    const bool expect_in_place = (other_refs == 0) && aligned;
    const uint8_t* expected_copy_ptr = nullptr;
    if (!expect_in_place) {
      // UnfreezeOrCopy allocates the copy before dropping the old handle.
      expected_copy_ptr = shadow.OnAllocate(view_size, manual_now);
    }
    ASSERT_OK_AND_ASSIGN(MutableBuffer reclaimed,
                         UnfreezeOrCopy(std::move(entry.buf), *pool));
    ASSERT_TRUE(CheckAligned(reclaimed, view_size)) << "step=" << step;
    ASSERT_TRUE(CheckCanary(reclaimed.data(), view_size, entry.tag,
                            entry.view_offset, entry.canary_len))
        << "step=" << step;
    const uint8_t new_tag = NextNonZeroTag(rng);
    WriteCanary(reclaimed, new_tag);

    const uint8_t* const reclaimed_ptr = reclaimed.data();
    const uint8_t* block_base = reclaimed_ptr;
    size_t block_size = view_size;
    uint64_t alloc_id = 0;
    if (expect_in_place) {
      EXPECT_EQ(reclaimed_ptr, orig_view) << "step=" << step;
      block_base = entry.block_base;
      block_size = entry.block_size;
      alloc_id = entry.alloc_id;
    } else {
      if (expected_copy_ptr != nullptr) {
        EXPECT_EQ(reclaimed_ptr, expected_copy_ptr) << "step=" << step;
      }
      EXPECT_TRUE(reclaimed.empty() || reclaimed_ptr != orig_view)
          << "step=" << step;
      if (other_refs == 0) {
        // Unique unaligned slice released parent after allocating the copy.
        shadow.OnReturn(entry.block_base, entry.block_size, manual_now);
      }
      alloc_id = ++next_alloc_id;
    }
    live_mut.push_back({.buf = std::move(reclaimed),
                        .block_base = block_base,
                        .block_size = block_size,
                        .alloc_id = alloc_id,
                        .tag = new_tag});
  }

  // Drop one read-only handle; parent block returns only when last ref drops.
  void StepDropImmutable(int step) {
    if (live_imm.empty()) return;
    LiveReadOnly entry = PopRandom(live_imm, rng);
    ASSERT_TRUE(CheckCanary(entry.buf.data(), entry.buf.size(), entry.tag,
                            entry.view_offset, entry.canary_len))
        << "step=" << step;
    const size_t other_refs = CountOtherRefs(entry.alloc_id);
    const uint8_t* const base = entry.block_base;
    const size_t block_size = entry.block_size;
    entry.buf = ImmutableBuffer();
    if (other_refs == 0) {
      shadow.OnReturn(base, block_size, manual_now);
    }
  }

  // Dispatches one step using explicit op weights without fall-through skew.
  void Step(int step) {
    const uint32_t op = static_cast<uint32_t>(rng() % 100);
    if (op < 36) {
      StepAllocate(step);
    } else if (op < 56) {
      StepDropMutable(step);
    } else if (op < 68) {
      StepFreezeAndSlice(step);
    } else if (op < 75) {
      StepUnfreezeImmutable(step);
    } else if (op < 82) {
      StepDropImmutable(step);
    } else if (op < 88) {
      // Silent advance: no TrimIdle(), forcing AcquireBlock/Insert to expire.
      manual_now +=
          absl::Milliseconds(static_cast<int64_t>(rng() % max_step_ms));
    } else if (op < 94) {
      manual_now +=
          absl::Milliseconds(static_cast<int64_t>(rng() % max_step_ms));
      EXPECT_EQ(pool->TrimIdle(), shadow.OnTrimIdle(manual_now))
          << "step=" << step;
    } else if (op == 94 && shadow.has_finite_ttl) {
      manual_now += opts.idle_ttl;
      EXPECT_EQ(pool->TrimIdle(), shadow.OnTrimIdle(manual_now))
          << "step=" << step;
    } else {
      EXPECT_EQ(pool->TrimAll(), shadow.OnTrimAll()) << "step=" << step;
    }
  }

  Options opts;
  absl::Duration manual_now = absl::ZeroDuration();
  ShadowCache shadow;
  std::unique_ptr<PooledHeapBufferAllocator> pool;
  std::mt19937_64 rng;
  std::vector<LiveMutable> live_mut;
  std::vector<LiveReadOnly> live_imm;
  uint64_t next_alloc_id = 0;
  uint64_t max_step_ms = 1;
};

void RunStatefulModelProfile(const Options& opts, uint64_t seed, int steps) {
  SCOPED_TRACE(Message() << "seed=" << seed << " steps=" << steps);
  if (opts.idle_ttl != absl::InfiniteDuration()) {
    ASSERT_GT(opts.idle_ttl, absl::ZeroDuration());
    ASSERT_LT(opts.idle_ttl, absl::Hours(24));
  }

  StatefulModelHarness h(opts, seed);
  ASSERT_EQ(h.pool->GetStats().bypassed, h.shadow.bypassed);

  for (int step = 0; step < steps; ++step) {
    h.Step(step);
    ASSERT_FALSE(Test::HasFatalFailure());
    ASSERT_TRUE(h.shadow.MatchesPool(*h.pool)) << "step=" << step;
  }

  EXPECT_GT(h.shadow.hits + h.shadow.misses + h.shadow.uncached, 0u);
  // Destroy pool while mutable, copied, and sliced buffers remain alive.
  h.pool.reset();
  for (const LiveMutable& e : h.live_mut) {
    EXPECT_TRUE(
        CheckCanary(e.buf.data(), e.buf.size(), e.tag, 0, e.buf.size()));
  }
  for (const LiveReadOnly& e : h.live_imm) {
    EXPECT_TRUE(CheckCanary(e.buf.data(), e.buf.size(), e.tag, e.view_offset,
                            e.canary_len));
  }
}

// Drives 37,000 fixed-seed lifecycle steps across 7 pool configs, asserting
// exact lockstep parity with `ShadowCache` (bytes, blocks, stats, LIFO reuse,
// slice retention, opportunistic/partial TTL expiry, and post-destroy
// survival).
TEST(PooledHeapBufferAllocatorModelTest,
     RandomizedLifecycleMatchesShadowCacheLifoReuseSliceRetentionAndTtl) {
  // Profiles: standard buckets, max_cached < max_block, empty-octave
  // [1800, 1900], 2-slot single bucket, 1..3B floor, infinite TTL, bypassed.
  ASSERT_NO_FATAL_FAILURE(RunStatefulModelProfile(
      MakeTestOptions({.idle_ttl = absl::Milliseconds(100)}), 0x5EEDC0DE1001ULL,
      10000));
  ASSERT_NO_FATAL_FAILURE(RunStatefulModelProfile(
      MakeTestOptions({.max_cached_bytes = 5000,
                       .max_block_bytes = 8192,
                       .idle_ttl = absl::Milliseconds(40)}),
      0x5EEDC0DE2002ULL, 7000));
  ASSERT_NO_FATAL_FAILURE(RunStatefulModelProfile(
      MakeTestOptions({.max_cached_bytes = 6144,
                       .min_pooled_bytes = 1800,
                       .max_block_bytes = 1900,
                       .idle_ttl = absl::Milliseconds(25)}),
      0x5EEDC0DE3003ULL, 5000));
  ASSERT_NO_FATAL_FAILURE(RunStatefulModelProfile(
      MakeTestOptions({.max_cached_bytes = 4096,
                       .min_pooled_bytes = 2048,
                       .max_block_bytes = 2048,
                       .idle_ttl = absl::Milliseconds(25)}),
      0x5EEDC0DE4004ULL, 5000));
  ASSERT_NO_FATAL_FAILURE(RunStatefulModelProfile(
      MakeTestOptions({.max_cached_bytes = 256,
                       .min_pooled_bytes = 0,
                       .max_block_bytes = 64,
                       .idle_ttl = absl::Milliseconds(30)}),
      0x5EEDC0DE5005ULL, 4000));
  ASSERT_NO_FATAL_FAILURE(RunStatefulModelProfile(
      MakeTestOptions({.max_cached_bytes = 16384,
                       .min_pooled_bytes = 512,
                       .max_block_bytes = 4096,
                       .idle_ttl = absl::InfiniteDuration()}),
      0x5EEDC0DE6006ULL, 4000));
  ASSERT_NO_FATAL_FAILURE(RunStatefulModelProfile(
      MakeTestOptions({.max_cached_bytes = 0,
                       .max_block_bytes = 4096,
                       .idle_ttl = absl::Milliseconds(30)}),
      0x5EEDC0DE7007ULL, 2000));
}

// == Concurrent Handoff and Teardown ==========================================

// Bounded cross-thread LIFO mailbox so workers exchange frozen buffers and
// slices, racing peer Release(acq_rel) against UnfreezeOrCopy
// IsUnique(acquire).
class SharedHandoffStack {
 public:
  void PushOrDrop(LiveReadOnly item) ABSL_LOCKS_EXCLUDED(mu_) {
    absl::MutexLock lock(mu_);
    if (count_ < slots_.size()) {
      slots_[count_++] = std::move(item);
    }
  }

  std::optional<LiveReadOnly> TryPop() ABSL_LOCKS_EXCLUDED(mu_) {
    absl::MutexLock lock(mu_);
    if (count_ == 0) return std::nullopt;
    LiveReadOnly item = std::move(slots_[--count_]);
    return item;
  }

  void Clear() ABSL_LOCKS_EXCLUDED(mu_) {
    absl::MutexLock lock(mu_);
    while (count_ > 0) {
      slots_[--count_] = LiveReadOnly{};
    }
  }

 private:
  absl::Mutex mu_;
  std::array<LiveReadOnly, 8> slots_ ABSL_GUARDED_BY(mu_);
  size_t count_ ABSL_GUARDED_BY(mu_) = 0;
};

void AssertConcurrentStatsInvariants(const PooledHeapBufferAllocator& pool,
                                     const Options& opts,
                                     uint64_t expected_allocs) {
  const Stats s = pool.GetStats();
  ASSERT_FALSE(s.bypassed);
  EXPECT_LE(s.cached_bytes, opts.max_cached_bytes);
  EXPECT_EQ(s.cached_blocks == 0, s.cached_bytes == 0);
  const size_t min_p = std::max<size_t>(opts.min_pooled_bytes, size_t{1});
  const size_t max_b = std::min(opts.max_block_bytes, opts.max_cached_bytes);
  EXPECT_LE(s.cached_blocks * min_p, s.cached_bytes);
  EXPECT_LE(s.cached_bytes, s.cached_blocks * max_b);
  EXPECT_EQ(s.cache_hits + s.cache_misses + s.uncached_allocations,
            expected_allocs);
}

struct ConcurrentWorkerContext {
  const PooledHeapBufferAllocator& pool;
  const Options& opts;
  absl::Barrier& start_barrier;
  SharedHandoffStack& handoff;
  std::atomic<uint64_t>& total_allocs;
};

void RunConcurrentWorker(const ConcurrentWorkerContext& ctx, int thread_id,
                         int ops_per_thread) {
  std::mt19937_64 rng(0xA110C0DE0000ULL ^ static_cast<uint64_t>(thread_id));
  std::vector<LiveMutable> held;
  // Race lazy EnsureInitialized() across Allocate, GetStats, and Trim*.
  ctx.start_barrier.Block();
  if (thread_id % 3 == 1) static_cast<void>(ctx.pool.GetStats());
  if (thread_id % 3 == 2) static_cast<void>(ctx.pool.TrimIdle());

  for (int i = 0; i < ops_per_thread; ++i) {
    const uint32_t op = static_cast<uint32_t>(rng() % 10);
    if (op < 4 && held.size() < 6) {
      const size_t size = PickRandomAllocationSize(rng, ctx.opts);
      const uint8_t tag = NextNonZeroTag(rng);
      absl::StatusOr<MutableBuffer> allocated = ctx.pool.Allocate(size);
      ASSERT_OK(allocated) << "thread=" << thread_id << " op=" << i;
      EXPECT_TRUE(CheckAligned(*allocated, size))
          << "thread=" << thread_id << " op=" << i;
      ctx.total_allocs.fetch_add(1, std::memory_order_relaxed);
      WriteCanary(*allocated, tag);
      held.push_back({.buf = std::move(*allocated), .tag = tag});
    } else if (op < 7 && !held.empty()) {
      LiveMutable entry = PopRandom(held, rng);
      EXPECT_TRUE(CheckCanary(entry.buf.data(), entry.buf.size(), entry.tag, 0,
                              entry.buf.size()))
          << "thread=" << thread_id << " op=" << i;
    } else if (op == 7 && !held.empty()) {
      // Freeze and publish a non-empty view to peer threads (optionally keeping
      // a local reference so peer UnfreezeOrCopy races our Release).
      LiveMutable entry = PopRandom(held, rng);
      if (entry.buf.empty()) continue;
      const size_t full_len = entry.buf.size();
      absl::StatusOr<ImmutableBuffer> frozen =
          FreezeMutableBuffer(std::move(entry.buf));
      ASSERT_OK(frozen) << "thread=" << thread_id << " op=" << i;
      ImmutableBuffer local_hold =
          (rng() % 2 == 0) ? *frozen : ImmutableBuffer();
      size_t offset = 0;
      if (full_len >= 512 && rng() % 2 == 0) {
        offset = 256;
      } else if (full_len >= 128 && rng() % 2 == 0) {
        offset = 64;
      }
      ImmutableBuffer to_send =
          offset > 0 ? frozen->Slice(/*offset=*/offset, /*length=*/64)
                     : std::move(*frozen);
      ctx.handoff.PushOrDrop({.buf = std::move(to_send),
                              .view_offset = offset,
                              .canary_len = full_len,
                              .tag = entry.tag});
      // Release local_hold after publish to race the peer's UnfreezeOrCopy.
      local_hold = ImmutableBuffer();
    } else if (op == 8) {
      std::optional<LiveReadOnly> peer_item = ctx.handoff.TryPop();
      if (!peer_item.has_value()) continue;
      EXPECT_TRUE(CheckCanary(peer_item->buf.data(), peer_item->buf.size(),
                              peer_item->tag, peer_item->view_offset,
                              peer_item->canary_len))
          << "thread=" << thread_id << " op=" << i;
      const uint8_t* const orig_view = peer_item->buf.data();
      absl::StatusOr<MutableBuffer> unfrozen =
          UnfreezeOrCopy(std::move(peer_item->buf), ctx.pool);
      ASSERT_OK(unfrozen) << "thread=" << thread_id << " op=" << i;
      EXPECT_TRUE(CheckCanary(unfrozen->data(), unfrozen->size(),
                              peer_item->tag, peer_item->view_offset,
                              peer_item->canary_len))
          << "thread=" << thread_id << " op=" << i;
      // Non-empty copy always gets a distinct address because peer_item->buf
      // stays alive until after Allocate() inside UnfreezeOrCopy().
      if (unfrozen->data() != orig_view) {
        ctx.total_allocs.fetch_add(1, std::memory_order_relaxed);
      }
      const uint8_t new_tag = NextNonZeroTag(rng);
      WriteCanary(*unfrozen, new_tag);
      held.push_back({.buf = std::move(*unfrozen), .tag = new_tag});
    } else {
      const Stats s = ctx.pool.GetStats();
      EXPECT_LE(s.cached_bytes, ctx.opts.max_cached_bytes)
          << "thread=" << thread_id << " op=" << i;
      EXPECT_EQ(s.cached_blocks == 0, s.cached_bytes == 0)
          << "thread=" << thread_id << " op=" << i;
      // Sparse trims so the cache fills between drains.
      if (i % 60 == 0) static_cast<void>(ctx.pool.TrimIdle());
      if (i % 180 == 0) static_cast<void>(ctx.pool.TrimAll());
    }
  }
  for (const LiveMutable& e : held) {
    EXPECT_TRUE(CheckCanary(e.buf.data(), e.buf.size(), e.tag, 0, e.buf.size()))
        << "thread=" << thread_id;
  }
}

// Runs 6 workers x 1,200 ops with cross-thread slice handoffs and a live 15ms
// sleeper, checking payload canaries, counter conservation, and idle drain.
TEST(PooledHeapBufferAllocatorModelTest,
     ConcurrentCrossThreadHandoffTrimsAndLiveSleeperPreservePayloadsAndStats) {
  const Options opts = MakeTestOptions({.idle_ttl = absl::Milliseconds(15)});
  const PooledHeapBufferAllocator pool = Peer::Create(opts);
  ASSERT_FALSE(pool.GetStats().bypassed);

  constexpr int kNumThreads = 6;
  constexpr int kOpsPerThread = 1200;
  absl::Barrier start_barrier(kNumThreads);
  SharedHandoffStack handoff;
  std::atomic<uint64_t> total_allocs{0};
  const ConcurrentWorkerContext ctx{.pool = pool,
                                    .opts = opts,
                                    .start_barrier = start_barrier,
                                    .handoff = handoff,
                                    .total_allocs = total_allocs};
  std::vector<std::thread> threads;
  threads.reserve(kNumThreads);
  for (int t = 0; t < kNumThreads; ++t) {
    threads.emplace_back(
        [&ctx, t]() { RunConcurrentWorker(ctx, t, kOpsPerThread); });
  }
  for (std::thread& w : threads) {
    w.join();
  }
  handoff.Clear();

  const uint64_t observed_allocs = total_allocs.load(std::memory_order_relaxed);
  EXPECT_GT(observed_allocs, 0u);
  AssertConcurrentStatsInvariants(pool, opts, observed_allocs);
  // Live sleeper must drain remaining idle blocks without an explicit Trim.
  EXPECT_TRUE(WaitUntilCachedBytesReaches(pool, 0, absl::Seconds(5)));
  EXPECT_EQ(pool.GetStats().cached_blocks, 0u);
}

// Races lazy init behind a barrier, then destroys the pool against alternating
// active (1ms) and parked sleepers while threads drop parents before slices.
TEST(
    PooledHeapBufferAllocatorModelTest,
    ConcurrentLazyInitAndPoolDestructionWithSharedSlicesAndSleeperAreRaceFree) {
  constexpr int kRounds = 8;
  constexpr int kNumThreads = 6;
  for (int round = 0; round < kRounds; ++round) {
    // Alternate active 1ms sleeper eviction vs parked empty-cache sleeper.
    const bool park_sleeper = (round % 2 == 0);
    const Options opts =
        MakeTestOptions({.idle_ttl = park_sleeper ? absl::Milliseconds(20)
                                                  : absl::Milliseconds(1)});
    std::unique_ptr<PooledHeapBufferAllocator> pool = Peer::MakeUnique(opts);

    absl::Barrier init_barrier(kNumThreads);
    absl::Barrier prep_done(kNumThreads + 1);
    absl::Barrier destroy_go(kNumThreads + 1);
    SharedHandoffStack shared_views;
    std::vector<std::thread> threads;
    threads.reserve(kNumThreads);

    for (int t = 0; t < kNumThreads; ++t) {
      threads.emplace_back([&pool, &init_barrier, &prep_done, &destroy_go,
                            &shared_views, t]() {
        auto unblock_barriers = [&prep_done, &destroy_go]() {
          prep_done.Block();
          destroy_go.Block();
        };
        // Barrier-race lazy EnsureInitialized() across all pool entry points.
        init_barrier.Block();
        if (t == 0) static_cast<void>(pool->GetStats());
        if (t == 1) static_cast<void>(pool->TrimIdle());
        if (t == 2) static_cast<void>(pool->TrimAll());

        const uint8_t tag = static_cast<uint8_t>((t * 17 + 3) | 1);
        const size_t size = 1024u + static_cast<size_t>(t % 3) * 1024u;
        absl::StatusOr<MutableBuffer> allocated = pool->Allocate(size);
        if (!allocated.ok()) {
          ADD_FAILURE() << allocated.status();
          unblock_barriers();
          return;
        }
        WriteCanary(*allocated, tag);
        absl::StatusOr<ImmutableBuffer> frozen =
            FreezeMutableBuffer(std::move(*allocated));
        if (!frozen.ok()) {
          ADD_FAILURE() << frozen.status();
          unblock_barriers();
          return;
        }
        ImmutableBuffer aligned_slice =
            frozen->Slice(/*offset=*/256, /*length=*/64);
        ImmutableBuffer unaligned_slice =
            frozen->Slice(/*offset=*/64, /*length=*/64);
        // Share a copy with peer threads so teardown races remote ref drops.
        shared_views.PushOrDrop(
            {.buf = *frozen, .view_offset = 0, .canary_len = size, .tag = tag});
        // Seed one cached block so the sleeper thread is guaranteed running.
        absl::StatusOr<MutableBuffer> seed = pool->Allocate(2048);
        if (!seed.ok()) {
          ADD_FAILURE() << seed.status();
          unblock_barriers();
          return;
        }
        seed = MutableBuffer();
        std::optional<LiveReadOnly> peer_view = shared_views.TryPop();

        unblock_barriers();
        // Pool is now concurrently destroying; drop parents before slices.
        frozen = ImmutableBuffer();
        EXPECT_TRUE(CheckCanary(aligned_slice.data(), aligned_slice.size(), tag,
                                256, size));
        EXPECT_TRUE(CheckCanary(unaligned_slice.data(), unaligned_slice.size(),
                                tag, 64, size));
        if (peer_view.has_value()) {
          EXPECT_TRUE(CheckCanary(peer_view->buf.data(), peer_view->buf.size(),
                                  peer_view->tag, peer_view->view_offset,
                                  peer_view->canary_len));
        }
      });
    }

    prep_done.Block();
    if (park_sleeper) {
      // Drain cache so sleeper parks in sleeper_waiting_for_work_ Wait().
      static_cast<void>(pool->TrimAll());
    }
    destroy_go.Block();
    pool.reset();
    for (std::thread& w : threads) {
      w.join();
    }
    shared_views.Clear();
  }
}

}  // namespace
}  // namespace intrinsic
