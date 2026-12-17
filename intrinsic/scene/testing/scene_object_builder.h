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

#ifndef INTRINSIC_SCENE_TESTING_SCENE_OBJECT_BUILDER_H_
#define INTRINSIC_SCENE_TESTING_SCENE_OBJECT_BUILDER_H_

#include "absl/strings/string_view.h"
#include "intrinsic/eigenmath/types.h"
#include "intrinsic/geometry/api/affine_transform_of_geometry.h"
#include "intrinsic/geometry/proto/v1/transformed_geometry.pb.h"
#include "intrinsic/math/pose3.h"
#include "intrinsic/scene/proto/v1/collision_rules.pb.h"
#include "intrinsic/scene/proto/v1/entity.pb.h"
#include "intrinsic/scene/proto/v1/scene_object.pb.h"

namespace intrinsic::scene_object {

// Builder for intrinsic_proto::scene_object::v1::Link protos in tests.
class LinkBuilder {
 public:
  LinkBuilder& AddCollisionGeometry(
      absl::string_view key,
      const intrinsic_proto::geometry::v1::TransformedGeometry& geometry);

  LinkBuilder& AddCollisionGeometry(
      absl::string_view key,
      const intrinsic::geo::TransformedGeometry& geometry);

  LinkBuilder& AddVisualGeometry(
      absl::string_view key,
      const intrinsic_proto::geometry::v1::TransformedGeometry& geometry);

  LinkBuilder& AddVisualGeometry(
      absl::string_view key,
      const intrinsic::geo::TransformedGeometry& geometry);

  LinkBuilder& AddGeometry(
      absl::string_view kind, absl::string_view key,
      const intrinsic_proto::geometry::v1::TransformedGeometry& geometry);

  LinkBuilder& AddGeometry(absl::string_view kind, absl::string_view key,
                           const intrinsic::geo::TransformedGeometry& geometry);

  LinkBuilder& AddEmptyGeometrySet(absl::string_view kind);

  intrinsic_proto::scene_object::v1::Link Build() const;

  // Convenience factories storing a single collision geometry under key "0".
  static intrinsic_proto::scene_object::v1::Link WithCollision(
      const intrinsic_proto::geometry::v1::TransformedGeometry& geometry);

  static intrinsic_proto::scene_object::v1::Link WithCollision(
      const intrinsic::geo::TransformedGeometry& geometry);

  // Convenience factories storing a single visual geometry under key "0".
  static intrinsic_proto::scene_object::v1::Link WithVisual(
      const intrinsic_proto::geometry::v1::TransformedGeometry& geometry);

  static intrinsic_proto::scene_object::v1::Link WithVisual(
      const intrinsic::geo::TransformedGeometry& geometry);

 private:
  intrinsic_proto::scene_object::v1::Link link_;
};

// Builder for intrinsic_proto::scene_object::v1::Joint protos in tests.
class JointBuilder {
 public:
  static JointBuilder Revolute(const intrinsic::eigenmath::Vector3d& axis =
                                   intrinsic::eigenmath::Vector3d::UnitZ());

  static JointBuilder Prismatic(const intrinsic::eigenmath::Vector3d& axis =
                                    intrinsic::eigenmath::Vector3d::UnitX());

  static JointBuilder Fixed();

  JointBuilder& WithSystemLimits(double lower, double upper);

  JointBuilder& WithParentTInboard(const intrinsic::Pose3d& pose);

  JointBuilder& WithOutboardTChild(const intrinsic::Pose3d& pose);

  intrinsic_proto::scene_object::v1::Joint Build() const;

 private:
  intrinsic_proto::scene_object::v1::Joint joint_;
};

// Flat, explicit-parenting builder for SceneObject protos in tests.
//
// Does not validate the constructed SceneObject; callers may build invalid
// protos (for example, when testing validation failures).
class SceneObjectBuilder {
 public:
  explicit SceneObjectBuilder(absl::string_view name = "");

  SceneObjectBuilder& AddRootLink(
      absl::string_view name,
      const intrinsic_proto::scene_object::v1::Link& link = {});

  SceneObjectBuilder& AddLink(
      absl::string_view name, absl::string_view parent_name,
      const intrinsic_proto::scene_object::v1::Link& link = {},
      const intrinsic::Pose3d& parent_t_this = intrinsic::Pose3d());

  SceneObjectBuilder& AddJoint(
      absl::string_view name, absl::string_view parent_name,
      const intrinsic_proto::scene_object::v1::Joint& joint,
      const intrinsic::Pose3d& parent_t_this = intrinsic::Pose3d());

  SceneObjectBuilder& AddFrame(
      absl::string_view name, absl::string_view parent_name,
      const intrinsic::Pose3d& parent_t_this = intrinsic::Pose3d(),
      bool is_attachment_frame = false);

  SceneObjectBuilder& AddEntity(
      intrinsic_proto::scene_object::v1::Entity entity);

  SceneObjectBuilder& AddCollisionRules(
      const intrinsic_proto::scene_object::v1::CollisionRules& rules);

  SceneObjectBuilder& ExcludeCollision(absl::string_view left_entity,
                                       absl::string_view right_entity,
                                       bool is_excluded = true);

  intrinsic_proto::scene_object::v1::SceneObject Build() const;

 private:
  intrinsic_proto::scene_object::v1::SceneObject scene_object_;
};

}  // namespace intrinsic::scene_object

#endif  // INTRINSIC_SCENE_TESTING_SCENE_OBJECT_BUILDER_H_
