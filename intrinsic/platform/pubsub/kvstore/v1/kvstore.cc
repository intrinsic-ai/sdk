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

#include "intrinsic/platform/pubsub/kvstore/v1/kvstore.h"

#include <algorithm>
#include <memory>
#include <optional>
#include <string>
#include <utility>
#include <variant>
#include <vector>

#include "absl/base/attributes.h"
#include "absl/container/flat_hash_map.h"
#include "absl/functional/function_ref.h"
#include "absl/functional/overload.h"
#include "absl/log/log.h"
#include "absl/memory/memory.h"
#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_cat.h"
#include "absl/strings/string_view.h"
#include "absl/time/clock.h"
#include "absl/time/time.h"
#include "google/protobuf/any.pb.h"
#include "google/protobuf/descriptor.h"
#include "google/protobuf/message.h"
#include "intrinsic/middleware/buffers/allocators/buffer_allocator.h"
#include "intrinsic/middleware/buffers/buffer_factory.h"
#include "intrinsic/middleware/buffers/immutable_buffer.h"
#include "intrinsic/middleware/buffers/mutable_buffer.h"
#include "intrinsic/platform/common/proto/workcell_info.pb.h"
#include "intrinsic/platform/pubsub/kvstore.h"
#include "intrinsic/platform/pubsub/kvstore/v1/key_validation.h"
#include "intrinsic/platform/pubsub/kvstore/v1/store_backend.h"
#include "intrinsic/platform/pubsub/pubsub.h"
#include "intrinsic/platform/pubsub/storage_location.pb.h"
#include "intrinsic/platform/pubsub/zenoh_pubsub_data.h"
#include "intrinsic/util/status/status_macros.h"
#include "intrinsic/util/time/deadline_timeout.h"

namespace intrinsic::kvstore::v1 {

using ::intrinsic::platform::proto::WorkcellInfo;
using ::intrinsic_proto::kvstore::StorageLocation;

namespace {

absl::Status ValidatePositiveTimeout(absl::Duration timeout,
                                     absl::string_view label) {
  if (timeout <= absl::ZeroDuration()) {
    return absl::InvalidArgumentError(absl::StrCat(label, " must be positive"));
  }
  return absl::OkStatus();
}

}  // namespace

namespace internal {

// Friend access bridge into V0 `PubSub` and `KeyValueStore` so `kvstore/v1`
// can retain `PubSubData`, bypass `FLAGS_use_replicated_kv_store`, and call
// protected `GetAny` / `ExecuteList` without exposing V0 internals publicly.
struct V0StoreAccess {
  static std::shared_ptr<::intrinsic::PubSubData> GetPubSubData(
      const ::intrinsic::PubSub& pubsub) {
    return pubsub.data_;
  }

  static std::unique_ptr<::intrinsic::KeyValueStore> MakeV0Store(
      std::string prefix) {
    return absl::WrapUnique(new ::intrinsic::KeyValueStore(
        ::intrinsic::KeyValueStore::BypassReplicationFlag{},
        std::move(prefix)));
  }

  static absl::StatusOr<google::protobuf::Any> GetAny(
      ::intrinsic::KeyValueStore& store, absl::string_view key,
      absl::Duration timeout) {
    return store.GetAny(key, timeout);
  }

  static absl::StatusOr<std::vector<std::string>> ExecuteList(
      ::intrinsic::KeyValueStore& store, absl::string_view prefixed_keyexpr,
      absl::Duration timeout) {
    return store.ExecuteList(prefixed_keyexpr, timeout);
  }
};

// Internal accessor for `WriteVerification` fields used by `kvstore.cc`
// without exposing the internal acknowledgement enum publicly.
struct WriteVerificationAccess {
  static absl::Status Validate(const WriteVerification& verification) {
    if (verification.IsVerified()) {
      return ValidatePositiveTimeout(verification.verification_timeout_,
                                     "WriteVerification timeout");
    }
    return absl::OkStatus();
  }

