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

#include <algorithm>
#include <atomic>
#include <bit>
#include <cstddef>
#include <cstdint>
#include <deque>
#include <iterator>
#include <list>
#include <memory>
#include <new>
#include <optional>
#include <utility>
#include <vector>

#include "absl/base/config.h"
#include "absl/base/nullability.h"
#include "absl/base/thread_annotations.h"
#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/synchronization/mutex.h"
#include "intrinsic/middleware/buffers/allocators/heap_buffer_allocator.h"
#include "intrinsic/middleware/buffers/buffer_internal.h"
#include "intrinsic/middleware/buffers/mutable_buffer.h"

namespace intrinsic {
namespace {

using ::intrinsic::buffer_internal::AlignedBytePtr;
using ::intrinsic::buffer_internal::AllocateAlignedBytes;
using ::intrinsic::buffer_internal::BufferControlBlock;
using ::intrinsic::buffer_internal::PrivateAccessor;

// Bypass pooling under ASan/HWASan/MSan/RTSan; keep active under TSan.
#if defined(ABSL_HAVE_ADDRESS_SANITIZER) ||                              \
    defined(ABSL_HAVE_HWADDRESS_SANITIZER) ||                            \
    defined(ABSL_HAVE_MEMORY_SANITIZER) || defined(ADDRESS_SANITIZER) || \
    defined(MEMORY_SANITIZER) || defined(REALTIME_SANITIZER) ||          \
    ABSL_HAVE_FEATURE(realtime_sanitizer)
constexpr bool kBypassForSanitizer = true;
#else
constexpr bool kBypassForSanitizer = false;
#endif

// Immutable quarter-octave geometric size classes (`1.0x`, `1.25x`, `1.5x`,
// `1.75x` per power of two) covering `[min_pooled_bytes, max_block_bytes]`
// with <= 25% worst-case slack and zero `size_t` overflow.
class BucketLayout {
 public:
  BucketLayout(size_t min_pooled_bytes, size_t max_block_bytes)
      : min_pooled_bytes_(min_pooled_bytes), max_block_bytes_(max_block_bytes) {
    size_t base = std::max<size_t>(std::bit_floor(min_pooled_bytes), size_t{4});
    while (base <= max_block_bytes) {
      const size_t quarter = base / 4;
      const size_t max_step =
          std::min<size_t>(3, (max_block_bytes - base) / quarter);
      for (size_t step = 0; step <= max_step; ++step) {
        const size_t candidate = base + step * quarter;
        if (candidate >= min_pooled_bytes) {
          capacities_.push_back(candidate);
        }
      }
      if (base > max_block_bytes / 2) {
        break;
      }
      base *= 2;
    }
    if (capacities_.empty() || capacities_.back() < max_block_bytes) {
      capacities_.push_back(max_block_bytes);
    }
  }

  size_t bucket_count() const noexcept { return capacities_.size(); }
  size_t capacity_of(size_t idx) const noexcept { return capacities_[idx]; }

  std::optional<size_t> FindBucketIndex(size_t size) const noexcept {
    if (size < min_pooled_bytes_ || size > max_block_bytes_) {
      return std::nullopt;
    }
    const auto it =
        std::lower_bound(capacities_.begin(), capacities_.end(), size);
    return static_cast<size_t>(std::distance(capacities_.begin(), it));
  }

 private:
  size_t min_pooled_bytes_;
  size_t max_block_bytes_;
  std::vector<size_t> capacities_;
};

struct PoolConfig {
  size_t max_cached_bytes;
  BucketLayout buckets;
};

struct LruEntry {
  size_t bucket_index;
  AlignedBytePtr storage;
};
using LruList = std::list<LruEntry>;

// Unsynchronized, bounded per-bucket LIFO cache with global oldest-first
// eviction. Caller holds `mutex_` on all calls and destroys `to_free` outside
// the lock so `munmap` never runs under contention.
class BlockCache {
 public:
  explicit BlockCache(const PoolConfig* absl_nonnull config)
      : config_(config), buckets_(config->buckets.bucket_count()) {}

  size_t cached_bytes() const noexcept { return cached_bytes_; }
  size_t cached_blocks() const noexcept { return cached_blocks_; }

  AlignedBytePtr PopLifo(size_t bucket_index) noexcept {
    auto& bucket = buckets_[bucket_index];
    if (bucket.empty()) {
      return nullptr;
    }
    const LruList::iterator lru_it = bucket.back();
    bucket.pop_back();
    AlignedBytePtr storage = std::move(lru_it->storage);
    lru_.erase(lru_it);
    cached_bytes_ -= config_->buckets.capacity_of(bucket_index);
    --cached_blocks_;
    return storage;
  }

