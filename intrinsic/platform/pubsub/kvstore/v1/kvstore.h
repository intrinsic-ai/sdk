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

#ifndef INTRINSIC_PLATFORM_PUBSUB_KVSTORE_V1_KVSTORE_H_
#define INTRINSIC_PLATFORM_PUBSUB_KVSTORE_V1_KVSTORE_H_

#include <concepts>
#include <memory>
#include <optional>
#include <string>
#include <type_traits>
#include <utility>
#include <variant>
#include <vector>

#include "absl/base/attributes.h"
#include "absl/container/flat_hash_map.h"
#include "absl/functional/function_ref.h"
#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_cat.h"
#include "absl/strings/string_view.h"
#include "absl/time/time.h"
#include "google/protobuf/any.pb.h"
#include "google/protobuf/message.h"
#include "intrinsic/middleware/buffers/allocators/buffer_allocator.h"
#include "intrinsic/middleware/buffers/allocators/heap_buffer_allocator.h"
#include "intrinsic/middleware/buffers/immutable_buffer.h"
#include "intrinsic/middleware/buffers/mutable_buffer.h"
#include "intrinsic/platform/pubsub/storage_location.pb.h"
#include "intrinsic/util/status/status_macros.h"

namespace intrinsic {
class PubSub;
}  // namespace intrinsic

namespace intrinsic::kvstore::v1 {

inline constexpr absl::Duration kDefaultGetTimeout = absl::Seconds(10);
inline constexpr absl::Duration kDefaultVerificationTimeout = absl::Seconds(30);

class KeyValueStore;
class Target;

namespace internal {

class StoreBackend;

struct WriteVerificationAccess;

absl::StatusOr<std::string> ResolveTargetPrefix(
    const Target& target,
    absl::FunctionRef<absl::StatusOr<std::string>()> resolve_workcell);

KeyValueStore MakeKeyValueStore(std::shared_ptr<StoreBackend> backend);

template <typename T>
concept ConcreteProtoMessage =
    std::same_as<T, std::remove_cvref_t<T>> &&
    std::derived_from<T, google::protobuf::Message> &&
    std::default_initializable<T>;

}  // namespace internal

// Immutable store target specifying which backing KVStore bucket a handle
// binds to. Construct via the free helpers (`Local()`, `WorkcellReplicated()`,
// `GlobalReplicated()`, `Custom(...)`, `FromStoreName(...)`); validation
// happens once in `Open()`.
class Target {
 public:
  // Defaults to the workcell-local store (`Local()`).
  Target() = default;

 private:
  struct LocalSpec {};
  struct WorkcellReplicatedSpec {
    std::optional<std::string> workcell_name;
  };
  struct GlobalReplicatedSpec {};
  struct CustomSpec {
    std::string prefix;
  };
  struct StoreNameSpec {
    std::string store_name;
  };

  using Spec = std::variant<LocalSpec, WorkcellReplicatedSpec,
                            GlobalReplicatedSpec, CustomSpec, StoreNameSpec>;

  explicit Target(Spec spec) : spec_(std::move(spec)) {}

  const Spec& spec() const ABSL_ATTRIBUTE_LIFETIME_BOUND { return spec_; }

  friend absl::StatusOr<std::string> internal::ResolveTargetPrefix(
      const Target& target,
      absl::FunctionRef<absl::StatusOr<std::string>()> resolve_workcell);
  friend Target Local();
  friend Target WorkcellReplicated();
  friend Target WorkcellReplicated(absl::string_view workcell_name);
  friend Target GlobalReplicated();
  friend Target Custom(absl::string_view prefix);
  friend Target FromStoreName(absl::string_view store_name);

