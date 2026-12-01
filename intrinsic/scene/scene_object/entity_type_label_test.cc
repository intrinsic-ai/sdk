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

#include "intrinsic/scene/scene_object/entity_type_label.h"

#include <gmock/gmock.h>
#include <gtest/gtest.h>

#include <string>

#include "absl/strings/string_view.h"
#include "intrinsic/scene/proto/v1/entity.pb.h"
#include "intrinsic/util/proto/parse_text_proto.h"

namespace intrinsic::scene_object {
namespace {

using intrinsic::ParseTextProtoOrDie;
using intrinsic_proto::scene_object::v1::Entity;
using ::testing::StrEq;
using ::testing::TestParamInfo;
using ::testing::TestWithParam;
using ::testing::Values;

struct EntityTypeLabelCase {
  std::string name;
  std::string entity_textproto;
  std::string expected_label;
};

// `EntityTypeLabel` maps each `Entity::entity_type` variant to its lowercase
// label and returns `"unknown"` when `entity_type` is unset.
using EntityTypeLabelTest = TestWithParam<EntityTypeLabelCase>;

TEST_P(EntityTypeLabelTest, ReturnsLowercaseLabelForEntityType) {
  const EntityTypeLabelCase& test_case = GetParam();
  const Entity entity = ParseTextProtoOrDie(test_case.entity_textproto);

  const absl::string_view label = EntityTypeLabel(entity);

  EXPECT_THAT(label, StrEq(test_case.expected_label));
}

INSTANTIATE_TEST_SUITE_P(
    EntityTypes, EntityTypeLabelTest,
    Values(EntityTypeLabelCase{"Link", R"pb(name: "base_link"
                                            link {})pb",
                               "link"},
           EntityTypeLabelCase{"Frame", R"pb(name: "tip_frame"
                                             frame {})pb",
                               "frame"},
           EntityTypeLabelCase{"Joint", R"pb(name: "j1"
                                             joint {})pb",
                               "joint"},
           EntityTypeLabelCase{"Sensor", R"pb(name: "camera"
                                              sensor {})pb",
                               "sensor"},
           EntityTypeLabelCase{"UnsetEntityType", R"pb(name: "unset")pb",
                               "unknown"}),
    [](const TestParamInfo<EntityTypeLabelCase>& info) {
      return info.param.name;
    });

}  // namespace
}  // namespace intrinsic::scene_object
