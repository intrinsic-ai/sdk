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

#include "intrinsic/geometry/coal/coal_conversion.h"

#include <memory>
#include <optional>
#include <utility>
#include <vector>

#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "coal/BV/OBB.h"
#include "coal/BVH/BVH_internal.h"
#include "coal/BVH/BVH_model.h"
#include "coal/collision_object.h"
#include "coal/shape/geometric_shapes.h"
#include "intrinsic/eigenmath/types.h"
#include "intrinsic/geometry/api/affine_transform_of_geometry.h"
#include "intrinsic/geometry/api/exact_geometry.h"
#include "intrinsic/geometry/api/triangle.h"
#include "intrinsic/geometry/internal/mesh/mesh.h"
#include "intrinsic/geometry/internal/util/scale_shape.h"
#include "intrinsic/geometry/shapes/box.h"
#include "intrinsic/geometry/shapes/capsule.h"
#include "intrinsic/geometry/shapes/cylinder.h"
#include "intrinsic/geometry/shapes/ellipsoid.h"
#include "intrinsic/geometry/shapes/shape_base.h"
#include "intrinsic/geometry/shapes/shape_ptrs.h"
#include "intrinsic/geometry/shapes/sphere.h"
#include "intrinsic/math/pose3.h"
#include "intrinsic/util/eigen.h"
#include "intrinsic/util/object_store/object_ref.h"
#include "intrinsic/util/status/status_macros.h"

