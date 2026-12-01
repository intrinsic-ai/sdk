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

#include "intrinsic/middleware/buffers/allocators/pooled_heap_buffer_allocator.h"

#include <atomic>
#include <cstddef>
#include <cstdint>
#include <cstring>
#include <limits>
#include <memory>
#include <numeric>
#include <thread>
#include <type_traits>
#include <utility>
#include <vector>

#include "absl/base/config.h"
#include "absl/status/statusor.h"
#include "absl/synchronization/barrier.h"
#include "absl/time/clock.h"
#include "absl/time/time.h"
#include "gmock/gmock.h"
#include "gtest/gtest.h"
#include "intrinsic/middleware/buffers/allocators/buffer_allocator.h"
#include "intrinsic/middleware/buffers/allocators/heap_buffer_allocator.h"
#include "intrinsic/middleware/buffers/buffer_factory.h"
#include "intrinsic/middleware/buffers/immutable_buffer.h"
#include "intrinsic/middleware/buffers/mutable_buffer.h"
#include "internal/testing.h"

namespace intrinsic {

class PooledHeapBufferAllocatorTestPeer {
 public:
  static PooledHeapBufferAllocator Create(
      PooledHeapBufferAllocator::Options options) {
    return PooledHeapBufferAllocator(PooledHeapBufferAllocator::InitParams{
        .options = options,
        .honor_sanitizer_bypass = false,
    });
  }
  static std::unique_ptr<PooledHeapBufferAllocator> MakeUnique(
      PooledHeapBufferAllocator::Options options) {
    return std::unique_ptr<PooledHeapBufferAllocator>(
        new PooledHeapBufferAllocator(PooledHeapBufferAllocator::InitParams{
            .options = options,
            .honor_sanitizer_bypass = false,
        }));
  }
  static PooledHeapBufferAllocator CreateWithManualClock(
      PooledHeapBufferAllocator::Options options,
      absl::Duration (*monotonic_now)(void*), void* clock_context,
      bool enable_sleeper) {
    return PooledHeapBufferAllocator(PooledHeapBufferAllocator::InitParams{
        .options = options,
        .honor_sanitizer_bypass = false,
        .monotonic_now = monotonic_now,
        .clock_context = clock_context,
        .enable_sleeper = enable_sleeper,
    });
  }
  static PooledHeapBufferAllocator CreateWithTcmallocProbe(
      PooledHeapBufferAllocator::Options options,
      bool (*is_tcmalloc_active)(void*),
      size_t (*tcmalloc_release_rate_bytes_per_sec)(void*), void* probe_context,
      bool honor_sanitizer_bypass = false) {
    return PooledHeapBufferAllocator(PooledHeapBufferAllocator::InitParams{
        .options = options,
        .honor_sanitizer_bypass = honor_sanitizer_bypass,
        .enable_sleeper = false,
        .is_tcmalloc_active = is_tcmalloc_active,
        .tcmalloc_release_rate_bytes_per_sec =
            tcmalloc_release_rate_bytes_per_sec,
        .probe_context = probe_context,
    });
  }
  static bool IsTcmallocActive() noexcept {
    return PooledHeapBufferAllocator::IsTcmallocActive();
  }
  static size_t TcmallocBackgroundReleaseBytesPerSec() noexcept {
    return PooledHeapBufferAllocator::TcmallocBackgroundReleaseBytesPerSec();
  }
};

namespace {

absl::Duration ReadManualClock(void* context) {
  return *static_cast<const absl::Duration*>(context);
}

bool WaitUntilCachedBytesReaches(const PooledHeapBufferAllocator& pool,
                                 size_t expected_bytes,
                                 absl::Duration timeout) {
  const absl::Time deadline = absl::Now() + timeout;
  while (absl::Now() < deadline) {
    if (pool.GetStats().cached_bytes == expected_bytes) {
      return true;
    }
    absl::SleepFor(absl::Milliseconds(5));
  }
  return pool.GetStats().cached_bytes == expected_bytes;
}

struct FakeTcmallocProbeState {
  bool active = false;
  size_t release_rate_bytes_per_sec = 0;
};

bool ReadFakeTcmallocActive(void* context) {
  return static_cast<const FakeTcmallocProbeState*>(context)->active;
}

size_t ReadFakeTcmallocReleaseRate(void* context) {
  return static_cast<const FakeTcmallocProbeState*>(context)
      ->release_rate_bytes_per_sec;
}

template <typename AllocatorT>
concept CanAllocateMutableWith = requires(AllocatorT&& a) {
  AllocateMutableBuffer(size_t{64}, std::forward<AllocatorT>(a));
};

template <typename AllocatorT>
concept CanCopyImmutableWith = requires(AllocatorT&& a) {
  CopyToImmutableBuffer(static_cast<const void*>(nullptr), size_t{0},
                        std::forward<AllocatorT>(a));
};

using ::testing::AssertionFailure;
using ::testing::AssertionResult;
using ::testing::AssertionSuccess;
using ::testing::ElementsAreArray;
using Options = PooledHeapBufferAllocator::Options;
using Peer = PooledHeapBufferAllocatorTestPeer;
using Stats = PooledHeapBufferAllocator::Stats;
using TcmallocBypassPolicy = PooledHeapBufferAllocator::TcmallocBypassPolicy;

#if defined(ABSL_HAVE_ADDRESS_SANITIZER) ||                              \
    defined(ABSL_HAVE_HWADDRESS_SANITIZER) ||                            \
    defined(ABSL_HAVE_MEMORY_SANITIZER) || defined(ADDRESS_SANITIZER) || \
    defined(MEMORY_SANITIZER) || defined(REALTIME_SANITIZER) ||          \
    ABSL_HAVE_FEATURE(realtime_sanitizer)
constexpr bool kSanitizerBypassActive = true;
#else
constexpr bool kSanitizerBypassActive = false;
#endif

struct TestOptions {
  size_t max_cached_bytes = 32 * 1024;
  size_t min_pooled_bytes = 1024;
  size_t max_block_bytes = 16 * 1024;
  absl::Duration idle_ttl = absl::Seconds(30);
};

Options MakeTestOptions(TestOptions opts = {}) {
  return {.max_cached_bytes = opts.max_cached_bytes,
          .min_pooled_bytes = opts.min_pooled_bytes,
          .max_block_bytes = opts.max_block_bytes,
          .tcmalloc_bypass_policy = TcmallocBypassPolicy::kNeverBypass,
          .idle_ttl = opts.idle_ttl};
}

AssertionResult CheckAligned(const MutableBuffer& buf, size_t expected_size) {
  if (!buf.valid() || buf.is_shm() || buf.size() != expected_size ||
      buf.alignment() != MutableBuffer::kAlignment ||
      reinterpret_cast<uintptr_t>(buf.data()) % MutableBuffer::kAlignment !=
          0u) {
    return AssertionFailure()
           << "buf={valid=" << buf.valid() << ", shm=" << buf.is_shm()
           << ", size=" << buf.size() << ", align=" << buf.alignment() << "}";
  }
  return AssertionSuccess();
}

AssertionResult CheckStats(const PooledHeapBufferAllocator& pool,
                           const Stats& expected) {
  const Stats s = pool.GetStats();
  if (s == expected) return AssertionSuccess();
  return AssertionFailure()
         << "actual={bypassed=" << s.bypassed << ", bytes=" << s.cached_bytes
         << ", blocks=" << s.cached_blocks << ", hits=" << s.cache_hits
         << ", misses=" << s.cache_misses
         << ", uncached=" << s.uncached_allocations << "}";
}

TEST(PooledHeapBufferAllocatorTest, EnforcesClosedBaseClassAndDefaultOptions) {
  static_assert(!std::is_copy_constructible_v<PooledHeapBufferAllocator>);
  static_assert(!std::is_move_constructible_v<PooledHeapBufferAllocator>);
  static_assert(std::is_base_of_v<BufferAllocator, PooledHeapBufferAllocator>);
  static_assert(CanAllocateMutableWith<const PooledHeapBufferAllocator&>);
  static_assert(!CanAllocateMutableWith<PooledHeapBufferAllocator>);
  static_assert(!CanAllocateMutableWith<const PooledHeapBufferAllocator&&>);
  static_assert(CanCopyImmutableWith<const PooledHeapBufferAllocator&>);
  static_assert(!CanCopyImmutableWith<PooledHeapBufferAllocator>);
  static_assert(!CanCopyImmutableWith<const PooledHeapBufferAllocator&&>);

  const Options defaults;
  EXPECT_EQ(defaults.max_cached_bytes, 256u * 1024u * 1024u);
  EXPECT_EQ(defaults.min_pooled_bytes, 4u * 1024u * 1024u);
  EXPECT_EQ(defaults.max_block_bytes, 256u * 1024u * 1024u);
  EXPECT_EQ(defaults.tcmalloc_bypass_policy,
            TcmallocBypassPolicy::kBypassWhenNotReleasing);
  EXPECT_EQ(defaults.idle_ttl, absl::Seconds(30));

  const PooledHeapBufferAllocator default_pool;
  const bool expected_bypass =
      kSanitizerBypassActive ||
      (Peer::IsTcmallocActive() &&
       Peer::TcmallocBackgroundReleaseBytesPerSec() == 0);
  EXPECT_TRUE(CheckStats(default_pool, {.bypassed = expected_bypass}));

  // Public constructor with kNeverBypass still honors real sanitizer bypass.
  const PooledHeapBufferAllocator public_pool(MakeTestOptions());
  EXPECT_EQ(public_pool.GetStats().bypassed, kSanitizerBypassActive);
}

TEST(PooledHeapBufferAllocatorTest, BypassesOnDisabledOrInvalidOptions) {
  for (const Options& opts : {
           MakeTestOptions({.max_cached_bytes = 0, .max_block_bytes = 4096}),
           MakeTestOptions({.max_cached_bytes = 8192, .max_block_bytes = 0}),
           MakeTestOptions({.max_cached_bytes = 8192,
                            .min_pooled_bytes = 4096,
                            .max_block_bytes = 2048}),
           MakeTestOptions({.max_cached_bytes = 2048,
                            .min_pooled_bytes = 4096,
                            .max_block_bytes = 8192}),
           MakeTestOptions({.max_cached_bytes = 8192,
                            .max_block_bytes = 4096,
                            .idle_ttl = absl::ZeroDuration()}),
           MakeTestOptions({.max_cached_bytes = 8192,
                            .max_block_bytes = 4096,
                            .idle_ttl = -absl::Seconds(1)}),
       }) {
    const PooledHeapBufferAllocator pool = Peer::Create(opts);
    EXPECT_TRUE(pool.GetStats().bypassed);
    {
      ASSERT_OK_AND_ASSIGN(MutableBuffer buf, pool.Allocate(2048));
      EXPECT_TRUE(CheckAligned(buf, 2048));
    }
    EXPECT_TRUE(
        CheckStats(pool, {.bypassed = true, .uncached_allocations = 1}));
    EXPECT_EQ(pool.TrimIdle(), 0u);
    EXPECT_EQ(pool.TrimAll(), 0u);
  }
}

TEST(PooledHeapBufferAllocatorTest,
     ZeroSizeAndOutOfRangeAndBoundaryOptionsDelegateCorrectly) {
  const PooledHeapBufferAllocator zero_floor =
      Peer::Create(MakeTestOptions({.min_pooled_bytes = 0}));
  ASSERT_OK_AND_ASSIGN(MutableBuffer heap_empty,
                       HeapBufferAllocator::Instance().Allocate(0));
  ASSERT_OK_AND_ASSIGN(const MutableBuffer pooled_empty,
                       zero_floor.Allocate(0));
  EXPECT_TRUE(CheckAligned(pooled_empty, 0));
  EXPECT_TRUE(pooled_empty.empty());
  EXPECT_EQ(pooled_empty.data(), heap_empty.data());

  struct Case {
    size_t max_cached, min_pooled, max_block, uncached, pooled, bucket_bytes;
  };
  constexpr size_t kMax = std::numeric_limits<size_t>::max();
  for (const Case& c : std::vector<Case>{{32768, 0, 16384, 0, 1, 4},
                                         {8192, 1536, 4096, 1535, 1536, 1536},
                                         {8192, 1024, 4096, 512, 3584, 3584},
                                         {8192, 1024, 4096, 4097, 3584, 3584},
                                         {5000, 1024, 8192, 5001, 5000, 5000},
                                         {2048, 2048, 2048, 2047, 2048, 2048},
                                         {kMax, 1024, kMax, 512, 2048, 2048}}) {
    const PooledHeapBufferAllocator pool =
        Peer::Create(MakeTestOptions({.max_cached_bytes = c.max_cached,
                                      .min_pooled_bytes = c.min_pooled,
                                      .max_block_bytes = c.max_block}));
    {
      ASSERT_OK_AND_ASSIGN(MutableBuffer buf, pool.Allocate(c.uncached));
      EXPECT_TRUE(CheckAligned(buf, c.uncached));
    }
    EXPECT_TRUE(CheckStats(pool, {.uncached_allocations = 1}));
    {
      ASSERT_OK_AND_ASSIGN(MutableBuffer buf, pool.Allocate(c.pooled));
      EXPECT_TRUE(CheckAligned(buf, c.pooled));
    }
    EXPECT_TRUE(CheckStats(pool, {.cached_bytes = c.bucket_bytes,
                                  .cached_blocks = 1,
                                  .cache_misses = 1,
                                  .uncached_allocations = 1}));
  }
}

TEST(PooledHeapBufferAllocatorTest,
     ReusesContiguousAlignedBlockLifoWithinBucketCapacity) {
  const PooledHeapBufferAllocator pool = Peer::Create(MakeTestOptions());
  // 2600, 2800, and 3072 all map into the 3072-byte quarter-octave bucket.
  uint8_t* ptr_a = nullptr;
  uint8_t* ptr_b = nullptr;
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer a, pool.Allocate(2600));
    ASSERT_OK_AND_ASSIGN(MutableBuffer b, pool.Allocate(2800));
    EXPECT_TRUE(CheckAligned(a, 2600));
    EXPECT_TRUE(CheckAligned(b, 2800));
    EXPECT_NE(a.data(), b.data());
    ptr_a = a.data();
    ptr_b = b.data();
    a = MutableBuffer();  // Returned first; B sits on top of the LIFO stack.
    b = MutableBuffer();
  }
  EXPECT_TRUE(CheckStats(
      pool, {.cached_bytes = 6144, .cached_blocks = 2, .cache_misses = 2}));

