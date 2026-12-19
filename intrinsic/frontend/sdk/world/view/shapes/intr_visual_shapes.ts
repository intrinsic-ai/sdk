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
 * @file The meshes and points that display loaded visual geometry.
 */
import * as three from 'three';

import {MaterialProperties} from '../../model/material_properties';
import {isMesh, isPoints} from '../../utils/three_typechecks';
import {hasVisibleMaterials, setMaterialsVisible} from '../materials';
import {createBvhTree} from './bvh';

/**
 * Helper function that will replace all points or meshes with Intrinsic styled,
 * BVH accelerated versions.
 * @param graph The root of the sub tree you wish to modify
 * @returns The new root of the modified tree.
 */
export function createIntrVisuals(graph: three.Object3D): three.Object3D {
  // Create a dummy parent because the root might change
  const root = new three.Object3D();
  root.matrixAutoUpdate = false;
  root.add(graph);

  const renderables: Array<three.Mesh | three.Points> = [];
  graph.traverse((n: three.Object3D) => {
    if (isMesh(n) || isPoints(n)) {
      // Don't mutate the scene graph mid-traversal.
      renderables.push(n);
    }
  });

  // Since meshes is built in depth-first order, we need to start from the
  // bottom.
  for (const renderable of renderables.reverse()) {
    // Make sure renderable has an updated matrix before we copy it.
    renderable.updateMatrix();
    const patched = isMesh(renderable)
      ? new IntrVisualMesh(renderable.geometry, renderable.material)
      : new IntrVisualPoints(renderable.geometry, renderable.material);
    renderable.parent?.add(patched);
    patched.applyMatrix4(renderable.matrix);
    // The new renderable uses the same geometry, so don't dispose it.
    renderable.removeFromParent();
  }
  // Return the root we may have just swapped out.
  return root.children[0];
}

/**
 * Custom Mesh class that encapsulates BVH acceleration and material property
 * overrides while keeping standard three.js materials.
 */
export class IntrVisualMesh extends three.Mesh {
  constructor(
    geometry: three.BufferGeometry,
    material:
      three.Material | three.Material[] = new three.MeshStandardMaterial(),
  ) {
    super(createBvhTree(geometry), material);
    // Compute normals in the shader if none are present.
    if (!this.geometry.hasAttribute('normal')) {
      for (const m of this.materials()) {
        if ('flatShading' in m) {
          m.flatShading = true;
        }
      }
    }
    // We default to a near-infinite attenuation distance on physical materials.
    // We can't directly use "Infinity" as the glTF exporter converts that to
    // zero for some reason.
    for (const m of this.materials()) {
      if (m instanceof three.MeshPhysicalMaterial) {
        m.attenuationDistance = 1e5;
      }
    }
  }

  private materials(): three.Material[] {
    return Array.isArray(this.material) ? this.material : [this.material];
  }

  override clone(): this {
    const mat = Array.isArray(this.material)
      ? this.material.map((m) => m.clone())
      : this.material.clone();
    const cloned = new IntrVisualMesh(this.geometry, mat).copy(this) as this;
    cloned.material = mat;
    return cloned;
  }

  updateMaterialProperties(materialProperties: MaterialProperties) {
    let material: three.MeshPhysicalMaterial;
    if (this.material instanceof three.MeshPhysicalMaterial) {
      material = this.material;
    } else {
      material = new three.MeshPhysicalMaterial({
        // Compute normals in the shader if none are present.
        flatShading: !this.geometry.hasAttribute('normal'),
        // We default to a near-infinite attenuation distance. We can't directly
        // use "Infinity" as the glTF exporter converts that to zero for some
        // reason.
        attenuationDistance: 1e5,
        visible: !this.isInvisible(),
      });
      this.material = material;
    }
    // NOTE - it is important that we don't update the `flatShading`
    // field of the material here. It is set correctly based on whether the
    // geometry has normals or not.
    material.color = new three.Color(materialProperties.color);
    material.metalness = materialProperties.metalness;
    material.roughness = materialProperties.roughness;
    material.transmission = materialProperties.transmission;
  }

  makeInvisible(enabled: boolean) {
    // Hides only this mesh, not its children (unlike `Object3D.visible`).
    setMaterialsVisible(this, !enabled, /* recursive= */ false);
  }

  isInvisible(): boolean {
    return !hasVisibleMaterials(this, /* recursive= */ false);
  }
}

/**
 * Custom Points class that encapsulates BVH acceleration and default point
 * styling using a standard three.js PointsMaterial.
 */
export class IntrVisualPoints extends three.Points {
  constructor(
    geometry: three.BufferGeometry,
    material?: three.Material | three.Material[],
  ) {
    const pointsMaterial = new three.PointsMaterial({
      size: 1,
      vertexColors: true,
      sizeAttenuation: false,
    });
    if (material instanceof three.PointsMaterial) {
      pointsMaterial.copy(material);
    }
    super(createBvhTree(geometry), pointsMaterial);
  }

  override clone(): this {
    const clone = new IntrVisualPoints(this.geometry).copy(this);
    // Ensure materials have unique references
    clone.material = Array.isArray(this.material)
      ? this.material.map((m) => m.clone())
      : this.material.clone();
    return clone as this;
  }

  isInvisible(): boolean {
    return false;
  }
}

/**
 * Apply a material to a threejs node.
 */
export function applyMaterialToNode(
  node: three.Object3D,
  materialProperties: MaterialProperties,
) {
  node.traverse((child: three.Object3D) => {
    if (child instanceof IntrVisualMesh) {
      child.updateMaterialProperties(materialProperties);
    }
  });
}