  Spec spec_ = LocalSpec{};
};

// Targets the default workcell-local store ("kv_store").
inline Target Local() { return Target(Target::LocalSpec{}); }

// Targets the cloud-replicated store for the current workcell
// ("kv_store_repl/<workcell>"), resolving the workcell name in `Open()`.
inline Target WorkcellReplicated() {
  return Target(Target::WorkcellReplicatedSpec{std::nullopt});
}

// Targets the cloud-replicated store for an explicit workcell name
// ("kv_store_repl/<workcell_name>").
inline Target WorkcellReplicated(absl::string_view workcell_name) {
  return Target(Target::WorkcellReplicatedSpec{std::string(workcell_name)});
}

// Targets the organization-wide cloud-replicated store
// ("kv_store_repl/global").
inline Target GlobalReplicated() {
  return Target(Target::GlobalReplicatedSpec{});
}

// Targets a custom configured Zenoh storage prefix (e.g. "capture_results").
// Built-in and transport-reserved prefixes ("kv_store", "kv_store_repl",
// "in", "interipc_ps") are rejected in `Open()`.
inline Target Custom(absl::string_view prefix) {
  return Target(Target::CustomSpec{std::string(prefix)});
}

// Parses a runtime `StorageLocation::store()` string in `Open()`:
// - "" or "kv_store" -> Local()
// - "kv_store_repl/global" -> GlobalReplicated()
// - "kv_store_repl/<cell>" -> WorkcellReplicated(<cell>)
// - Any other valid prefix -> Custom(<prefix>)
// Rejects bare "kv_store_repl", multi-segment replicated paths, or trailing
// slashes.
inline Target FromStoreName(absl::string_view store_name) {
  return Target(Target::StoreNameSpec{std::string(store_name)});
}

// Option structs are aggregates; append new fields and never reorder, rename,
// or remove existing fields (preserves C++20 designated-initializer order and
// layout).

// Store-wide options for `Open()`.
struct OpenOptions {
  // Bounds workcell-name discovery polling when opening `WorkcellReplicated()`
  // without an explicit workcell name. Must be positive for every target
  // (checked in `Open()`); only consulted by `WorkcellReplicated()` without an
  // explicit name (not a per-operation read timeout).
  absl::Duration workcell_lookup_timeout = kDefaultGetTimeout;

  bool operator==(const OpenOptions&) const = default;
};

// Write acknowledgement policy for `Set()` and `SetRaw()`.
// Verified modes require a positive `timeout` (`> absl::ZeroDuration()`; read
// timeouts accept zero), validated in `Set()` and `SetRaw()`: non-positive
// returns `InvalidArgumentError`, read-back timeout returns
// `DeadlineExceededError`, and `HighConsistency()` conflict returns
// `AbortedError`. Default construction is private so `WriteVerification{}` is
// rejected; construct via `Unverified()`, `FirstReply(...)`, or
// `HighConsistency(...)`.
class WriteVerification {
 public:
  // Fire-and-forget write without read-back verification.
  static WriteVerification Unverified() { return WriteVerification(); }

  // Blocks until any reply with matching encoding is read back.
  static WriteVerification FirstReply(
      absl::Duration timeout = kDefaultVerificationTimeout) {
    return WriteVerification(AckMode::kFirstReply, timeout);
  }

  // Blocks until read-back bytes match the written payload and aborts on
  // concurrent conflicting writes.
  static WriteVerification HighConsistency(
      absl::Duration timeout = kDefaultVerificationTimeout) {
    return WriteVerification(AckMode::kHighConsistency, timeout);
  }

  bool IsVerified() const { return ack_mode_ != AckMode::kNone; }

  bool operator==(const WriteVerification&) const = default;

 private:
  enum class AckMode {
    kNone,
    kFirstReply,
    kHighConsistency,
  };

  WriteVerification() = default;
  WriteVerification(AckMode ack_mode, absl::Duration verification_timeout)
      : ack_mode_(ack_mode), verification_timeout_(verification_timeout) {}

  friend struct internal::WriteVerificationAccess;

  AckMode ack_mode_ = AckMode::kNone;
  absl::Duration verification_timeout_ = absl::ZeroDuration();
};

// Per-operation write options for `Set()` and `SetRaw()`.
// Intentionally non-`constexpr` so future non-literal fields stay
// source-compatible.
struct SetOptions {
  WriteVerification verification = WriteVerification::Unverified();