  ASSERT_OK_AND_ASSIGN(MutableBuffer first, pool.Allocate(3072));
  ASSERT_TRUE(CheckAligned(first, 3072));
  EXPECT_EQ(first.data(), ptr_b);
  std::memset(first.data(), 0x5A, first.size());
  EXPECT_EQ(first.data()[0], 0x5A);
  EXPECT_EQ(first.data()[3071], 0x5A);

  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer second, pool.Allocate(3000));
    EXPECT_EQ(second.data(), ptr_a);
  }
  EXPECT_TRUE(CheckStats(pool, {.cached_bytes = 3072,
                                .cached_blocks = 1,
                                .cache_hits = 2,
                                .cache_misses = 2}));
}

TEST(PooledHeapBufferAllocatorTest,
     CacheMissPreservesIdleBlocksInOtherBuckets) {
  const PooledHeapBufferAllocator pool = Peer::Create(MakeTestOptions());
  uint8_t* ptr_2k = nullptr;
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer cached, pool.Allocate(2048));
    ptr_2k = cached.data();
  }
  ASSERT_OK_AND_ASSIGN(MutableBuffer other, pool.Allocate(4096));
  EXPECT_TRUE(CheckStats(
      pool, {.cached_bytes = 2048, .cached_blocks = 1, .cache_misses = 2}));
  ASSERT_OK_AND_ASSIGN(MutableBuffer reused, pool.Allocate(2048));
  EXPECT_EQ(reused.data(), ptr_2k);
  EXPECT_TRUE(CheckStats(pool, {.cache_hits = 1, .cache_misses = 2}));
}

