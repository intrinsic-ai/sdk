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

#include <atomic>
#include <cstddef>
#include <cstdint>
#include <cstdlib>
#include <filesystem>
#include <memory>
#include <numeric>
#include <system_error>
#include <thread>
#include <type_traits>
#include <utility>
#include <vector>

#include "absl/status/status.h"
#include "absl/status/status_matchers.h"
#include "absl/status/statusor.h"
#include "gmock/gmock.h"
#include "gtest/gtest.h"
#include "intrinsic/middleware/buffers/allocators/buffer_allocator.h"
#include "intrinsic/middleware/buffers/buffer_factory.h"
#include "intrinsic/middleware/buffers/immutable_buffer.h"
#include "intrinsic/middleware/buffers/mutable_buffer.h"
#include "intrinsic/middleware/imw.h"
#include "internal/testing.h"

namespace intrinsic {
namespace {

using ::absl_testing::IsOk;
using ::absl_testing::StatusIs;
using ::testing::ElementsAreArray;
using ::testing::TempDir;

constexpr char kShmDisabledConfig[] = R"json({
  "mode": "peer",
  "listen": { "endpoints": ["tcp/127.0.0.1:0"] },
  "scouting": { "multicast": { "enabled": false } },
  "transport": {
    "shared_memory": { "enabled": false }
  }
})json";

constexpr char kShmEnabledConfig[] = R"json({
  "mode": "peer",
  "listen": { "endpoints": ["tcp/127.0.0.1:0"] },
  "scouting": { "multicast": { "enabled": false } },
  "transport": {
    "shared_memory": {
      "enabled": true,
      "transport_optimization": { "enabled": false }
    }
  }
})json";

// Points Zenoh's POSIX SHM backend at a test-private temporary directory so
// SHM segments never collide with other tests or pollute /dev/shm.
const std::filesystem::path& EnsureIsolatedZenohShmDir() {
  static const auto* const kShmDir = []() {
    auto* dir = new std::filesystem::path(std::filesystem::path(TempDir()) /
                                          "shm_buffer_allocator_test");
    std::error_code ec;
    std::filesystem::create_directories(*dir, ec);
    EXPECT_FALSE(ec) << ec.message();
    setenv("ZENOH_SHM_PATH", dir->c_str(), /*overwrite=*/1);
    return dir;
  }();
  return *kShmDir;
}

size_t CountShmFiles(const std::filesystem::path& dir) {
  size_t count = 0;
  std::error_code ec;
  std::filesystem::directory_iterator it(dir, ec);
  for (; !ec && it != std::filesystem::directory_iterator(); it.increment(ec)) {
    ++count;
  }
  EXPECT_FALSE(ec) << ec.message();
  return count;
}

class ScopedImwSession {
 public:
  explicit ScopedImwSession(const char* config) {
    EnsureIsolatedZenohShmDir();
    initialized_ = (imw_init(config) == IMW_OK);
  }

  ScopedImwSession(const ScopedImwSession&) = delete;
  ScopedImwSession& operator=(const ScopedImwSession&) = delete;

  ~ScopedImwSession() { Reset(); }

  bool initialized() const { return initialized_; }

  void Reset() {
    if (initialized_) {
      EXPECT_EQ(imw_fini(), IMW_OK);
      EXPECT_EQ(imw_destroy_session_when_unused(), IMW_OK);
      initialized_ = false;
    }
  }

 private:
  bool initialized_ = false;
};

TEST(ShmBufferAllocatorTest, EnforcesClosedBaseClassAndNonMovableTraits) {
  static_assert(std::is_base_of_v<BufferAllocator, ShmBufferAllocator>);
  static_assert(!std::is_copy_constructible_v<ShmBufferAllocator>);
  static_assert(!std::is_copy_assignable_v<ShmBufferAllocator>);
  static_assert(!std::is_move_constructible_v<ShmBufferAllocator>);
  static_assert(!std::is_move_assignable_v<ShmBufferAllocator>);
  static_assert(!std::is_default_constructible_v<ShmBufferAllocator>);
  static_assert(!std::is_constructible_v<ShmBufferAllocator,
                                         ShmBufferAllocator::Options>);

  const ShmBufferAllocator::Options default_options;
  EXPECT_EQ(default_options.pool_size_bytes, 0);
  EXPECT_EQ(default_options.alignment_bytes, MutableBuffer::kAlignment);
}

