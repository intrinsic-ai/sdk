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

#ifndef INTRINSIC_GEOMETRY_COAL_COAL_CONVERSION_H_
#define INTRINSIC_GEOMETRY_COAL_COAL_CONVERSION_H_

#include <memory>
#include <vector>

#include "absl/status/statusor.h"
#include "coal/collision_object.h"
#include "intrinsic/geometry/api/affine_transform_of_geometry.h"
#include "intrinsic/math/pose3.h"

namespace intrinsic::geo {

// One `@coal` collision geometry and its pose in the reference frame of the
// `TransformedGeometry` it was created from.
struct CoalCollider {
  std::shared_ptr<coal::CollisionGeometry> geometry;
  Pose3d ref_t_collider;
};

// Converts `geometry` into `@coal` colliders in the reference frame of
// `geometry`.
//
// If every primitive of `geometry` has an analytic `@coal` form after scaling,
// returns one `coal::Box`, `coal::Sphere`, `coal::Ellipsoid`, `coal::Cylinder`,
// or `coal::Capsule` per primitive. Otherwise returns one
// `coal::BVHModel<coal::OBB>` over the triangle mesh of `geometry`, for example
// for a mesh, a frustum, a cylinder with non-uniform scale, or a primitive
// whose transform has a zero or negative scale or shear. Triangles without
// area are dropped. Returns an empty vector if `geometry` has no mesh or no
// triangle with area.
//
// Returns UNIMPLEMENTED if `geometry` is a point cloud, INVALID_ARGUMENT if a
// mesh vertex is not finite, and INTERNAL if `@coal` fails to build the mesh
// BVH.
absl::StatusOr<std::vector<CoalCollider>> ToCoalColliders(
    const TransformedGeometry& geometry);

}  // namespace intrinsic::geo

#endif  // INTRINSIC_GEOMETRY_COAL_COAL_CONVERSION_H_
