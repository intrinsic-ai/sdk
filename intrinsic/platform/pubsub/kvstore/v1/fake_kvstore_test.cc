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

#include <gmock/gmock.h>
#include <gtest/gtest.h>

#include <cstring>
#include <memory>
#include <optional>
#include <string>
#include <thread>
#include <utility>
#include <vector>

#include "absl/container/flat_hash_map.h"
#include "absl/status/status.h"
#include "absl/status/status_matchers.h"
#include "absl/status/statusor.h"
#include "absl/strings/string_view.h"
#include "absl/synchronization/notification.h"
#include "absl/time/time.h"
#include "google/protobuf/any.pb.h"
#include "google/protobuf/descriptor.h"
#include "google/protobuf/descriptor.pb.h"
#include "google/protobuf/dynamic_message.h"
#include "google/protobuf/message.h"
#include "google/protobuf/wrappers.pb.h"
#include "intrinsic/middleware/buffers/allocators/pooled_heap_buffer_allocator.h"
#include "intrinsic/middleware/buffers/buffer_factory.h"
#include "intrinsic/middleware/buffers/immutable_buffer.h"
#include "intrinsic/middleware/buffers/mutable_buffer.h"
#include "internal/testing.h"
#include "intrinsic/platform/common/proto/workcell_info.pb.h"
#include "intrinsic/platform/pubsub/kvstore/v1/kvstore.h"
#include "intrinsic/platform/pubsub/storage_location.pb.h"
#include "intrinsic/util/status/status_macros.h"

