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

#include "intrinsic/platform/pubsub/kvstore/v1/fake_kvstore.h"

#include <memory>
#include <optional>
#include <string>
#include <utility>
#include <variant>
#include <vector>

#include "absl/base/attributes.h"
#include "absl/base/thread_annotations.h"
#include "absl/container/flat_hash_map.h"
#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_cat.h"
#include "absl/strings/str_split.h"
#include "absl/strings/string_view.h"
#include "absl/synchronization/mutex.h"
#include "google/protobuf/any.pb.h"
#include "intrinsic/middleware/buffers/allocators/buffer_allocator.h"
#include "intrinsic/middleware/buffers/buffer_factory.h"
#include "intrinsic/middleware/buffers/immutable_buffer.h"
#include "intrinsic/platform/common/proto/workcell_info.pb.h"
#include "intrinsic/platform/pubsub/kvstore/v1/key_validation.h"
#include "intrinsic/platform/pubsub/kvstore/v1/kvstore.h"
#include "intrinsic/platform/pubsub/kvstore/v1/store_backend.h"
#include "intrinsic/platform/pubsub/zenoh_util/zenoh_helpers.h"
#include "intrinsic/util/status/status_macros.h"

namespace intrinsic::kvstore::v1 {

using ::intrinsic::platform::proto::WorkcellInfo;

namespace {

using StoredValue = std::variant<google::protobuf::Any, ImmutableBuffer>;

}  // namespace

struct FakeBackend::SharedState {
  explicit SharedState(std::string configured_workcell)
      : workcell_name(std::move(configured_workcell)) {}

  const std::string workcell_name;
  absl::Mutex mutex;
  absl::flat_hash_map<std::string, StoredValue> entries ABSL_GUARDED_BY(mutex);
};

class FakeBackend::StoreBackendImpl final : public internal::StoreBackend {
 public:
  StoreBackendImpl(std::shared_ptr<FakeBackend::SharedState> state,
                   std::string store_prefix)
      : state_(std::move(state)), store_prefix_(std::move(store_prefix)) {}

  absl::string_view StorePrefix() const ABSL_ATTRIBUTE_LIFETIME_BOUND override {
    return store_prefix_;
  }

  absl::Status SetAny(absl::string_view key, const google::protobuf::Any& value,
                      const SetOptions& /*options*/) const override {
    return Put(key, value);
  }

  absl::Status SetRaw(absl::string_view key, ImmutableBuffer value,
                      const SetOptions& /*options*/) const override {
    // Preserve the 256-byte alignment contract of `GetRaw`, `GetAllRaw`, and
    // `CreateRawSubscription` when storing an unaligned `Slice()`.
    if (value.alignment() < ImmutableBuffer::kAlignment) {
      INTR_ASSIGN_OR_RETURN(value,
                            CopyToImmutableBuffer(value.data(), value.size()));
    }
    return Put(key, std::move(value));
  }

  absl::StatusOr<google::protobuf::Any> GetAny(
      absl::string_view key, const GetOptions& /*options*/) const override {
    return FindTyped<google::protobuf::Any>(key,
                                            "stores raw bytes, not a Protobuf");
  }

  absl::StatusOr<ImmutableBuffer> GetRaw(
      absl::string_view key, const GetOptions& /*options*/,
      const BufferAllocator& allocator) const override {
    INTR_ASSIGN_OR_RETURN(
        ImmutableBuffer stored,
        FindTyped<ImmutableBuffer>(key, "stores a Protobuf, not raw bytes"));
    return CopyToImmutableBuffer(stored.data(), stored.size(), allocator);
  }

  absl::StatusOr<absl::flat_hash_map<std::string, google::protobuf::Any>>
  GetAllAny(absl::string_view keyexpr,
            const GetAllOptions& /*options*/) const override {
    return CollectMatchingTyped<google::protobuf::Any>(keyexpr);
  }

  absl::StatusOr<absl::flat_hash_map<std::string, ImmutableBuffer>> GetAllRaw(
      absl::string_view keyexpr,
      const GetAllOptions& /*options*/) const override {
    return CollectMatchingTyped<ImmutableBuffer>(keyexpr);
  }

  absl::StatusOr<std::vector<std::string>> ListKeys(
      absl::string_view keyexpr,
      const ListOptions& /*options*/) const override {
    std::vector<std::string> keys;
    ForEachMatchingEntry(
        keyexpr, [&](absl::string_view key, const StoredValue& /*unused*/) {
          keys.emplace_back(key);
        });
    return keys;
  }

  absl::Status Delete(absl::string_view key,
                      const DeleteOptions& /*options*/) const override {
    const std::string full_key = internal::JoinStorePrefix(store_prefix_, key);
    absl::MutexLock lock(&state_->mutex);
    state_->entries.erase(full_key);
    return absl::OkStatus();
  }

  absl::Status DeleteMatching(
      absl::string_view keyexpr,
      const DeleteMatchingOptions& /*options*/) const override {
    const std::string full_pattern =
        internal::JoinStorePrefix(store_prefix_, keyexpr);
    const std::vector<absl::string_view> pattern_segs =
        absl::StrSplit(full_pattern, '/');
    absl::MutexLock lock(&state_->mutex);
    absl::erase_if(state_->entries, [&](const auto& entry) {
      if (!internal::StripStorePrefix(entry.first, store_prefix_).has_value()) {
        return false;
      }
      const std::vector<absl::string_view> key_segs =
          absl::StrSplit(entry.first, '/');
      return MatchesZenohKeyExprSegments(pattern_segs, key_segs);
    });
    return absl::OkStatus();
  }

