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

#include "intrinsic/scene/validate/scene_object_collision_evaluator.h"

#include <algorithm>
#include <iterator>
#include <memory>
#include <string>
#include <utility>
#include <vector>

#include "absl/base/nullability.h"
#include "absl/container/flat_hash_map.h"
#include "absl/log/absl_check.h"
#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_cat.h"
#include "absl/strings/string_view.h"
#include "coal/collision.h"
#include "coal/collision_data.h"
#include "coal/collision_object.h"
#include "coal/math/transform.h"
#include "intrinsic/geometry/api/affine_transform_of_geometry.h"
#include "intrinsic/geometry/api/io.h"
#include "intrinsic/geometry/coal/coal_conversion.h"
#include "intrinsic/geometry/storage/geometry_deserializer.h"
#include "intrinsic/math/pose3.h"
#include "intrinsic/scene/proto/v1/collision_rules.pb.h"
#include "intrinsic/scene/proto/v1/entity.pb.h"
#include "intrinsic/scene/proto/v1/scene_object.pb.h"
#include "intrinsic/scene/scene_object/scene_object_view.h"
#include "intrinsic/util/status/status_macros.h"
#include "intrinsic/world/geometry_types.h"
#include "intrinsic/world/proto/geometry_component.pb.h"
#include "intrinsic/world/proto/kinematics_component.pb.h"