namespace intrinsic::geo {
namespace {

using ::intrinsic::matrixToPoseAndScale;
using ::intrinsic::eigenmath::AffineTransform3d;
using ::intrinsic::eigenmath::Vector3d;

// Scale factors at or below this value are treated as zero.
constexpr double kMinScale = 1e-9;

// Relative tolerance below which the three scale factors are treated as equal.
constexpr double kScaleEqualityThreshold = 1e-8;

// Triangles whose squared doubled area in square meters is at most this value
// are dropped because they have no area.
constexpr double kMinSquaredDoubledArea = 1e-30;

// Returns the analytic `@coal` shape equal to `scaled` with its local bounding
// box computed, or nullptr if `scaled` has no analytic `@coal` form (for
// example a frustum).
std::shared_ptr<coal::CollisionGeometry> MakeAnalyticShape(
    const ShapeBase& scaled) {
  std::shared_ptr<coal::CollisionGeometry> shape;
  switch (scaled.getType()) {
    case ShapeType::BOX: {
      const Vector3d& size = scaled.get<Box>().getSize();
      shape = std::make_shared<coal::Box>(size.x(), size.y(), size.z());
      break;
    }
    case ShapeType::ELLIPSOID: {
      const Vector3d& radii = scaled.get<Ellipsoid>().getRadii();
      shape =
          std::make_shared<coal::Ellipsoid>(radii.x(), radii.y(), radii.z());
      break;
    }
    case ShapeType::SPHERE:
      shape = std::make_shared<coal::Sphere>(scaled.get<Sphere>().getRadius());
      break;
    case ShapeType::CYLINDER: {
      const Cylinder& cylinder = scaled.get<Cylinder>();
      shape = std::make_shared<coal::Cylinder>(cylinder.getRadius(),
                                               cylinder.getLength());
      break;
    }
    case ShapeType::CAPSULE: {
      const Capsule& capsule = scaled.get<Capsule>();
      shape = std::make_shared<coal::Capsule>(capsule.getRadius(),
                                              capsule.getLength());
      break;
    }
    default:
      return nullptr;
  }
  shape->computeLocalAABB();
  return shape;
}

// Returns one analytic collider per primitive of `geometry`, in the reference
// frame of `geometry`. Returns std::nullopt, so that the caller uses the mesh
// instead, if `geometry` has no primitives or if a primitive has no analytic
// `@coal` form after scaling (for example a cylinder with non-uniform scale, a
// frustum, or a transform with a zero or negative scale or shear).
std::optional<std::vector<CoalCollider>> TryCreateAnalyticColliders(
    const TransformedGeometry& geometry) {
  const auto& primitives =
      geometry.shape().GetExactGeometry().GetPrimitiveShapes();
  if (primitives.empty()) {
    return std::nullopt;
  }
  std::vector<CoalCollider> colliders;
  for (const TransformedPrimitiveShapePtr& primitive : primitives) {
    const absl::StatusOr<std::pair<Pose3d, Vector3d>> decomposed =
        matrixToPoseAndScale(geometry.ref_t_shape() * primitive.ref_t_shape());
    if (!decomposed.ok() || !(decomposed->second.array() > kMinScale).all()) {
      return std::nullopt;
    }
    const auto& [ref_t_shape, decomposed_scale] = *decomposed;
    // `ScaleShape` needs exactly equal factors for a uniform scale, and the
    // decomposition adds rounding errors.
    const Vector3d scale = decomposed_scale.isApproxToConstant(
                               decomposed_scale.x(), kScaleEqualityThreshold)
                               ? Vector3d::Constant(decomposed_scale.x())
                               : decomposed_scale;
    const absl::StatusOr<std::unique_ptr<ShapeBase>> scaled =
        ScaleShape(*primitive.shape(), scale);
    if (!scaled.ok()) {
      return std::nullopt;
    }
    std::shared_ptr<coal::CollisionGeometry> coal_geometry =
        MakeAnalyticShape(**scaled);
    if (coal_geometry == nullptr) {
      return std::nullopt;
    }
    colliders.push_back(
        {.geometry = std::move(coal_geometry), .ref_t_collider = ref_t_shape});
  }
  return colliders;
}

// Returns a `coal::BVHModel<coal::OBB>` collider over the triangles of the
// mesh of `geometry`, with vertices in the reference frame of `geometry`.
// Drops triangles without area and returns std::nullopt if no triangle is left
// or `geometry` has no mesh. Returns UNIMPLEMENTED if `geometry` is a point
// cloud, INVALID_ARGUMENT if a vertex is not finite, and INTERNAL if `@coal`
// fails to build the BVH.
absl::StatusOr<std::optional<CoalCollider>> MeshColliderFromTransformedGeometry(
    const TransformedGeometry& geometry) {
  const ExactGeometry& exact_geometry = geometry.shape().GetExactGeometry();
  if (exact_geometry.HasPointCloud()) {
    return absl::UnimplementedError(
        "Point cloud to @coal collider conversion is not implemented");
  }
  if (!exact_geometry.HasMesh()) {
    return std::nullopt;
  }
  INTR_ASSIGN_OR_RETURN(const ObjectRef<Mesh> mesh_ref,
                        exact_geometry.GetMesh());
  const AffineTransform3d ref_t_shape(geometry.ref_t_shape());
  std::vector<Triangle> triangles;
  for (const Triangle& shape_triangle : mesh_ref.Value().ExtractTriangles()) {
    const Triangle triangle{ref_t_shape * shape_triangle.v0,
                            ref_t_shape * shape_triangle.v1,
                            ref_t_shape * shape_triangle.v2};
    if (!triangle.v0.allFinite() || !triangle.v1.allFinite() ||
        !triangle.v2.allFinite()) {
      return absl::InvalidArgumentError("Geometry has non-finite vertices");
    }
    if ((triangle.v1 - triangle.v0)
            .cross(triangle.v2 - triangle.v0)
            .squaredNorm() > kMinSquaredDoubledArea) {
      triangles.push_back(triangle);
    }
  }
  if (triangles.empty()) {
    return std::nullopt;
  }
  auto bvh = std::make_shared<coal::BVHModel<coal::OBB>>();
  if (bvh->beginModel() != coal::BVH_OK) {
    return absl::InternalError("@coal cannot start the mesh BVH");
  }
  for (const Triangle& triangle : triangles) {
    if (bvh->addTriangle(triangle.v0, triangle.v1, triangle.v2) !=
        coal::BVH_OK) {
      return absl::InternalError("@coal cannot add a triangle to the mesh BVH");
    }
  }
  if (bvh->endModel() != coal::BVH_OK) {
    return absl::InternalError("@coal cannot build the mesh BVH");
  }
  bvh->computeLocalAABB();
  return CoalCollider{.geometry = std::move(bvh),
                      .ref_t_collider = Pose3d::Identity()};
}

}  // namespace

absl::StatusOr<std::vector<CoalCollider>> ToCoalColliders(
    const TransformedGeometry& geometry) {
  if (std::optional<std::vector<CoalCollider>> analytic =
          TryCreateAnalyticColliders(geometry);
      analytic.has_value()) {
    return std::move(*analytic);
  }
  INTR_ASSIGN_OR_RETURN(std::optional<CoalCollider> mesh_collider,
                        MeshColliderFromTransformedGeometry(geometry));
  if (!mesh_collider.has_value()) {
    return std::vector<CoalCollider>();
  }
  return std::vector<CoalCollider>{*std::move(mesh_collider)};
}

}  // namespace intrinsic::geo