  // Splices evicted blocks onto `to_free`; returns `storage` on metadata OOM
  // so the caller frees outside `mutex_`.
  AlignedBytePtr Insert(AlignedBytePtr storage, size_t bucket_index,
                        LruList* absl_nonnull to_free) noexcept {
    const size_t capacity = config_->buckets.capacity_of(bucket_index);
    if (capacity > config_->max_cached_bytes) {
      return storage;
    }
    while (!lru_.empty() &&
           cached_bytes_ > config_->max_cached_bytes - capacity) {
      EvictOldest(to_free);
    }
#if defined(__cpp_exceptions)
    try {
      lru_.emplace_back(LruEntry{bucket_index, nullptr});
      const LruList::iterator lru_it = std::prev(lru_.end());
      buckets_[bucket_index].push_back(lru_it);
      lru_it->storage = std::move(storage);
    } catch (const std::bad_alloc&) {
      if (!lru_.empty() && lru_.back().storage == nullptr) {
        lru_.pop_back();
      }
      return storage;
    }
#else
    lru_.emplace_back(LruEntry{bucket_index, std::move(storage)});
    buckets_[bucket_index].push_back(std::prev(lru_.end()));
#endif
    cached_bytes_ += capacity;
    ++cached_blocks_;
    return nullptr;
  }

  size_t DrainAll(LruList* absl_nonnull to_free) noexcept {
    size_t freed_bytes = 0;
    while (!lru_.empty()) {
      freed_bytes += EvictOldest(to_free);
    }
    return freed_bytes;
  }

 private:
  size_t EvictOldest(LruList* absl_nonnull to_free) noexcept {
    const LruList::iterator oldest = lru_.begin();
    const size_t victim_idx = oldest->bucket_index;
    buckets_[victim_idx].pop_front();
    to_free->splice(to_free->end(), lru_, oldest);
    const size_t capacity = config_->buckets.capacity_of(victim_idx);
    cached_bytes_ -= capacity;
    --cached_blocks_;
    return capacity;
  }

  const PoolConfig* absl_nonnull config_;
  std::vector<std::deque<LruList::iterator>> buckets_;
  LruList lru_;
  size_t cached_bytes_ = 0;
  size_t cached_blocks_ = 0;
};

}  // namespace

class PooledHeapBufferAllocator::PoolState {
 public:
  struct AcquireResult {
    AlignedBytePtr storage;
    bool cache_hit = false;
  };

  class Ref {
   public:
    explicit Ref(PoolState* state) noexcept : state_(state) {
      if (state_ != nullptr) state_->Retain();
    }
    Ref(Ref&& other) noexcept : state_(std::exchange(other.state_, nullptr)) {}
    Ref(const Ref&) = delete;
    Ref& operator=(const Ref&) = delete;
    Ref& operator=(Ref&&) = delete;
    ~Ref() {
      if (state_ != nullptr) state_->Release();
    }
    PoolState* get() const noexcept { return state_; }

   private:
    PoolState* state_;
  };

  class ControlBlock final : public BufferControlBlock {
   public:
    ControlBlock(AlignedBytePtr storage, size_t bucket_index,
                 Ref pool_state) noexcept
        : storage_(std::move(storage)),
          bucket_index_(bucket_index),
          pool_state_(std::move(pool_state)) {}
    ~ControlBlock() override {
      if (PoolState* state = pool_state_.get(); state != nullptr) {
        state->Return(std::move(storage_), bucket_index_);
      }
    }
    [[nodiscard]] bool IsWritable() const noexcept override { return true; }

   private:
    AlignedBytePtr storage_;
    size_t bucket_index_;
    Ref pool_state_;
  };

  explicit PoolState(PoolConfig config)
      : config_(std::move(config)), cache_(&config_) {}
  void Retain() noexcept { ref_count_.fetch_add(1, std::memory_order_relaxed); }
  void Release() noexcept {
    if (ref_count_.fetch_sub(1, std::memory_order_acq_rel) == 1) delete this;
  }
  std::optional<size_t> FindBucketIndex(size_t size) const noexcept {
    return config_.buckets.FindBucketIndex(size);
  }

  AcquireResult AcquireBlock(size_t bucket_index) {
    AlignedBytePtr storage;
    {
      absl::MutexLock lock(mutex_);
      if (!closed_) {
        storage = cache_.PopLifo(bucket_index);
      }
    }
    if (storage != nullptr) {
      return {.storage = std::move(storage), .cache_hit = true};
    }
    const size_t capacity = config_.buckets.capacity_of(bucket_index);
    AlignedBytePtr fresh = AllocateAlignedBytes(capacity);
    if (fresh == nullptr && TrimAll() > 0) {
      fresh = AllocateAlignedBytes(capacity);
    }
    return {.storage = std::move(fresh), .cache_hit = false};
  }

  void Return(AlignedBytePtr storage, size_t bucket_index) noexcept {
    if (storage == nullptr) {
      return;
    }
    LruList to_free;
    AlignedBytePtr uncached;
    {
      absl::MutexLock lock(mutex_);
      uncached =
          closed_ ? std::move(storage)
                  : cache_.Insert(std::move(storage), bucket_index, &to_free);
    }
  }