TEST(PooledHeapBufferAllocatorTest,
     EvictsOldestAcrossAndWithinBucketsWhenExceedingMaxCachedBytes) {
  const PooledHeapBufferAllocator pool = Peer::Create(
      MakeTestOptions({.max_cached_bytes = 6144, .max_block_bytes = 4096}));

  uint8_t* newest_ptr = nullptr;
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer oldest, pool.Allocate(4096));
    ASSERT_OK_AND_ASSIGN(MutableBuffer middle, pool.Allocate(2048));
    ASSERT_OK_AND_ASSIGN(MutableBuffer newest, pool.Allocate(4096));
    newest_ptr = newest.data();
    oldest = MutableBuffer();
    middle = MutableBuffer();
    newest = MutableBuffer();  // Evicts oldest 4 KiB; keeps middle + newest.
  }
  EXPECT_TRUE(CheckStats(
      pool, {.cached_bytes = 6144, .cached_blocks = 2, .cache_misses = 3}));
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer reused, pool.Allocate(4096));
    EXPECT_EQ(reused.data(), newest_ptr);
  }
  EXPECT_EQ(pool.TrimAll(), 6144u);
  EXPECT_TRUE(CheckStats(pool, {.cache_hits = 1, .cache_misses = 3}));

  // Same-bucket FIFO eviction (0 evicted) and LIFO reuse order (3 -> 2 -> 1).
  std::vector<MutableBuffer> four;
  std::vector<uint8_t*> ptrs;
  for (int i = 0; i < 4; ++i) {
    ASSERT_OK_AND_ASSIGN(MutableBuffer buf, pool.Allocate(2048));
    ptrs.push_back(buf.data());
    four.push_back(std::move(buf));
  }
  for (MutableBuffer& buf : four) {
    buf = MutableBuffer();
  }
  std::vector<MutableBuffer> pops;
  for (int i = 3; i >= 1; --i) {
    ASSERT_OK_AND_ASSIGN(MutableBuffer buf, pool.Allocate(2048));
    EXPECT_EQ(buf.data(), ptrs[i]);
    pops.push_back(std::move(buf));
  }
  // Multi-victim eviction: returning 4 KiB evicts 1 and 2, keeping 3 + big.
  uint8_t* big_ptr = nullptr;
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer big, pool.Allocate(4096));
    big_ptr = big.data();
    while (!pops.empty()) {
      pops.pop_back();  // Returns 1, then 2, then 3 (newest 2 KiB).
    }
    big = MutableBuffer();
  }
  EXPECT_EQ(pool.GetStats().cached_blocks, 2u);
  EXPECT_EQ(pool.GetStats().cached_bytes, 6144u);
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer reused_small, pool.Allocate(2048));
    EXPECT_EQ(reused_small.data(), ptrs[3]);
  }
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer reused_big, pool.Allocate(4096));
    EXPECT_EQ(reused_big.data(), big_ptr);
  }
}