namespace intrinsic::scene_object {
namespace {

using ::intrinsic::geo::CoalCollider;
using ::intrinsic::geo::ToCoalColliders;
using ::intrinsic::geo::ToGeometry;
using ::intrinsic::geo::TransformedGeometry;
using ::intrinsic_proto::scene_object::v1::CollisionEntityPair;
using ::intrinsic_proto::scene_object::v1::CollisionExclusionRule;
using ::intrinsic_proto::scene_object::v1::Entity;
using ::intrinsic_proto::world::GeometryComponent;
using ::intrinsic_proto::world::KinematicsComponent;

using LinkCollisionObjects = std::vector<coal::CollisionObject>;

coal::Transform3s ToCoalTransform(const Pose3d& pose) {
  return coal::Transform3s(pose.rotationMatrix(), pose.translation());
}

// Returns the `"Intrinsic_Collision"` geometry set of the link `entity`, or
// `nullptr` if none exists.
const GeometryComponent::GeometrySet* absl_nullable FindCollisionGeometrySet(
    const Entity& entity) {
  const auto& named_geometries =
      entity.link().geometry_component().named_geometries();
  const auto it = named_geometries.find(kKindCollisionGeometry);
  if (it == named_geometries.end()) {
    return nullptr;
  }
  return &it->second;
}

// Returns the colliders of all geometries in `geometry_set` (the geometries of
// one link), in the link frame. Returns an error if a geometry cannot be
// loaded or converted.
absl::StatusOr<std::vector<CoalCollider>> CreateLinkColliders(
    const GeometryComponent::GeometrySet& geometry_set,
    const GeometryDeserializer* absl_nullable geometry_deserializer) {
  std::vector<CoalCollider> colliders;
  for (const auto& [name, geometry_proto] : geometry_set.named_geometries()) {
    INTR_ASSIGN_OR_RETURN(const TransformedGeometry geometry,
                          ToGeometry(geometry_proto, geometry_deserializer),
                          _ << "Cannot load geometry '" << name << "'");
    INTR_ASSIGN_OR_RETURN(std::vector<CoalCollider> geometry_colliders,
                          ToCoalColliders(geometry),
                          _ << "Invalid geometry '" << name << "'");
    colliders.insert(colliders.end(),
                     std::make_move_iterator(geometry_colliders.begin()),
                     std::make_move_iterator(geometry_colliders.end()));
  }
  return colliders;
}

// Returns the nearest ancestor of the entity `name` that is a link, skipping
// joints and frames, or nullptr if there is none.
const Entity* absl_nullable FindParentLink(const SceneObjectView& view,
                                           absl::string_view name) {
  for (const Entity* parent = view.GetParent(name); parent != nullptr;
       parent = view.GetParent(parent->name())) {
    if (parent->has_link()) {
      return parent;
    }
  }
  return nullptr;
}

// Returns the nearest ancestor of the entity `name` that is a movable (not
// fixed) joint, or the root entity if there is none. Links with the same
// result move together for all joint values, like the rigidly attached entity
// groups of ObjectWorld (`GetRigidlyAttachedEntitiesMap()`).
const Entity& FindRigidGroupRoot(const SceneObjectView& view,
                                 absl::string_view name) {
  for (const Entity* parent = view.GetParent(name); parent != nullptr;
       parent = view.GetParent(parent->name())) {
    if (parent->has_joint() &&
        parent->joint().kinematics_component().motion_type() !=
            KinematicsComponent::MOTION_TYPE_FIXED) {
      return *parent;
    }
  }
  return view.GetRootEntity();
}

// Returns true if `pair` names the links `link_a` and `link_b` in either
// order. An empty entity name matches every link.
bool RulePairMatches(const CollisionEntityPair& pair, absl::string_view link_a,
                     absl::string_view link_b) {
  const auto matches = [](absl::string_view rule_name, absl::string_view link) {
    return rule_name.empty() || rule_name == link;
  };
  const std::string& left = pair.left_entity().entity_name();
  const std::string& right = pair.right_entity().entity_name();
  return (matches(left, link_a) && matches(right, link_b)) ||
         (matches(left, link_b) && matches(right, link_a));
}

// Returns true if the last exclusion rule of the SceneObject in `view` that
// matches the links `link_a` and `link_b` has `is_excluded: true`.
bool IsExcludedByRules(const SceneObjectView& view, absl::string_view link_a,
                       absl::string_view link_b) {
  const auto& rules = view.scene_object().collision_rules().exclusion_rules();
  const auto last_match =
      std::find_if(rules.rbegin(), rules.rend(),
                   [link_a, link_b](const CollisionExclusionRule& rule) {
                     return RulePairMatches(rule.entity_pair(), link_a, link_b);
                   });
  return last_match != rules.rend() && last_match->is_excluded();
}

// Transforms `colliders` of link `link_name` from the link frame into the
// SceneObject root frame using `root_t_link`. Returns INVALID_ARGUMENT if
// any transformed pose or world bounding box is not finite.
absl::StatusOr<LinkCollisionObjects> CreateLinkCollisionObjects(
    absl::string_view link_name, const std::vector<CoalCollider>& colliders,
    const Pose3d& root_t_link) {
  LinkCollisionObjects objects;
  objects.reserve(colliders.size());
  for (const CoalCollider& collider : colliders) {
    const coal::Transform3s root_t_collider =
        ToCoalTransform(root_t_link * collider.ref_t_collider);
    if (!root_t_collider.getTranslation().allFinite() ||
        !root_t_collider.getRotation().allFinite()) {
      return absl::InvalidArgumentError(absl::StrCat(
          "Collider pose of link '", link_name, "' is not finite"));
    }
    const coal::CollisionObject& object = objects.emplace_back(
        collider.geometry, root_t_collider, /*compute_local_aabb=*/false);
    if (!object.getAABB().min_.allFinite() ||
        !object.getAABB().max_.allFinite()) {
      return absl::InvalidArgumentError(absl::StrCat(
          "World bounding box of link '", link_name, "' is not finite"));
    }
  }
  return objects;
}

// Returns true if `@coal` reports a contact between `object_a` and `object_b`.
bool ObjectsCollide(const coal::CollisionObject& object_a,
                    const coal::CollisionObject& object_b) {
  coal::CollisionRequest request;
  request.enable_contact = false;
  coal::CollisionResult result;
  return coal::collide(&object_a, &object_b, request, result) > 0;
}

// Returns true if any object of one link collides with any object of the other
// link. Only object pairs whose world boxes overlap are passed to `@coal`.
bool LinksCollide(const LinkCollisionObjects& objects_a,
                  const LinkCollisionObjects& objects_b) {
  for (const coal::CollisionObject& object_a : objects_a) {
    for (const coal::CollisionObject& object_b : objects_b) {
      if (object_a.getAABB().overlap(object_b.getAABB()) &&
          ObjectsCollide(object_a, object_b)) {
        return true;
      }
    }
  }
  return false;
}

}  // namespace

absl::StatusOr<SceneObjectCollisionEvaluator>
SceneObjectCollisionEvaluator::Create(
    SceneObjectView view,
    const GeometryDeserializer* absl_nullable geometry_deserializer) {
  std::vector<LinkColliders> links;
  // Rigid group root and nearest ancestor link of each entry of `links`.
  std::vector<const Entity*> rigid_group_roots;
  std::vector<const Entity*> parent_links;
  for (const Entity* entity : view.GetEntitiesInTreeOrder()) {
    // Entities that are not links have an empty `link()`, so they have no
    // geometry set.
    const GeometryComponent::GeometrySet* geometry_set =
        FindCollisionGeometrySet(*entity);
    if (geometry_set == nullptr) {
      continue;
    }
    INTR_ASSIGN_OR_RETURN(
        std::vector<CoalCollider> colliders,
        CreateLinkColliders(*geometry_set, geometry_deserializer),
        _ << "Invalid '" << kKindCollisionGeometry << "' geometry of link '"
          << entity->name() << "'");
    if (colliders.empty()) {
      continue;
    }
    links.push_back(
        {.name = entity->name(), .colliders = std::move(colliders)});
    rigid_group_roots.push_back(&FindRigidGroupRoot(view, entity->name()));
    parent_links.push_back(FindParentLink(view, entity->name()));
  }

  std::vector<std::pair<int, int>> candidate_pairs;
  const int num_links = links.size();
  for (int i = 0; i < num_links; ++i) {
    for (int j = i + 1; j < num_links; ++j) {
      // Links in the same rigid group and adjacent links are always skipped,
      // so exclusion rules are only checked for the other pairs.
      const bool is_same_rigid_group =
          rigid_group_roots[i] == rigid_group_roots[j];
      // `links` is in depth-first pre-order (`i < j`), so `links[j]` cannot be
      // an ancestor of `links[i]`.
      const bool is_adjacent = parent_links[j] != nullptr &&
                               parent_links[j]->name() == links[i].name;
      if (!is_same_rigid_group && !is_adjacent &&
          !IsExcludedByRules(view, links[i].name, links[j].name)) {
        candidate_pairs.emplace_back(i, j);
      }
    }
  }
  return SceneObjectCollisionEvaluator(std::make_unique<const CollisionData>(
      CollisionData{.view = std::move(view),
                    .links = std::move(links),
                    .candidate_pairs = std::move(candidate_pairs)}));
}

absl::StatusOr<std::vector<CollisionPair>>
SceneObjectCollisionEvaluator::FindCollisions(
    const absl::flat_hash_map<absl::string_view, double>& joint_values) const {
  ABSL_DCHECK(data_ != nullptr);
  INTR_ASSIGN_OR_RETURN(
      (const absl::flat_hash_map<absl::string_view, Pose3d> root_t_entity),
      data_->view.GetRootPosesWithJointValues(joint_values));
  std::vector<LinkCollisionObjects> link_objects;
  link_objects.reserve(data_->links.size());
  for (const LinkColliders& link : data_->links) {
    // `data_->view` contains every link, so `root_t_entity` has its pose.
    INTR_ASSIGN_OR_RETURN(
        LinkCollisionObjects objects,
        CreateLinkCollisionObjects(link.name, link.colliders,
                                   root_t_entity.at(link.name)));
    link_objects.push_back(std::move(objects));
  }

  std::vector<CollisionPair> collisions;
  for (const auto& [index_a, index_b] : data_->candidate_pairs) {
    if (LinksCollide(link_objects[index_a], link_objects[index_b])) {
      const auto [name_a, name_b] =
          std::minmax(data_->links[index_a].name, data_->links[index_b].name);
      collisions.push_back({.link_a = name_a, .link_b = name_b});
    }
  }
  std::sort(collisions.begin(), collisions.end());
  return collisions;
}

}  // namespace intrinsic::scene_object