  bool operator==(const SetOptions&) const = default;
};

// Per-operation read options for `Get()` and `GetRaw()`.
struct GetOptions {
  absl::Duration timeout = kDefaultGetTimeout;

  bool operator==(const GetOptions&) const = default;
};

// Per-operation query options for `GetAll()` and `GetAllRaw()`.
struct GetAllOptions {
  absl::Duration timeout = kDefaultGetTimeout;

  bool operator==(const GetAllOptions&) const = default;
};

// Per-operation query options for `ListKeys()`.
struct ListOptions {
  absl::Duration timeout = kDefaultGetTimeout;

  bool operator==(const ListOptions&) const = default;
};

// Per-operation options for exact-key `Delete()`.
struct DeleteOptions {
  bool operator==(const DeleteOptions&) const = default;
};

// Per-operation options for wildcard `DeleteMatching()`.
struct DeleteMatchingOptions {
  bool operator==(const DeleteMatchingOptions&) const = default;
};

// Copyable, thread-safe handle bound to a single backing KVStore target.
// All input keys/key expressions and all returned keys are unprefixed.
class KeyValueStore {
 public:
  KeyValueStore(const KeyValueStore&) = default;
  KeyValueStore& operator=(const KeyValueStore&) = default;
  KeyValueStore(KeyValueStore&&) noexcept = default;
  KeyValueStore& operator=(KeyValueStore&&) noexcept = default;
  ~KeyValueStore() = default;

  // Writes a Protobuf value to `key`. Defaults to fire-and-forget
  // (`WriteVerification::Unverified()`); pass
  // `{.verification = WriteVerification::FirstReply(...)}` or
  // `{.verification = WriteVerification::HighConsistency(...)}` for verified
  // writes. Rejects wildcards and reserved prefixes. See `WriteVerification`
  // for verified-write preconditions and errors.
  absl::Status Set(absl::string_view key, const google::protobuf::Any& value,
                   const SetOptions& options = {}) const;
  absl::Status Set(absl::string_view key,
                   const google::protobuf::Message& value,
                   const SetOptions& options = {}) const;

  // Writes raw bytes to `key`. Defaults to fire-and-forget
  // (`WriteVerification::Unverified()`). Leaves `MutableBuffer` untouched if
  // validation fails before freezing. See `WriteVerification` for
  // verified-write preconditions and errors.
  absl::Status SetRaw(absl::string_view key, ImmutableBuffer value,
                      const SetOptions& options = {}) const;
  absl::Status SetRaw(absl::string_view key, MutableBuffer&& value,
                      const SetOptions& options = {}) const;
  absl::Status SetRaw(absl::string_view key, const MutableBuffer&,
                      const SetOptions& = {}) const = delete;

  // Reads and unpacks the Protobuf value stored at `key` (or returns the raw
  // `google::protobuf::Any` directly when `T` is `google::protobuf::Any`).
  // Returns `InvalidArgumentError` on type mismatch, wrong encoding, invalid
  // key, or negative timeout, `NotFoundError` if missing, or
  // `DeadlineExceededError` on timeout.
  template <typename T>
  absl::StatusOr<T> Get(absl::string_view key,
                        const GetOptions& options = {}) const
    requires internal::ConcreteProtoMessage<T>
  {
    INTR_ASSIGN_OR_RETURN(google::protobuf::Any any_value,
                          GetAny(key, options));
    if constexpr (std::same_as<T, google::protobuf::Any>) {
      return any_value;
    } else {
      T value;
      if (!any_value.UnpackTo(&value)) {
        return absl::InvalidArgumentError(
            absl::StrCat("Type mismatch for key '", key, "': expected ",
                         value.GetTypeName(), ", got ", any_value.type_url()));
      }
      return value;
    }
  }