TEST(PooledHeapBufferAllocatorTest,
     TrimAllAndInfiniteAndSaturatedTtlManageRetentionDeterministically) {
  const PooledHeapBufferAllocator inf_pool =
      Peer::Create(MakeTestOptions({.idle_ttl = absl::InfiniteDuration()}));
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer buf, inf_pool.Allocate(4096));
    EXPECT_TRUE(CheckAligned(buf, 4096));
  }
  EXPECT_EQ(inf_pool.TrimIdle(), 0u);
  EXPECT_EQ(inf_pool.GetStats().cached_bytes, 4096u);
  EXPECT_EQ(inf_pool.TrimAll(), 4096u);
  EXPECT_TRUE(CheckStats(inf_pool, {.cache_misses = 1}));

  // Finite 1000-year TTL saturates `std::chrono::nanoseconds` cleanly.
  const PooledHeapBufferAllocator sat_pool =
      Peer::Create(MakeTestOptions({.idle_ttl = absl::Hours(24 * 365 * 1000)}));
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer buf, sat_pool.Allocate(4096));
    EXPECT_TRUE(CheckAligned(buf, 4096));
  }
  EXPECT_EQ(sat_pool.TrimIdle(), 0u);
  EXPECT_EQ(sat_pool.GetStats().cached_bytes, 4096u);
  EXPECT_EQ(sat_pool.TrimAll(), 4096u);

  // Deterministic `TrimIdle()` and opportunistic expiry with manual clock.
  absl::Duration manual_now = absl::ZeroDuration();
  const PooledHeapBufferAllocator manual_pool = Peer::CreateWithManualClock(
      MakeTestOptions({.idle_ttl = absl::Milliseconds(10)}), &ReadManualClock,
      &manual_now, /*enable_sleeper=*/false);
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer old_a, manual_pool.Allocate(4096));
    ASSERT_OK_AND_ASSIGN(MutableBuffer old_b, manual_pool.Allocate(4096));
    EXPECT_TRUE(CheckAligned(old_a, 4096));
    EXPECT_TRUE(CheckAligned(old_b, 4096));
  }
  manual_now = absl::Milliseconds(6);
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer buf, manual_pool.Allocate(2048));
    EXPECT_TRUE(CheckAligned(buf, 2048));
  }
  EXPECT_TRUE(CheckStats(
      manual_pool,
      {.cached_bytes = 10 * 1024, .cached_blocks = 3, .cache_misses = 3}));

  manual_now = absl::Milliseconds(9);
  EXPECT_EQ(manual_pool.TrimIdle(), 0u);
  EXPECT_EQ(manual_pool.GetStats().cached_blocks, 3u);

  manual_now = absl::Milliseconds(10);
  EXPECT_EQ(manual_pool.TrimIdle(), 8u * 1024u);
  EXPECT_EQ(manual_pool.GetStats().cached_bytes, 2048u);
  EXPECT_EQ(manual_pool.GetStats().cached_blocks, 1u);

  manual_now = absl::Milliseconds(16);
  EXPECT_EQ(manual_pool.TrimIdle(), 2048u);
  EXPECT_EQ(manual_pool.GetStats().cached_bytes, 0u);

  // Opportunistic expiry on AcquireBlock (evicts expired entry before pop).
  ASSERT_OK(manual_pool.Allocate(4096));
  const Stats before_acquire = manual_pool.GetStats();
  manual_now = absl::Milliseconds(26);
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer trigger, manual_pool.Allocate(4096));
    EXPECT_TRUE(trigger.valid());
    EXPECT_TRUE(CheckStats(manual_pool,
                           {.cache_hits = before_acquire.cache_hits,
                            .cache_misses = before_acquire.cache_misses + 1}));
  }
  EXPECT_EQ(manual_pool.TrimAll(), 4096u);

  // Opportunistic expiry on BlockCache::Insert when a newer block returns.
  manual_now = absl::Milliseconds(30);
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer fresh_return,
                         manual_pool.Allocate(2048));
    ASSERT_OK_AND_ASSIGN(MutableBuffer stale_entry, manual_pool.Allocate(4096));
    stale_entry = MutableBuffer();  // Expires at t=40ms.
    EXPECT_EQ(manual_pool.GetStats().cached_bytes, 4096u);
    manual_now = absl::Milliseconds(40);
    fresh_return = MutableBuffer();  // Evicts expired 4096, caches 2048.
  }
  EXPECT_EQ(manual_pool.GetStats().cached_blocks, 1u);
  EXPECT_EQ(manual_pool.GetStats().cached_bytes, 2048u);
}