  static std::optional<::intrinsic::KeyValueStore::SetWithVerificationOptions>
  ToV0Options(const WriteVerification& verification) {
    using AckMode = WriteVerification::AckMode;
    using V0Options = ::intrinsic::KeyValueStore::SetWithVerificationOptions;
    using V0Mode = V0Options::VerificationMode;
    switch (verification.ack_mode_) {
      case AckMode::kNone:
        return std::nullopt;
      case AckMode::kFirstReply:
        return V0Options{
            .mode = V0Mode::kFirstReply,
            .timeout = verification.verification_timeout_,
        };
      case AckMode::kHighConsistency:
        return V0Options{
            .mode = V0Mode::kHighConsistency,
            .timeout = verification.verification_timeout_,
        };
    }
    LOG(FATAL) << "Unknown WriteVerification AckMode";
  }
};

absl::StatusOr<std::string> ResolveTargetPrefix(
    const Target& target,
    absl::FunctionRef<absl::StatusOr<std::string>()> resolve_workcell) {
  return std::visit(
      absl::Overload{
          [](const Target::LocalSpec&) -> absl::StatusOr<std::string> {
            return std::string(kLocalStorePrefix);
          },
          [](const Target::GlobalReplicatedSpec&)
              -> absl::StatusOr<std::string> {
            return absl::StrCat(kReplicationStorePrefix, "/",
                                kGlobalReplicationNamespace);
          },
          [&](const Target::WorkcellReplicatedSpec& workcell)
              -> absl::StatusOr<std::string> {
            if (workcell.workcell_name.has_value()) {
              INTR_RETURN_IF_ERROR(
                  ValidateWorkcellName(*workcell.workcell_name));
              return absl::StrCat(kReplicationStorePrefix, "/",
                                  *workcell.workcell_name);
            }
            INTR_ASSIGN_OR_RETURN(std::string resolved, resolve_workcell());
            INTR_RETURN_IF_ERROR(ValidateWorkcellName(resolved));
            return absl::StrCat(kReplicationStorePrefix, "/", resolved);
          },
          [](const Target::CustomSpec& custom) -> absl::StatusOr<std::string> {
            INTR_RETURN_IF_ERROR(ValidateCustomPrefix(custom.prefix));
            return custom.prefix;
          },
          [](const Target::StoreNameSpec& store_name)
              -> absl::StatusOr<std::string> {
            return ResolveStoreNamePrefix(store_name.store_name);
          },
      },
      target.spec());
}

KeyValueStore MakeKeyValueStore(std::shared_ptr<StoreBackend> backend) {
  return KeyValueStore(std::move(backend));
}

}  // namespace internal

namespace {

constexpr absl::Duration kWorkcellLookupRetryInterval = absl::Milliseconds(100);

// Packs `value` into an `Any`. If `value` has dynamic type
// `google.protobuf.Any` (including `DynamicMessage`), copies it directly
// instead of double-wrapping an `Any` inside another `Any`.
absl::StatusOr<google::protobuf::Any> PackMessageToAny(
    absl::string_view key, const google::protobuf::Message& value) {
  google::protobuf::Any any;
  const google::protobuf::Descriptor* value_desc = value.GetDescriptor();
  const google::protobuf::Descriptor* any_desc =
      google::protobuf::Any::descriptor();
  if (value_desc == any_desc) {
    any.CopyFrom(value);
    return any;
  }
  if (value_desc != nullptr &&
      value_desc->full_name() == any_desc->full_name()) {
    std::string bytes;
    if (!value.SerializeToString(&bytes) || !any.ParseFromString(bytes)) {
      return absl::InternalError(
          absl::StrCat("Failed to copy Any value for key '", key, "'"));
    }
    return any;
  }
  if (!any.PackFrom(value)) {
    return absl::InternalError(
        absl::StrCat("Failed to pack value for key '", key, "'"));
  }
  return any;
}

std::optional<absl::string_view> StripOrLogWarning(
    absl::string_view full_key, absl::string_view store_prefix,
    absl::string_view context) {
  std::optional<absl::string_view> stripped =
      internal::StripStorePrefix(full_key, store_prefix);
  if (!stripped.has_value()) {
    LOG_EVERY_N_SEC(WARNING, 10) << context << " without expected prefix '"
                                 << store_prefix << "/': " << full_key;
  }
  return stripped;
}

absl::Status ValidateNonNegativeTimeout(absl::Duration timeout) {
  if (timeout < absl::ZeroDuration()) {
    return absl::InvalidArgumentError("Timeout must be zero or positive");
  }
  return absl::OkStatus();
}

absl::StatusOr<ImmutableBuffer> ValidateAndFreezeMutableBuffer(
    absl::string_view key, absl::string_view store_prefix,
    MutableBuffer&& value) {
  if (!value.valid()) {
    return absl::InvalidArgumentError("Cannot set an invalid MutableBuffer");
  }
  INTR_RETURN_IF_ERROR(internal::ValidateKey(key, store_prefix));
  return FreezeMutableBuffer(std::move(value));
}
absl::StatusOr<std::string> ResolveWorkcellName(
    const ::intrinsic::PubSub& pubsub, absl::Duration timeout) {
  // Retain `PubSubData` across the lookup poll so the Zenoh session stays open.
  std::shared_ptr<::intrinsic::PubSubData> pubsub_data =
      internal::V0StoreAccess::GetPubSubData(pubsub);
  std::unique_ptr<::intrinsic::KeyValueStore> local_store =
      internal::V0StoreAccess::MakeV0Store(
          std::string(internal::kLocalStorePrefix));

  const absl::Time deadline = ToDeadline(timeout);
  while (true) {
    const absl::Duration remaining = ToTimeout(deadline);
    if (remaining <= absl::ZeroDuration()) {
      return absl::DeadlineExceededError("Timed out waiting for workcell info");
    }
    const absl::Duration poll_timeout = std::min(kDefaultGetTimeout, remaining);
    absl::StatusOr<google::protobuf::Any> any_info =
        internal::V0StoreAccess::GetAny(
            *local_store, internal::kWorkcellInfoKey, poll_timeout);
    if (any_info.ok()) {
      WorkcellInfo info;
      if (!any_info->UnpackTo(&info)) {
        return absl::InvalidArgumentError(
            absl::StrCat("Failed to unpack workcell info: expected ",
                         info.GetTypeName(), ", got ", any_info->type_url()));
      }
      return info.workcell_name();
    }
    if (!absl::IsNotFound(any_info.status()) &&
        !absl::IsDeadlineExceeded(any_info.status())) {
      return any_info.status();
    }
    // Sleeping the interval when less budget remains would expire the deadline
    // without leaving time for another attempt.
    if (ToTimeout(deadline) <= kWorkcellLookupRetryInterval) {
      return absl::DeadlineExceededError("Timed out waiting for workcell info");
    }
    absl::SleepFor(kWorkcellLookupRetryInterval);
  }
}

class ZenohBackend final : public internal::StoreBackend {
 public:
  ZenohBackend(std::shared_ptr<::intrinsic::PubSubData> pubsub_data,
               std::string store_prefix)
      : pubsub_data_(std::move(pubsub_data)),
        store_prefix_(std::move(store_prefix)),
        v0_store_(internal::V0StoreAccess::MakeV0Store(store_prefix_)) {}