TEST(ShmBufferAllocatorTest,
     CreateFailsWhenSessionUninitializedDisabledOrOptionsInvalid) {
  ASSERT_FALSE(imw_is_initialized());
  EXPECT_THAT(ShmBufferAllocator::Create({.pool_size_bytes = 64 * 1024}),
              StatusIs(absl::StatusCode::kFailedPrecondition));

  {
    ScopedImwSession disabled_session(kShmDisabledConfig);
    ASSERT_TRUE(disabled_session.initialized());
    EXPECT_THAT(ShmBufferAllocator::Create({.pool_size_bytes = 64 * 1024}),
                StatusIs(absl::StatusCode::kUnimplemented));
  }

  {
    ScopedImwSession enabled_session(kShmEnabledConfig);
    ASSERT_TRUE(enabled_session.initialized());
    EXPECT_THAT(ShmBufferAllocator::Create({.pool_size_bytes = 0}),
                StatusIs(absl::StatusCode::kInvalidArgument));
    EXPECT_THAT(ShmBufferAllocator::Create(
                    {.pool_size_bytes = 64 * 1024, .alignment_bytes = 128}),
                StatusIs(absl::StatusCode::kInvalidArgument));
    EXPECT_THAT(ShmBufferAllocator::Create(
                    {.pool_size_bytes = 64 * 1024, .alignment_bytes = 300}),
                StatusIs(absl::StatusCode::kInvalidArgument));
    EXPECT_THAT(ShmBufferAllocator::Create(
                    {.pool_size_bytes = 64 * 1024, .alignment_bytes = 8192}),
                StatusIs(absl::StatusCode::kInvalidArgument));
  }
}

TEST(ShmBufferAllocatorTest,
     AllocatesAlignedShmBuffersThroughFactoryHelpersAndHandlesOom) {
  ScopedImwSession session(kShmEnabledConfig);
  ASSERT_TRUE(session.initialized());

  // 6 KiB pool fits at most one 4 KiB chunk, making exhaustion deterministic.
  ASSERT_OK_AND_ASSIGN(std::unique_ptr<ShmBufferAllocator> alloc_256,
                       ShmBufferAllocator::Create({.pool_size_bytes = 6144}));
  ASSERT_OK_AND_ASSIGN(std::unique_ptr<ShmBufferAllocator> alloc_4096,
                       ShmBufferAllocator::Create({.pool_size_bytes = 64 * 1024,
                                                   .alignment_bytes = 4096}));

  // Non-multiple size through AllocateMutableBuffer preserves SHM backing and
  // 256-byte alignment.
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer buf,
                         AllocateMutableBuffer(/*size=*/100, *alloc_256));
    EXPECT_TRUE(buf.valid());
    EXPECT_TRUE(buf.is_shm());
    EXPECT_EQ(buf.size(), 100);
    EXPECT_EQ(reinterpret_cast<uintptr_t>(buf.data()) % 256, 0);
  }

  // Zero-byte allocation succeeds as an aligned empty host buffer.
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer empty_buf,
                         AllocateMutableBuffer(/*size=*/0, *alloc_256));
    EXPECT_TRUE(empty_buf.valid());
    EXPECT_FALSE(empty_buf.is_shm());
    EXPECT_TRUE(empty_buf.empty());
    EXPECT_NE(empty_buf.data(), nullptr);
    EXPECT_EQ(reinterpret_cast<uintptr_t>(empty_buf.data()) %
                  MutableBuffer::kAlignment,
              0);
  }

  // CopyToImmutableBuffer and UnfreezeOrCopy preserve 4096-byte SHM alignment.
  std::vector<uint8_t> expected(1024);
  std::iota(expected.begin(), expected.end(), uint8_t{7});
  ASSERT_OK_AND_ASSIGN(
      ImmutableBuffer imm,
      CopyToImmutableBuffer(expected.data(), expected.size(), *alloc_4096));
  EXPECT_TRUE(imm.valid());
  EXPECT_TRUE(imm.is_shm());
  EXPECT_EQ(reinterpret_cast<uintptr_t>(imm.data()) % 4096, 0);
  EXPECT_THAT(imm, ElementsAreArray(expected));

  ASSERT_OK_AND_ASSIGN(MutableBuffer copied,
                       UnfreezeOrCopy(std::move(imm), *alloc_4096));
  EXPECT_TRUE(copied.valid());
  EXPECT_TRUE(copied.is_shm());
  EXPECT_EQ(reinterpret_cast<uintptr_t>(copied.data()) % 4096, 0);
  EXPECT_THAT(copied, ElementsAreArray(expected));

  // Pool exhaustion fails fast with kResourceExhausted and reclaims on drop.
  {
    ASSERT_OK_AND_ASSIGN(MutableBuffer held, alloc_256->Allocate(4096));
    EXPECT_TRUE(held.is_shm());
    EXPECT_THAT(alloc_256->Allocate(4096),
                StatusIs(absl::StatusCode::kResourceExhausted));
  }
  EXPECT_THAT(alloc_256->Allocate(4096), IsOk());

  // Concurrent Allocate() calls across multiple threads stay thread-safe.
  // Size the pool (128 KiB at 256-byte alignment = 256 x 512-byte slots) so
  // concurrent allocations never race on lazy GC reclamation.
  ASSERT_OK_AND_ASSIGN(
      std::unique_ptr<ShmBufferAllocator> concurrent_alloc,
      ShmBufferAllocator::Create({.pool_size_bytes = 128 * 1024}));
  const BufferAllocator& base_allocator = *concurrent_alloc;
  std::atomic<bool> failed{false};
  std::vector<std::thread> threads;
  threads.reserve(4);
  for (int t = 0; t < 4; ++t) {
    threads.emplace_back([&base_allocator, &failed]() {
      for (int i = 0; i < 32; ++i) {
        absl::StatusOr<MutableBuffer> buf = base_allocator.Allocate(512);
        if (!buf.ok() || !buf->is_shm() ||
            (reinterpret_cast<uintptr_t>(buf->data()) % 256) != 0) {
          failed.store(true);
          break;
        }
      }
    });
  }
  for (std::thread& thread : threads) {
    thread.join();
  }
  EXPECT_FALSE(failed.load());
}