TEST(PooledHeapBufferAllocatorTest,
     BackgroundSleeperReclaimsIdleBlocksAcrossMultipleCycles) {
  const PooledHeapBufferAllocator pool =
      Peer::Create(MakeTestOptions({.idle_ttl = absl::Milliseconds(40)}));
  for (int cycle = 0; cycle < 2; ++cycle) {
    {
      ASSERT_OK_AND_ASSIGN(MutableBuffer buf, pool.Allocate(4096));
      EXPECT_TRUE(CheckAligned(buf, 4096));
    }
    EXPECT_TRUE(WaitUntilCachedBytesReaches(pool, 0, absl::Seconds(5)));
    EXPECT_EQ(pool.GetStats().cached_blocks, 0u);
  }
}

TEST(PooledHeapBufferAllocatorTest,
     WorksWithBufferFactoryHelpersAndOutlivesPoolDestruction) {
  const PooledHeapBufferAllocator pool = Peer::Create(MakeTestOptions());
  const std::vector<uint8_t> payload(4096, 0xAB);
  const uint8_t* first_ptr = nullptr;
  {
    ASSERT_OK_AND_ASSIGN(
        ImmutableBuffer first,
        CopyToImmutableBuffer(payload.data(), payload.size(), pool));
    EXPECT_FALSE(first.is_shm());
    EXPECT_THAT(first, ElementsAreArray(payload));
    first_ptr = first.data();
  }
  ASSERT_OK_AND_ASSIGN(MutableBuffer second,
                       AllocateMutableBuffer(payload.size(), pool));
  EXPECT_FALSE(second.is_shm());
  EXPECT_EQ(second.data(), first_ptr);

  ImmutableBuffer surviving;
  ImmutableBuffer slice;
  std::vector<uint8_t> expected(2048);
  std::iota(expected.begin(), expected.end(), uint8_t{1});
  {
    const std::unique_ptr<PooledHeapBufferAllocator> temp_pool =
        Peer::MakeUnique(MakeTestOptions());
    ASSERT_OK_AND_ASSIGN(
        ImmutableBuffer buf,
        CopyToImmutableBuffer(expected.data(), expected.size(), *temp_pool));
    surviving = buf;
    slice = buf.Slice(/*offset=*/256, /*length=*/64);
  }
  EXPECT_TRUE(surviving.valid());
  EXPECT_FALSE(surviving.is_shm());
  EXPECT_THAT(surviving, ElementsAreArray(expected));
  ASSERT_TRUE(slice.valid());
  EXPECT_EQ(slice.size(), 64u);
  EXPECT_EQ(slice.data()[0], expected[256]);
}

