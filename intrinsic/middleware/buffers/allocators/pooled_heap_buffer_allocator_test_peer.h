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

#ifndef INTRINSIC_MIDDLEWARE_BUFFERS_ALLOCATORS_POOLED_HEAP_BUFFER_ALLOCATOR_TEST_PEER_H_
#define INTRINSIC_MIDDLEWARE_BUFFERS_ALLOCATORS_POOLED_HEAP_BUFFER_ALLOCATOR_TEST_PEER_H_

#include <cstddef>
#include <cstdint>
#include <memory>

#include "absl/time/clock.h"
#include "absl/time/time.h"
#include "gtest/gtest.h"
#include "intrinsic/middleware/buffers/allocators/pooled_heap_buffer_allocator.h"
#include "intrinsic/middleware/buffers/mutable_buffer.h"

namespace intrinsic {

namespace pooled_allocator_test {

struct InitOverrides {
  bool honor_sanitizer_bypass = false;
  absl::Duration (*monotonic_now)(void*) = nullptr;
  void* clock_context = nullptr;
  bool enable_sleeper = true;
  bool (*is_tcmalloc_active)(void*) = nullptr;
  size_t (*tcmalloc_release_rate_bytes_per_sec)(void*) = nullptr;
  void* probe_context = nullptr;
};

}  // namespace pooled_allocator_test

class PooledHeapBufferAllocatorTestPeer {
 public:
  using Overrides = pooled_allocator_test::InitOverrides;

  static PooledHeapBufferAllocator Create(
      PooledHeapBufferAllocator::Options options, Overrides overrides = {}) {
    return PooledHeapBufferAllocator(ToInitParams(options, overrides));
  }
  static std::unique_ptr<PooledHeapBufferAllocator> MakeUnique(
      PooledHeapBufferAllocator::Options options, Overrides overrides = {}) {
    return std::unique_ptr<PooledHeapBufferAllocator>(
        new PooledHeapBufferAllocator(ToInitParams(options, overrides)));
  }
  static bool IsTcmallocActive() noexcept {
    return PooledHeapBufferAllocator::IsTcmallocActive();
  }
  static size_t TcmallocBackgroundReleaseBytesPerSec() noexcept {
    return PooledHeapBufferAllocator::TcmallocBackgroundReleaseBytesPerSec();
  }

 private:
  static PooledHeapBufferAllocator::InitParams ToInitParams(
      PooledHeapBufferAllocator::Options options, Overrides overrides) {
    return PooledHeapBufferAllocator::InitParams{
        .options = options,
        .honor_sanitizer_bypass = overrides.honor_sanitizer_bypass,
        .monotonic_now = overrides.monotonic_now,
        .clock_context = overrides.clock_context,
        .enable_sleeper = overrides.enable_sleeper,
        .is_tcmalloc_active = overrides.is_tcmalloc_active,
        .tcmalloc_release_rate_bytes_per_sec =
            overrides.tcmalloc_release_rate_bytes_per_sec,
        .probe_context = overrides.probe_context,
    };
  }
};

namespace pooled_allocator_test {

struct TestOptions {
  size_t max_cached_bytes = 32 * 1024;
  size_t min_pooled_bytes = 1024;
  size_t max_block_bytes = 16 * 1024;
  absl::Duration idle_ttl = absl::Seconds(30);
};

inline absl::Duration ReadManualClock(void* context) {
  return *static_cast<const absl::Duration*>(context);
}

inline bool WaitUntilCachedBytesReaches(const PooledHeapBufferAllocator& pool,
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

inline PooledHeapBufferAllocator::Options MakeTestOptions(
    TestOptions opts = {}) {
  return {.max_cached_bytes = opts.max_cached_bytes,
          .min_pooled_bytes = opts.min_pooled_bytes,
          .max_block_bytes = opts.max_block_bytes,
          .tcmalloc_bypass_policy =
              PooledHeapBufferAllocator::TcmallocBypassPolicy::kNeverBypass,
          .idle_ttl = opts.idle_ttl};
}

inline ::testing::AssertionResult CheckAligned(const MutableBuffer& buf,
                                               size_t expected_size) {
  if (!buf.valid() || buf.is_shm() || buf.size() != expected_size ||
      buf.alignment() != MutableBuffer::kAlignment ||
      reinterpret_cast<uintptr_t>(buf.data()) % MutableBuffer::kAlignment !=
          0u) {
    return ::testing::AssertionFailure()
           << "buf={valid=" << buf.valid() << ", shm=" << buf.is_shm()
           << ", size=" << buf.size() << ", align=" << buf.alignment() << "}";
  }
  return ::testing::AssertionSuccess();
}

inline ::testing::AssertionResult CheckStats(
    const PooledHeapBufferAllocator& pool,
    const PooledHeapBufferAllocator::Stats& expected) {
  const PooledHeapBufferAllocator::Stats s = pool.GetStats();
  if (s == expected) return ::testing::AssertionSuccess();
  return ::testing::AssertionFailure()
         << "actual={bypassed=" << s.bypassed << ", bytes=" << s.cached_bytes
         << ", blocks=" << s.cached_blocks << ", hits=" << s.cache_hits
         << ", misses=" << s.cache_misses
         << ", uncached=" << s.uncached_allocations << "}";
}

}  // namespace pooled_allocator_test
}  // namespace intrinsic

#endif  // INTRINSIC_MIDDLEWARE_BUFFERS_ALLOCATORS_POOLED_HEAP_BUFFER_ALLOCATOR_TEST_PEER_H_
