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

// Copyright 2026 Intrinsic Innovation LLC. All rights reserved.

#include "intrinsic/scene/scene_object/scene_object_pbtxt.h"

#include <gmock/gmock.h>
#include <gtest/gtest.h>

#include <cstdint>
#include <memory>
#include <string>
#include <utility>

#include "absl/status/status.h"
#include "absl/status/status_matchers.h"
#include "absl/status/statusor.h"
#include "absl/strings/string_view.h"
#include "google/protobuf/any.pb.h"
#include "google/protobuf/descriptor.h"
#include "google/protobuf/descriptor.pb.h"
#include "google/protobuf/descriptor_database.h"
#include "google/protobuf/dynamic_message.h"
#include "google/protobuf/message.h"
#include "google/protobuf/struct.pb.h"
#include "internal/testing.h"
#include "intrinsic/scene/proto/v1/scene_object.pb.h"
#include "intrinsic/util/proto/parse_text_proto.h"
#include "protobuf-matchers/protocol-buffer-matchers.h"

namespace intrinsic::scene_object {
namespace {

using absl_testing::IsOkAndHolds;
using absl_testing::StatusIs;
using intrinsic::ParseTextProtoOrDie;
using intrinsic_proto::scene_object::v1::SceneObject;
using protobuf_matchers::EqualsProto;
using ::testing::AllOf;
using ::testing::Contains;
using ::testing::HasSubstr;
using ::testing::Not;
using ::testing::Property;
using ::testing::TestParamInfo;
using ::testing::TestWithParam;
using ::testing::Values;

constexpr absl::string_view kCustomAttachmentFile =
    "custom_pbtxt_test/attachment.proto";
constexpr absl::string_view kCustomAttachmentTypeUrl =
    "type.googleapis.com/custom_pbtxt_test.CustomAttachment";

struct DynamicAnyPayload {
  google::protobuf::FileDescriptorSet fds;
  google::protobuf::Any packed_any;
};

// Returns a FileDescriptorSet defining `custom_pbtxt_test.CustomAttachment`, a
// message type absent from the generated DescriptorPool.
google::protobuf::FileDescriptorSet MakeCustomAttachmentFds() {
  return ParseTextProtoOrDie(R"pb(
    file {
      name: "custom_pbtxt_test/attachment.proto"
      package: "custom_pbtxt_test"
      syntax: "proto3"
      message_type {
        name: "CustomAttachment"
        field {
          name: "label"
          number: 1
          label: LABEL_OPTIONAL
          type: TYPE_STRING
        }
        field {
          name: "priority"
          number: 2
          label: LABEL_OPTIONAL
          type: TYPE_INT32
        }
      }
    }
  )pb");
}

// Returns a FileDescriptorSet containing an unrelated message type so tests can
// supply a non-empty descriptor set missing `CustomAttachment`.
std::shared_ptr<const google::protobuf::FileDescriptorSet> MakeUnrelatedFds() {
  return std::make_shared<google::protobuf::FileDescriptorSet>(
      ParseTextProtoOrDie(R"pb(
        file {
          name: "other_pbtxt_test/unrelated.proto"
          package: "other_pbtxt_test"
          syntax: "proto3"
          message_type { name: "UnrelatedMessage" }
        }
      )pb"));
}

// Builds a synthetic `custom_pbtxt_test.CustomAttachment` descriptor set and
// packs an instance with `label` and `priority` into `google.protobuf.Any`.
absl::StatusOr<DynamicAnyPayload> MakeDynamicCustomAny(absl::string_view label,
                                                       int32_t priority) {
  google::protobuf::FileDescriptorSet fds = MakeCustomAttachmentFds();
  google::protobuf::SimpleDescriptorDatabase db;
  if (!db.Add(fds.file(0))) {
    return absl::InternalError(
        "Failed to register dynamic FileDescriptorProto.");
  }
  google::protobuf::DescriptorPool pool(&db);
  const google::protobuf::Descriptor* const descriptor =
      pool.FindMessageTypeByName("custom_pbtxt_test.CustomAttachment");
  if (descriptor == nullptr) {
    return absl::InternalError("Failed to find dynamic CustomAttachment.");
  }
  google::protobuf::DynamicMessageFactory factory(&pool);
  std::unique_ptr<google::protobuf::Message> msg(
      factory.GetPrototype(descriptor)->New());
  const google::protobuf::Reflection* const reflection = msg->GetReflection();
  reflection->SetString(msg.get(), descriptor->FindFieldByName("label"),
                        std::string(label));
  reflection->SetInt32(msg.get(), descriptor->FindFieldByName("priority"),
                       priority);

  DynamicAnyPayload result;
  result.fds = std::move(fds);
  result.packed_any.set_type_url(kCustomAttachmentTypeUrl);
  result.packed_any.set_value(msg->SerializeAsString());
  return result;
}

// Builds a `SceneObject` with multiple entities and `google.protobuf.Struct`
// `user_data` entries.
SceneObject MakeSceneObjectWithStructUserData() {
  return ParseTextProtoOrDie(R"pb(
    name: "struct_object"
    entities {
      name: "base_link"
      link {}
    }
    entities {
      name: "tip_frame"
      parent_name: "base_link"
      frame {}
    }
    user_data {
      key: "meta"
      value {
        [type.googleapis.com/google.protobuf.Struct] {
          fields {
            key: "vendor"
            value { string_value: "intrinsic" }
          }
          fields {
            key: "revision"
            value { number_value: 2 }
          }
        }
      }
    }
    user_data {
      key: "calibration"
      value {
        [type.googleapis.com/google.protobuf.Struct] {
          fields {
            key: "scale"
            value { number_value: 1.5 }
          }
          fields {
            key: "verified"
            value { bool_value: true }
          }
        }
      }
    }
  )pb");
}

// `BuildSceneObjectUserDataFds` always includes `SceneObject` and
// `google.protobuf.Struct` descriptors and merges caller-supplied files.
TEST(BuildSceneObjectUserDataFdsTest, IncludesDefaultDescriptorsWhenFdsIsNull) {
  const google::protobuf::FileDescriptorSet combined =
      BuildSceneObjectUserDataFds(/*fds=*/nullptr);

  EXPECT_THAT(
      combined.file(),
      AllOf(Contains(Property(&google::protobuf::FileDescriptorProto::name,
                              SceneObject::descriptor()->file()->name())),
            Contains(Property(
                &google::protobuf::FileDescriptorProto::name,
                google::protobuf::Struct::descriptor()->file()->name()))));
}

TEST(BuildSceneObjectUserDataFdsTest,
     MergesCallerDescriptorsWhenFdsIsProvided) {
  const google::protobuf::FileDescriptorSet custom_fds =
      MakeCustomAttachmentFds();

  const google::protobuf::FileDescriptorSet combined =
      BuildSceneObjectUserDataFds(&custom_fds);

  EXPECT_THAT(
      combined.file(),
      AllOf(Contains(Property(&google::protobuf::FileDescriptorProto::name,
                              kCustomAttachmentFile)),
            Contains(Property(&google::protobuf::FileDescriptorProto::name,
                              SceneObject::descriptor()->file()->name())),
            Contains(Property(
                &google::protobuf::FileDescriptorProto::name,
                google::protobuf::Struct::descriptor()->file()->name()))));
}

// `FormatSceneObjectPbtxt` expands `google.protobuf.Any` entries in `user_data`
// using default and caller-supplied descriptors.
TEST(FormatSceneObjectPbtxtTest, ExpandsStructUserDataWhenFdsIsNull) {
  const SceneObject scene_object = MakeSceneObjectWithStructUserData();

  EXPECT_THAT(FormatSceneObjectPbtxt(scene_object, /*fds=*/nullptr),
              IsOkAndHolds(AllOf(
                  HasSubstr("[type.googleapis.com/google.protobuf.Struct]"),
                  HasSubstr("intrinsic"), Not(HasSubstr("type_url:")))));
}

TEST(FormatSceneObjectPbtxtTest,
     ExpandsCustomAnyUserDataWhenFdsIncludesDescriptor) {
  ASSERT_OK_AND_ASSIGN(const DynamicAnyPayload custom_any,
                       MakeDynamicCustomAny(/*label=*/"jaw_v2",
                                            /*priority=*/7));
  SceneObject scene_object = ParseTextProtoOrDie(R"pb(
    name: "annotated_object"
    entities {
      name: "base_link"
      link {}
    }
  )pb");
  (*scene_object.mutable_user_data())["attachment"] = custom_any.packed_any;

  EXPECT_THAT(
      FormatSceneObjectPbtxt(scene_object, &custom_any.fds),
      IsOkAndHolds(AllOf(
          HasSubstr("[type.googleapis.com/custom_pbtxt_test.CustomAttachment]"),
          HasSubstr("label: \"jaw_v2\""), HasSubstr("priority: 7"),
          Not(HasSubstr("type_url:")))));
}

TEST(FormatSceneObjectPbtxtTest,
     ReturnsInvalidArgumentWhenFdsHasConflictingSymbols) {
  const SceneObject scene_object = ParseTextProtoOrDie(R"pb(
    name: "empty_user_data"
  )pb");
  const google::protobuf::FileDescriptorSet conflicting_fds =
      ParseTextProtoOrDie(R"pb(
        file {
          name: "conflict_pbtxt_test/first.proto"
          package: "conflict_pbtxt_test"
          syntax: "proto3"
          message_type { name: "DuplicateMessage" }
        }
        file {
          name: "conflict_pbtxt_test/second.proto"
          package: "conflict_pbtxt_test"
          syntax: "proto3"
          message_type { name: "DuplicateMessage" }
        }
      )pb");

  EXPECT_THAT(FormatSceneObjectPbtxt(scene_object, &conflicting_fds),
              StatusIs(absl::StatusCode::kInvalidArgument,
                       HasSubstr("Failed to add descriptor")));
}

struct FormatErrorCase {
  std::string name;
  std::string type_url;
  std::string value_bytes;
  std::shared_ptr<const google::protobuf::FileDescriptorSet> fds;
  absl::StatusCode expected_code;
  std::string expected_message_substr;
};

// `FormatSceneObjectPbtxt` rejects `user_data` entries whose type descriptor is
// missing or whose serialized `Any` payload is corrupt.
using FormatSceneObjectPbtxtErrorTest = TestWithParam<FormatErrorCase>;

TEST_P(FormatSceneObjectPbtxtErrorTest, ReturnsErrorWhenUserDataIsInvalid) {
  const FormatErrorCase& test_case = GetParam();
  SceneObject scene_object = ParseTextProtoOrDie(R"pb(name: "bad_object")pb");
  google::protobuf::Any& entry = (*scene_object.mutable_user_data())["item"];
  entry.set_type_url(test_case.type_url);
  entry.set_value(test_case.value_bytes);

  EXPECT_THAT(FormatSceneObjectPbtxt(scene_object, test_case.fds.get()),
              StatusIs(test_case.expected_code,
                       HasSubstr(test_case.expected_message_substr)));
}

INSTANTIATE_TEST_SUITE_P(
    InvalidUserData, FormatSceneObjectPbtxtErrorTest,
    Values(FormatErrorCase{"MissingCustomDescriptorWithNullFds",
                           std::string(kCustomAttachmentTypeUrl), "",
                           /*fds=*/nullptr, absl::StatusCode::kNotFound,
                           "descriptor"},
           FormatErrorCase{"MissingCustomDescriptorWithIncompleteFds",
                           std::string(kCustomAttachmentTypeUrl), "",
                           MakeUnrelatedFds(), absl::StatusCode::kNotFound,
                           "descriptor"},
           // 0x80 starts an incomplete varint in the serialized Any payload.
           FormatErrorCase{"CorruptAnyBytes",
                           "type.googleapis.com/google.protobuf.Struct", "\x80",
                           /*fds=*/nullptr, absl::StatusCode::kInvalidArgument,
                           "unpack"}),
    [](const TestParamInfo<FormatErrorCase>& info) { return info.param.name; });

// `ParseSceneObjectPbtxt` parses literal textproto inputs and round-trips
// formatted textproto across empty, built-in `Struct`, and dynamic custom `Any`
// `user_data`.
TEST(ParseSceneObjectPbtxtTest, ParsesLiteralStructPbtxtWhenFdsIsNull) {
  const std::string pbtxt = R"pb(
    name: "literal_object"
    entities {
      name: "base_link"
      link {}
    }
    entities {
      name: "tip_frame"
      parent_name: "base_link"
      frame {}
    }
    user_data {
      key: "meta"
      value {
        [type.googleapis.com/google.protobuf.Struct] {
          fields {
            key: "vendor"
            value { string_value: "intrinsic" }
          }
          fields {
            key: "revision"
            value { number_value: 2 }
          }
        }
      }
    }
  )pb";

  EXPECT_THAT(ParseSceneObjectPbtxt(pbtxt, /*fds=*/nullptr),
              IsOkAndHolds(EqualsProto(pbtxt)));
}

TEST(ParseSceneObjectPbtxtTest,
     ParsesLiteralCustomAnyPbtxtWhenFdsIncludesDescriptor) {
  ASSERT_OK_AND_ASSIGN(const DynamicAnyPayload custom_any,
                       MakeDynamicCustomAny(/*label=*/"jaw_v2",
                                            /*priority=*/7));
  SceneObject expected = ParseTextProtoOrDie(R"pb(
    name: "literal_custom"
    entities {
      name: "base_link"
      link {}
    }
  )pb");
  (*expected.mutable_user_data())["attachment"] = custom_any.packed_any;
  constexpr absl::string_view kPbtxt = R"pb(
    name: "literal_custom"
    entities {
      name: "base_link"
      link {}
    }
    user_data {
      key: "attachment"
      value {
        [type.googleapis.com/custom_pbtxt_test.CustomAttachment] {
          label: "jaw_v2"
          priority: 7
        }
      }
    }
  )pb";