TEST(PooledHeapBufferAllocatorTest,
     UnfreezeOrCopyReclaimsUniquePooledBufferInPlace) {
  const PooledHeapBufferAllocator pool = Peer::Create(MakeTestOptions());
  const std::vector<uint8_t> payload(4096, 0xCD);
  const uint8_t* orig_ptr = nullptr;
  {
    ASSERT_OK_AND_ASSIGN(
        ImmutableBuffer frozen,
        CopyToImmutableBuffer(payload.data(), payload.size(), pool));
    orig_ptr = frozen.data();
    ASSERT_OK_AND_ASSIGN(MutableBuffer reclaimed,
                         UnfreezeOrCopy(std::move(frozen), pool));
    EXPECT_FALSE(frozen.valid());
    EXPECT_EQ(reclaimed.data(), orig_ptr);
    EXPECT_EQ(reclaimed.size(), payload.size());
    EXPECT_THAT(reclaimed, ElementsAreArray(payload));
    EXPECT_EQ(pool.GetStats().cached_blocks, 0u);
  }
  EXPECT_EQ(pool.GetStats().cached_blocks, 1u);
  ASSERT_OK_AND_ASSIGN(MutableBuffer reused, pool.Allocate(payload.size()));
  EXPECT_EQ(reused.data(), orig_ptr);
  EXPECT_EQ(pool.GetStats().cache_hits, 1u);
}

