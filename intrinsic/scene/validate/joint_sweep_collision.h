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

#ifndef INTRINSIC_SCENE_VALIDATE_JOINT_SWEEP_COLLISION_H_
#define INTRINSIC_SCENE_VALIDATE_JOINT_SWEEP_COLLISION_H_

#include <string>
#include <vector>

#include "absl/base/nullability.h"
#include "absl/status/statusor.h"
#include "intrinsic/geometry/storage/geometry_deserializer.h"
#include "intrinsic/scene/proto/v1/scene_object.pb.h"
#include "intrinsic/scene/scene_object/scene_object_view.h"
#include "intrinsic/scene/validate/scene_object_collision_evaluator.h"

namespace intrinsic::scene_object {

// Result of checking collisions at one joint position sample.
struct JointSweepSample {
  // Joint position of the sample in radians or meters.
  double position = 0.0;
  // Link pairs in collision at this sample, sorted.
  std::vector<CollisionPair> collisions;
};

// Collision sweep result for one revolute or prismatic joint.
struct JointSweepResult {
  std::string joint_name;
  // Samples ordered by non-decreasing `position`, including samples without
  // collisions, so the swept range is
  // [`samples.front().position`, `samples.back().position`]. Empty if the joint
  // is not swept, for example a prismatic joint without finite system limits.
  std::vector<JointSweepSample> samples;
};

// Joint sweep collision report for a SceneObject.
struct JointSweepCollisionReport {
  // Link pairs in collision at the rest pose, sorted.
  std::vector<CollisionPair> rest_collisions;
  // One result per revolute or prismatic joint, in entity tree order.
  std::vector<JointSweepResult> joint_results;
  // Human-readable findings that are not errors, such as joints without a
  // child link or without finite system position limits.
  std::vector<std::string> warnings;
};

// Options for `CheckJointSweepCollisions()`.
struct CheckJointSweepCollisionsOptions {
  // Number of positions to check per joint, in [2, 1000].
  int sweep_samples_per_joint = 5;
};

// Checks the link collisions of the SceneObject in `view` only: with all joints
// at their rest positions, and sweeps each revolute or prismatic joint over
// `options.sweep_samples_per_joint` positions while all other joints stay at
// their rest positions. For each sample, reports all colliding link pairs in
// the SceneObject, including any stationary pairs that already collided at rest
// (see `SceneObjectCollisionEvaluator` for the collision rules). Discrete 1-DOF
// sampling can miss collisions between samples (tunneling) and does not check
// multi-joint combinations.
//
// Each joint is swept over its finite system position limits. Equal finite
// limits (`lower == upper`) produce a single sample at that position. A
// revolute joint without finite system limits is swept over [-pi, pi], and a
// prismatic joint without them is not swept; both cases add a warning to the
// report. When `lower < upper`, 5 samples with a range that strictly contains 0
// (`lower < 0 < upper`) produce {lower, lower / 2, 0, upper / 2, upper};
// otherwise the samples are evenly spaced from lower to upper.
//
// This function does not report structural problems of the SceneObject.
// Callers that also want structural validation run `ValidateSceneObject()`
// separately.
//
// `geometry_deserializer` is required only if a link geometry uses a
// `geo_ref`. Returns INVALID_ARGUMENT if `options.sweep_samples_per_joint` is
// not in [2, 1000], and propagates any error from
// `SceneObjectCollisionEvaluator::Create()` or `FindCollisions()`.
absl::StatusOr<JointSweepCollisionReport> CheckJointSweepCollisions(
    SceneObjectView view,
    const GeometryDeserializer* absl_nullable geometry_deserializer = nullptr,
    const CheckJointSweepCollisionsOptions& options = {});

// Same as above, but first creates a `SceneObjectView` of `scene_object`.
// Returns the INVALID_ARGUMENT error of `SceneObjectView::Create()` if
// `scene_object` is invalid.
absl::StatusOr<JointSweepCollisionReport> CheckJointSweepCollisions(
    const intrinsic_proto::scene_object::v1::SceneObject& scene_object,
    const GeometryDeserializer* absl_nullable geometry_deserializer = nullptr,
    const CheckJointSweepCollisionsOptions& options = {});

}  // namespace intrinsic::scene_object

#endif  // INTRINSIC_SCENE_VALIDATE_JOINT_SWEEP_COLLISION_H_