  size_t TrimAll() {
    LruList to_free;
    size_t freed_bytes = 0;
    {
      absl::MutexLock lock(mutex_);
      freed_bytes = cache_.DrainAll(&to_free);
    }
    return freed_bytes;
  }

  void FillCacheStats(
      PooledHeapBufferAllocator::Stats* absl_nonnull stats) const {
    absl::MutexLock lock(mutex_);
    stats->cached_bytes = cache_.cached_bytes();
    stats->cached_blocks = cache_.cached_blocks();
  }

  void Shutdown() noexcept {
    LruList to_free;
    {
      absl::MutexLock lock(mutex_);
      closed_ = true;
      cache_.DrainAll(&to_free);
    }
  }

  static PoolState* Create(const PooledHeapBufferAllocator::Options& options,
                           bool honor_sanitizer_bypass) noexcept {
    const size_t min_pooled = std::max<size_t>(options.min_pooled_bytes, 1);
    const size_t max_block =
        std::min(options.max_block_bytes, options.max_cached_bytes);
    if ((honor_sanitizer_bypass && kBypassForSanitizer) || max_block == 0 ||
        min_pooled > max_block) {
      return nullptr;
    }
#if defined(__cpp_exceptions)
    try {
      return new PoolState(
          PoolConfig{.max_cached_bytes = options.max_cached_bytes,
                     .buckets = BucketLayout(min_pooled, max_block)});
    } catch (const std::bad_alloc&) {
      return nullptr;
    }
#else
    return new (std::nothrow)
        PoolState(PoolConfig{.max_cached_bytes = options.max_cached_bytes,
                             .buckets = BucketLayout(min_pooled, max_block)});
#endif
  }

 private:
  const PoolConfig config_;
  std::atomic<size_t> ref_count_{1};
  mutable absl::Mutex mutex_;
  BlockCache cache_ ABSL_GUARDED_BY(mutex_);
  bool closed_ ABSL_GUARDED_BY(mutex_) = false;
};

PooledHeapBufferAllocator::PooledHeapBufferAllocator()
    : PooledHeapBufferAllocator(Options{}) {}

PooledHeapBufferAllocator::PooledHeapBufferAllocator(Options options)
    : PooledHeapBufferAllocator(options, /*honor_sanitizer_bypass=*/true) {}

PooledHeapBufferAllocator::PooledHeapBufferAllocator(
    Options options, bool honor_sanitizer_bypass)
    : state_(PoolState::Create(options, honor_sanitizer_bypass)) {}

PooledHeapBufferAllocator::~PooledHeapBufferAllocator() {
  if (state_ != nullptr) {
    state_->Shutdown();
    state_->Release();
  }
}

absl::StatusOr<MutableBuffer> PooledHeapBufferAllocator::Allocate(
    size_t size) const {
  const std::optional<size_t> bucket_index = (state_ != nullptr && size > 0)
                                                 ? state_->FindBucketIndex(size)
                                                 : std::nullopt;
  if (!bucket_index.has_value()) {
    absl::StatusOr<MutableBuffer> buf =
        HeapBufferAllocator::Instance().Allocate(size);
    if (buf.ok()) {
      uncached_allocations_.fetch_add(1, std::memory_order_relaxed);
    }
    return buf;
  }
  PoolState::AcquireResult acquired = state_->AcquireBlock(*bucket_index);
  if (acquired.storage == nullptr) {
    return absl::ResourceExhaustedError(
        "Failed to allocate aligned pooled heap buffer");
  }
  uint8_t* const data = acquired.storage.get();
  // Per C++ [expr.new], if `new (std::nothrow)` returns nullptr, arguments are
  // not evaluated, so `acquired.storage` frees cleanly on exit.
  auto* impl = new (std::nothrow) PoolState::ControlBlock(
      std::move(acquired.storage), *bucket_index, PoolState::Ref(state_));
  if (impl == nullptr) {
    return absl::ResourceExhaustedError(
        "Failed to allocate MutableBuffer control block");
  }
  (acquired.cache_hit ? cache_hits_ : cache_misses_)
      .fetch_add(1, std::memory_order_relaxed);
  return PrivateAccessor::CreateMutableBuffer(data, size, impl,
                                              /*is_shm=*/false);
}

size_t PooledHeapBufferAllocator::TrimAll() const {
  return state_ != nullptr ? state_->TrimAll() : 0;
}

PooledHeapBufferAllocator::Stats PooledHeapBufferAllocator::GetStats() const {
  Stats stats;
  stats.cache_hits = cache_hits_.load(std::memory_order_relaxed);
  stats.cache_misses = cache_misses_.load(std::memory_order_relaxed);
  stats.uncached_allocations =
      uncached_allocations_.load(std::memory_order_relaxed);
  if (state_ == nullptr) {
    stats.bypassed = true;
    return stats;
  }
  state_->FillCacheStats(&stats);
  return stats;
}

}  // namespace intrinsic