  absl::string_view StorePrefix() const ABSL_ATTRIBUTE_LIFETIME_BOUND override {
    return store_prefix_;
  }

  absl::Status SetAny(absl::string_view key, const google::protobuf::Any& value,
                      const SetOptions& options) const override {
    if (const std::optional<
            ::intrinsic::KeyValueStore::SetWithVerificationOptions>
            v0_options = internal::WriteVerificationAccess::ToV0Options(
                options.verification);
        v0_options.has_value()) {
      return v0_store_->SetWithVerification(key, value, *v0_options);
    }
    return v0_store_->Set(key, value);
  }

  absl::Status SetRaw(absl::string_view key, ImmutableBuffer value,
                      const SetOptions& options) const override {
    if (const std::optional<
            ::intrinsic::KeyValueStore::SetWithVerificationOptions>
            v0_options = internal::WriteVerificationAccess::ToV0Options(
                options.verification);
        v0_options.has_value()) {
      return v0_store_->SetRawWithVerification(key, std::move(value),
                                               *v0_options);
    }
    return v0_store_->SetRaw(key, std::move(value));
  }

  absl::StatusOr<google::protobuf::Any> GetAny(
      absl::string_view key, const GetOptions& options) const override {
    return internal::V0StoreAccess::GetAny(*v0_store_, key, options.timeout);
  }

  absl::StatusOr<ImmutableBuffer> GetRaw(
      absl::string_view key, const GetOptions& options,
      const BufferAllocator& allocator) const override {
    return v0_store_->GetRaw(key, options.timeout, allocator);
  }

  absl::StatusOr<absl::flat_hash_map<std::string, google::protobuf::Any>>
  GetAll(absl::string_view keyexpr,
         const GetAllOptions& options) const override {
    INTR_ASSIGN_OR_RETURN(
        (absl::flat_hash_map<std::string, google::protobuf::Any> prefixed_map),
        v0_store_->GetAllSynchronous(keyexpr, options.timeout));
    return StripMapKeys(std::move(prefixed_map), "Skipping KVStore key");
  }

