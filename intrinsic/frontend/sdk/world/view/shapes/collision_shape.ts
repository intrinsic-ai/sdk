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
 * @file The shape that displays collision geometry.
 */
import * as three from 'three';

import * as mathUtils from '../../utils/math';
import {isMesh} from '../../utils/three_typechecks';
import * as colors from '../colors';
import {createBvhTree} from './bvh';

/** Material properties used to style collision shapes. */
export interface CollisionShapeMaterialProperties {
  color?: three.Color;
  lineColor?: three.Color;
  opacity?: number;
  lineOpacity?: number;
  transparent?: boolean;
  depthWrite?: boolean;
  wireframe?: boolean;
}

/**
 * Creates a wireframed geometry based on a provided geometry.
 * @param geometry The BufferGeometry used to construct the wireframe
 */
export class CollisionShape extends three.Mesh {
  lines: three.LineSegments | three.Mesh;
  linesMaterial = new three.MeshStandardMaterial({
    color: colors.PRIMARY_LIGHT,
    wireframe: true,
    side: three.DoubleSide,
    transparent: true,
    opacity: 0.15,
    depthTest: true,
    depthWrite: false,
    metalness: 0,
    toneMapped: false,
  });
  override material: three.MeshBasicMaterial;

  // The geometry is optional because Object3D.clone calls the constructor
  // without arguments (and then `copy`).
  constructor(
    geometry?: three.BufferGeometry,
    meshColor = colors.PRIMARY_LIGHT,
    lineColor = colors.PRIMARY_LIGHT,
  ) {
    super(geometry);
    if (geometry) {
      createBvhTree(geometry);
    }
    this.material = new three.MeshBasicMaterial({
      color: meshColor,
      side: three.DoubleSide,
      transparent: true,
      opacity: 0.24,
      depthTest: true,
      depthWrite: false,
    });

    this.linesMaterial.color.set(lineColor);
    this.lines = new three.Mesh(this.geometry, this.linesMaterial);
    this.add(this.lines);
  }

  override copy(source: this, recursive = true): this {
    // The constructor already created `lines`, so copy everything but the
    // children, and make `lines` match the source's.
    super.copy(source, false);
    // Like three.js's copy, share the materials with the source.
    this.linesMaterial = source.linesMaterial;
    this.lines.copy(source.lines, false);
    if (recursive) {
      for (const child of source.children) {
        if (child !== source.lines) {
          this.add(child.clone());
        }
      }
    }
    return this;
  }

  applyMaterialProperties(props: CollisionShapeMaterialProperties) {
    // Updates material properties. If `color` is provided but `lineColor` is omitted, `lineColor`
    // inherits `color`.
    const targetColor = props.color ?? this.material.color;
    const targetLineColor =
      props.lineColor ?? props.color ?? this.linesMaterial.color;
    this.material.color.set(targetColor);
    this.linesMaterial.color.set(targetLineColor);
    this.material.opacity = props.opacity ?? this.material.opacity;
    this.material.transparent = props.transparent ?? this.material.transparent;
    this.material.depthWrite = props.depthWrite ?? this.material.depthWrite;
    this.linesMaterial.opacity =
      props.lineOpacity ?? this.linesMaterial.opacity;
    if (props.wireframe !== undefined) {
      this.lines.visible = props.wireframe;
    }
  }

  static applyToSubtree(graph: three.Object3D) {
    // Create a dummy parent to make traversal easier
    if (!graph.parent) {
      const root = new three.Object3D();
      root.add(graph);
    }
    const meshes: three.Mesh[] = [];
    graph.traverse((n: three.Object3D) => {
      if (isMesh(n)) {
        // Don't mutate the scene graph mid-traversal.
        meshes.push(n);
      }
    });

    // Since meshes is built in depth-first order, we need to start from the
    // bottom.
    for (const mesh of meshes.reverse()) {
      const collisionShape = new CollisionShape(mesh.geometry);
      // Swap out the original for the modified version
      mesh.parent?.add(collisionShape);
      mathUtils.updateObjectLocalTransform(collisionShape, mesh.matrix, true);
      mesh.removeFromParent();
    }
  }

  makeInvisible(enabled: boolean) {
    this.material.visible = !enabled;
    this.linesMaterial.visible = !enabled;
  }

  isInvisible(): boolean {
    return !this.material.visible || !this.linesMaterial.visible;
  }

  destroy() {
    this.removeFromParent();
    this.geometry.dispose();
    this.lines.geometry.dispose();
  }
}
