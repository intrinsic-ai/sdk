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

#ifndef INTRINSIC_SCENE_VALIDATE_SCENE_OBJECT_COLLISION_EVALUATOR_H_
#define INTRINSIC_SCENE_VALIDATE_SCENE_OBJECT_COLLISION_EVALUATOR_H_

#include <compare>
#include <memory>
#include <string>
#include <utility>
#include <vector>

#include "absl/base/nullability.h"
#include "absl/container/flat_hash_map.h"
#include "absl/log/absl_check.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_format.h"
#include "absl/strings/string_view.h"
#include "intrinsic/geometry/coal/coal_conversion.h"
#include "intrinsic/geometry/storage/geometry_deserializer.h"
#include "intrinsic/scene/scene_object/scene_object_view.h"

namespace intrinsic::scene_object {

// Pair of links in collision. `link_a` is lexicographically less than
// `link_b`.
struct CollisionPair {
  std::string link_a;
  std::string link_b;

  friend auto operator<=>(const CollisionPair&, const CollisionPair&) = default;

  template <typename Sink>
  friend void AbslStringify(Sink& sink, const CollisionPair& pair) {
    absl::Format(&sink, "CollisionPair{\"%s\", \"%s\"}", pair.link_a,
                 pair.link_b);
  }
};

// Finds the colliding link pairs of a SceneObject for given joint values.
//
// `Create()` builds the link colliders once from a `SceneObjectView`.
// `FindCollisions()` then returns the colliding link pairs for any number of
// joint configurations without rebuilding the colliders.
//
// Example:
//
//   INTR_ASSIGN_OR_RETURN(SceneObjectView view,
//                         SceneObjectView::Create(std::move(scene_object)));
//   INTR_ASSIGN_OR_RETURN(
//       const SceneObjectCollisionEvaluator evaluator,
//       SceneObjectCollisionEvaluator::Create(std::move(view)));
//   INTR_ASSIGN_OR_RETURN(const std::vector<CollisionPair> rest_collisions,
//                         evaluator.FindCollisions());
//   INTR_ASSIGN_OR_RETURN(const std::vector<CollisionPair> moved_collisions,
//                         evaluator.FindCollisions({{"joint_1", 0.5}}));
class SceneObjectCollisionEvaluator {
 public:
  SceneObjectCollisionEvaluator(const SceneObjectCollisionEvaluator&) = delete;
  SceneObjectCollisionEvaluator& operator=(
      const SceneObjectCollisionEvaluator&) = delete;
  SceneObjectCollisionEvaluator(SceneObjectCollisionEvaluator&&) = default;
  SceneObjectCollisionEvaluator& operator=(SceneObjectCollisionEvaluator&&) =
      default;

  // Builds the link colliders in `view` and keeps `view` for
  // `FindCollisions()`. Create a new evaluator after the geometry or the
  // collision rules of the SceneObject change. Links without
  // `"Intrinsic_Collision"` geometry are skipped.
  //
  // Reads only `GeometryComponent.named_geometries` (ignores the deprecated
  // `geometries` field). `geometry_deserializer` is required only if a link
  // geometry uses a `geo_ref`; returns INVALID_ARGUMENT if it is needed but
  // null or a mesh vertex is not finite, UNIMPLEMENTED for point-cloud
  // geometries, INTERNAL if `@coal` fails to build a mesh BVH, or any error
  // returned while loading a geometry.
  static absl::StatusOr<SceneObjectCollisionEvaluator> Create(
      SceneObjectView view,
      const GeometryDeserializer* absl_nullable geometry_deserializer =
          nullptr);

  // Returns the view of the SceneObject that this evaluator checks.
  const SceneObjectView& view() const {
    ABSL_DCHECK(data_ != nullptr);
    return data_->view;
  }

  // Returns the colliding link pairs sorted by (`link_a`, `link_b`), with the
  // joints in `joint_values` (keyed by joint entity name; radians for revolute
  // joints and meters for prismatic joints) at the given positions and all
  // other joints at their rest positions (see
  // `SceneObjectView::GetRootPosesWithJointValues()`). Joint position limits
  // are not enforced.
  //
  // Links without collision geometry are not checked. These link pairs are
  // skipped:
  //   * Links in the same rigid group, which have the same nearest ancestor
  //     revolute or prismatic joint (or none), like in ObjectWorld. Fixed
  //     joints do not separate groups.
  //   * A link and its nearest ancestor link (connected through any joints),
  //     like in ObjectWorld.
  //   * Pairs excluded by `scene_object.collision_rules().exclusion_rules()`,
  //     evaluated with last-rule-wins semantics per `collision_rules.proto`: an
  //     empty entity name matches every link, and a later rule with
  //     `is_excluded: false` cancels an earlier exclusion (including wildcard
  //     rules). Rules cannot cancel the two exclusions above.
  //
  // Returns INVALID_ARGUMENT if a key of `joint_values` is not a revolute or
  // prismatic joint or a value is not finite, or if a computed collider pose or
  // world bounding box is not finite.
  absl::StatusOr<std::vector<CollisionPair>> FindCollisions(
      const absl::flat_hash_map<absl::string_view, double>& joint_values = {})
      const;

 private:
  // Colliders of one link, in the link frame.
  struct LinkColliders {
    std::string name;
    // Non-empty colliders of this link. Links whose geometries all have zero
    // area (for example after a zero scale) are omitted from `links`.
    std::vector<geo::CoalCollider> colliders;
  };

  struct CollisionData {
    SceneObjectView view;
    // Links with non-empty collision geometry in depth-first tree order
    // (parallel to `link_objects` in `FindCollisions()`).
    std::vector<LinkColliders> links;
    // Indices into `links` of the link pairs to check, with first < second.
    std::vector<std::pair<int, int>> candidate_pairs;
  };

  explicit SceneObjectCollisionEvaluator(
      std::unique_ptr<const CollisionData> data)
      : data_(std::move(data)) {}

  // Immutable after `Create()`, keeping `candidate_pairs` indices valid into
  // `links` while allowing `= default` moves.
  std::unique_ptr<const CollisionData> data_;
};

}  // namespace intrinsic::scene_object

#endif  // INTRINSIC_SCENE_VALIDATE_SCENE_OBJECT_COLLISION_EVALUATOR_H_