  absl::StatusOr<absl::flat_hash_map<std::string, ImmutableBuffer>> GetAllRaw(
      absl::string_view keyexpr, const GetAllOptions& options) const override {
    INTR_ASSIGN_OR_RETURN(
        (absl::flat_hash_map<std::string, ImmutableBuffer> prefixed_map),
        v0_store_->GetAllRawSynchronous(keyexpr, options.timeout));
    return StripMapKeys(std::move(prefixed_map), "Skipping KVStore raw key");
  }

  absl::StatusOr<std::vector<std::string>> ListKeys(
      absl::string_view keyexpr, const ListOptions& options) const override {
    const std::string prefixed_keyexpr =
        internal::JoinStorePrefix(store_prefix_, keyexpr);
    INTR_ASSIGN_OR_RETURN(std::vector<std::string> prefixed_keys,
                          internal::V0StoreAccess::ExecuteList(
                              *v0_store_, prefixed_keyexpr, options.timeout));
    std::vector<std::string> result;
    result.reserve(prefixed_keys.size());
    for (const std::string& full_key : prefixed_keys) {
      if (std::optional<absl::string_view> stripped = StripOrLogWarning(
              full_key, store_prefix_, "Skipping listed KVStore key")) {
        result.emplace_back(*stripped);
      }
    }
    return result;
  }

  absl::Status Delete(absl::string_view key,
                      const DeleteOptions& /*options*/) const override {
    return v0_store_->Delete(key);
  }

  absl::Status DeleteMatching(
      absl::string_view keyexpr,
      const DeleteMatchingOptions& /*options*/) const override {
    return v0_store_->Delete(keyexpr);
  }