TEST(PooledHeapBufferAllocatorTest,
     ConcurrentAllocateFreezeSliceAndReleaseIsThreadSafe) {
  const Options opts = MakeTestOptions({.idle_ttl = absl::Milliseconds(20)});
  const PooledHeapBufferAllocator pool = Peer::Create(opts);
  constexpr int kNumThreads = 8;
  constexpr int kIterations = 150;
  std::atomic<int> failures{0};
  std::vector<std::thread> threads;
  for (int t = 0; t < kNumThreads; ++t) {
    threads.emplace_back([&pool, &failures, t]() {
      for (int i = 0; i < kIterations; ++i) {
        const size_t size = 1024u + static_cast<size_t>((t + i) % 5) * 1500u;
        absl::StatusOr<MutableBuffer> buf = pool.Allocate(size);
        if (!buf.ok() || !buf->valid() || buf->is_shm() ||
            buf->size() != size) {
          failures.fetch_add(1, std::memory_order_relaxed);
          continue;
        }
        const uint8_t tag = static_cast<uint8_t>((t * 31 + i) & 0xFF);
        std::memset(buf->data(), tag, size);
        absl::StatusOr<ImmutableBuffer> frozen =
            FreezeMutableBuffer(std::move(*buf));
        if (!frozen.ok() || frozen->data()[0] != tag ||
            frozen->data()[size - 1] != tag) {
          failures.fetch_add(1, std::memory_order_relaxed);
          continue;
        }
        ImmutableBuffer slice = frozen->Slice(/*offset=*/256, /*length=*/64);
        if (!slice.valid() || slice.data()[0] != tag) {
          failures.fetch_add(1, std::memory_order_relaxed);
        }
        if (i % 25 == 0) {
          pool.TrimIdle();
        }
        if (i % 50 == 0) {
          static_cast<void>(pool.GetStats());
          pool.TrimAll();
        }
      }
    });
  }
  for (std::thread& w : threads) {
    w.join();
  }
  EXPECT_EQ(failures.load(std::memory_order_relaxed), 0);
  const Stats s = pool.GetStats();
  EXPECT_LE(s.cached_bytes, opts.max_cached_bytes);
  EXPECT_EQ(s.cache_hits + s.cache_misses + s.uncached_allocations,
            static_cast<uint64_t>(kNumThreads * kIterations));
}

TEST(PooledHeapBufferAllocatorTest,
     ConcurrentPoolDestructionWhileWorkersReleaseBuffersIsSafe) {
  constexpr int kRounds = 12;
  constexpr int kNumThreads = 6;
  constexpr int kBuffersPerThread = 8;
  const Options opts = MakeTestOptions({.idle_ttl = absl::Milliseconds(20)});
  for (int round = 0; round < kRounds; ++round) {
    std::unique_ptr<PooledHeapBufferAllocator> pool = Peer::MakeUnique(opts);
    ASSERT_OK(pool->Allocate(4096));
    absl::Barrier all_allocated(kNumThreads + 1);
    std::atomic<int> failures{0};
    std::vector<std::thread> threads;
    for (int t = 0; t < kNumThreads; ++t) {
      threads.emplace_back([&pool, &all_allocated, &failures, t]() {
        std::vector<MutableBuffer> held;
        held.reserve(kBuffersPerThread);
        for (int i = 0; i < kBuffersPerThread; ++i) {
          absl::StatusOr<MutableBuffer> buf =
              pool->Allocate(2048u + static_cast<size_t>((t + i) % 3) * 1024u);
          if (!buf.ok()) {
            failures.fetch_add(1, std::memory_order_relaxed);
            continue;
          }
          held.push_back(std::move(*buf));
        }
        all_allocated.Block();
        held.clear();
      });
    }
    all_allocated.Block();
    pool.reset();
    for (std::thread& w : threads) {
      w.join();
    }
    EXPECT_EQ(failures.load(std::memory_order_relaxed), 0);
  }
}