  absl::StatusOr<std::unique_ptr<internal::SubscriptionHandle>> SubscribeAny(
      absl::string_view /*keyexpr*/,
      ValueCallback<google::protobuf::Any> /*callback*/,
      SubscriptionOptions /*options*/) const override {
    return absl::UnimplementedError(
        "FakeBackend subscriptions are added in the follow-up PR");
  }

  absl::StatusOr<std::unique_ptr<internal::SubscriptionHandle>> SubscribeRaw(
      absl::string_view /*keyexpr*/, RawValueCallback /*callback*/,
      SubscriptionOptions /*options*/) const override {
    return absl::UnimplementedError(
        "FakeBackend subscriptions are added in the follow-up PR");
  }

 private:
  template <typename ValueT>
  absl::Status Put(absl::string_view key, ValueT&& value) const {
    const std::string full_key = internal::JoinStorePrefix(store_prefix_, key);
    StoredValue stored(std::forward<ValueT>(value));
    absl::MutexLock lock(&state_->mutex);
    state_->entries.insert_or_assign(full_key, std::move(stored));
    return absl::OkStatus();
  }

  template <typename ValueT>
  absl::StatusOr<ValueT> FindTyped(absl::string_view key,
                                   absl::string_view mismatch_suffix) const {
    const std::string full_key = internal::JoinStorePrefix(store_prefix_, key);
    absl::MutexLock lock(&state_->mutex);
    auto it = state_->entries.find(full_key);
    if (it == state_->entries.end()) {
      return absl::NotFoundError(
          absl::StrCat("Key '", key, "' not found in KVStore"));
    }
    const auto* typed = std::get_if<ValueT>(&it->second);
    if (typed == nullptr) {
      return absl::InvalidArgumentError(
          absl::StrCat("Key '", key, "' ", mismatch_suffix));
    }
    return *typed;
  }

  template <typename Visitor>
  void ForEachMatchingEntry(absl::string_view keyexpr, Visitor visit) const {
    const std::string full_pattern =
        internal::JoinStorePrefix(store_prefix_, keyexpr);
    const std::vector<absl::string_view> pattern_segs =
        absl::StrSplit(full_pattern, '/');
    absl::MutexLock lock(&state_->mutex);
    for (const auto& [full_key, val] : state_->entries) {
      std::optional<absl::string_view> stripped =
          internal::StripStorePrefix(full_key, store_prefix_);
      if (!stripped.has_value()) {
        continue;
      }
      const std::vector<absl::string_view> key_segs =
          absl::StrSplit(full_key, '/');
      if (MatchesZenohKeyExprSegments(pattern_segs, key_segs)) {
        visit(*stripped, val);
      }
    }
  }

  template <typename ValueT>
  absl::flat_hash_map<std::string, ValueT> CollectMatchingTyped(
      absl::string_view keyexpr) const {
    absl::flat_hash_map<std::string, ValueT> result;
    ForEachMatchingEntry(keyexpr,
                         [&](absl::string_view key, const StoredValue& val) {
                           if (const auto* typed = std::get_if<ValueT>(&val)) {
                             result.emplace(std::string(key), *typed);
                           }
                         });
    return result;
  }

  std::shared_ptr<FakeBackend::SharedState> state_;
  std::string store_prefix_;
};

FakeBackend::FakeBackend() : FakeBackend(Options{}) {}

FakeBackend::FakeBackend(Options options)
    : state_(std::make_shared<SharedState>(std::move(options.workcell_name))) {}

absl::StatusOr<KeyValueStore> FakeBackend::Open(
    const Target& target, const OpenOptions& options) const {
  INTR_RETURN_IF_ERROR(internal::ValidateOpenOptions(options));

  auto resolve_workcell = [&]() -> absl::StatusOr<std::string> {
    if (!state_->workcell_name.empty()) {
      return state_->workcell_name;
    }
    const std::string info_key = internal::JoinStorePrefix(
        internal::kLocalStorePrefix, internal::kWorkcellInfoKey);
    absl::MutexLock lock(&state_->mutex);
    auto it = state_->entries.find(info_key);
    if (it == state_->entries.end()) {
      return absl::NotFoundError(
          "Workcell name is not configured in FakeBackend (set "
          "FakeBackend::Options::workcell_name or seed "
          "kv_store/workcell_info)");
    }
    const auto* any = std::get_if<google::protobuf::Any>(&it->second);
    WorkcellInfo info;
    if (any == nullptr || !any->UnpackTo(&info)) {
      return absl::InvalidArgumentError(
          "Seeded kv_store/workcell_info entry is not a WorkcellInfo proto");
    }
    return info.workcell_name();
  };

  INTR_ASSIGN_OR_RETURN(
      std::string store_prefix,
      internal::ResolveTargetPrefix(target, resolve_workcell));
  auto backend =
      std::make_shared<StoreBackendImpl>(state_, std::move(store_prefix));
  return internal::MakeKeyValueStore(std::move(backend));
}

}  // namespace intrinsic::kvstore::v1
