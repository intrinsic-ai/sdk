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

#include "intrinsic/scene/testing/scene_object_builder.h"

#include <utility>

#include "absl/strings/string_view.h"
#include "intrinsic/eigenmath/types.h"
#include "intrinsic/geometry/api/affine_transform_of_geometry.h"
#include "intrinsic/geometry/api/io.h"
#include "intrinsic/geometry/proto/v1/transformed_geometry.pb.h"
#include "intrinsic/math/pose3.h"
#include "intrinsic/math/proto_conversion.h"
#include "intrinsic/scene/proto/v1/collision_rules.pb.h"
#include "intrinsic/scene/proto/v1/entity.pb.h"
#include "intrinsic/scene/proto/v1/scene_object.pb.h"
#include "intrinsic/util/macros.h"
#include "intrinsic/world/geometry_types.h"
#include "intrinsic/world/proto/geometry_component.pb.h"
#include "intrinsic/world/proto/kinematics_component.pb.h"

namespace intrinsic::scene_object {
namespace {

using ::intrinsic::kKindCollisionGeometry;
using ::intrinsic::kKindVisualGeometry;
using ::intrinsic::Pose3d;
using ::intrinsic::ToProto;
using ::intrinsic::ToVectorProto;
using ::intrinsic::eigenmath::Vector3d;
using ::intrinsic::geo::TransformedGeometry;
using TransformedGeometryProto =
    ::intrinsic_proto::geometry::v1::TransformedGeometry;
using ::intrinsic_proto::scene_object::v1::CollisionExclusionRule;
using ::intrinsic_proto::scene_object::v1::CollisionRules;
using ::intrinsic_proto::scene_object::v1::Entity;
using ::intrinsic_proto::scene_object::v1::Joint;
using ::intrinsic_proto::scene_object::v1::Link;
using ::intrinsic_proto::scene_object::v1::SceneObject;
using ::intrinsic_proto::world::GeometryComponent;
using ::intrinsic_proto::world::KinematicsComponent;

// Appends a new Entity with name, setting parent_name and parent_t_this only
// for child entities (non-empty parent_name).
Entity* AddEntityWithPose(SceneObject& scene_object, absl::string_view name,
                          absl::string_view parent_name,
                          const Pose3d& parent_t_this) {
  Entity* entity = scene_object.add_entities();
  entity->set_name(name);
  if (!parent_name.empty()) {
    entity->set_parent_name(parent_name);
    *entity->mutable_parent_t_this() = ToProto(parent_t_this);
  }
  return entity;
}

}  // namespace

LinkBuilder& LinkBuilder::AddCollisionGeometry(
    absl::string_view key, const TransformedGeometryProto& geometry) {
  return AddGeometry(kKindCollisionGeometry, key, geometry);
}

LinkBuilder& LinkBuilder::AddCollisionGeometry(
    absl::string_view key, const TransformedGeometry& geometry) {
  return AddGeometry(kKindCollisionGeometry, key, geometry);
}

LinkBuilder& LinkBuilder::AddVisualGeometry(
    absl::string_view key, const TransformedGeometryProto& geometry) {
  return AddGeometry(kKindVisualGeometry, key, geometry);
}

LinkBuilder& LinkBuilder::AddVisualGeometry(
    absl::string_view key, const TransformedGeometry& geometry) {
  return AddGeometry(kKindVisualGeometry, key, geometry);
}

LinkBuilder& LinkBuilder::AddGeometry(
    absl::string_view kind, absl::string_view key,
    const TransformedGeometryProto& geometry) {
  GeometryComponent::GeometrySet& geometry_set =
      (*link_.mutable_geometry_component()->mutable_named_geometries())[kind];
  (*geometry_set.mutable_named_geometries())[key] = geometry;
  return *this;
}

LinkBuilder& LinkBuilder::AddGeometry(absl::string_view kind,
                                      absl::string_view key,
                                      const TransformedGeometry& geometry) {
  ASSIGN_OR_DIE(const TransformedGeometryProto geometry_proto,
                ToProto(geometry));
  return AddGeometry(kind, key, geometry_proto);
}

LinkBuilder& LinkBuilder::AddEmptyGeometrySet(absl::string_view kind) {
  (*link_.mutable_geometry_component()->mutable_named_geometries())[kind];
  return *this;
}

Link LinkBuilder::Build() const { return link_; }

Link LinkBuilder::WithCollision(const TransformedGeometryProto& geometry) {
  return LinkBuilder().AddCollisionGeometry("0", geometry).Build();
}

Link LinkBuilder::WithCollision(const TransformedGeometry& geometry) {
  return LinkBuilder().AddCollisionGeometry("0", geometry).Build();
}

Link LinkBuilder::WithVisual(const TransformedGeometryProto& geometry) {
  return LinkBuilder().AddVisualGeometry("0", geometry).Build();
}

Link LinkBuilder::WithVisual(const TransformedGeometry& geometry) {
  return LinkBuilder().AddVisualGeometry("0", geometry).Build();
}

JointBuilder JointBuilder::Revolute(const Vector3d& axis) {
  JointBuilder builder;
  KinematicsComponent* kinematics =
      builder.joint_.mutable_kinematics_component();
  kinematics->set_motion_type(KinematicsComponent::MOTION_TYPE_REVOLUTE);
  *kinematics->mutable_axis() = ToVectorProto(axis);
  return builder;
}

JointBuilder JointBuilder::Prismatic(const Vector3d& axis) {
  JointBuilder builder;
  KinematicsComponent* kinematics =
      builder.joint_.mutable_kinematics_component();
  kinematics->set_motion_type(KinematicsComponent::MOTION_TYPE_PRISMATIC);
  *kinematics->mutable_axis() = ToVectorProto(axis);
  return builder;
}

JointBuilder JointBuilder::Fixed() {
  JointBuilder builder;
  builder.joint_.mutable_kinematics_component()->set_motion_type(
      KinematicsComponent::MOTION_TYPE_FIXED);
  return builder;
}

JointBuilder& JointBuilder::WithSystemLimits(double lower, double upper) {
  KinematicsComponent::Limits::LimitPair* limits =
      joint_.mutable_kinematics_component()
          ->mutable_system_limits()
          ->mutable_fixed_limits();
  limits->set_lower(lower);
  limits->set_upper(upper);
  return *this;
}

JointBuilder& JointBuilder::WithParentTInboard(const Pose3d& pose) {
  *joint_.mutable_kinematics_component()->mutable_parent_t_inboard() =
      ToProto(pose);
  return *this;
}

JointBuilder& JointBuilder::WithOutboardTChild(const Pose3d& pose) {
  *joint_.mutable_kinematics_component()->mutable_outboard_t_child() =
      ToProto(pose);
  return *this;
}

Joint JointBuilder::Build() const { return joint_; }

SceneObjectBuilder::SceneObjectBuilder(absl::string_view name) {
  scene_object_.set_name(name);
}

SceneObjectBuilder& SceneObjectBuilder::AddRootLink(absl::string_view name,
                                                    const Link& link) {
  *AddEntityWithPose(scene_object_, name, /*parent_name=*/"", Pose3d())
       ->mutable_link() = link;
  return *this;
}

SceneObjectBuilder& SceneObjectBuilder::AddLink(absl::string_view name,
                                                absl::string_view parent_name,
                                                const Link& link,
                                                const Pose3d& parent_t_this) {
  *AddEntityWithPose(scene_object_, name, parent_name, parent_t_this)
       ->mutable_link() = link;
  return *this;
}

SceneObjectBuilder& SceneObjectBuilder::AddJoint(absl::string_view name,
                                                 absl::string_view parent_name,
                                                 const Joint& joint,
                                                 const Pose3d& parent_t_this) {
  *AddEntityWithPose(scene_object_, name, parent_name, parent_t_this)
       ->mutable_joint() = joint;
  return *this;
}

SceneObjectBuilder& SceneObjectBuilder::AddFrame(absl::string_view name,
                                                 absl::string_view parent_name,
                                                 const Pose3d& parent_t_this,
                                                 bool is_attachment_frame) {
  AddEntityWithPose(scene_object_, name, parent_name, parent_t_this)
      ->mutable_frame()
      ->set_is_attachment_frame(is_attachment_frame);
  return *this;
}

SceneObjectBuilder& SceneObjectBuilder::AddEntity(Entity entity) {
  *scene_object_.add_entities() = std::move(entity);
  return *this;
}

SceneObjectBuilder& SceneObjectBuilder::AddCollisionRules(
    const CollisionRules& rules) {
  scene_object_.mutable_collision_rules()->MergeFrom(rules);
  return *this;
}

SceneObjectBuilder& SceneObjectBuilder::ExcludeCollision(
    absl::string_view left_entity, absl::string_view right_entity,
    bool is_excluded) {
  CollisionExclusionRule* rule =
      scene_object_.mutable_collision_rules()->add_exclusion_rules();
  if (!left_entity.empty()) {
    rule->mutable_entity_pair()->mutable_left_entity()->set_entity_name(
        left_entity);
  }
  if (!right_entity.empty()) {
    rule->mutable_entity_pair()->mutable_right_entity()->set_entity_name(
        right_entity);
  }
  rule->set_is_excluded(is_excluded);
  return *this;
}

SceneObject SceneObjectBuilder::Build() const { return scene_object_; }

}  // namespace intrinsic::scene_object
