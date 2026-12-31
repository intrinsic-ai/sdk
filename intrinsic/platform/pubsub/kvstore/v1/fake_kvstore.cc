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

#include <cstdint>
#include <memory>
#include <optional>
#include <string>
#include <thread>
#include <utility>
#include <variant>
#include <vector>

#include "absl/base/attributes.h"
#include "absl/base/thread_annotations.h"
#include "absl/cleanup/cleanup.h"
#include "absl/container/flat_hash_map.h"
#include "absl/log/check.h"
#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_cat.h"
#include "absl/strings/str_split.h"
#include "absl/strings/string_view.h"
#include "absl/synchronization/mutex.h"
#include "absl/types/span.h"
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
using SubscriptionValueCallback =
    std::variant<ValueCallback<google::protobuf::Any>, RawValueCallback>;

struct SubscriptionRecord {
  SubscriptionRecord(std::string store_prefix_in,
                     std::string full_key_expression_in,
                     SubscriptionValueCallback value_callback_in,
                     DeletionCallback deletion_callback_in)
      : store_prefix(std::move(store_prefix_in)),
        full_key_expression(std::move(full_key_expression_in)),
        full_pattern_segments(absl::StrSplit(full_key_expression, '/')),
        value_callback(std::move(value_callback_in)),
        deletion_callback(std::move(deletion_callback_in)) {}

  SubscriptionRecord(const SubscriptionRecord&) = delete;
  SubscriptionRecord& operator=(const SubscriptionRecord&) = delete;

  std::string store_prefix;
  std::string full_key_expression;
  std::vector<absl::string_view> full_pattern_segments;
  SubscriptionValueCallback value_callback;
  DeletionCallback deletion_callback;
};

struct SubscriptionRegistry {
  absl::Mutex mutex;
  uint64_t next_id ABSL_GUARDED_BY(mutex) = 1;
  absl::flat_hash_map<uint64_t, std::shared_ptr<SubscriptionRecord>>
      subscriptions ABSL_GUARDED_BY(mutex);
  absl::flat_hash_map<std::pair<uint64_t, std::thread::id>, int>
      active_callbacks ABSL_GUARDED_BY(mutex);
};

bool HasActiveCallbacks(const SubscriptionRegistry& registry, uint64_t id)
    ABSL_EXCLUSIVE_LOCKS_REQUIRED(registry.mutex) {
  for (const auto& [entry, count] : registry.active_callbacks) {
    if (entry.first == id && count > 0) {
      return true;
    }
  }
  return false;
}

class FakeSubscriptionHandle final : public internal::SubscriptionHandle {
 public:
  FakeSubscriptionHandle(std::shared_ptr<SubscriptionRegistry> registry,
                         uint64_t id)
      : registry_(std::move(registry)), id_(id) {}

  ~FakeSubscriptionHandle() override { Unsubscribe(); }

  void Unsubscribe() override {
    if (registry_ == nullptr) {
      return;
    }
    std::shared_ptr<SubscriptionRegistry> reg = std::move(registry_);
    const uint64_t id = id_;
    std::shared_ptr<SubscriptionRecord> removed;
    {
      absl::MutexLock lock(&reg->mutex);
      CHECK(!reg->active_callbacks.contains({id, std::this_thread::get_id()}))
          << "Cannot Unsubscribe or destroy a Subscription from inside its own "
             "callback (deadlocks real Zenoh subscriptions)";
      auto it = reg->subscriptions.find(id);
      if (it != reg->subscriptions.end()) {
        removed = std::move(it->second);
        reg->subscriptions.erase(it);
      }
      auto wait_cond = [&reg, id]() ABSL_EXCLUSIVE_LOCKS_REQUIRED(reg->mutex) {
        return !HasActiveCallbacks(*reg, id);
      };
      reg->mutex.Await(absl::Condition(&wait_cond));
    }
  }

 private:
  std::shared_ptr<SubscriptionRegistry> registry_;
  uint64_t id_ = 0;
};

struct SubscriptionMatch {
  uint64_t id;
  absl::string_view unprefixed_key;
};