namespace intrinsic::kvstore::v1 {
namespace {

using ::absl_testing::IsOk;
using ::absl_testing::IsOkAndHolds;
using ::absl_testing::StatusIs;
using ::google::protobuf::Int32Value;
using ::google::protobuf::StringValue;
using ::intrinsic::platform::proto::WorkcellInfo;
using ::testing::ElementsAre;
using ::testing::HasSubstr;
using ::testing::IsEmpty;
using ::testing::Pair;
using ::testing::Property;
using ::testing::UnorderedElementsAre;

absl::StatusOr<MutableBuffer> MakeMutable(absl::string_view data) {
  INTR_ASSIGN_OR_RETURN(MutableBuffer buf, AllocateMutableBuffer(data.size()));
  if (!data.empty()) {
    std::memcpy(buf.data(), data.data(), data.size());
  }
  return buf;
}

absl::StatusOr<ImmutableBuffer> MakeImmutable(absl::string_view data) {
  INTR_ASSIGN_OR_RETURN(MutableBuffer buf, MakeMutable(data));
  return FreezeMutableBuffer(std::move(buf));
}

absl::string_view AsStringView(const ImmutableBuffer& buf) {
  return absl::string_view(reinterpret_cast<const char*>(buf.data()),
                           buf.size());
}

TEST(FakeKvStoreV1Test, OpenTargetsAndValidation) {
  FakeBackend fake({.workcell_name = "cell-1"});

  struct TargetCase {
    Target target;
    absl::string_view expected_store;
  };
  for (const TargetCase& tc : {
           TargetCase{Local(), "kv_store"},
           TargetCase{WorkcellReplicated(), "kv_store_repl/cell-1"},
           TargetCase{WorkcellReplicated("cell-2"), "kv_store_repl/cell-2"},
           TargetCase{GlobalReplicated(), "kv_store_repl/global"},
           TargetCase{Custom("capture_results"), "capture_results"},
       }) {
    ASSERT_OK_AND_ASSIGN(KeyValueStore store, fake.Open(tc.target));
    ASSERT_OK_AND_ASSIGN(auto loc, store.MakeStorageLocation("a/b"));
    EXPECT_EQ(loc.store(), tc.expected_store);
    EXPECT_EQ(loc.key(), "a/b");
  }

  // Representative target and OpenOptions rejection checks (full syntax matrix
  // lives in key_validation_test.cc).
  EXPECT_THAT(
      fake.Open(Custom("kv_store")),
      StatusIs(absl::StatusCode::kInvalidArgument, HasSubstr("Local()")));
  for (const Target& bad : {
           Custom("kv_store/sub"),
           WorkcellReplicated("global"),
           FromStoreName("kv_store_repl/a/b"),
       }) {
    EXPECT_THAT(fake.Open(bad), StatusIs(absl::StatusCode::kInvalidArgument));
  }
  EXPECT_THAT(fake.Open(Local(), {.workcell_lookup_timeout = absl::Seconds(0)}),
              StatusIs(absl::StatusCode::kInvalidArgument));
}

TEST(FakeKvStoreV1Test, WorkcellLookupFallsBackToSeededWorkcellInfo) {
  FakeBackend fake;
  EXPECT_THAT(fake.Open(WorkcellReplicated()),
              StatusIs(absl::StatusCode::kNotFound));

  ASSERT_OK_AND_ASSIGN(KeyValueStore local, fake.Open());
  ASSERT_OK_AND_ASSIGN(ImmutableBuffer raw_info, MakeImmutable("not-a-proto"));
  ASSERT_THAT(local.SetRaw("workcell_info", std::move(raw_info)), IsOk());
  EXPECT_THAT(fake.Open(WorkcellReplicated()),
              StatusIs(absl::StatusCode::kInvalidArgument));

  StringValue wrong_info;
  wrong_info.set_value("wrong-proto");
  ASSERT_THAT(local.SetProto("workcell_info", wrong_info), IsOk());
  EXPECT_THAT(fake.Open(WorkcellReplicated()),
              StatusIs(absl::StatusCode::kInvalidArgument));

  WorkcellInfo info;
  info.set_workcell_name("cell-seeded");
  ASSERT_THAT(local.SetProto("workcell_info", info), IsOk());

  ASSERT_OK_AND_ASSIGN(KeyValueStore repl, fake.Open(WorkcellReplicated()));
  ASSERT_OK_AND_ASSIGN(auto loc, repl.MakeStorageLocation("cfg"));
  EXPECT_EQ(loc.store(), "kv_store_repl/cell-seeded");
  EXPECT_EQ(loc.key(), "cfg");
}

TEST(FakeKvStoreV1Test, CrossServiceStorageLocationRoundTrip) {
  FakeBackend fake({.workcell_name = "cell-1"});
  ASSERT_OK_AND_ASSIGN(KeyValueStore writer, fake.Open(WorkcellReplicated()));
  ASSERT_OK_AND_ASSIGN(ImmutableBuffer mesh, MakeImmutable("mesh-bytes"));
  ASSERT_THAT(writer.SetRaw("meshes/part_1", mesh), IsOk());

  ASSERT_OK_AND_ASSIGN(auto loc, writer.MakeStorageLocation("meshes/part_1"));
  ASSERT_OK_AND_ASSIGN(KeyValueStore reader,
                       fake.Open(FromStoreName(loc.store())));

  ASSERT_OK_AND_ASSIGN(ImmutableBuffer got_via_loc, reader.GetRaw(loc.key()));
  EXPECT_EQ(AsStringView(got_via_loc), "mesh-bytes");

  // Empty store string maps to Local().
  ASSERT_OK_AND_ASSIGN(KeyValueStore local, fake.Open());
  StringValue val;
  val.set_value("hello");
  ASSERT_THAT(local.SetProto("greeting", val), IsOk());
  ASSERT_OK_AND_ASSIGN(KeyValueStore empty_store_reader,
                       fake.Open(FromStoreName("")));
  EXPECT_THAT(empty_store_reader.GetProto<StringValue>("greeting"),
              IsOkAndHolds(Property(&StringValue::value, "hello")));
}

TEST(FakeKvStoreV1Test, SetProtoGetProtoUnpackAndDynamicAnyAvoidsDoubleWrap) {
  FakeBackend fake;
  ASSERT_OK_AND_ASSIGN(KeyValueStore store, fake.Open());

  StringValue msg;
  msg.set_value("alpha");
  ASSERT_THAT(store.SetProto("k1", msg), IsOk());

  ASSERT_OK_AND_ASSIGN(StringValue got, store.GetProto<StringValue>("k1"));
  EXPECT_EQ(got.value(), "alpha");

  ASSERT_OK_AND_ASSIGN(google::protobuf::Any got_any,
                       store.GetProto<google::protobuf::Any>("k1"));
  StringValue unpacked;
  ASSERT_TRUE(got_any.UnpackTo(&unpacked));
  EXPECT_EQ(unpacked.value(), "alpha");

  // Type mismatch returns InvalidArgumentError (not InternalError).
  EXPECT_THAT(store.GetProto<Int32Value>("k1"),
              StatusIs(absl::StatusCode::kInvalidArgument));
  EXPECT_THAT(store.GetProto<StringValue>("missing"),
              StatusIs(absl::StatusCode::kNotFound));

  // Passing an Any through const google::protobuf::Message& does NOT
  // double-wrap Any inside Any.
  google::protobuf::Any wrapped;
  ASSERT_TRUE(wrapped.PackFrom(msg));
  const google::protobuf::Message& base_ref = wrapped;
  ASSERT_THAT(store.SetProto("k2", base_ref), IsOk());
  ASSERT_OK_AND_ASSIGN(StringValue got_k2, store.GetProto<StringValue>("k2"));
  EXPECT_EQ(got_k2.value(), "alpha");

  // Verified writes accept FirstReply/HighConsistency and reject non-positive
  // verification timeouts.
  ASSERT_THAT(
      store.SetProto("k3", msg,
                     {.verification = WriteVerification::HighConsistency()}),
      IsOk());
  ASSERT_THAT(store.SetProto("k3", msg,
                             {.verification = WriteVerification::FirstReply()}),
              IsOk());
  EXPECT_THAT(store.SetProto(
                  "k3", msg,
                  {.verification =
                       WriteVerification::HighConsistency(absl::Seconds(0))}),
              StatusIs(absl::StatusCode::kInvalidArgument));
}

TEST(FakeKvStoreV1Test, RawBuffersAllocatorAndValidationPreserveMutable) {
  FakeBackend fake;
  ASSERT_OK_AND_ASSIGN(KeyValueStore store, fake.Open());

  ASSERT_OK_AND_ASSIGN(MutableBuffer bad_key_buf, MakeMutable("keep-me"));
  EXPECT_THAT(store.SetRaw("kv_store/double", std::move(bad_key_buf)),
              StatusIs(absl::StatusCode::kInvalidArgument));
  EXPECT_TRUE(bad_key_buf.valid());

  ASSERT_OK_AND_ASSIGN(MutableBuffer ok_buf, MakeMutable("raw-payload"));
  ASSERT_THAT(
      store.SetRaw("blobs/1", std::move(ok_buf),
                   {.verification = WriteVerification::HighConsistency()}),
      IsOk());
  EXPECT_FALSE(ok_buf.valid());

  PooledHeapBufferAllocator pool({
      .min_pooled_bytes = 1,
      .tcmalloc_bypass_policy =
          PooledHeapBufferAllocator::TcmallocBypassPolicy::kNeverBypass,
  });
  ASSERT_OK_AND_ASSIGN(ImmutableBuffer got, store.GetRaw("blobs/1", {}, pool));
  EXPECT_EQ(AsStringView(got), "raw-payload");
  EXPECT_GE(pool.GetStats().cache_misses, 1);

  // Unaligned Slice() inputs are re-aligned on write to preserve kAlignment.
  ASSERT_OK_AND_ASSIGN(ImmutableBuffer root_buf,
                       MakeImmutable("xaligned-data"));
  ImmutableBuffer unaligned = root_buf.Slice(1, root_buf.size() - 1);
  ASSERT_LT(unaligned.alignment(), ImmutableBuffer::kAlignment);
  ASSERT_THAT(store.SetRaw("blobs/unaligned", unaligned), IsOk());
  ASSERT_OK_AND_ASSIGN(auto all_raw, store.GetAllRaw("blobs/unaligned"));
  ASSERT_TRUE(all_raw.contains("blobs/unaligned"));
  EXPECT_EQ(all_raw.at("blobs/unaligned").alignment(),
            ImmutableBuffer::kAlignment);
  EXPECT_EQ(AsStringView(all_raw.at("blobs/unaligned")), "aligned-data");

  // Encoding isolation.
  EXPECT_THAT(store.GetProto<StringValue>("blobs/1"),
              StatusIs(absl::StatusCode::kInvalidArgument));
  StringValue proto_val;
  proto_val.set_value("p");
  ASSERT_THAT(store.SetProto("protos/1", proto_val), IsOk());
  EXPECT_THAT(store.GetRaw("protos/1"),
              StatusIs(absl::StatusCode::kInvalidArgument));
}

TEST(FakeKvStoreV1Test,
     UnprefixedGetAllProtoGetAllRawListKeysDeleteAndDeleteMatching) {
  FakeBackend fake;
  ASSERT_OK_AND_ASSIGN(KeyValueStore store, fake.Open());

  StringValue v1;
  v1.set_value("one");
  StringValue v2;
  v2.set_value("two");
  ASSERT_THAT(store.SetProto("cal/s1", v1), IsOk());
  ASSERT_THAT(store.SetProto("cal/s2", v2), IsOk());
  ASSERT_OK_AND_ASSIGN(ImmutableBuffer raw, MakeImmutable("bytes"));
  ASSERT_THAT(store.SetRaw("cal/raw_1", raw), IsOk());
  ASSERT_THAT(store.SetProto("other/k", v1), IsOk());

  ASSERT_OK_AND_ASSIGN(auto all_protos, store.GetAllProto("cal/**"));
  ASSERT_EQ(all_protos.size(), 2);
  ASSERT_TRUE(all_protos.contains("cal/s1"));
  ASSERT_TRUE(all_protos.contains("cal/s2"));
  StringValue unpacked_s1;
  ASSERT_TRUE(all_protos.at("cal/s1").UnpackTo(&unpacked_s1));
  EXPECT_EQ(unpacked_s1.value(), "one");
  StringValue unpacked_s2;
  ASSERT_TRUE(all_protos.at("cal/s2").UnpackTo(&unpacked_s2));
  EXPECT_EQ(unpacked_s2.value(), "two");

  ASSERT_OK_AND_ASSIGN(auto all_raw, store.GetAllRaw("cal/**"));
  ASSERT_EQ(all_raw.size(), 1);
  ASSERT_TRUE(all_raw.contains("cal/raw_1"));
  EXPECT_EQ(AsStringView(all_raw.at("cal/raw_1")), "bytes");

  EXPECT_THAT(store.ListKeys("cal/**"), IsOkAndHolds(UnorderedElementsAre(
                                            "cal/s1", "cal/s2", "cal/raw_1")));

  // Exact Delete rejects wildcards and reserved prefixes; idempotent on missing
  // concrete keys.
  EXPECT_THAT(store.Delete("cal/**"),
              StatusIs(absl::StatusCode::kInvalidArgument));
  EXPECT_THAT(store.Delete("kv_store/cal/s1"),
              StatusIs(absl::StatusCode::kInvalidArgument));
  EXPECT_THAT(store.Delete("does/not/exist"), IsOk());

  ASSERT_THAT(store.Delete("cal/s1"), IsOk());
  EXPECT_THAT(store.GetProto<StringValue>("cal/s1"),
              StatusIs(absl::StatusCode::kNotFound));

  // Explicit wildcard wipe.
  ASSERT_THAT(store.DeleteMatching("cal/**"), IsOk());
  EXPECT_THAT(store.ListKeys("**"), IsOkAndHolds(ElementsAre("other/k")));
}

TEST(FakeKvStoreV1Test, NestedCustomStoreDeleteMatchingPreservesParentKeys) {
  FakeBackend fake;
  ASSERT_OK_AND_ASSIGN(KeyValueStore parent, fake.Open(Custom("a")));
  ASSERT_OK_AND_ASSIGN(KeyValueStore child, fake.Open(Custom("a/b")));

  StringValue v;
  v.set_value("keep");
  ASSERT_THAT(parent.SetProto("b", v), IsOk());
  ASSERT_THAT(child.SetProto("c", v), IsOk());

  std::vector<std::string> parent_deletes;
  ASSERT_OK_AND_ASSIGN(
      Subscription parent_exact,
      parent.CreateProtoSubscription<StringValue>(
          "b", [](absl::string_view, const StringValue&) {},
          {.on_delete = [&parent_deletes](absl::string_view key) {
            parent_deletes.emplace_back(key);
          }}));
  ASSERT_OK_AND_ASSIGN(
      Subscription parent_wild,
      parent.CreateProtoSubscription<StringValue>(
          "*", [](absl::string_view, const StringValue&) {},
          {.on_delete = [&parent_deletes](absl::string_view key) {
            parent_deletes.emplace_back(key);
          }}));

  ASSERT_THAT(child.DeleteMatching("**"), IsOk());
  EXPECT_THAT(child.ListKeys("**"), IsOkAndHolds(IsEmpty()));
  EXPECT_THAT(parent.GetProto<StringValue>("b"),
              IsOkAndHolds(Property(&StringValue::value, "keep")));
  EXPECT_THAT(parent_deletes, IsEmpty());
}

TEST(FakeKvStoreV1Test, SubscriptionsUnprefixedTypedAnyRawAndMoveAssign) {
  FakeBackend fake;
  ASSERT_OK_AND_ASSIGN(KeyValueStore store, fake.Open());

  std::vector<std::pair<std::string, std::string>> typed_events;
  std::vector<std::string> deleted_keys;
  std::vector<std::pair<std::string, absl::StatusCode>> errors;

  ASSERT_OK_AND_ASSIGN(
      Subscription typed_sub,
      store.CreateProtoSubscription<StringValue>(
          "cal/**",
          [&typed_events, &store](absl::string_view key,
                                  const StringValue& msg) {
            typed_events.emplace_back(std::string(key), msg.value());
            // Re-entrant read inside callback must not deadlock.
            EXPECT_THAT(store.GetProto<StringValue>(key), IsOk());
          },
          {.on_delete =
               [&deleted_keys](absl::string_view key) {
                 deleted_keys.emplace_back(key);
               },
           .on_error =
               [&errors](absl::string_view key, absl::Status status) {
                 errors.emplace_back(std::string(key), status.code());
               }}));
  EXPECT_EQ(typed_sub.KeyExpr(), "cal/**");

  std::vector<std::string> any_keys;
  ASSERT_OK_AND_ASSIGN(Subscription any_sub,
                       store.CreateProtoSubscription<google::protobuf::Any>(
                           "cal/**", [&any_keys](absl::string_view key,
                                                 const google::protobuf::Any&) {
                             any_keys.emplace_back(key);
                           }));

  std::vector<std::pair<std::string, std::string>> raw_events;
  std::vector<std::string> raw_deleted;
  ASSERT_OK_AND_ASSIGN(
      Subscription raw_sub,
      store.CreateRawSubscription(
          "cal/**",
          [&raw_events](absl::string_view key, ImmutableBuffer buf) {
            raw_events.emplace_back(std::string(key),
                                    std::string(AsStringView(buf)));
          },
          {.on_delete = [&raw_deleted](absl::string_view key) {
            raw_deleted.emplace_back(key);
          }}));

  std::vector<std::string> narrow_deleted;
  ASSERT_OK_AND_ASSIGN(
      Subscription narrow_sub,
      store.CreateProtoSubscription<StringValue>(
          "cal/run_1", [](absl::string_view, const StringValue&) {},
          {.on_delete = [&narrow_deleted](absl::string_view key) {
            narrow_deleted.emplace_back(key);
          }}));

  StringValue s;
  s.set_value("ok");
  ASSERT_THAT(store.SetProto("cal/run_1", s), IsOk());

  Int32Value wrong;
  wrong.set_value(42);
  ASSERT_THAT(store.SetProto("cal/run_2", wrong), IsOk());

  ASSERT_OK_AND_ASSIGN(ImmutableBuffer raw, MakeImmutable("bin"));
  ASSERT_THAT(store.SetRaw("cal/bin_1", raw), IsOk());

  EXPECT_THAT(typed_events, ElementsAre(Pair("cal/run_1", "ok")));
  EXPECT_THAT(errors, ElementsAre(Pair("cal/run_2",
                                       absl::StatusCode::kInvalidArgument)));
  EXPECT_THAT(any_keys, ElementsAre("cal/run_1", "cal/run_2"));
  EXPECT_THAT(raw_events, ElementsAre(Pair("cal/bin_1", "bin")));

  ASSERT_THAT(store.Delete("cal/run_1"), IsOk());
  EXPECT_THAT(deleted_keys, ElementsAre("cal/run_1"));
  EXPECT_THAT(raw_deleted, ElementsAre("cal/run_1"));
  EXPECT_THAT(narrow_deleted, ElementsAre("cal/run_1"));

  // Deleting a missing key still notifies matching subscribers.
  deleted_keys.clear();
  raw_deleted.clear();
  narrow_deleted.clear();
  ASSERT_THAT(store.Delete("cal/missing"), IsOk());
  EXPECT_THAT(deleted_keys, ElementsAre("cal/missing"));
  EXPECT_THAT(raw_deleted, ElementsAre("cal/missing"));
  EXPECT_TRUE(narrow_deleted.empty());

  deleted_keys.clear();
  raw_deleted.clear();
  narrow_deleted.clear();
  ASSERT_THAT(store.DeleteMatching("cal/**"), IsOk());
  EXPECT_THAT(deleted_keys, ElementsAre("cal/**"));
  EXPECT_THAT(raw_deleted, ElementsAre("cal/**"));
  EXPECT_THAT(narrow_deleted, ElementsAre("cal/**"));

  // Move-assign unsubscribes the previous subscription cleanly.
  typed_sub = std::move(any_sub);
  EXPECT_EQ(typed_sub.KeyExpr(), "cal/**");
  EXPECT_EQ(any_sub.KeyExpr(), "");
  typed_events.clear();
  any_keys.clear();
  ASSERT_THAT(store.SetProto("cal/after_move", s), IsOk());
  EXPECT_TRUE(typed_events.empty());
  EXPECT_THAT(any_keys, ElementsAre("cal/after_move"));

  typed_sub.Unsubscribe();
  typed_sub.Unsubscribe();  // Idempotent.
  raw_sub.Unsubscribe();
}

TEST(FakeKvStoreV1Test,
     SetProtoAcceptsDynamicMessageAnyFromSeparateDescriptorPool) {
  FakeBackend fake;
  ASSERT_OK_AND_ASSIGN(KeyValueStore store, fake.Open());

  // Build an independent DescriptorPool containing google.protobuf.Any so
  // `dynamic_any->GetDescriptor() != google::protobuf::Any::descriptor()`.
  google::protobuf::FileDescriptorProto any_file_proto;
  google::protobuf::Any::descriptor()->file()->CopyTo(&any_file_proto);
  google::protobuf::DescriptorPool pool;
  const google::protobuf::FileDescriptor* file_desc =
      pool.BuildFile(any_file_proto);
  ASSERT_NE(file_desc, nullptr);
  const google::protobuf::Descriptor* dynamic_any_desc =
      pool.FindMessageTypeByName("google.protobuf.Any");
  ASSERT_NE(dynamic_any_desc, nullptr);
  ASSERT_NE(dynamic_any_desc, google::protobuf::Any::descriptor());

  StringValue inner;
  inner.set_value("from_dynamic_any");
  google::protobuf::Any generated_any;
  ASSERT_TRUE(generated_any.PackFrom(inner));

  google::protobuf::DynamicMessageFactory factory(&pool);
  std::unique_ptr<google::protobuf::Message> dynamic_any(
      factory.GetPrototype(dynamic_any_desc)->New());
  ASSERT_TRUE(dynamic_any->ParseFromString(generated_any.SerializeAsString()));

  // Pass via base `const google::protobuf::Message&` overload without aborting.
  ASSERT_THAT(store.SetProto("dyn/any", *dynamic_any), IsOk());
  ASSERT_OK_AND_ASSIGN(StringValue got, store.GetProto<StringValue>("dyn/any"));
  EXPECT_EQ(got.value(), "from_dynamic_any");
}

TEST(FakeKvStoreV1Test, WildcardQueriesAndFacadeArgumentGuards) {
  FakeBackend fake;
  ASSERT_OK_AND_ASSIGN(KeyValueStore store, fake.Open());
  ASSERT_OK_AND_ASSIGN(KeyValueStore global,
                       fake.Open(FromStoreName("kv_store_repl/global")));

  StringValue v;
  v.set_value("val");
  ASSERT_THAT(store.SetProto("prefix_1/leaf", v), IsOk());
  ASSERT_THAT(store.SetProto("prefix_2/leaf", v), IsOk());
  ASSERT_THAT(store.SetProto("cam_a_mid_b_rgb", v), IsOk());
  ASSERT_THAT(store.SetProto("cam_a_rgb", v), IsOk());
  ASSERT_THAT(store.SetProto("a", v), IsOk());
  ASSERT_THAT(store.SetProto("aba", v), IsOk());
  ASSERT_THAT(global.SetProto("g", v), IsOk());

  EXPECT_THAT(store.ListKeys("*/**"),
              IsOkAndHolds(UnorderedElementsAre(
                  "prefix_1/leaf", "prefix_2/leaf", "cam_a_mid_b_rgb",
                  "cam_a_rgb", "a", "aba")));
  EXPECT_THAT(
      store.ListKeys("prefix_$*/leaf"),
      IsOkAndHolds(UnorderedElementsAre("prefix_1/leaf", "prefix_2/leaf")));
  EXPECT_THAT(store.ListKeys("cam_$*_mid_$*_rgb"),
              IsOkAndHolds(UnorderedElementsAre("cam_a_mid_b_rgb")));
  EXPECT_THAT(store.ListKeys("a$*a"),
              IsOkAndHolds(UnorderedElementsAre("aba")));

  // Facade argument guard smoke checks (exhaustive validation in
  // key_validation_test.cc).
  EXPECT_THAT(store.ListKeys("a/$*/b"),
              StatusIs(absl::StatusCode::kInvalidArgument));
  EXPECT_THAT(store.GetProto<StringValue>("prefix_1/leaf",
                                          {.timeout = absl::Milliseconds(-1)}),
              StatusIs(absl::StatusCode::kInvalidArgument));
  EXPECT_THAT(store.CreateProtoSubscription<StringValue>("**", nullptr),
              StatusIs(absl::StatusCode::kInvalidArgument,
                       HasSubstr("CreateProtoSubscription requires a non-null "
                                 "value_callback")));
  EXPECT_THAT(store.CreateRawSubscription("**", nullptr),
              StatusIs(absl::StatusCode::kInvalidArgument));
}

TEST(FakeKvStoreV1Test, SameThreadUnsubscribeSkipsSiblingAndCrossThreadWaits) {
  FakeBackend fake;
  ASSERT_OK_AND_ASSIGN(KeyValueStore store, fake.Open());

  int a_calls = 0;
  int b_calls = 0;
  std::optional<Subscription> sub_a;
  std::optional<Subscription> sub_b;

  // Sibling Unsubscribe() destroys the unsubscribed callback's captures before
  // returning (even while another match from the same SetProto() is still
  // running).
  auto token_a = std::make_shared<int>(1);
  auto token_b = std::make_shared<int>(2);
  std::weak_ptr<int> weak_a = token_a;
  std::weak_ptr<int> weak_b = token_b;
  bool sibling_destroyed_before_return = false;

  ASSERT_OK_AND_ASSIGN(
      sub_a,
      store.CreateProtoSubscription<StringValue>(
          "ev/*",
          [&a_calls, &sub_b, &weak_b, &sibling_destroyed_before_return,
           t = std::move(token_a)](absl::string_view, const StringValue&) {
            static_cast<void>(t);
            ++a_calls;
            if (sub_b.has_value()) {
              sub_b->Unsubscribe();
              sibling_destroyed_before_return = weak_b.expired();
            }
          }));
  ASSERT_OK_AND_ASSIGN(
      sub_b,
      store.CreateProtoSubscription<StringValue>(
          "ev/*",
          [&b_calls, &sub_a, &weak_a, &sibling_destroyed_before_return,
           t = std::move(token_b)](absl::string_view, const StringValue&) {
            static_cast<void>(t);
            ++b_calls;
            if (sub_a.has_value()) {
              sub_a->Unsubscribe();
              sibling_destroyed_before_return = weak_a.expired();
            }
          }));

  StringValue v;
  v.set_value("ping");
  ASSERT_THAT(store.SetProto("ev/one", v), IsOk());
  // Whichever callback ran first unsubscribed the other before it could fire.
  EXPECT_EQ(a_calls + b_calls, 1);
  EXPECT_TRUE(sibling_destroyed_before_return);

  // Nested same-thread SetProto() inside a callback dispatches cleanly without
  // corrupting active callback accounting.
  std::vector<std::string> nested_keys;
  ASSERT_OK_AND_ASSIGN(
      Subscription nested_sub,
      store.CreateProtoSubscription<StringValue>(
          "nested/*", [&store, &nested_keys, &v](absl::string_view key,
                                                 const StringValue&) {
            nested_keys.emplace_back(key);
            if (key == "nested/first") {
              EXPECT_THAT(store.SetProto("nested/second", v), IsOk());
            }
          }));
  ASSERT_THAT(store.SetProto("nested/first", v), IsOk());
  EXPECT_THAT(nested_keys, ElementsAre("nested/first", "nested/second"));
  nested_sub.Unsubscribe();

  // Cross-thread Unsubscribe() waits until an in-flight callback returns and
  // its captured state is destroyed, without blocking unrelated subscriptions.
  absl::Notification entered_callback;
  absl::Notification allow_callback_exit;
  absl::Notification unsub_finished;
  absl::Notification unrelated_unsub_finished;
  auto blocking_token = std::make_shared<int>(3);
  std::weak_ptr<int> weak_blocking = blocking_token;
  ASSERT_OK_AND_ASSIGN(
      Subscription blocking_sub,
      store.CreateProtoSubscription<StringValue>(
          "sync/*", [&entered_callback, &allow_callback_exit,
                     t = std::move(blocking_token)](absl::string_view,
                                                    const StringValue&) {
            static_cast<void>(t);
            entered_callback.Notify();
            allow_callback_exit.WaitForNotification();
          }));
  ASSERT_OK_AND_ASSIGN(
      Subscription unrelated_sub,
      store.CreateProtoSubscription<StringValue>(
          "unrelated/*", [](absl::string_view, const StringValue&) {}));

  std::thread writer(
      [&store, &v]() { EXPECT_THAT(store.SetProto("sync/k", v), IsOk()); });
  entered_callback.WaitForNotification();

  // Unsubscribing an unrelated subscription on another thread must not block
  // on `blocking_sub`'s in-flight callback.
  std::thread unrelated_unsub_thread(
      [&unrelated_sub, &unrelated_unsub_finished]() {
        unrelated_sub.Unsubscribe();
        unrelated_unsub_finished.Notify();
      });
  EXPECT_TRUE(unrelated_unsub_finished.WaitForNotificationWithTimeout(
      absl::Seconds(5)));

  bool destroyed_before_unsub_return = false;
  std::thread unsub_thread([&blocking_sub, &unsub_finished, &weak_blocking,
                            &destroyed_before_unsub_return]() {
    blocking_sub.Unsubscribe();
    destroyed_before_unsub_return = weak_blocking.expired();
    unsub_finished.Notify();
  });
  EXPECT_FALSE(
      unsub_finished.WaitForNotificationWithTimeout(absl::Milliseconds(20)));
  allow_callback_exit.Notify();
  unrelated_unsub_thread.join();
  unsub_thread.join();
  writer.join();
  EXPECT_TRUE(unsub_finished.HasBeenNotified());
  EXPECT_TRUE(destroyed_before_unsub_return);

  // Callback holding the last reference to the `Subscription`'s owner must not
  // UAF or double-unsubscribe when `Unsubscribe()` destroys the callback.
  struct SelfOwned {
    Subscription sub;
  };
  auto owner = std::make_shared<SelfOwned>();
  std::weak_ptr<SelfOwned> weak_owner = owner;
  ASSERT_OK_AND_ASSIGN(owner->sub,
                       store.CreateProtoSubscription<StringValue>(
                           "owner_teardown/*",
                           [owner](absl::string_view, const StringValue&) {}));
  SelfOwned* raw_owner = owner.get();
  owner.reset();
  ASSERT_FALSE(weak_owner.expired());
  raw_owner->sub.Unsubscribe();
  EXPECT_TRUE(weak_owner.expired());
}

}  // namespace
}  // namespace intrinsic::kvstore::v1