TEST(PooledHeapBufferAllocatorTest,
     AutoTcmallocPolicyEvaluatesReleaseRateLazilyOnFirstAllocate) {
  FakeTcmallocProbeState probe{.active = false,
                               .release_rate_bytes_per_sec = 0};
  Options opts = MakeTestOptions();
  opts.tcmalloc_bypass_policy = TcmallocBypassPolicy::kBypassWhenNotReleasing;

  // 1. glibc (TCMalloc inactive): pooling stays active.
  {
    const PooledHeapBufferAllocator pool = Peer::CreateWithTcmallocProbe(
        opts, &ReadFakeTcmallocActive, &ReadFakeTcmallocReleaseRate, &probe);
    EXPECT_FALSE(pool.GetStats().bypassed);
    {
      ASSERT_OK_AND_ASSIGN(MutableBuffer buf, pool.Allocate(2048));
      EXPECT_TRUE(CheckAligned(buf, 2048));
    }
    EXPECT_TRUE(CheckStats(
        pool, {.cached_bytes = 2048, .cached_blocks = 1, .cache_misses = 1}));
  }

  // 2. Non-releasing TCMalloc (rate == 0): bypasses and stays frozen even if
  // release rate becomes non-zero after first Allocate().
  probe = {.active = true, .release_rate_bytes_per_sec = 0};
  {
    const PooledHeapBufferAllocator pool = Peer::CreateWithTcmallocProbe(
        opts, &ReadFakeTcmallocActive, &ReadFakeTcmallocReleaseRate, &probe);
    EXPECT_TRUE(pool.GetStats().bypassed);
    {
      ASSERT_OK_AND_ASSIGN(MutableBuffer buf, pool.Allocate(2048));
      EXPECT_TRUE(CheckAligned(buf, 2048));
    }
    EXPECT_TRUE(
        CheckStats(pool, {.bypassed = true, .uncached_allocations = 1}));

    probe.release_rate_bytes_per_sec = 25 * 1024 * 1024;
    EXPECT_TRUE(pool.GetStats().bypassed);
    {
      ASSERT_OK_AND_ASSIGN(MutableBuffer buf, pool.Allocate(2048));
      EXPECT_TRUE(CheckAligned(buf, 2048));
    }
    EXPECT_TRUE(
        CheckStats(pool, {.bypassed = true, .uncached_allocations = 2}));
  }

  // 3. Lazy evaluation: pool constructed before `main()` enables 25 MiB/s
  // release sees the updated rate on first Allocate() (even after GetStats())
  // and freezes pooling afterward.
  probe = {.active = true, .release_rate_bytes_per_sec = 0};
  {
    const PooledHeapBufferAllocator pool = Peer::CreateWithTcmallocProbe(
        opts, &ReadFakeTcmallocActive, &ReadFakeTcmallocReleaseRate, &probe);
    EXPECT_TRUE(pool.GetStats().bypassed);
    probe.release_rate_bytes_per_sec = 25 * 1024 * 1024;
    EXPECT_FALSE(pool.GetStats().bypassed);
    {
      ASSERT_OK_AND_ASSIGN(MutableBuffer buf, pool.Allocate(2048));
      EXPECT_TRUE(CheckAligned(buf, 2048));
    }
    EXPECT_TRUE(CheckStats(
        pool, {.cached_bytes = 2048, .cached_blocks = 1, .cache_misses = 1}));

    probe.release_rate_bytes_per_sec = 0;
    EXPECT_FALSE(pool.GetStats().bypassed);
    {
      ASSERT_OK_AND_ASSIGN(MutableBuffer buf, pool.Allocate(2048));
      EXPECT_TRUE(CheckAligned(buf, 2048));
    }
    EXPECT_TRUE(CheckStats(pool, {.cached_bytes = 2048,
                                  .cached_blocks = 1,
                                  .cache_hits = 1,
                                  .cache_misses = 1}));
  }

  // 4. `kBypassAlways` bypasses only when TCMalloc is active; `kNeverBypass`
  // pools even when TCMalloc is non-releasing.
  probe = {.active = true, .release_rate_bytes_per_sec = 25 * 1024 * 1024};
  Options always_opts = opts;
  always_opts.tcmalloc_bypass_policy = TcmallocBypassPolicy::kBypassAlways;
  EXPECT_TRUE(
      Peer::CreateWithTcmallocProbe(always_opts, &ReadFakeTcmallocActive,
                                    &ReadFakeTcmallocReleaseRate, &probe)
          .GetStats()
          .bypassed);
  probe = {.active = false, .release_rate_bytes_per_sec = 0};
  EXPECT_FALSE(
      Peer::CreateWithTcmallocProbe(always_opts, &ReadFakeTcmallocActive,
                                    &ReadFakeTcmallocReleaseRate, &probe)
          .GetStats()
          .bypassed);

  probe = {.active = true, .release_rate_bytes_per_sec = 0};
  Options never_opts = opts;
  never_opts.tcmalloc_bypass_policy = TcmallocBypassPolicy::kNeverBypass;
  EXPECT_FALSE(
      Peer::CreateWithTcmallocProbe(never_opts, &ReadFakeTcmallocActive,
                                    &ReadFakeTcmallocReleaseRate, &probe)
          .GetStats()
          .bypassed);
}

}  // namespace
}  // namespace intrinsic