std::vector<SubscriptionMatch> CollectMatchingSubscriptions(
    SubscriptionRegistry& registry, absl::string_view full_key_or_pattern,
    absl::Span<const absl::string_view> target_segs, bool is_pattern) {
  std::vector<SubscriptionMatch> matches;
  absl::MutexLock lock(&registry.mutex);
  if (registry.subscriptions.empty()) {
    return matches;
  }
  for (const auto& [id, record] : registry.subscriptions) {
    const bool matched = is_pattern
                             ? ZenohKeyExprSegmentsIntersect(
                                   record->full_pattern_segments, target_segs)
                             : MatchesZenohKeyExprSegments(
                                   record->full_pattern_segments, target_segs);
    if (!matched) {
      continue;
    }
    std::optional<absl::string_view> stripped =
        internal::StripStorePrefix(full_key_or_pattern, record->store_prefix);
    if (!stripped.has_value()) {
      continue;
    }
    matches.push_back(SubscriptionMatch{id, *stripped});
  }
  return matches;
}

template <typename DispatchFn>
void DispatchToMatchingSubscriptions(
    std::shared_ptr<SubscriptionRegistry> registry,
    absl::string_view full_key_or_pattern,
    absl::Span<const absl::string_view> target_segs, bool is_pattern,
    DispatchFn dispatch_fn) {
  const std::vector<SubscriptionMatch> matches = CollectMatchingSubscriptions(
      *registry, full_key_or_pattern, target_segs, is_pattern);
  const std::thread::id self_tid = std::this_thread::get_id();
  for (const SubscriptionMatch& match : matches) {
    std::shared_ptr<SubscriptionRecord> record;
    {
      absl::MutexLock lock(&registry->mutex);
      auto it = registry->subscriptions.find(match.id);
      if (it == registry->subscriptions.end()) {
        continue;
      }
      record = it->second;
      ++registry->active_callbacks[{match.id, self_tid}];
    }
    absl::Cleanup release = [&registry, &record, id = match.id, self_tid]() {
      // Release the local record handle before clearing `active_callbacks` so a
      // concurrent `Unsubscribe()` does not return while callback captures are
      // still alive.
      record.reset();
      absl::MutexLock lock(&registry->mutex);
      auto it = registry->active_callbacks.find({id, self_tid});
      if (it != registry->active_callbacks.end() && --it->second <= 0) {
        registry->active_callbacks.erase(it);
      }
    };
    dispatch_fn(*record, match.unprefixed_key);
  }
}

}  // namespace

struct FakeBackend::SharedState {
  explicit SharedState(std::string configured_workcell)
      : workcell_name(std::move(configured_workcell)),
        subscriptions(std::make_shared<SubscriptionRegistry>()) {}

