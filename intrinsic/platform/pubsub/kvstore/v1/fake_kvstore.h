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

#ifndef INTRINSIC_PLATFORM_PUBSUB_KVSTORE_V1_FAKE_KVSTORE_H_
#define INTRINSIC_PLATFORM_PUBSUB_KVSTORE_V1_FAKE_KVSTORE_H_

#include <memory>
#include <string>

#include "absl/status/statusor.h"
#include "intrinsic/platform/pubsub/kvstore/v1/kvstore.h"

namespace intrinsic::kvstore::v1 {

// PubSub-free, shared-state in-memory KVStore backend for unit tests.
//
// All `KeyValueStore` handles opened from the same `FakeBackend` (or its
// copies, which alias the same underlying state) share one backing keyspace
// keyed by full Zenoh path ("<store_prefix>/<key>"), so cross-service
// `MakeStorageLocation` + `FromStoreName` flows work without Zenoh or `PubSub`.
// Operations are thread-safe; a moved-from `FakeBackend` must only be assigned
// to or destroyed.
//
// Example:
//   kv::FakeBackend fake({.workcell_name = "cell-1"});
//   INTR_ASSIGN_OR_RETURN(kv::KeyValueStore store, fake.Open());
//   INTR_ASSIGN_OR_RETURN(kv::KeyValueStore repl,
//                         fake.Open(kv::WorkcellReplicated()));
class FakeBackend {
 public:
  struct Options {
    // Workcell name returned by `Open(WorkcellReplicated())`. If empty,
    // `Open(WorkcellReplicated())` checks whether "workcell_info" was seeded in
    // the local store before returning `NotFoundError`.
    std::string workcell_name;
  };

  FakeBackend();
  explicit FakeBackend(Options options);
  ~FakeBackend() = default;

  FakeBackend(const FakeBackend&) = default;
  FakeBackend& operator=(const FakeBackend&) = default;
  FakeBackend(FakeBackend&&) noexcept = default;
  FakeBackend& operator=(FakeBackend&&) noexcept = default;

  // Opens a `KeyValueStore` handle bound to `target` (defaults to `Local()`).
  absl::StatusOr<KeyValueStore> Open(const Target& target = Local(),
                                     const OpenOptions& options = {}) const;

 private:
  struct SharedState;
  class StoreBackendImpl;

  std::shared_ptr<SharedState> state_;
};

}  // namespace intrinsic::kvstore::v1

#endif  // INTRINSIC_PLATFORM_PUBSUB_KVSTORE_V1_FAKE_KVSTORE_H_
