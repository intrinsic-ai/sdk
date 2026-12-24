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

#ifndef INTRINSIC_SCENE_MJSPEC_TESTING_MJSPEC_MATCHERS_H_
#define INTRINSIC_SCENE_MJSPEC_TESTING_MJSPEC_MATCHERS_H_

#include <gmock/gmock.h>

#include <array>
#include <memory>
#include <string>

#include "mujoco/mjmodel.h"
#include "mujoco/mjspec.h"
#include "mujoco/mjtype.h"
#include "mujoco/mujoco.h"

namespace intrinsic::mjspec {

// Matches a 3-element double array/container within `tol`.
inline auto Vec3Near(double x, double y, double z, double tol = 1e-9) {
  return ::testing::ElementsAre(::testing::DoubleNear(x, tol),
                                ::testing::DoubleNear(y, tol),
                                ::testing::DoubleNear(z, tol));
}

// Matches any `mjs*` element pointer whose element name matches `name_matcher`.
MATCHER_P(HasName, name_matcher, "") {
  if (arg == nullptr || arg->element == nullptr) {
    *result_listener << "is nullptr";
    return false;
  }
  const mjString* name_str = mjs_getName(arg->element);
  const std::string actual = name_str != nullptr ? mjs_getString(name_str) : "";
  *result_listener << "whose name is " << ::testing::PrintToString(actual);
  return ExplainMatchResult(name_matcher, actual, result_listener);
}

// Matches any `mjs*` pointer (body, geom, joint, site) whose `pos` matches
// `pos_matcher`.
MATCHER_P(HasPos, pos_matcher, "") {
  if (arg == nullptr) {
    *result_listener << "is nullptr";
    return false;
  }
  const std::array<double, 3> actual = {arg->pos[0], arg->pos[1], arg->pos[2]};
  *result_listener << "whose pos is " << ::testing::PrintToString(actual);
  return ExplainMatchResult(pos_matcher, actual, result_listener);
}

// Joint matchers (`mjsJoint*`).

MATCHER_P(HasJointType, type_matcher, "") {
  if (arg == nullptr) {
    *result_listener << "is nullptr";
    return false;
  }
  *result_listener << "whose joint type is " << static_cast<int>(arg->type);
  return ExplainMatchResult(type_matcher, arg->type, result_listener);
}

MATCHER_P(HasJointAxis, axis_matcher, "") {
  if (arg == nullptr) {
    *result_listener << "is nullptr";
    return false;
  }
  const std::array<double, 3> actual = {arg->axis[0], arg->axis[1],
                                        arg->axis[2]};
  *result_listener << "whose axis is " << ::testing::PrintToString(actual);
  return ExplainMatchResult(axis_matcher, actual, result_listener);
}

MATCHER_P3(HasJointRange, lower, upper, tol, "") {
  if (arg == nullptr) {
    *result_listener << "is nullptr";
    return false;
  }
  const bool is_limited = arg->limited == mjLIMITED_TRUE ||
                          (arg->limited == mjLIMITED_AUTO &&
                           !(arg->range[0] == 0.0 && arg->range[1] == 0.0));
  if (!is_limited) {
    *result_listener << "is not limited (limited="
                     << static_cast<int>(arg->limited) << ", range=["
                     << arg->range[0] << ", " << arg->range[1] << "])";
    return false;
  }
  const std::array<double, 2> actual = {arg->range[0], arg->range[1]};
  *result_listener << "whose range is " << ::testing::PrintToString(actual);
  return ExplainMatchResult(
      ::testing::ElementsAre(::testing::DoubleNear(lower, tol),
                             ::testing::DoubleNear(upper, tol)),
      actual, result_listener);
}

inline auto HasJointRange(double lower, double upper) {
  return HasJointRange(lower, upper, 1e-9);
}

MATCHER(IsUnlimitedJoint, "") {
  if (arg == nullptr) {
    *result_listener << "is nullptr";
    return false;
  }
  *result_listener << "whose limited flag is " << static_cast<int>(arg->limited)
                   << " with range [" << arg->range[0] << ", " << arg->range[1]
                   << "]";
  return arg->limited == mjLIMITED_FALSE ||
         (arg->limited == mjLIMITED_AUTO && arg->range[0] == 0.0 &&
          arg->range[1] == 0.0);
}

MATCHER_P3(HasActuatorForceRange, lower, upper, tol, "") {
  if (arg == nullptr) {
    *result_listener << "is nullptr";
    return false;
  }
  const bool is_limited =
      arg->actfrclimited == mjLIMITED_TRUE ||
      (arg->actfrclimited == mjLIMITED_AUTO &&
       !(arg->actfrcrange[0] == 0.0 && arg->actfrcrange[1] == 0.0));
  if (!is_limited) {
    *result_listener << "does not have actuator force limits (actfrclimited="
                     << static_cast<int>(arg->actfrclimited)
                     << ", actfrcrange=[" << arg->actfrcrange[0] << ", "
                     << arg->actfrcrange[1] << "])";
    return false;
  }
  const std::array<double, 2> actual = {arg->actfrcrange[0],
                                        arg->actfrcrange[1]};
  *result_listener << "whose actfrcrange is "
                   << ::testing::PrintToString(actual);
  return ExplainMatchResult(
      ::testing::ElementsAre(::testing::DoubleNear(lower, tol),
                             ::testing::DoubleNear(upper, tol)),
      actual, result_listener);
}

inline auto HasActuatorForceRange(double lower, double upper) {
  return HasActuatorForceRange(lower, upper, 1e-9);
}

MATCHER(IsActuatorForceUnlimited, "") {
  if (arg == nullptr) {
    *result_listener << "is nullptr";
    return false;
  }
  *result_listener << "whose actfrclimited flag is "
                   << static_cast<int>(arg->actfrclimited)
                   << " with actfrcrange [" << arg->actfrcrange[0] << ", "
                   << arg->actfrcrange[1] << "]";
  return arg->actfrclimited == mjLIMITED_FALSE ||
         (arg->actfrclimited == mjLIMITED_AUTO && arg->actfrcrange[0] == 0.0 &&
          arg->actfrcrange[1] == 0.0);
}

MATCHER_P(HasJointDamping, damping_matcher, "") {
  if (arg == nullptr) {
    *result_listener << "is nullptr";
    return false;
  }
  *result_listener << "whose damping[0] is " << arg->damping[0];
  return ExplainMatchResult(damping_matcher, arg->damping[0], result_listener);
}

MATCHER_P(HasJointFrictionLoss, friction_matcher, "") {
  if (arg == nullptr) {
    *result_listener << "is nullptr";
    return false;
  }
  *result_listener << "whose frictionloss is " << arg->frictionloss;
  return ExplainMatchResult(friction_matcher, arg->frictionloss,
                            result_listener);
}

// Spec compilation matcher (`mjSpec*`). Compiles a copy so `arg` is never
// mutated in place.

MATCHER(CompilesCleanly, "") {
  if (arg == nullptr) {
    *result_listener << "is nullptr";
    return false;
  }
  std::unique_ptr<mjSpec, decltype(&mj_deleteSpec)> copy(mj_copySpec(arg),
                                                         &mj_deleteSpec);
  if (copy == nullptr) {
    *result_listener << "failed to copy mjSpec";
    return false;
  }
  mjModel* model = mj_compile(copy.get(), nullptr);
  if (model == nullptr) {
    *result_listener << "failed to compile: " << mjs_getError(copy.get());
    return false;
  }
  mj_deleteModel(model);
  const int num_warnings = mjs_numWarnings(copy.get());
  if (num_warnings > 0) {
    const char* warning = mjs_getWarning(copy.get(), 0);
    *result_listener << "compiled with " << num_warnings
                     << " warning(s): " << (warning != nullptr ? warning : "");
    return false;
  }
  return true;
}

}  // namespace intrinsic::mjspec

#endif  // INTRINSIC_SCENE_MJSPEC_TESTING_MJSPEC_MATCHERS_H_