TEST(ShmBufferAllocatorTest,
     DestructorReleasesProviderAndBuffersOutliveAllocatorAndSession) {
  std::vector<uint8_t> expected(1024);
  std::iota(expected.begin(), expected.end(), uint8_t{31});
  ImmutableBuffer survivor;

  {
    ScopedImwSession session(kShmEnabledConfig);
    ASSERT_TRUE(session.initialized());

    const size_t baseline_files = CountShmFiles(EnsureIsolatedZenohShmDir());
    ASSERT_OK_AND_ASSIGN(
        std::unique_ptr<ShmBufferAllocator> transient_alloc,
        ShmBufferAllocator::Create({.pool_size_bytes = 64 * 1024}));
    EXPECT_EQ(CountShmFiles(EnsureIsolatedZenohShmDir()), baseline_files + 1);
    transient_alloc = nullptr;
    EXPECT_EQ(CountShmFiles(EnsureIsolatedZenohShmDir()), baseline_files);

    // Buffer survives both allocator destruction and later session teardown.
    ASSERT_OK_AND_ASSIGN(
        std::unique_ptr<ShmBufferAllocator> survivor_alloc,
        ShmBufferAllocator::Create({.pool_size_bytes = 64 * 1024}));
    ASSERT_OK_AND_ASSIGN(survivor,
                         CopyToImmutableBuffer(expected.data(), expected.size(),
                                               *survivor_alloc));
    survivor_alloc = nullptr;
    EXPECT_THAT(survivor, ElementsAreArray(expected));

    // Destructor ignores expected kFailedPrecondition after session teardown.
    ASSERT_OK_AND_ASSIGN(
        std::unique_ptr<ShmBufferAllocator> teardown_survivor,
        ShmBufferAllocator::Create({.pool_size_bytes = 64 * 1024}));
    session.Reset();
    EXPECT_THAT(teardown_survivor->Allocate(256),
                StatusIs(absl::StatusCode::kFailedPrecondition));
    teardown_survivor = nullptr;
  }

  ASSERT_FALSE(imw_is_initialized());
  EXPECT_TRUE(survivor.valid());
  EXPECT_TRUE(survivor.is_shm());
  EXPECT_THAT(survivor, ElementsAreArray(expected));

  // Destructor ignores expected kNotFound when a stale allocator from a prior
  // session is destroyed after a fresh session starts, leaving new session
  // providers unaffected (no cross-session ID aliasing).
  std::unique_ptr<ShmBufferAllocator> stale_alloc;
  {
    ScopedImwSession first_session(kShmEnabledConfig);
    ASSERT_TRUE(first_session.initialized());
    ASSERT_OK_AND_ASSIGN(stale_alloc, ShmBufferAllocator::Create(
                                          {.pool_size_bytes = 64 * 1024}));
  }
  {
    ScopedImwSession second_session(kShmEnabledConfig);
    ASSERT_TRUE(second_session.initialized());
    ASSERT_OK_AND_ASSIGN(
        std::unique_ptr<ShmBufferAllocator> fresh_alloc,
        ShmBufferAllocator::Create({.pool_size_bytes = 64 * 1024}));
    EXPECT_THAT(stale_alloc->Allocate(256),
                StatusIs(absl::StatusCode::kNotFound));
    stale_alloc = nullptr;
    EXPECT_THAT(fresh_alloc->Allocate(256), IsOk());
  }
}

}  // namespace
}  // namespace intrinsic
