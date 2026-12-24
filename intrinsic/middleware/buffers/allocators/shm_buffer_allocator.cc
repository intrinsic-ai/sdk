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

#include "intrinsic/middleware/buffers/allocators/shm_buffer_allocator.h"

#include <cstddef>
#include <cstdint>
#include <memory>
#include <type_traits>

#include "absl/log/log.h"
#include "absl/memory/memory.h"
#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "intrinsic/middleware/buffers/mutable_buffer.h"
#include "intrinsic/middleware/imw.h"

namespace intrinsic {

static_assert(std::is_same_v<imw_shm_provider_id_t, uint64_t>,
              "ShmBufferAllocator::provider_id_ must match "
              "imw_shm_provider_id_t");
static_assert(MutableBuffer::kAlignment == kImwMinShmProviderAlignmentBytes,
              "Default ShmBufferAllocator alignment must match IMW minimum");

ShmBufferAllocator::ShmBufferAllocator(uint64_t provider_id) noexcept
    : provider_id_(provider_id) {}

absl::StatusOr<std::unique_ptr<ShmBufferAllocator>> ShmBufferAllocator::Create(
    Options options) {
  const absl::StatusOr<imw_shm_provider_id_t> provider_id =
      imw_create_shm_provider({
          .pool_size_bytes = options.pool_size_bytes,
          .alignment_bytes = options.alignment_bytes,
      });
  if (!provider_id.ok()) {
    return provider_id.status();
  }
  return absl::WrapUnique(new ShmBufferAllocator(*provider_id));
}

ShmBufferAllocator::~ShmBufferAllocator() {
  const absl::Status status = imw_destroy_shm_provider(provider_id_);
  if (!status.ok() && !absl::IsFailedPrecondition(status) &&
      !absl::IsNotFound(status)) {
    LOG(WARNING) << "Failed to destroy SHM provider " << provider_id_ << ": "
                 << status;
  }
}

absl::StatusOr<MutableBuffer> ShmBufferAllocator::Allocate(size_t size) const {
  return imw_allocate_shm_buffer(provider_id_, size);
}

}  // namespace intrinsic
