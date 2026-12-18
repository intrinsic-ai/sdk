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

#include "intrinsic/scene/processing/entity_editing.h"

#include <cmath>
#include <optional>
#include <string>
#include <type_traits>
#include <utility>
#include <variant>

#include "absl/container/flat_hash_map.h"
#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_cat.h"
#include "absl/strings/string_view.h"
#include "intrinsic/math/pose3.h"
#include "intrinsic/math/proto_conversion.h"
#include "intrinsic/scene/proto/v1/collision_rules.pb.h"
#include "intrinsic/scene/proto/v1/entity.pb.h"
#include "intrinsic/scene/proto/v1/object_properties.pb.h"
#include "intrinsic/scene/proto/v1/scene_object.pb.h"
#include "intrinsic/scene/proto/v1/scene_object_updates.pb.h"
#include "intrinsic/scene/scene_object/scene_object_view.h"
#include "intrinsic/scene/util/scene_object_updates.h"
#include "intrinsic/scene/validate/scene_object_validation.h"
#include "intrinsic/util/status/status_macros.h"

namespace intrinsic::scene_object {
namespace {

using ::intrinsic::Pose3d;
using ::intrinsic::ToProto;
using ::intrinsic_proto::scene_object::v1::CollisionEntityPair;
using ::intrinsic_proto::scene_object::v1::CollisionExclusionRule;
using ::intrinsic_proto::scene_object::v1::CreateFrameUpdate;
using ::intrinsic_proto::scene_object::v1::DeleteEntityUpdate;
using ::intrinsic_proto::scene_object::v1::Entity;
using ::intrinsic_proto::scene_object::v1::EntityPoseUpdate;
using ::intrinsic_proto::scene_object::v1::NamedConfiguration;
using ::intrinsic_proto::scene_object::v1::ReparentEntityUpdate;
using ::intrinsic_proto::scene_object::v1::SceneObject;
using ::intrinsic_proto::scene_object::v1::SceneObjectUpdates;
using ::intrinsic_proto::scene_object::v1::UpdateCollisionRules;
using ::intrinsic_proto::scene_object::v1::UpdateFrameProperties;
using ::intrinsic_proto::scene_object::v1::UpdatePhysicsProperties;

// Applies `updates` to an already-validated `scene_object`, verifies post-edit
// SceneObject invariants, and returns the updated SceneObject.
absl::StatusOr<SceneObject> ApplyUpdates(const SceneObject& scene_object,
                                         const SceneObjectUpdates& updates) {
  INTR_ASSIGN_OR_RETURN(
      SceneObjectUpdateResult update_result,
      ProcessSceneObjectUpdates(
          scene_object, updates,
          SceneObjectUpdateOptions{.validate_original_scene_object = false}));
  INTR_RETURN_IF_ERROR(ValidateSceneObject(update_result.result));
  return std::move(update_result).result;
}

absl::Status ValidateFinitePose(absl::string_view frame_name,
                                const Pose3d& pose, absl::string_view label) {
  if (!pose.translation().allFinite() ||
      !pose.quaternion().coeffs().allFinite()) {
    return absl::InvalidArgumentError(
        absl::StrCat("Frame '", frame_name, "' ", label, " must be finite"));
  }
  return absl::OkStatus();
}

// Returns INVALID_ARGUMENT if `relative_pose.pose` has any non-finite
// translation or quaternion component, or if `relative_pose.relative_to` is an
// empty entity name.
absl::Status ValidateRelativePose(absl::string_view frame_name,
                                  const RelativePose& relative_pose) {
  INTR_RETURN_IF_ERROR(
      ValidateFinitePose(frame_name, relative_pose.pose, "pose"));
  if (const auto* const ref_entity =
          std::get_if<std::string>(&relative_pose.relative_to);
      ref_entity != nullptr && ref_entity->empty()) {
    return absl::InvalidArgumentError(absl::StrCat(
        "relative_to must not be empty for frame '", frame_name, "'"));
  }
  return absl::OkStatus();
}

absl::StatusOr<const Entity*> FindFrameEntity(const SceneObjectView& view,
                                              absl::string_view frame_name) {
  const Entity* const entity = view.FindEntity(frame_name);
  if (entity == nullptr) {
    return absl::NotFoundError(
        absl::StrCat("Frame '", frame_name, "' not found"));
  }
  if (!entity->has_frame()) {
    return absl::InvalidArgumentError(
        absl::StrCat("Entity '", frame_name, "' is not a frame"));
  }
  return entity;
}

// Validates that `entity_name` identifies an existing link entity in `view`.
absl::Status ValidateLinkEntity(const SceneObjectView& view,
                                absl::string_view entity_name) {
  const Entity* const entity = view.FindEntity(entity_name);
  if (entity == nullptr) {
    return absl::NotFoundError(
        absl::StrCat("Link '", entity_name, "' not found"));
  }
  if (!entity->has_link()) {
    return absl::InvalidArgumentError(
        absl::StrCat("Entity '", entity_name, "' is not a link"));
  }
  return absl::OkStatus();
}

// Resolves `relative_pose` for `frame_name` into `parent_name`'s local frame
// using `view`, rejecting results that overflow to non-finite values.
// Precondition: `parent_name` exists in `view` and `relative_pose` passed
// `ValidateRelativePose`.
absl::StatusOr<Pose3d> ResolveParentTFrame(const SceneObjectView& view,
                                           absl::string_view frame_name,
                                           absl::string_view parent_name,
                                           const RelativePose& relative_pose) {
  const absl::string_view source_entity = std::visit(
      [&view, parent_name](const auto& ref) -> absl::string_view {
        using RefType = std::decay_t<decltype(ref)>;
        if constexpr (std::is_same_v<RefType, ParentFrame>) {
          return parent_name;
        } else if constexpr (std::is_same_v<RefType, RootFrame>) {
          return view.GetRootEntity().name();
        } else {
          static_assert(std::is_same_v<RefType, std::string>);
          return ref;
        }
      },
      relative_pose.relative_to);
  if (source_entity == parent_name) {
    return relative_pose.pose;
  }
  INTR_ASSIGN_OR_RETURN(const Pose3d parent_t_source,
                        view.GetRelativePose(parent_name, source_entity));
  const Pose3d parent_t_frame = parent_t_source * relative_pose.pose;
  INTR_RETURN_IF_ERROR(
      ValidateFinitePose(frame_name, parent_t_frame, "resolved pose"));
  return parent_t_frame;
}

// Validates UpdateFrameParams fields before inspecting the SceneObject.
absl::Status ValidateUpdateFrameParams(const UpdateFrameParams& params) {
  if (params.frame_name.empty()) {
    return absl::InvalidArgumentError("Missing frame_name");
  }
  if (params.parent_name.has_value() && params.parent_name->empty()) {
    return absl::InvalidArgumentError(absl::StrCat(
        "parent_name must not be empty for frame '", params.frame_name, "'"));
  }
  if (params.pose.has_value()) {
    return ValidateRelativePose(params.frame_name, *params.pose);
  }
  return absl::OkStatus();
}

}  // namespace

absl::StatusOr<SceneObject> AddFrame(const SceneObject& scene_object,
                                     const AddFrameParams& params) {
  if (params.frame_name.empty()) {
    return absl::InvalidArgumentError("Missing frame_name");
  }
  if (params.parent_name.empty()) {
    return absl::InvalidArgumentError(absl::StrCat(
        "Missing parent_name for new frame '", params.frame_name, "'"));
  }
  INTR_RETURN_IF_ERROR(ValidateRelativePose(params.frame_name, params.pose));
  INTR_ASSIGN_OR_RETURN(const SceneObjectView view,
                        SceneObjectView::Create(scene_object));
  if (view.FindEntity(params.frame_name) != nullptr) {
    return absl::AlreadyExistsError(
        absl::StrCat("Entity '", params.frame_name, "' already exists"));
  }
  if (view.FindEntity(params.parent_name) == nullptr) {
    return absl::NotFoundError(
        absl::StrCat("Parent entity '", params.parent_name, "' not found"));
  }
  INTR_ASSIGN_OR_RETURN(const Pose3d parent_t_frame,
                        ResolveParentTFrame(view, params.frame_name,
                                            params.parent_name, params.pose));

  SceneObjectUpdates updates;
  CreateFrameUpdate* const create =
      updates.add_updates()->mutable_create_frame();
  create->set_parent_name(params.parent_name);
  create->set_new_frame_name(params.frame_name);
  *create->mutable_parent_t_new_frame() = ToProto(parent_t_frame);
  create->set_designate_as_attachment_frame(params.is_attachment_frame);
  return ApplyUpdates(scene_object, updates);
}

absl::StatusOr<SceneObject> UpdateFrame(const SceneObject& scene_object,
                                        const UpdateFrameParams& params) {
  INTR_RETURN_IF_ERROR(ValidateUpdateFrameParams(params));
  INTR_ASSIGN_OR_RETURN(const SceneObjectView view,
                        SceneObjectView::Create(scene_object));
  INTR_ASSIGN_OR_RETURN(const Entity* const existing,
                        FindFrameEntity(view, params.frame_name));
  if (params.parent_name.has_value() &&
      view.FindEntity(*params.parent_name) == nullptr) {
    return absl::NotFoundError(
        absl::StrCat("Parent entity '", *params.parent_name, "' not found"));
  }

  SceneObjectUpdates updates;
  if (params.parent_name.has_value() &&
      *params.parent_name != existing->parent_name()) {
    ReparentEntityUpdate* const reparent =
        updates.add_updates()->mutable_reparent_entity();
    reparent->set_entity_name(params.frame_name);
    reparent->set_new_parent_name(*params.parent_name);
  }
  if (params.pose.has_value()) {
    const absl::string_view target_parent =
        params.parent_name.has_value()
            ? absl::string_view(*params.parent_name)
            : absl::string_view(existing->parent_name());
    INTR_ASSIGN_OR_RETURN(const Pose3d parent_t_frame,
                          ResolveParentTFrame(view, params.frame_name,
                                              target_parent, *params.pose));
    EntityPoseUpdate* const pose_update =
        updates.add_updates()->mutable_entity_pose();
    pose_update->set_entity_name(params.frame_name);
    *pose_update->mutable_parent_t_this() = ToProto(parent_t_frame);
  }
  if (params.is_attachment_frame.has_value() &&
      *params.is_attachment_frame != existing->frame().is_attachment_frame()) {
    UpdateFrameProperties* const prop_update =
        updates.add_updates()->mutable_update_frame_properties();
    prop_update->set_frame_name(params.frame_name);
    prop_update->set_is_attachment_frame(*params.is_attachment_frame);
  }
  if (updates.updates().empty()) {
    return scene_object;
  }
  return ApplyUpdates(scene_object, updates);
}

absl::StatusOr<SceneObject> DeleteFrame(const SceneObject& scene_object,
                                        const DeleteFrameParams& params) {
  if (params.frame_name.empty()) {
    return absl::InvalidArgumentError("Missing frame_name");
  }
  if (!DeleteEntityUpdate::ChildPolicy_IsValid(params.child_policy)) {
    return absl::InvalidArgumentError(absl::StrCat(
        "Unsupported child_policy: ", static_cast<int>(params.child_policy)));
  }
  INTR_ASSIGN_OR_RETURN(const SceneObjectView view,
                        SceneObjectView::Create(scene_object));
  INTR_RETURN_IF_ERROR(FindFrameEntity(view, params.frame_name).status());

  SceneObjectUpdates updates;
  DeleteEntityUpdate* const del =
      updates.add_updates()->mutable_delete_entity();
  del->set_entity_name(params.frame_name);
  del->set_child_policy(params.child_policy);
  return ApplyUpdates(scene_object, updates);
}

absl::StatusOr<SceneObject> AddCollisionExclusion(
    const SceneObject& scene_object, absl::string_view entity_a,
    absl::string_view entity_b) {
  if (entity_a.empty() || entity_b.empty() || entity_a == entity_b) {
    return absl::InvalidArgumentError(
        absl::StrCat("entity_a ('", entity_a, "') and entity_b ('", entity_b,
                     "') must be distinct non-empty entity names"));
  }
  INTR_ASSIGN_OR_RETURN(const SceneObjectView view,
                        SceneObjectView::Create(scene_object));
  INTR_RETURN_IF_ERROR(ValidateLinkEntity(view, entity_a));
  INTR_RETURN_IF_ERROR(ValidateLinkEntity(view, entity_b));

  CollisionEntityPair entity_pair;
  entity_pair.mutable_left_entity()->set_entity_name(entity_a);
  entity_pair.mutable_right_entity()->set_entity_name(entity_b);

  SceneObjectUpdates updates;
  UpdateCollisionRules* const remove_update =
      updates.add_updates()->mutable_update_collision_rules();
  remove_update->set_policy(UpdateCollisionRules::POLICY_REMOVE);
  *remove_update->mutable_exclusion_rule()->mutable_entity_pair() = entity_pair;

  UpdateCollisionRules* const append_update =
      updates.add_updates()->mutable_update_collision_rules();
  append_update->set_policy(UpdateCollisionRules::POLICY_APPEND);
  CollisionExclusionRule* const exclusion_rule =
      append_update->mutable_exclusion_rule();
  exclusion_rule->set_is_excluded(true);
  *exclusion_rule->mutable_entity_pair() = std::move(entity_pair);
  return ApplyUpdates(scene_object, updates);
}

absl::StatusOr<SceneObject> SetNamedConfiguration(
    const SceneObject& scene_object, absl::string_view config_name,
    const absl::flat_hash_map<std::string, double>& joint_positions) {
  if (config_name.empty()) {
    return absl::InvalidArgumentError("Named configuration has no name");
  }
  if (joint_positions.empty()) {
    return absl::InvalidArgumentError(
        absl::StrCat("Named configuration '", config_name,
                     "' joint_positions must contain at least one joint"));
  }
  for (const auto& [joint_name, position] : joint_positions) {
    if (joint_name.empty()) {
      return absl::InvalidArgumentError(
          absl::StrCat("Named configuration '", config_name,
                       "' has a joint position with an empty joint name"));
    }
    if (!std::isfinite(position)) {
      return absl::InvalidArgumentError(
          absl::StrCat("Named configuration '", config_name, "' joint '",
                       joint_name, "' position must be finite"));
    }
  }
  INTR_RETURN_IF_ERROR(ValidateSceneObject(scene_object));

  SceneObjectUpdates updates;
  NamedConfiguration* const config = updates.add_updates()
                                         ->mutable_set_named_configurations()
                                         ->add_named_configurations_to_set();
  config->set_name(config_name);
  config->mutable_joint_positions()->insert(joint_positions.begin(),
                                            joint_positions.end());
  return ApplyUpdates(scene_object, updates);
}

absl::StatusOr<SceneObject> SetLinkMass(const SceneObject& scene_object,
                                        absl::string_view link_name,
                                        double mass_kg) {
  if (link_name.empty()) {
    return absl::InvalidArgumentError("Missing link_name");
  }
  if (!std::isfinite(mass_kg) || mass_kg <= 0.0) {
    return absl::InvalidArgumentError(
        absl::StrCat("Link '", link_name,
                     "' mass must be positive and finite, got ", mass_kg));
  }
  INTR_RETURN_IF_ERROR(ValidateSceneObject(scene_object));

  SceneObjectUpdates updates;
  UpdatePhysicsProperties* const physics_update =
      updates.add_updates()->mutable_update_physics_properties();
  physics_update->set_entity_name(link_name);
  physics_update->set_mass_kg(mass_kg);
  return ApplyUpdates(scene_object, updates);
}

}  // namespace intrinsic::scene_object
