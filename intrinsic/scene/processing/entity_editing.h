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

#ifndef INTRINSIC_SCENE_PROCESSING_ENTITY_EDITING_H_
#define INTRINSIC_SCENE_PROCESSING_ENTITY_EDITING_H_

#include <optional>
#include <string>
#include <variant>

#include "absl/container/flat_hash_map.h"
#include "absl/status/statusor.h"
#include "absl/strings/string_view.h"
#include "intrinsic/math/pose3.h"
#include "intrinsic/scene/proto/v1/scene_object.pb.h"
#include "intrinsic/scene/proto/v1/scene_object_updates.pb.h"

namespace intrinsic::scene_object {

// Reference frame tag indicating a pose is expressed in the target entity's
// parent frame.
struct ParentFrame {};

// Reference frame tag indicating a pose is expressed in the SceneObject's
// root entity frame.
struct RootFrame {};

// A pose paired with the reference frame it is expressed in:
// - `ParentFrame`: the target entity's parent (default)
// - `RootFrame`: the SceneObject's root entity
// - `std::string`: another named entity in the SceneObject
struct RelativePose {
  using ReferenceFrame = std::variant<ParentFrame, RootFrame, std::string>;

  Pose3d pose = Pose3d::Identity();
  ReferenceFrame relative_to = ParentFrame{};
};

// Parameters for creating a new reference frame entity in a SceneObject.
// `parent_name` names the parent link or frame entity. `pose` specifies the
// new frame's pose and reference frame (`ParentFrame` by default, `RootFrame`,
// or another named entity) and is converted into `parent_name`'s local frame.
struct AddFrameParams {
  std::string frame_name;
  std::string parent_name;
  RelativePose pose;
  bool is_attachment_frame = false;
};

// Creates a new frame entity in `scene_object`.
absl::StatusOr<intrinsic_proto::scene_object::v1::SceneObject> AddFrame(
    const intrinsic_proto::scene_object::v1::SceneObject& scene_object,
    const AddFrameParams& params);

// Parameters for updating an existing reference frame entity named
// `frame_name`. Optional fields left as `std::nullopt` preserve the existing
// frame's property. When `pose` is set, it specifies the frame's pose and
// reference frame (`ParentFrame` by default, `RootFrame`, or another named
// entity) and is converted into the target parent's local frame.
struct UpdateFrameParams {
  std::string frame_name;
  std::optional<std::string> parent_name;
  std::optional<RelativePose> pose;
  std::optional<bool> is_attachment_frame;
};

// Updates an existing frame entity's parent, pose, and attachment-frame flag.
// When `params.parent_name` is set and `params.pose` is unset, reparenting
// preserves the frame's root pose unless the new parent is an attachment frame,
// in which case `parent_t_this` is set to identity. When `params.pose` uses a
// named `relative_to` entity, it is resolved against the input `scene_object`'s
// poses. If `params.pose` is unset and `params.parent_name` and
// `params.is_attachment_frame` are unset or match the existing frame, returns
// `scene_object` after validation.
absl::StatusOr<intrinsic_proto::scene_object::v1::SceneObject> UpdateFrame(
    const intrinsic_proto::scene_object::v1::SceneObject& scene_object,
    const UpdateFrameParams& params);

// Parameters for deleting an existing reference frame entity named
// `frame_name`. `child_policy` controls how child entities of the frame are
// handled and defaults to `CHILD_POLICY_REPARENT_CHILDREN` (reparenting
// children to the frame's parent while preserving their poses). Use
// `CHILD_POLICY_DELETE_RECURSIVELY` to delete child entities recursively, or
// `CHILD_POLICY_FAIL_IF_PRESENT` to reject deletion when children exist.
struct DeleteFrameParams {
  std::string frame_name;
  intrinsic_proto::scene_object::v1::DeleteEntityUpdate::ChildPolicy
      child_policy = intrinsic_proto::scene_object::v1::DeleteEntityUpdate::
          CHILD_POLICY_REPARENT_CHILDREN;
};

// Deletes the frame entity named `params.frame_name` using
// `params.child_policy`.
absl::StatusOr<intrinsic_proto::scene_object::v1::SceneObject> DeleteFrame(
    const intrinsic_proto::scene_object::v1::SceneObject& scene_object,
    const DeleteFrameParams& params);

// Excludes collisions between link entities `entity_a` and `entity_b` in
// `scene_object`, removing any prior exact rules for the pair in either order
// and appending the new rule last so it takes precedence over earlier wildcard
// rules.
absl::StatusOr<intrinsic_proto::scene_object::v1::SceneObject>
AddCollisionExclusion(
    const intrinsic_proto::scene_object::v1::SceneObject& scene_object,
    absl::string_view entity_a, absl::string_view entity_b);

// Sets or overwrites a named configuration with finite positions for every
// movable joint (radians for revolute joints, meters for prismatic joints) in
// `scene_object`, preserving other existing named configurations and kinematics
// properties. `config_name`, `joint_positions`, and every joint name in
// `joint_positions` must be non-empty (so `scene_object` must have at least one
// movable joint). Returns `INVALID_ARGUMENT` if `scene_object` is invalid, any
// precondition fails, or `joint_positions.size()` does not match the number of
// movable joints; returns `NOT_FOUND` if a named joint does not exist as a
// movable joint.
absl::StatusOr<intrinsic_proto::scene_object::v1::SceneObject>
SetNamedConfiguration(
    const intrinsic_proto::scene_object::v1::SceneObject& scene_object,
    absl::string_view config_name,
    const absl::flat_hash_map<std::string, double>& joint_positions);

// Sets the mass (in kilograms) of link `link_name` in `scene_object` without
// modifying other physics properties (including `inertia`). `mass_kg` must be
// positive and finite. Returns `INVALID_ARGUMENT` if `scene_object` is invalid,
// `link_name` is empty or not a link, or `mass_kg` is not positive and finite;
// returns `NOT_FOUND` if `link_name` does not exist.
absl::StatusOr<intrinsic_proto::scene_object::v1::SceneObject> SetLinkMass(
    const intrinsic_proto::scene_object::v1::SceneObject& scene_object,
    absl::string_view link_name, double mass_kg);

}  // namespace intrinsic::scene_object

#endif  // INTRINSIC_SCENE_PROCESSING_ENTITY_EDITING_H_