  // Reads raw unparsed payload bytes stored at `key`.
  // `allocator` is borrowed only for the duration of this blocking call; the
  // returned `ImmutableBuffer` safely outlives it. The rvalue overload is
  // deleted so callers do not accidentally construct a fresh pool per read.
  // Returns `InvalidArgumentError` on invalid key, negative timeout, or non-raw
  // encoding; `NotFoundError` if missing; `DeadlineExceededError` on timeout;
  // `InternalError` on transport or payload read errors; or the allocator's
  // error status if buffer allocation fails.
  absl::StatusOr<ImmutableBuffer> GetRaw(absl::string_view key,
                                         const GetOptions& options = {}) const {
    return GetRaw(key, options, HeapBufferAllocator::Instance());
  }
  absl::StatusOr<ImmutableBuffer> GetRaw(
      absl::string_view key, const GetOptions& options,
      const BufferAllocator& allocator) const;
  absl::StatusOr<ImmutableBuffer> GetRaw(
      absl::string_view key, const GetOptions& options,
      const BufferAllocator&&) const = delete;

  // Synchronously queries all Protobuf entries matching `keyexpr`, returning a
  // map keyed by unprefixed keys. Non-Protobuf and corrupt entries are skipped.
  // Returns `InvalidArgumentError` on invalid `keyexpr` or negative timeout, or
  // `DeadlineExceededError` on timeout (discarding any partial replies).
  absl::StatusOr<absl::flat_hash_map<std::string, google::protobuf::Any>>
  GetAll(absl::string_view keyexpr, const GetAllOptions& options = {}) const;

  // Synchronously queries all raw-byte entries matching `keyexpr`, returning a
  // map keyed by unprefixed keys. Non-raw entries are skipped; allocation
  // failures fail the call. Returns `InvalidArgumentError` on invalid `keyexpr`
  // or negative timeout, or `DeadlineExceededError` on timeout (discarding any
  // partial replies).
  absl::StatusOr<absl::flat_hash_map<std::string, ImmutableBuffer>> GetAllRaw(
      absl::string_view keyexpr, const GetAllOptions& options = {}) const;

  // Lists all live keys (Protobuf and raw) matching the explicit unprefixed
  // `keyexpr` (pass "**" explicitly if a full-store scan is required). Returned
  // keys are unprefixed and deduplicated; order is unspecified. Returns
  // `InvalidArgumentError` on invalid `keyexpr` or negative timeout, or
  // `DeadlineExceededError` on timeout (discarding any partial replies).
  absl::StatusOr<std::vector<std::string>> ListKeys(
      absl::string_view keyexpr, const ListOptions& options = {}) const;

  // Fire-and-forget exact-key deletion. Rejects wildcards and reserved
  // prefixes; idempotent when the key does not exist.
  absl::Status Delete(absl::string_view key,
                      const DeleteOptions& options = {}) const;

  // Fire-and-forget wildcard deletion matching `keyexpr` (e.g.
  // "calibration/sessions/**" or "**").
  absl::Status DeleteMatching(absl::string_view keyexpr,
                              const DeleteMatchingOptions& options = {}) const;

  // Builds a `StorageLocation` proto carrying this handle's backing store name
  // and the validated unprefixed `key` for cross-service gRPC handoffs.
  absl::StatusOr<intrinsic_proto::kvstore::StorageLocation> MakeStorageLocation(
      absl::string_view key) const;

 private:
  friend KeyValueStore internal::MakeKeyValueStore(
      std::shared_ptr<internal::StoreBackend>);

  explicit KeyValueStore(std::shared_ptr<internal::StoreBackend> backend);

  absl::StatusOr<google::protobuf::Any> GetAny(absl::string_view key,
                                               const GetOptions& options) const;

  std::shared_ptr<internal::StoreBackend> backend_;
};

// Opens a `KeyValueStore` handle backed by `pubsub` for `target` (defaults to
// `Local()`). Target validation and optional workcell-name lookup happen once
// here.
absl::StatusOr<KeyValueStore> Open(const PubSub& pubsub,
                                   const Target& target = Local(),
                                   const OpenOptions& options = {});

}  // namespace intrinsic::kvstore::v1

#endif  // INTRINSIC_PLATFORM_PUBSUB_KVSTORE_V1_KVSTORE_H_