  EXPECT_THAT(ParseSceneObjectPbtxt(kPbtxt, &custom_any.fds),
              IsOkAndHolds(EqualsProto(expected)));
}

TEST(ParseSceneObjectPbtxtTest,
     RoundTripsSceneObjectWithoutUserDataWhenFdsIsNull) {
  const SceneObject scene_object = ParseTextProtoOrDie(R"pb(
    name: "plain_object"
    entities {
      name: "base_link"
      link {}
    }
  )pb");
  ASSERT_OK_AND_ASSIGN(const std::string pbtxt,
                       FormatSceneObjectPbtxt(scene_object, /*fds=*/nullptr));

  EXPECT_THAT(ParseSceneObjectPbtxt(pbtxt, /*fds=*/nullptr),
              IsOkAndHolds(EqualsProto(scene_object)));
}

TEST(ParseSceneObjectPbtxtTest, RoundTripsStructUserDataWhenFdsIsNull) {
  const SceneObject scene_object = MakeSceneObjectWithStructUserData();
  ASSERT_OK_AND_ASSIGN(const std::string pbtxt,
                       FormatSceneObjectPbtxt(scene_object, /*fds=*/nullptr));

  EXPECT_THAT(ParseSceneObjectPbtxt(pbtxt, /*fds=*/nullptr),
              IsOkAndHolds(EqualsProto(scene_object)));
}

TEST(ParseSceneObjectPbtxtTest,
     RoundTripsCustomAnyUserDataWhenFdsIncludesDescriptor) {
  ASSERT_OK_AND_ASSIGN(const DynamicAnyPayload custom_any,
                       MakeDynamicCustomAny(/*label=*/"jaw_v2",
                                            /*priority=*/7));
  SceneObject scene_object = ParseTextProtoOrDie(R"pb(
    name: "annotated_object"
    entities {
      name: "base_link"
      link {}
    }
  )pb");
  (*scene_object.mutable_user_data())["attachment"] = custom_any.packed_any;
  ASSERT_OK_AND_ASSIGN(const std::string pbtxt,
                       FormatSceneObjectPbtxt(scene_object, &custom_any.fds));

  EXPECT_THAT(ParseSceneObjectPbtxt(pbtxt, &custom_any.fds),
              IsOkAndHolds(EqualsProto(scene_object)));
}

struct ParseErrorCase {
  std::string name;
  std::string pbtxt;
  std::shared_ptr<const google::protobuf::FileDescriptorSet> fds;
  absl::StatusCode expected_code;
  std::string expected_message_substr;
};

// `ParseSceneObjectPbtxt` rejects malformed textproto, unresolvable `Any` types
// (both expanded and raw), and corrupt `Any` payloads for null and non-null
// descriptor sets.
using ParseSceneObjectPbtxtErrorTest = TestWithParam<ParseErrorCase>;

TEST_P(ParseSceneObjectPbtxtErrorTest, ReturnsErrorWhenInputIsInvalid) {
  const ParseErrorCase& test_case = GetParam();

  EXPECT_THAT(ParseSceneObjectPbtxt(test_case.pbtxt, test_case.fds.get()),
              StatusIs(test_case.expected_code,
                       HasSubstr(test_case.expected_message_substr)));
}

INSTANTIATE_TEST_SUITE_P(
    InvalidPbtxt, ParseSceneObjectPbtxtErrorTest,
    Values(
        ParseErrorCase{"MalformedTextprotoWithNullFds", "name: [unterminated\n",
                       /*fds=*/nullptr, absl::StatusCode::kInvalidArgument,
                       "Cannot parse protobuf"},
        ParseErrorCase{"MalformedTextprotoWithEmptyFds",
                       "name: [unterminated\n",
                       std::make_shared<google::protobuf::FileDescriptorSet>(),
                       absl::StatusCode::kInvalidArgument, "parse"},
        ParseErrorCase{
            "ExpandedCustomAnyWithNullFds", R"pb(
              name: "custom"
              user_data {
                key: "attachment"
                value {
                  [type.googleapis.com/custom_pbtxt_test.CustomAttachment] {
                    label: "v1"
                  }
                }
              }
            )pb",
            /*fds=*/nullptr, absl::StatusCode::kInvalidArgument,
            "Cannot parse protobuf"},
        ParseErrorCase{
            "ExpandedCustomAnyWithIncompleteFds", R"pb(
              name: "custom"
              user_data {
                key: "attachment"
                value {
                  [type.googleapis.com/custom_pbtxt_test.CustomAttachment] {
                    label: "v1"
                  }
                }
              }
            )pb",
            MakeUnrelatedFds(), absl::StatusCode::kInvalidArgument,
            "CustomAttachment"},
        ParseErrorCase{
            "UnexpandedCustomAnyWithNullFds", R"pb(
              name: "custom"
              user_data {
                key: "attachment"
                value {
                  type_url: "type.googleapis.com/custom_pbtxt_test.CustomAttachment"
                }
              }
            )pb",
            /*fds=*/nullptr, absl::StatusCode::kNotFound, "descriptor"},
        ParseErrorCase{
            "UnexpandedCustomAnyWithIncompleteFds", R"pb(
              name: "custom"
              user_data {
                key: "attachment"
                value {
                  type_url: "type.googleapis.com/custom_pbtxt_test.CustomAttachment"
                }
              }
            )pb",
            MakeUnrelatedFds(), absl::StatusCode::kNotFound, "descriptor"},
        // \200 (0x80) starts an incomplete varint in the serialized Any
        // payload.
        ParseErrorCase{
            "CorruptAnyBytesWithNullFds", R"pb(
              name: "corrupt"
              user_data {
                key: "meta"
                value {
                  type_url: "type.googleapis.com/google.protobuf.Struct"
                  value: "\200"
                }
              }
            )pb",
            /*fds=*/nullptr, absl::StatusCode::kInvalidArgument, "unpack"},
        ParseErrorCase{
            "CorruptAnyBytesWithEmptyFds", R"pb(
              name: "corrupt"
              user_data {
                key: "meta"
                value {
                  type_url: "type.googleapis.com/google.protobuf.Struct"
                  value: "\200"
                }
              }
            )pb",
            std::make_shared<google::protobuf::FileDescriptorSet>(),
            absl::StatusCode::kInvalidArgument, "unpack"}),
    [](const TestParamInfo<ParseErrorCase>& info) { return info.param.name; });

}  // namespace
}  // namespace intrinsic::scene_object
