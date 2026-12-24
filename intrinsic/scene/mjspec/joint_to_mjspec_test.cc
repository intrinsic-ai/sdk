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

#include "intrinsic/scene/mjspec/joint_to_mjspec.h"

#include <gmock/gmock.h>
#include <gtest/gtest.h>

#include <limits>
#include <numbers>
#include <string>
#include <vector>

#include "absl/status/status.h"
#include "absl/status/status_matchers.h"
#include "absl/types/span.h"
#include "internal/testing.h"
#include "intrinsic/eigenmath/types.h"
#include "intrinsic/math/pose3.h"
#include "intrinsic/scene/mjspec/testing/mjspec_matchers.h"
#include "intrinsic/scene/mjspec/testing/mjspec_test_utils.h"
#include "intrinsic/world/proto/kinematics_component.pb.h"
#include "mujoco/mjmodel.h"
#include "mujoco/mjspec.h"
#include "mujoco/mjtype.h"
#include "mujoco/mujoco.h"

namespace intrinsic::mjspec {
namespace {

using ::absl_testing::IsOk;
using ::absl_testing::IsOkAndHolds;
using ::absl_testing::StatusIs;
using ::intrinsic_proto::world::KinematicsComponent;
using MotionType = KinematicsComponent::MotionType;
using ::testing::AllOf;
using ::testing::DoubleNear;
using ::testing::ElementsAre;
using ::testing::Eq;
using ::testing::Field;
using ::testing::HasSubstr;
using ::testing::IsNull;
using ::testing::NotNull;

mjsBody* AddDynamicBody(mjSpec* spec) {
  mjsBody* world = mjs_findBody(spec, "world");
  mjsBody* body = mjs_addBody(world, nullptr);
  body->explicitinertial = 1;
  body->mass = 1.0;
  body->inertia[0] = body->inertia[1] = body->inertia[2] = 0.1;
  return body;
}

TEST(JointToMjSpecTest, FixedJointReturnsNullptrAndAddsNoJoint) {
  UniqueSpec spec = MakeSpec();
  mjsBody* child = AddDynamicBody(spec.get());

  KinematicsComponent kin;
  kin.set_motion_type(KinematicsComponent::MOTION_TYPE_FIXED);

  EXPECT_THAT(AddJointToBody(spec.get(), child, kin,
                             {.joint_name = "fixed_j",
                              .child_t_joint = Pose3d::Identity()}),
              IsOkAndHolds(IsNull()));

  UniqueModel model(mj_compile(spec.get(), nullptr));
  ASSERT_THAT(model, NotNull()) << mjs_getError(spec.get());
  EXPECT_THAT(model->njnt, Eq(0));
}

struct MovableJointCase {
  std::string name;
  MotionType motion_type;
  mjtJoint expected_mj_type;
};

class MovableJointTypeTest : public ::testing::TestWithParam<MovableJointCase> {
};

TEST_P(MovableJointTypeTest, AddsJointWithOutboardPoseLimitsAndDynamics) {
  const MovableJointCase& test_case = GetParam();
  UniqueSpec spec = MakeSpec();
  mjsBody* child = AddDynamicBody(spec.get());

  KinematicsComponent kin;
  kin.set_motion_type(test_case.motion_type);
  kin.mutable_axis()->set_x(1.0);
  kin.mutable_axis()->set_y(0.0);
  kin.mutable_axis()->set_z(0.0);
  kin.mutable_system_limits()->mutable_fixed_limits()->set_lower(-1.5);
  kin.mutable_system_limits()->mutable_fixed_limits()->set_upper(2.0);
  kin.mutable_system_limits()->set_effort(50.0);
  kin.set_damping(0.3);
  kin.set_friction(0.1);

  // Rotate axis +X by +90 deg around Z -> +Y in child frame.
  const Pose3d child_t_joint(
      eigenmath::Quaterniond(eigenmath::AngleAxisd(
          std::numbers::pi / 2.0, eigenmath::Vector3d::UnitZ())),
      eigenmath::Vector3d(0.1, -0.2, 0.3));

  ASSERT_OK_AND_ASSIGN(
      mjsJoint * joint,
      AddJointToBody(spec.get(), child, kin,
                     {.joint_name = "j1", .child_t_joint = child_t_joint}));
  EXPECT_THAT(
      joint,
      AllOf(HasName(Eq("j1")), HasJointType(Eq(test_case.expected_mj_type)),
            HasPos(Vec3Near(0.1, -0.2, 0.3)),
            HasJointAxis(Vec3Near(0.0, 1.0, 0.0)), HasJointRange(-1.5, 2.0),
            HasActuatorForceRange(-50.0, 50.0),
            HasJointDamping(DoubleNear(0.3, 1e-9)),
            HasJointFrictionLoss(DoubleNear(0.1, 1e-9))));

  UniqueModel model(mj_compile(spec.get(), nullptr));
  ASSERT_THAT(model, NotNull()) << mjs_getError(spec.get());
  ASSERT_THAT(model->njnt, Eq(1));
  EXPECT_THAT(model->jnt_type[0], Eq(test_case.expected_mj_type));
  EXPECT_THAT(absl::MakeConstSpan(&model->jnt_pos[0], 3),
              Vec3Near(0.1, -0.2, 0.3));
  EXPECT_THAT(absl::MakeConstSpan(&model->jnt_axis[0], 3),
              Vec3Near(0.0, 1.0, 0.0));
  EXPECT_THAT(absl::MakeConstSpan(&model->jnt_range[0], 2),
              ElementsAre(DoubleNear(-1.5, 1e-9), DoubleNear(2.0, 1e-9)));
  EXPECT_THAT(absl::MakeConstSpan(&model->jnt_actfrcrange[0], 2),
              ElementsAre(DoubleNear(-50.0, 1e-9), DoubleNear(50.0, 1e-9)));
  EXPECT_THAT(model->dof_damping[0], DoubleNear(0.3, 1e-9));
  EXPECT_THAT(model->dof_frictionloss[0], DoubleNear(0.1, 1e-9));
}

TEST_P(MovableJointTypeTest,
       DefaultsAxisToPositiveZAndLeavesOptionalParamsUnset) {
  const MovableJointCase& test_case = GetParam();
  UniqueSpec spec = MakeSpec();
  mjsBody* child = AddDynamicBody(spec.get());

  KinematicsComponent kin;
  kin.set_motion_type(test_case.motion_type);

  // Rotate default +Z axis by +90 deg around X -> -Y in child frame.
  const Pose3d child_t_joint(
      eigenmath::Quaterniond(eigenmath::AngleAxisd(
          std::numbers::pi / 2.0, eigenmath::Vector3d::UnitX())),
      eigenmath::Vector3d::Zero());

  ASSERT_OK_AND_ASSIGN(
      mjsJoint * joint,
      AddJointToBody(spec.get(), child, kin,
                     {.joint_name = "j_def", .child_t_joint = child_t_joint}));
  EXPECT_THAT(joint, AllOf(HasJointType(Eq(test_case.expected_mj_type)),
                           HasJointAxis(Vec3Near(0.0, -1.0, 0.0)),
                           IsUnlimitedJoint(), IsActuatorForceUnlimited(),
                           HasJointDamping(DoubleNear(0.0, 1e-9)),
                           HasJointFrictionLoss(DoubleNear(0.0, 1e-9))));
  EXPECT_THAT(spec.get(), CompilesCleanly());
}

TEST_P(MovableJointTypeTest, InfiniteLimitsAndEffortTranslateToUnlimited) {
  const MovableJointCase& test_case = GetParam();
  UniqueSpec spec = MakeSpec();
  mjsBody* child = AddDynamicBody(spec.get());

  KinematicsComponent kin;
  kin.set_motion_type(test_case.motion_type);
  kin.mutable_system_limits()->mutable_fixed_limits()->set_lower(
      -std::numeric_limits<double>::infinity());
  kin.mutable_system_limits()->mutable_fixed_limits()->set_upper(
      std::numeric_limits<double>::infinity());
  kin.mutable_system_limits()->set_effort(
      std::numeric_limits<double>::infinity());

  ASSERT_OK_AND_ASSIGN(mjsJoint * joint,
                       AddJointToBody(spec.get(), child, kin,
                                      {.joint_name = "j_inf",
                                       .child_t_joint = Pose3d::Identity()}));
  EXPECT_THAT(joint, AllOf(HasJointType(Eq(test_case.expected_mj_type)),
                           IsUnlimitedJoint(), IsActuatorForceUnlimited()));
  EXPECT_THAT(spec.get(), CompilesCleanly());
}

TEST_P(MovableJointTypeTest, OverridesInheritedSpecDefaultJointValues) {
  const MovableJointCase& test_case = GetParam();
  UniqueSpec spec = MakeSpec();
  mjsDefault* main_default = mjs_getSpecDefault(spec.get());
  ASSERT_THAT(main_default, NotNull());
  main_default->joint->ref = 0.5;
  main_default->joint->limited = mjLIMITED_TRUE;
  main_default->joint->range[0] = -1.0;
  main_default->joint->range[1] = 1.0;
  main_default->joint->actfrclimited = mjLIMITED_TRUE;
  main_default->joint->actfrcrange[0] = -10.0;
  main_default->joint->actfrcrange[1] = 10.0;
  main_default->joint->damping[0] = 2.5;
  main_default->joint->frictionloss = 0.7;

  mjsBody* child = AddDynamicBody(spec.get());
  KinematicsComponent kin;
  kin.set_motion_type(test_case.motion_type);

  ASSERT_OK_AND_ASSIGN(mjsJoint * joint,
                       AddJointToBody(spec.get(), child, kin,
                                      {.joint_name = "j_override_defaults",
                                       .child_t_joint = Pose3d::Identity()}));
  EXPECT_THAT(joint, AllOf(Field(&mjsJoint::ref, DoubleNear(0.0, 1e-9)),
                           IsUnlimitedJoint(), IsActuatorForceUnlimited(),
                           HasJointDamping(DoubleNear(0.0, 1e-9)),
                           HasJointFrictionLoss(DoubleNear(0.0, 1e-9))));
  EXPECT_THAT(spec.get(), CompilesCleanly());
}

TEST_P(MovableJointTypeTest,
       DuplicateNameReturnsInvalidArgumentAndCleansUpSpec) {
  const MovableJointCase& test_case = GetParam();
  UniqueSpec spec = MakeSpec();
  mjsBody* child1 = AddDynamicBody(spec.get());
  mjsBody* child2 = AddDynamicBody(spec.get());

  KinematicsComponent kin;
  kin.set_motion_type(test_case.motion_type);
  ASSERT_THAT(
      AddJointToBody(spec.get(), child1, kin,
                     {.joint_name = "j1", .child_t_joint = Pose3d::Identity()}),
      IsOk());
  EXPECT_THAT(
      AddJointToBody(spec.get(), child2, kin,
                     {.joint_name = "j1", .child_t_joint = Pose3d::Identity()}),
      StatusIs(absl::StatusCode::kInvalidArgument));

  UniqueModel model(mj_compile(spec.get(), nullptr));
  ASSERT_THAT(model, NotNull()) << mjs_getError(spec.get());
  EXPECT_THAT(model->njnt, Eq(1));
}

INSTANTIATE_TEST_SUITE_P(
    MovableJointTypes, MovableJointTypeTest,
    ::testing::Values(
        MovableJointCase{
            .name = "Revolute",
            .motion_type = KinematicsComponent::MOTION_TYPE_REVOLUTE,
            .expected_mj_type = mjJNT_HINGE},
        MovableJointCase{
            .name = "Prismatic",
            .motion_type = KinematicsComponent::MOTION_TYPE_PRISMATIC,
            .expected_mj_type = mjJNT_SLIDE}),
    [](const ::testing::TestParamInfo<MovableJointCase>& info) {
      return info.param.name;
    });

struct AxisNormalizationCase {
  std::string name;
  MotionType motion_type;
  mjtJoint expected_mj_type;
  eigenmath::Vector3d input_axis;
  Pose3d child_t_joint;
  eigenmath::Vector3d expected_axis;
};

class JointAxisNormalizationTest
    : public ::testing::TestWithParam<AxisNormalizationCase> {};

TEST_P(JointAxisNormalizationTest, NormalizesAndRotatesAxis) {
  const AxisNormalizationCase& test_case = GetParam();
  UniqueSpec spec = MakeSpec();
  mjsBody* child = AddDynamicBody(spec.get());

  KinematicsComponent kin;
  kin.set_motion_type(test_case.motion_type);
  kin.mutable_axis()->set_x(test_case.input_axis.x());
  kin.mutable_axis()->set_y(test_case.input_axis.y());
  kin.mutable_axis()->set_z(test_case.input_axis.z());

  ASSERT_OK_AND_ASSIGN(
      mjsJoint * joint,
      AddJointToBody(
          spec.get(), child, kin,
          {.joint_name = "j_axis", .child_t_joint = test_case.child_t_joint}));
  EXPECT_THAT(joint,
              AllOf(HasJointType(Eq(test_case.expected_mj_type)),
                    HasJointAxis(Vec3Near(test_case.expected_axis.x(),
                                          test_case.expected_axis.y(),
                                          test_case.expected_axis.z()))));
  EXPECT_THAT(spec.get(), CompilesCleanly());
}

INSTANTIATE_TEST_SUITE_P(
    AxisNormalization, JointAxisNormalizationTest,
    ::testing::Values(
        AxisNormalizationCase{
            .name = "RevoluteNonUnitAxis",
            .motion_type = KinematicsComponent::MOTION_TYPE_REVOLUTE,
            .expected_mj_type = mjJNT_HINGE,
            .input_axis = eigenmath::Vector3d(0.0, 3.0, 4.0),
            .child_t_joint = Pose3d::Identity(),
            .expected_axis = eigenmath::Vector3d(0.0, 0.6, 0.8)},
        AxisNormalizationCase{
            .name = "PrismaticSmallAxis",
            .motion_type = KinematicsComponent::MOTION_TYPE_PRISMATIC,
            .expected_mj_type = mjJNT_SLIDE,
            .input_axis = eigenmath::Vector3d(1e-7, 0.0, 0.0),
            .child_t_joint = Pose3d::Identity(),
            .expected_axis = eigenmath::Vector3d(1.0, 0.0, 0.0)},
        AxisNormalizationCase{
            .name = "RevoluteSmallAxis",
            .motion_type = KinematicsComponent::MOTION_TYPE_REVOLUTE,
            .expected_mj_type = mjJNT_HINGE,
            .input_axis = eigenmath::Vector3d(0.0, -1e-7, 0.0),
            .child_t_joint = Pose3d::Identity(),
            .expected_axis = eigenmath::Vector3d(0.0, -1.0, 0.0)},
        AxisNormalizationCase{
            .name = "RevoluteHugeFiniteAxis",
            .motion_type = KinematicsComponent::MOTION_TYPE_REVOLUTE,
            .expected_mj_type = mjJNT_HINGE,
            .input_axis =
                eigenmath::Vector3d(std::numeric_limits<double>::max(),
                                    std::numeric_limits<double>::max(), 0.0),
            .child_t_joint = Pose3d::Identity(),
            .expected_axis = eigenmath::Vector3d(
                std::numbers::sqrt2 / 2.0, std::numbers::sqrt2 / 2.0, 0.0)},
        AxisNormalizationCase{
            .name = "PrismaticRotatedNonUnitAxis",
            .motion_type = KinematicsComponent::MOTION_TYPE_PRISMATIC,
            .expected_mj_type = mjJNT_SLIDE,
            .input_axis = eigenmath::Vector3d(0.0, 0.0, 5.0),
            .child_t_joint = Pose3d(
                eigenmath::Quaterniond(eigenmath::AngleAxisd(
                    std::numbers::pi / 2.0, eigenmath::Vector3d::UnitY())),
                eigenmath::Vector3d::Zero()),
            .expected_axis = eigenmath::Vector3d(1.0, 0.0, 0.0)}),
    [](const ::testing::TestParamInfo<AxisNormalizationCase>& info) {
      return info.param.name;
    });

struct LimitAngleUnitCase {
  std::string name;
  MotionType motion_type;
  bool use_degrees;
  double lower;
  double upper;
  double expected_spec_lower;
  double expected_spec_upper;
};

class JointLimitAngleUnitTest
    : public ::testing::TestWithParam<LimitAngleUnitCase> {};

TEST_P(JointLimitAngleUnitTest, ScalesHingeLimitsOnlyWhenSpecUsesDegrees) {
  const LimitAngleUnitCase& test_case = GetParam();
  UniqueSpec spec = MakeSpec(test_case.use_degrees ? 1 : 0);
  mjsBody* child = AddDynamicBody(spec.get());

  KinematicsComponent kin;
  kin.set_motion_type(test_case.motion_type);
  kin.mutable_system_limits()->mutable_fixed_limits()->set_lower(
      test_case.lower);
  kin.mutable_system_limits()->mutable_fixed_limits()->set_upper(
      test_case.upper);

  ASSERT_OK_AND_ASSIGN(mjsJoint * joint,
                       AddJointToBody(spec.get(), child, kin,
                                      {.joint_name = "j_unit",
                                       .child_t_joint = Pose3d::Identity()}));
  EXPECT_THAT(joint, HasJointRange(test_case.expected_spec_lower,
                                   test_case.expected_spec_upper));

  UniqueModel model(mj_compile(spec.get(), nullptr));
  ASSERT_THAT(model, NotNull()) << mjs_getError(spec.get());
  ASSERT_THAT(model->njnt, Eq(1));
  EXPECT_THAT(absl::MakeConstSpan(&model->jnt_range[0], 2),
              ElementsAre(DoubleNear(test_case.lower, 1e-9),
                          DoubleNear(test_case.upper, 1e-9)));
}

INSTANTIATE_TEST_SUITE_P(
    LimitAngleUnits, JointLimitAngleUnitTest,
    ::testing::Values(
        LimitAngleUnitCase{
            .name = "RevoluteRadians",
            .motion_type = KinematicsComponent::MOTION_TYPE_REVOLUTE,
            .use_degrees = false,
            .lower = -1.5,
            .upper = 2.0,
            .expected_spec_lower = -1.5,
            .expected_spec_upper = 2.0},
        LimitAngleUnitCase{
            .name = "RevoluteDegrees",
            .motion_type = KinematicsComponent::MOTION_TYPE_REVOLUTE,
            .use_degrees = true,
            .lower = -1.5,
            .upper = 2.0,
            .expected_spec_lower = -1.5 * 180.0 / std::numbers::pi,
            .expected_spec_upper = 2.0 * 180.0 / std::numbers::pi},
        LimitAngleUnitCase{
            .name = "PrismaticRadians",
            .motion_type = KinematicsComponent::MOTION_TYPE_PRISMATIC,
            .use_degrees = false,
            .lower = -0.5,
            .upper = 1.25,
            .expected_spec_lower = -0.5,
            .expected_spec_upper = 1.25},
        LimitAngleUnitCase{
            .name = "PrismaticDegreesUnscaled",
            .motion_type = KinematicsComponent::MOTION_TYPE_PRISMATIC,
            .use_degrees = true,
            .lower = -0.5,
            .upper = 1.25,
            .expected_spec_lower = -0.5,
            .expected_spec_upper = 1.25}),
    [](const ::testing::TestParamInfo<LimitAngleUnitCase>& info) {
      return info.param.name;
    });

struct InvalidJointCase {
  std::string name;
  bool use_degrees = false;
  KinematicsComponent kinematics;
  Pose3d child_t_joint = Pose3d::Identity();
  std::string expected_error_substring;
};

std::vector<InvalidJointCase> MakeInvalidJointCases() {
  constexpr double kNaN = std::numeric_limits<double>::quiet_NaN();
  constexpr double kInf = std::numeric_limits<double>::infinity();
  std::vector<InvalidJointCase> cases;

  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_UNDEFINED);
    cases.push_back({.name = "UndefinedMotionType",
                     .kinematics = kin,
                     .expected_error_substring = "Unsupported joint motion"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(static_cast<MotionType>(99));
    cases.push_back({.name = "UnknownMotionType",
                     .kinematics = kin,
                     .expected_error_substring = "Unsupported joint motion"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_REVOLUTE);
    kin.mutable_axis()->set_x(kNaN);
    cases.push_back({.name = "RevoluteNanAxis",
                     .kinematics = kin,
                     .expected_error_substring = "non-finite axis"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_PRISMATIC);
    kin.mutable_axis()->set_y(kInf);
    cases.push_back({.name = "PrismaticInfAxis",
                     .kinematics = kin,
                     .expected_error_substring = "non-finite axis"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_REVOLUTE);
    kin.mutable_axis()->set_x(0.0);
    kin.mutable_axis()->set_y(0.0);
    kin.mutable_axis()->set_z(0.0);
    cases.push_back({.name = "RevoluteZeroAxis",
                     .kinematics = kin,
                     .expected_error_substring = "zero or near-zero axis"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_PRISMATIC);
    kin.mutable_axis()->set_x(1e-13);
    cases.push_back({.name = "PrismaticNearZeroAxis",
                     .kinematics = kin,
                     .expected_error_substring = "zero or near-zero axis"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_REVOLUTE);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_lower(kNaN);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_upper(1.0);
    cases.push_back({.name = "RevoluteNanLowerLimit",
                     .kinematics = kin,
                     .expected_error_substring = "invalid fixed limits"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_PRISMATIC);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_lower(0.0);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_upper(kNaN);
    cases.push_back({.name = "PrismaticNanUpperLimit",
                     .kinematics = kin,
                     .expected_error_substring = "invalid fixed limits"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_REVOLUTE);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_lower(2.0);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_upper(-1.0);
    cases.push_back({.name = "RevoluteInvertedLimits",
                     .kinematics = kin,
                     .expected_error_substring = "invalid fixed limits"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_PRISMATIC);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_lower(1.0);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_upper(-1.0);
    cases.push_back({.name = "PrismaticInvertedLimits",
                     .kinematics = kin,
                     .expected_error_substring = "invalid fixed limits"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_REVOLUTE);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_lower(kInf);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_upper(kInf);
    cases.push_back({.name = "RevolutePositiveInfLimits",
                     .kinematics = kin,
                     .expected_error_substring = "invalid infinite limits"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_PRISMATIC);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_lower(-kInf);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_upper(-kInf);
    cases.push_back({.name = "PrismaticNegativeInfLimits",
                     .kinematics = kin,
                     .expected_error_substring = "invalid infinite limits"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_PRISMATIC);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_lower(0.0);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_upper(kInf);
    cases.push_back({.name = "PrismaticOneSidedUpperInf",
                     .kinematics = kin,
                     .expected_error_substring = "one-sided fixed limits"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_REVOLUTE);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_lower(-kInf);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_upper(0.0);
    cases.push_back({.name = "RevoluteOneSidedLowerInf",
                     .kinematics = kin,
                     .expected_error_substring = "one-sided fixed limits"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_REVOLUTE);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_lower(1.5);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_upper(1.5);
    cases.push_back({.name = "RevoluteEqualLimits",
                     .kinematics = kin,
                     .expected_error_substring = "equal fixed limits"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_PRISMATIC);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_lower(0.0);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_upper(0.0);
    cases.push_back({.name = "PrismaticEqualLimits",
                     .kinematics = kin,
                     .expected_error_substring = "equal fixed limits"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_REVOLUTE);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_lower(-1e308);
    kin.mutable_system_limits()->mutable_fixed_limits()->set_upper(1e308);
    cases.push_back({.name = "RevoluteOverflowingDegreeLimits",
                     .use_degrees = true,
                     .kinematics = kin,
                     .expected_error_substring = "overflowing fixed limits"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_REVOLUTE);
    kin.mutable_system_limits()->set_effort(-1.0);
    cases.push_back({.name = "RevoluteNegativeEffort",
                     .kinematics = kin,
                     .expected_error_substring = "invalid effort limit"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_PRISMATIC);
    kin.mutable_system_limits()->set_effort(-kInf);
    cases.push_back({.name = "PrismaticNegInfEffort",
                     .kinematics = kin,
                     .expected_error_substring = "invalid effort limit"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_REVOLUTE);
    kin.mutable_system_limits()->set_effort(kNaN);
    cases.push_back({.name = "RevoluteNanEffort",
                     .kinematics = kin,
                     .expected_error_substring = "invalid effort limit"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_REVOLUTE);
    cases.push_back(
        {.name = "RevoluteNanChildTJointTranslation",
         .kinematics = kin,
         .child_t_joint = Pose3d(eigenmath::Vector3d(kNaN, 0.0, 0.0)),
         .expected_error_substring = "non-finite child_t_joint translation"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_PRISMATIC);
    cases.push_back(
        {.name = "PrismaticInfChildTJointTranslation",
         .kinematics = kin,
         .child_t_joint = Pose3d(eigenmath::Vector3d(0.0, kInf, 0.0)),
         .expected_error_substring = "non-finite child_t_joint translation"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_REVOLUTE);
    kin.set_damping(-0.5);
    cases.push_back({.name = "RevoluteNegativeDamping",
                     .kinematics = kin,
                     .expected_error_substring = "invalid damping"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_PRISMATIC);
    kin.set_damping(kNaN);
    cases.push_back({.name = "PrismaticNanDamping",
                     .kinematics = kin,
                     .expected_error_substring = "invalid damping"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_REVOLUTE);
    kin.set_friction(-0.1);
    cases.push_back({.name = "RevoluteNegativeFriction",
                     .kinematics = kin,
                     .expected_error_substring = "invalid friction"});
  }
  {
    KinematicsComponent kin;
    kin.set_motion_type(KinematicsComponent::MOTION_TYPE_PRISMATIC);
    kin.set_friction(kInf);
    cases.push_back({.name = "PrismaticInfFriction",
                     .kinematics = kin,
                     .expected_error_substring = "invalid friction"});
  }

  return cases;
}

class InvalidJointInputTest
    : public ::testing::TestWithParam<InvalidJointCase> {};

TEST_P(InvalidJointInputTest, RejectsInvalidInputWithoutMutatingSpec) {
  const InvalidJointCase& test_case = GetParam();
  UniqueSpec spec = MakeSpec(test_case.use_degrees ? 1 : 0);
  mjsBody* child = AddDynamicBody(spec.get());

  EXPECT_THAT(AddJointToBody(spec.get(), child, test_case.kinematics,
                             {.joint_name = "j_" + test_case.name,
                              .child_t_joint = test_case.child_t_joint}),
              StatusIs(absl::StatusCode::kInvalidArgument,
                       HasSubstr(test_case.expected_error_substring)));

  UniqueModel model(mj_compile(spec.get(), nullptr));
  ASSERT_THAT(model, NotNull()) << mjs_getError(spec.get());
  EXPECT_THAT(model->njnt, Eq(0));
}

INSTANTIATE_TEST_SUITE_P(
    InvalidJointInputs, InvalidJointInputTest,
    ::testing::ValuesIn(MakeInvalidJointCases()),
    [](const ::testing::TestParamInfo<InvalidJointCase>& info) {
      return info.param.name;
    });

}  // namespace
}  // namespace intrinsic::mjspec
