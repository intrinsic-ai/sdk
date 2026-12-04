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

/**
 * @file BVH (bounding volume hierarchy) acceleration for raycasts.
 *
 * This is our internal integration with the three-mesh-bvh library, which we
 * use for BVH-accelerated raycasts. Meshes and geometries should use the
 * functions here if they wish to use accelerated raycasting. Refer here for
 * the integration guide: https://github.com/gkjohnson/three-mesh-bvh
 *
 * Note: By design, we do not export any three-mesh-bvh types or functions
 * here. This keeps three-mesh-bvh as an internal implementation detail and
 * avoids needing to require it as a peer dependency for third-party users.
 */
import * as three from 'three';
import {MeshBVH, acceleratedRaycast} from 'three-mesh-bvh';

// Raycasts against meshes and points use the BVH of their geometry if it has
// one (see `createBvhTree`). For geometries without one, three-mesh-bvh's
// raycast falls back to three.js's. Setting it on the prototypes (as
// three-mesh-bvh suggests) means that clones of meshes keep it too.
three.Mesh.prototype.raycast = acceleratedRaycast;
three.Points.prototype.raycast = acceleratedRaycast;

/**
 * Builds a BVH (bounding volume hierarchy) of `geometry` for fast raycasts,
 * unless it has one already. Note that while creating the MeshBVH,
 * three-mesh-bvh reorders the original geometry's triangles. This should have
 * no effect on rendering though.
 * @returns The geometry.
 */
export function createBvhTree<T extends three.BufferGeometry>(geometry: T): T {
  geometry.boundsTree ??= new MeshBVH(geometry);
  return geometry;
}
