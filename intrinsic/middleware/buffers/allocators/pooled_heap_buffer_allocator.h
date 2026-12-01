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

#ifndef INTRINSIC_MIDDLEWARE_BUFFERS_ALLOCATORS_POOLED_HEAP_BUFFER_ALLOCATOR_H_
#define INTRINSIC_MIDDLEWARE_BUFFERS_ALLOCATORS_POOLED_HEAP_BUFFER_ALLOCATOR_H_

#include <atomic>
#include <cstddef>
#include <cstdint>

#include "absl/status/statusor.h"
#include "intrinsic/middleware/buffers/allocators/buffer_allocator.h"
#include "intrinsic/middleware/buffers/mutable_buffer.h"

namespace intrinsic {

// Opt-in, bounded, thread-safe host heap buffer allocator that pools large
// 256-byte-aligned allocations to avoid repeated OS `mmap`/`munmap` and page
// fault overhead on multi-megabyte payloads.
//
// Pooling delegates directly to `HeapBufferAllocator::Instance()` when:
//   - Compiled under ASan, HWASan, MSan, or RTSan (TSan stays active).
//   - `Options` disable caching (`max_cached_bytes == 0`,
//     `max_block_bytes == 0`, or `min_pooled_bytes` exceeds
//     `std::min(max_block_bytes, max_cached_bytes)`).
//   - Initial pool-state allocation fails under OOM (`GetStats().bypassed`
//     reports `true`).
//
// Scope instances to a client, service, or pipeline rather than per RPC and
// keep alive during `Allocate()`; returned buffers outlive the pool safely and
// retain up to `max_cached_bytes` until `TrimAll()` or destruction (locks
// mutex).
class PooledHeapBufferAllocator final : public BufferAllocator {
 public:
  struct Options {
    // Hard cap on idle cached bytes (`0` disables pooling). In-flight buffers
    // do not count toward this cap.
    size_t max_cached_bytes = 256 * 1024 * 1024;
    // Minimum requested byte size eligible for pooling.
    size_t min_pooled_bytes = 4 * 1024 * 1024;
    // Maximum cached block capacity (`0` disables pooling); larger requests
    // delegate to heap.
    size_t max_block_bytes = 256 * 1024 * 1024;
  };

  struct Stats {
    size_t cached_bytes = 0;
    size_t cached_blocks = 0;
    bool bypassed = false;
    uint64_t cache_hits = 0;
    uint64_t cache_misses = 0;
    uint64_t uncached_allocations = 0;
    bool operator==(const Stats&) const = default;
  };

  PooledHeapBufferAllocator();
  explicit PooledHeapBufferAllocator(Options options);
  PooledHeapBufferAllocator(const PooledHeapBufferAllocator&) = delete;
  PooledHeapBufferAllocator& operator=(const PooledHeapBufferAllocator&) =
      delete;
  ~PooledHeapBufferAllocator();

  // Allocates a 256-byte-aligned buffer (`is_shm() == false`). Blocks return to
  // the pool when the last `MutableBuffer`/`ImmutableBuffer` handle drops.
  [[nodiscard]] absl::StatusOr<MutableBuffer> Allocate(
      size_t size) const override;

  // Evicts all idle cached blocks immediately and returns total bytes freed.
  size_t TrimAll() const;

  // Returns a point-in-time snapshot of cache usage, bypass state, and counts.
  [[nodiscard]] Stats GetStats() const;

 private:
  class PoolState;
  friend class PooledHeapBufferAllocatorTestPeer;

  PooledHeapBufferAllocator(Options options, bool honor_sanitizer_bypass);

  // Intrusively refcounted (avoids `libc++` `__release_weak` TSan false
  // positives); null when bypassed (delegates to `HeapBufferAllocator`).
  PoolState* const state_;
  mutable std::atomic<uint64_t> cache_hits_{0};
  mutable std::atomic<uint64_t> cache_misses_{0};
  mutable std::atomic<uint64_t> uncached_allocations_{0};
};

}  // namespace intrinsic

#endif  // INTRINSIC_MIDDLEWARE_BUFFERS_ALLOCATORS_POOLED_HEAP_BUFFER_ALLOCATOR_H_