 private:
  template <typename ValueT>
  absl::flat_hash_map<std::string, ValueT> StripMapKeys(
      absl::flat_hash_map<std::string, ValueT> prefixed_map,
      absl::string_view context) const {
    absl::flat_hash_map<std::string, ValueT> result;
    result.reserve(prefixed_map.size());
    for (auto& [full_key, val] : prefixed_map) {
      if (std::optional<absl::string_view> stripped =
              StripOrLogWarning(full_key, store_prefix_, context)) {
        result.emplace(std::string(*stripped), std::move(val));
      }
    }
    return result;
  }
  // `pubsub_data_` must outlive `v0_store_`.
  std::shared_ptr<::intrinsic::PubSubData> pubsub_data_;
  std::string store_prefix_;
  std::unique_ptr<::intrinsic::KeyValueStore> v0_store_;
};

}  // namespace

KeyValueStore::KeyValueStore(std::shared_ptr<internal::StoreBackend> backend)
    : backend_(std::move(backend)) {}

absl::Status KeyValueStore::Set(absl::string_view key,
                                const google::protobuf::Any& value,
                                const SetOptions& options) const {
  INTR_RETURN_IF_ERROR(
      internal::WriteVerificationAccess::Validate(options.verification));
  INTR_RETURN_IF_ERROR(internal::ValidateKey(key, backend_->StorePrefix()));
  return backend_->SetAny(key, value, options);
}

absl::Status KeyValueStore::Set(absl::string_view key,
                                const google::protobuf::Message& value,
                                const SetOptions& options) const {
  INTR_RETURN_IF_ERROR(
      internal::WriteVerificationAccess::Validate(options.verification));
  INTR_RETURN_IF_ERROR(internal::ValidateKey(key, backend_->StorePrefix()));
  INTR_ASSIGN_OR_RETURN(google::protobuf::Any any,
                        PackMessageToAny(key, value));
  return backend_->SetAny(key, any, options);
}

absl::Status KeyValueStore::SetRaw(absl::string_view key, ImmutableBuffer value,
                                   const SetOptions& options) const {
  INTR_RETURN_IF_ERROR(
      internal::WriteVerificationAccess::Validate(options.verification));
  if (!value.valid()) {
    return absl::InvalidArgumentError("Cannot set an invalid ImmutableBuffer");
  }
  INTR_RETURN_IF_ERROR(internal::ValidateKey(key, backend_->StorePrefix()));
  return backend_->SetRaw(key, std::move(value), options);
}

absl::Status KeyValueStore::SetRaw(absl::string_view key, MutableBuffer&& value,
                                   const SetOptions& options) const {
  INTR_RETURN_IF_ERROR(
      internal::WriteVerificationAccess::Validate(options.verification));
  INTR_ASSIGN_OR_RETURN(ImmutableBuffer frozen,
                        ValidateAndFreezeMutableBuffer(
                            key, backend_->StorePrefix(), std::move(value)));
  return backend_->SetRaw(key, std::move(frozen), options);
}

absl::StatusOr<google::protobuf::Any> KeyValueStore::GetAny(
    absl::string_view key, const GetOptions& options) const {
  INTR_RETURN_IF_ERROR(ValidateNonNegativeTimeout(options.timeout));
  INTR_RETURN_IF_ERROR(internal::ValidateKey(key, backend_->StorePrefix()));
  return backend_->GetAny(key, options);
}

absl::StatusOr<ImmutableBuffer> KeyValueStore::GetRaw(
    absl::string_view key, const GetOptions& options,
    const BufferAllocator& allocator) const {
  INTR_RETURN_IF_ERROR(ValidateNonNegativeTimeout(options.timeout));
  INTR_RETURN_IF_ERROR(internal::ValidateKey(key, backend_->StorePrefix()));
  return backend_->GetRaw(key, options, allocator);
}

absl::StatusOr<absl::flat_hash_map<std::string, google::protobuf::Any>>
KeyValueStore::GetAll(absl::string_view keyexpr,
                      const GetAllOptions& options) const {
  INTR_RETURN_IF_ERROR(ValidateNonNegativeTimeout(options.timeout));
  INTR_RETURN_IF_ERROR(
      internal::ValidateKeyExpr(keyexpr, backend_->StorePrefix()));
  return backend_->GetAll(keyexpr, options);
}

absl::StatusOr<absl::flat_hash_map<std::string, ImmutableBuffer>>
KeyValueStore::GetAllRaw(absl::string_view keyexpr,
                         const GetAllOptions& options) const {
  INTR_RETURN_IF_ERROR(ValidateNonNegativeTimeout(options.timeout));
  INTR_RETURN_IF_ERROR(
      internal::ValidateKeyExpr(keyexpr, backend_->StorePrefix()));
  return backend_->GetAllRaw(keyexpr, options);
}

absl::StatusOr<std::vector<std::string>> KeyValueStore::ListKeys(
    absl::string_view keyexpr, const ListOptions& options) const {
  INTR_RETURN_IF_ERROR(ValidateNonNegativeTimeout(options.timeout));
  INTR_RETURN_IF_ERROR(
      internal::ValidateKeyExpr(keyexpr, backend_->StorePrefix()));
  INTR_ASSIGN_OR_RETURN(std::vector<std::string> keys,
                        backend_->ListKeys(keyexpr, options));
  std::sort(keys.begin(), keys.end());
  keys.erase(std::unique(keys.begin(), keys.end()), keys.end());
  return keys;
}

absl::Status KeyValueStore::Delete(absl::string_view key,
                                   const DeleteOptions& options) const {
  INTR_RETURN_IF_ERROR(internal::ValidateKey(key, backend_->StorePrefix()));
  return backend_->Delete(key, options);
}

absl::Status KeyValueStore::DeleteMatching(
    absl::string_view keyexpr, const DeleteMatchingOptions& options) const {
  INTR_RETURN_IF_ERROR(
      internal::ValidateKeyExpr(keyexpr, backend_->StorePrefix()));
  return backend_->DeleteMatching(keyexpr, options);
}

absl::StatusOr<StorageLocation> KeyValueStore::MakeStorageLocation(
    absl::string_view key) const {
  INTR_RETURN_IF_ERROR(internal::ValidateKey(key, backend_->StorePrefix()));
  StorageLocation location;
  location.set_store(std::string(backend_->StorePrefix()));
  location.set_key(std::string(key));
  return location;
}

namespace internal {

absl::Status ValidateOpenOptions(const OpenOptions& options) {
  return ValidatePositiveTimeout(options.workcell_lookup_timeout,
                                 "OpenOptions::workcell_lookup_timeout");
}

}  // namespace internal

absl::StatusOr<KeyValueStore> Open(const PubSub& pubsub, const Target& target,
                                   const OpenOptions& options) {
  INTR_RETURN_IF_ERROR(internal::ValidateOpenOptions(options));
  INTR_ASSIGN_OR_RETURN(
      std::string store_prefix, internal::ResolveTargetPrefix(target, [&]() {
        return ResolveWorkcellName(pubsub, options.workcell_lookup_timeout);
      }));
  auto backend = std::make_shared<ZenohBackend>(
      internal::V0StoreAccess::GetPubSubData(pubsub), std::move(store_prefix));
  return internal::MakeKeyValueStore(std::move(backend));
}

}  // namespace intrinsic::kvstore::v1
