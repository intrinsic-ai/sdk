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

#ifndef INTRINSIC_MIDDLEWARE_BUFFERS_ALLOCATORS_SHM_BUFFER_ALLOCATOR_H_
#define INTRINSIC_MIDDLEWARE_BUFFERS_ALLOCATORS_SHM_BUFFER_ALLOCATOR_H_

#include <cstddef>
#include <cstdint>
#include <memory>

#include "absl/status/statusor.h"
#include "intrinsic/middleware/buffers/allocators/buffer_allocator.h"
#include "intrinsic/middleware/buffers/mutable_buffer.h"

namespace intrinsic {

// RAII, thread-safe allocator backed by a session-scoped Zenoh POSIX shared
// memory provider.
//
// Each `ShmBufferAllocator` owns one dedicated SHM pool created via
// `imw_create_shm_provider()` and destroys it in `~ShmBufferAllocator()`.
// Allocations are fail-fast (`Allocate()` returns
// `absl::StatusCode::kResourceExhausted` when the pool is full); callers that
// want heap fallback should compose `HeapBufferAllocator::Instance()`
// explicitly.
//
// Lifetime:
//   - Requires an initialized IMW/PubSub session with shared memory enabled in
//     its Zenoh config when calling `Create()`.
//   - Keep the allocator alive while threads are calling `Allocate()` (or reset
//     the `std::unique_ptr` after joining worker threads during shutdown).
//   - Buffers returned by `Allocate()` manage their own SHM references and
//     remain valid even after `ShmBufferAllocator` is destroyed or the session
//     tears down.
class ShmBufferAllocator final : public BufferAllocator {
 public:
  struct Options {
    // Total SHM pool capacity in bytes (must be non-zero; rounded up to a
    // multiple of `alignment_bytes`).
    size_t pool_size_bytes = 0;
    // Power-of-two byte alignment in [256, 4096] bytes
    // (`MutableBuffer::kAlignment` up to portable page size).
    size_t alignment_bytes = MutableBuffer::kAlignment;
  };

  // Creates a new session-scoped SHM pool with `options`.
  //
  // Possible error status codes:
  //   - absl::StatusCode::kFailedPrecondition: IMW is not initialized or
  //     session is tearing down.
  //   - absl::StatusCode::kUnimplemented: Shared memory is disabled in the
  //     active session's Zenoh config.
  //   - absl::StatusCode::kInvalidArgument: `options.pool_size_bytes` is zero
  //     or overflows alignment, or `options.alignment_bytes` is not a power of
  //     two in [256, 4096] bytes.
  //   - absl::StatusCode::kInternal: Zenoh layout or POSIX SHM provider
  //     creation failed.
  [[nodiscard]] static absl::StatusOr<std::unique_ptr<ShmBufferAllocator>>
  Create(Options options);

  ShmBufferAllocator(const ShmBufferAllocator&) = delete;
  ShmBufferAllocator& operator=(const ShmBufferAllocator&) = delete;

  ~ShmBufferAllocator();

  // Allocates a writable buffer of `size` bytes. Non-zero allocations come from
  // this allocator's SHM pool aligned to `options.alignment_bytes`
  // (`is_shm() == true`); zero-byte allocations return a valid empty host
  // buffer (`is_shm() == false`) aligned to `MutableBuffer::kAlignment` (256
  // bytes).
  //
  // Possible error status codes:
  //   - absl::StatusCode::kFailedPrecondition: IMW session has torn down.
  //   - absl::StatusCode::kNotFound: Underlying SHM provider is no longer
  //     active in the current session.
  //   - absl::StatusCode::kInvalidArgument: `size` exceeds the maximum valid
  //     layout size for `options.alignment_bytes`.
  //   - absl::StatusCode::kResourceExhausted: Pool is out of memory or
  //     fragmented after garbage collection and defragmentation.
  //   - absl::StatusCode::kInternal: Unexpected Zenoh allocation or wrapping
  //     failure.
  [[nodiscard]] absl::StatusOr<MutableBuffer> Allocate(
      size_t size) const override;

 private:
  explicit ShmBufferAllocator(uint64_t provider_id) noexcept;

  const uint64_t provider_id_;
};

}  // namespace intrinsic

#endif  // INTRINSIC_MIDDLEWARE_BUFFERS_ALLOCATORS_SHM_BUFFER_ALLOCATOR_H_