  const std::string workcell_name;
  absl::Mutex mutex;
  absl::flat_hash_map<std::string, StoredValue> entries ABSL_GUARDED_BY(mutex);
  const std::shared_ptr<SubscriptionRegistry> subscriptions;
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
    return Put<ValueCallback<google::protobuf::Any>>(key, value);
  }

  absl::Status SetRaw(absl::string_view key, ImmutableBuffer value,
                      const SetOptions& /*options*/) const override {
    // Preserve the 256-byte alignment contract of `GetRaw`, `GetAllRaw`, and
    // `CreateRawSubscription` when storing an unaligned `Slice()`.
    if (value.alignment() < ImmutableBuffer::kAlignment) {
      INTR_ASSIGN_OR_RETURN(value,
                            CopyToImmutableBuffer(value.data(), value.size()));
    }
    return Put<RawValueCallback>(key, value);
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
    {
      absl::MutexLock lock(&state_->mutex);
      state_->entries.erase(full_key);
    }
    const std::vector<absl::string_view> key_segs =
        absl::StrSplit(full_key, '/');
    NotifyDeletion(full_key, key_segs, /*is_pattern=*/false);
    return absl::OkStatus();
  }

  absl::Status DeleteMatching(
      absl::string_view keyexpr,
      const DeleteMatchingOptions& /*options*/) const override {
    const std::string full_pattern =
        internal::JoinStorePrefix(store_prefix_, keyexpr);
    const std::vector<absl::string_view> pattern_segs =
        absl::StrSplit(full_pattern, '/');
    {
      absl::MutexLock lock(&state_->mutex);
      absl::erase_if(state_->entries, [&](const auto& entry) {
        if (!internal::StripStorePrefix(entry.first, store_prefix_)
                 .has_value()) {
          return false;
        }
        const std::vector<absl::string_view> key_segs =
            absl::StrSplit(entry.first, '/');
        return MatchesZenohKeyExprSegments(pattern_segs, key_segs);
      });
    }
    // Every concrete key in `store_prefix_` has at least one segment after
    // `store_prefix_/`, so match `store_prefix_/*/**` for `**` deletes to avoid
    // notifying parent-store boundary subscriptions (e.g. store "a" key "b").
    std::vector<absl::string_view> match_segs;
    if (keyexpr == "**") {
      match_segs = absl::StrSplit(store_prefix_, '/');
      match_segs.push_back("*");
      match_segs.push_back("**");
    }
    // Match real Zenoh `z_delete(keyexpr)` by delivering one wildcard deletion
    // event to every intersecting subscription.
    NotifyDeletion(full_pattern,
                   keyexpr == "**" ? absl::MakeConstSpan(match_segs)
                                   : absl::MakeConstSpan(pattern_segs),
                   /*is_pattern=*/true);
    return absl::OkStatus();
  }

  absl::StatusOr<std::unique_ptr<internal::SubscriptionHandle>> SubscribeAny(
      absl::string_view keyexpr, ValueCallback<google::protobuf::Any> callback,
      SubscriptionOptions options) const override {
    return RegisterSubscription(keyexpr, std::move(callback),
                                std::move(options.on_delete));
  }

  absl::StatusOr<std::unique_ptr<internal::SubscriptionHandle>> SubscribeRaw(
      absl::string_view keyexpr, RawValueCallback callback,
      SubscriptionOptions options) const override {
    return RegisterSubscription(keyexpr, std::move(callback),
                                std::move(options.on_delete));
  }

 private:
  template <typename CallbackT, typename ValueT>
  absl::Status Put(absl::string_view key, const ValueT& value) const {
    const std::string full_key = internal::JoinStorePrefix(store_prefix_, key);
    StoredValue stored(value);
    {
      absl::MutexLock lock(&state_->mutex);
      state_->entries.insert_or_assign(full_key, std::move(stored));
    }
    const std::vector<absl::string_view> key_segs =
        absl::StrSplit(full_key, '/');
    std::shared_ptr<SubscriptionRegistry> registry = state_->subscriptions;
    DispatchToMatchingSubscriptions(
        std::move(registry), full_key, key_segs, /*is_pattern=*/false,
        [&value](const SubscriptionRecord& record,
                 absl::string_view unprefixed_key) {
          if (const auto* cb = std::get_if<CallbackT>(&record.value_callback);
              cb != nullptr && *cb != nullptr) {
            (*cb)(unprefixed_key, value);
          }
        });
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

  void NotifyDeletion(absl::string_view full_key_or_pattern,
                      absl::Span<const absl::string_view> target_segs,
                      bool is_pattern) const {
    std::shared_ptr<SubscriptionRegistry> registry = state_->subscriptions;
    DispatchToMatchingSubscriptions(
        std::move(registry), full_key_or_pattern, target_segs, is_pattern,
        [](const SubscriptionRecord& record, absl::string_view unprefixed_key) {
          if (record.deletion_callback != nullptr) {
            record.deletion_callback(unprefixed_key);
          }
        });
  }

  absl::StatusOr<std::unique_ptr<internal::SubscriptionHandle>>
  RegisterSubscription(absl::string_view keyexpr,
                       SubscriptionValueCallback value_callback,
                       DeletionCallback deletion_callback) const {
    auto record = std::make_shared<SubscriptionRecord>(
        store_prefix_, internal::JoinStorePrefix(store_prefix_, keyexpr),
        std::move(value_callback), std::move(deletion_callback));
    uint64_t id = 0;
    {
      absl::MutexLock lock(&state_->subscriptions->mutex);
      id = state_->subscriptions->next_id++;
      state_->subscriptions->subscriptions.emplace(id, std::move(record));
    }
    return std::make_unique<FakeSubscriptionHandle>(state_->subscriptions, id);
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
