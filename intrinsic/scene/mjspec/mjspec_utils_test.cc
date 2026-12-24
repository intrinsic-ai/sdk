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

#include "intrinsic/scene/mjspec/mjspec_utils.h"

#include <gmock/gmock.h>
#include <gtest/gtest.h>

#include "absl/status/status.h"
#include "absl/status/status_matchers.h"
#include "intrinsic/scene/mjspec/testing/mjspec_matchers.h"
#include "intrinsic/scene/mjspec/testing/mjspec_test_utils.h"
#include "mujoco/mjspec.h"
#include "mujoco/mjtype.h"
#include "mujoco/mujoco.h"

namespace intrinsic::mjspec {
namespace {

using ::absl_testing::IsOk;
using ::absl_testing::StatusIs;
using ::testing::Not;
using ::testing::NotNull;

TEST(MjspecUtilsTest, SetElementNameRejectsDuplicates) {
  UniqueSpec spec = MakeSpec();
  mjsBody* world = mjs_findBody(spec.get(), "world");
  mjsBody* b1 = mjs_addBody(world, nullptr);
  mjsBody* b2 = mjs_addBody(world, nullptr);

  EXPECT_THAT(SetElementName(spec.get(), b1->element, "link_a"), IsOk());
  EXPECT_THAT(SetElementName(spec.get(), b2->element, "link_a"),
              StatusIs(absl::StatusCode::kInvalidArgument));
}

TEST(MjspecUtilsTest, MatchersSafetyAndNonMutatingCompile) {
  UniqueSpec spec = MakeSpec();
  spec->compiler.discardvisual = 1;
  mjsBody* world = mjs_findBody(spec.get(), "world");
  mjsBody* body = mjs_addBody(world, nullptr);
  ASSERT_THAT(SetElementName(spec.get(), body->element, "vis_link"), IsOk());
  mjsGeom* vis = mjs_addGeom(body, nullptr);
  ASSERT_THAT(SetElementName(spec.get(), vis->element, "vis_geom"), IsOk());
  vis->group = 0;
  vis->contype = 0;
  vis->conaffinity = 0;
  vis->type = mjGEOM_SPHERE;
  vis->size[0] = 0.2;

  EXPECT_THAT(spec.get(), CompilesCleanly());
  // CompilesCleanly must not mutate the original spec via discardvisual.
  EXPECT_THAT(mjs_findElement(spec.get(), mjOBJ_GEOM, "vis_geom"), NotNull());

  // Joint matchers handle MuJoCo's default mjLIMITED_AUTO consistently.
  mjsJoint* auto_joint = mjs_addJoint(body, nullptr);
  EXPECT_THAT(auto_joint, IsUnlimitedJoint());
  EXPECT_THAT(auto_joint, Not(HasJointRange(0.0, 0.0)));
  EXPECT_THAT(auto_joint, IsActuatorForceUnlimited());
  EXPECT_THAT(auto_joint, Not(HasActuatorForceRange(0.0, 0.0)));

  auto_joint->range[0] = -1.0;
  auto_joint->range[1] = 1.0;
  auto_joint->actfrcrange[0] = -10.0;
  auto_joint->actfrcrange[1] = 10.0;
  EXPECT_THAT(auto_joint, Not(IsUnlimitedJoint()));
  EXPECT_THAT(auto_joint, HasJointRange(-1.0, 1.0));
  EXPECT_THAT(auto_joint, Not(IsActuatorForceUnlimited()));
  EXPECT_THAT(auto_joint, HasActuatorForceRange(-10.0, 10.0));

  auto_joint->limited = mjLIMITED_FALSE;
  auto_joint->actfrclimited = mjLIMITED_FALSE;
  EXPECT_THAT(auto_joint, IsUnlimitedJoint());
  EXPECT_THAT(auto_joint, Not(HasJointRange(-1.0, 1.0)));
  EXPECT_THAT(auto_joint, IsActuatorForceUnlimited());
  EXPECT_THAT(auto_joint, Not(HasActuatorForceRange(-10.0, 10.0)));
}

}  // namespace
}  // namespace intrinsic::mjspec
