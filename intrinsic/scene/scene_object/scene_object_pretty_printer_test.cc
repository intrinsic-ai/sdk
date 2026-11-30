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

#include "intrinsic/scene/scene_object/scene_object_pretty_printer.h"

#include <gmock/gmock.h>
#include <gtest/gtest.h>

#include "intrinsic/scene/proto/v1/scene_object.pb.h"
#include "intrinsic/util/proto/parse_text_proto.h"

namespace intrinsic {
namespace scene_object {
namespace {

TEST(SceneObjectPrettyPrinterTest, PrettyPrints) {
  intrinsic_proto::scene_object::v1::SceneObject so = ParseTextProtoOrDie(R"pb(
    name: "my_scene_object"
    entities {
      name: "my_link"
      link {}
      parent_t_this {
        position { x: -1e-100 y: 1.23456e+200 z: 1.7976931348623157e+308 }
        orientation { x: 0 y: 0 z: 0 w: 1 }
      }
    }
    entities {
      name: "my_frame"
      parent_name: "my_link"
      frame {}
    }
    entities {
      name: "my_sensor"
      parent_name: "my_link"
      sensor {}
    }
    entities {
      name: "my_other_frame"
      parent_name: "my_frame"
      frame {}
    }
    entities {
      name: "my_joint"
      parent_name: "my_link"
      joint { kinematics_component { motion_type: MOTION_TYPE_PRISMATIC } }
    }
    entities {
      name: "my_moving_link"
      parent_name: "my_joint"
      link {}
    }
  )pb");

  EXPECT_THAT(PrettyPrintSceneObject(so), ::testing::StrEq(R"so(
link "my_link" ptt: (t: -1e-100 1.2346e+200 1.7977e+308 | o: 0 0 0 1)
|
-- frame "my_frame" ptt: (t: 0 0 0 | o: 0 0 0 1)
|  |
|  -- frame "my_other_frame" ptt: (t: 0 0 0 | o: 0 0 0 1)
|
-- joint "my_joint" ptt: (t: 0 0 0 | o: 0 0 0 1)
|  |
|  -- link "my_moving_link" ptt: (t: 0 0 0 | o: 0 0 0 1)
|
-- sensor "my_sensor" ptt: (t: 0 0 0 | o: 0 0 0 1)
)so"));
}

TEST(SceneObjectPrettyPrinterTest, PrintsErrorForInvalidSceneObject) {
  intrinsic_proto::scene_object::v1::SceneObject so =
      ParseTextProtoOrDie(R"pb(name: "empty")pb");

  EXPECT_THAT(PrettyPrintSceneObject(so),
              ::testing::StartsWith("Error printing scene object: "));
}

}  // namespace
}  // namespace scene_object
}  // namespace intrinsic
