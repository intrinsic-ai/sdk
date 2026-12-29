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

#include "intrinsic/scene/validate/joint_sweep_collision.h"

#include <algorithm>
#include <cmath>
#include <numbers>
#include <string>
#include <utility>
#include <vector>

#include "absl/base/nullability.h"
#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_cat.h"
#include "absl/strings/string_view.h"
#include "intrinsic/geometry/storage/geometry_deserializer.h"
#include "intrinsic/scene/proto/v1/entity.pb.h"
#include "intrinsic/scene/proto/v1/scene_object.pb.h"
#include "intrinsic/scene/scene_object/scene_object_view.h"
#include "intrinsic/scene/validate/scene_object_collision_evaluator.h"
#include "intrinsic/util/status/status_macros.h"
#include "intrinsic/world/proto/kinematics_component.pb.h"

namespace intrinsic::scene_object {
namespace {

using ::intrinsic_proto::scene_object::v1::Entity;
using ::intrinsic_proto::scene_object::v1::SceneObject;
using ::intrinsic_proto::world::KinematicsComponent;

// With this many samples and a range that strictly contains 0
// (`lower < 0 < upper`), the samples are
// {lower, lower / 2, 0, upper / 2, upper}.
constexpr int kSymmetricSampleCount = 5;

// Bounds of `sweep_samples_per_joint`.
constexpr int kMinSweepSamplesPerJoint = 2;
constexpr int kMaxSweepSamplesPerJoint = 1000;

// Swept position range of a joint.
struct SweepRange {
  double lower = 0.0;
  double upper = 0.0;
  // False if the joint is not swept.
  bool is_swept = true;
  // Empty unless the joint has no finite system position limits.
  std::string warning;
};

// Returns the system position limits of the revolute or prismatic `joint` if
// both are finite. Otherwise returns [-pi, pi] for a revolute joint and no
// sweep for a prismatic joint, each with a warning.
SweepRange GetSweepRange(const Entity& joint) {
  const KinematicsComponent& kinematics = joint.joint().kinematics_component();
  const KinematicsComponent::Limits& system_limits = kinematics.system_limits();
  const double lower = system_limits.fixed_limits().lower();
  const double upper = system_limits.fixed_limits().upper();
  if (system_limits.has_fixed_limits() && std::isfinite(lower) &&
      std::isfinite(upper)) {
    return {.lower = lower, .upper = upper};
  }
  if (kinematics.motion_type() == KinematicsComponent::MOTION_TYPE_REVOLUTE) {
    return {.lower = -std::numbers::pi,
            .upper = std::numbers::pi,
            .warning = absl::StrCat("Revolute joint '", joint.name(),
                                    "' has no finite system limits; sweeping "
                                    "[-pi, pi]")};
  }
  return {.is_swept = false,
          .warning = absl::StrCat("Prismatic joint '", joint.name(),
                                  "' has no finite system limits; sweep "
                                  "skipped")};
}

// Returns true if the joint `joint_name` has at least one child entity that is
// a link.
bool HasChildLink(const SceneObjectView& view, absl::string_view joint_name) {
  return std::ranges::any_of(
      view.GetChildren(joint_name),
      [](const Entity* child) { return child->has_link(); });
}

// Returns one position if `lower == upper` or `num_samples == 1`,
// `num_samples` joint positions in [lower, upper] when `lower < upper` and
// `num_samples >= 2`, or no positions if `range` is not swept or
// `num_samples <= 0`.
std::vector<double> GetSamplePositions(const SweepRange& range,
                                       int num_samples) {
  if (!range.is_swept || num_samples <= 0) {
    return {};
  }
  if (range.lower == range.upper || num_samples == 1) {
    return {range.lower};
  }
  if (num_samples == kSymmetricSampleCount && range.lower < 0.0 &&
      range.upper > 0.0) {
    return {range.lower, 0.5 * range.lower, 0.0, 0.5 * range.upper,
            range.upper};
  }
  std::vector<double> positions;
  positions.reserve(num_samples);
  for (int i = 0; i < num_samples; ++i) {
    positions.push_back(std::lerp(range.lower, range.upper,
                                  static_cast<double>(i) / (num_samples - 1)));
  }
  return positions;
}

// Sweeps the revolute or prismatic `joint` over `range` while all other joints
// stay at their rest positions, and reports the colliding link pairs of each
// sample. Returns no samples if `range` is not swept.
absl::StatusOr<JointSweepResult> SweepJoint(
    const SceneObjectCollisionEvaluator& evaluator, const Entity& joint,
    const SweepRange& range, int sweep_samples_per_joint) {
  const std::vector<double> positions =
      GetSamplePositions(range, sweep_samples_per_joint);
  std::vector<JointSweepSample> samples;
  samples.reserve(positions.size());
  for (const double position : positions) {
    INTR_ASSIGN_OR_RETURN(std::vector<CollisionPair> collisions,
                          evaluator.FindCollisions({{joint.name(), position}}),
                          _ << "While sweeping joint '" << joint.name()
                            << "' at position " << position);
    samples.push_back(
        {.position = position, .collisions = std::move(collisions)});
  }
  return JointSweepResult{
      .joint_name = joint.name(),
      .samples = std::move(samples),
  };
}

}  // namespace

absl::StatusOr<JointSweepCollisionReport> CheckJointSweepCollisions(
    SceneObjectView view,
    const GeometryDeserializer* absl_nullable geometry_deserializer,
    const CheckJointSweepCollisionsOptions& options) {
  if (options.sweep_samples_per_joint < kMinSweepSamplesPerJoint ||
      options.sweep_samples_per_joint > kMaxSweepSamplesPerJoint) {
    return absl::InvalidArgumentError(absl::StrCat(
        "sweep_samples_per_joint must be in [", kMinSweepSamplesPerJoint, ", ",
        kMaxSweepSamplesPerJoint, "], got ", options.sweep_samples_per_joint));
  }
  INTR_ASSIGN_OR_RETURN(const SceneObjectCollisionEvaluator evaluator,
                        SceneObjectCollisionEvaluator::Create(
                            std::move(view), geometry_deserializer));

  INTR_ASSIGN_OR_RETURN(std::vector<CollisionPair> rest_collisions,
                        evaluator.FindCollisions());
  std::vector<JointSweepResult> joint_results;
  std::vector<std::string> warnings;
  for (const Entity* joint :
       evaluator.view().FilterEntities([](const Entity& entity) {
         return entity.has_joint() &&
                entity.joint().kinematics_component().motion_type() !=
                    KinematicsComponent::MOTION_TYPE_FIXED;
       })) {
    const SweepRange range = GetSweepRange(*joint);
    if (!range.warning.empty()) {
      warnings.push_back(range.warning);
    }
    INTR_ASSIGN_OR_RETURN(
        JointSweepResult joint_result,
        SweepJoint(evaluator, *joint, range, options.sweep_samples_per_joint));
    if (!HasChildLink(evaluator.view(), joint->name())) {
      warnings.push_back(
          absl::StrCat("Joint '", joint->name(), "' has no child link"));
    }
    joint_results.push_back(std::move(joint_result));
  }
  return JointSweepCollisionReport{
      .rest_collisions = std::move(rest_collisions),
      .joint_results = std::move(joint_results),
      .warnings = std::move(warnings),
  };
}

absl::StatusOr<JointSweepCollisionReport> CheckJointSweepCollisions(
    const SceneObject& scene_object,
    const GeometryDeserializer* absl_nullable geometry_deserializer,
    const CheckJointSweepCollisionsOptions& options) {
  INTR_ASSIGN_OR_RETURN(SceneObjectView view,
                        SceneObjectView::Create(scene_object));
  return CheckJointSweepCollisions(std::move(view), geometry_deserializer,
                                   options);
}

}  // namespace intrinsic::scene_object
