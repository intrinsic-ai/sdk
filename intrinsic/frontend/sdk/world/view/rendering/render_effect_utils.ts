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
 * @file Helpers shared by the renderers of `RenderEffects`, which don't depend
 * on the kind of three.js renderer.
 */
import * as three from 'three';

import {isMesh, isPoints} from '../../utils/three_typechecks';

/** How strongly a highlight brightens its objects. */
export const HIGHLIGHT_STRENGTH = 0.15;
/** How strongly dimming fades inactive objects toward `DIM_COLOR`. */
export const DIM_STRENGTH = 0.55;
/** The soft neutral grey that dimming fades inactive objects toward. */
export const DIM_COLOR = new three.Color(0xdcdcdc);

/** A three.js renderer: `WebGLRenderer` or `WebGPURenderer`. */
interface SceneRenderer {
  render(scene: three.Object3D, camera: three.Camera): void;
}

/** Renders only `shapes` of `scene`, hiding its other shapes. */
export function renderShapes(
  renderer: SceneRenderer,
  scene: three.Scene,
  camera: three.Camera,
  shapes: ReadonlySet<three.Object3D>,
) {
  const hidden: three.Object3D[] = [];
  scene.traverseVisible((object) => {
    if (isShape(object) && !shapes.has(object)) {
      hidden.push(object);
    }
  });
  for (const object of hidden) {
    object.visible = false;
  }
  try {
    renderer.render(scene, camera);
  } finally {
    for (const object of hidden) {
      object.visible = true;
    }
  }
}

/**
 * Hides the shapes of `scene` that don't hide the shapes behind them (see
 * `occludes`), e.g. helpers drawn on top of everything or transparent shapes,
 * for rendering the depth of the scene. Returns a function that shows them
 * again.
 */
export function hideNonOccluders(scene: three.Object3D): () => void {
  const hidden: three.Object3D[] = [];
  scene.traverseVisible((object) => {
    if (isShape(object) && !occludes(object)) {
      hidden.push(object);
    }
  });
  for (const object of hidden) {
    object.visible = false;
  }
  return () => {
    for (const object of hidden) {
      object.visible = true;
    }
  };
}

/** Whether `shape` hides the shapes behind it. */
function occludes(shape: three.Object3D): boolean {
  if (!isMesh(shape)) {
    return false;
  }
  const materials: three.Material[] = Array.isArray(shape.material)
    ? shape.material
    : [shape.material];
  return materials.some(
    (material) =>
      material.visible &&
      material.depthWrite &&
      material.depthTest &&
      !material.transparent,
  );
}

/** Whether `object` is drawn: a mesh, points, a line or a sprite. */
function isShape(object: three.Object3D): boolean {
  return (
    isMesh(object) ||
    isPoints(object) ||
    object instanceof three.Line ||
    object instanceof three.Sprite
  );
}

/**
 * Collects the shapes for each highlight. When a shape appears in multiple
 * highlights, later highlights take precedence over earlier ones. Highlights
 * with the same color are merged into a single pass.
 */
export function resolveHighlights(
  highlights: Iterable<{
    readonly objects: Iterable<three.Object3D>;
    readonly color: three.Color;
  }>,
): Array<{shapes: Set<three.Object3D>; color: three.Color}> {
  const list = [...highlights];
  const claimed = new Set<three.Object3D>();
  const byColor = new Map<
    string,
    {shapes: Set<three.Object3D>; color: three.Color}
  >();
  for (let i = list.length - 1; i >= 0; i--) {
    const {objects, color} = list[i];
    const colorKey = `${color.r},${color.g},${color.b}`;
    for (const shape of collectShapes(objects)) {
      if (!claimed.has(shape)) {
        claimed.add(shape);
        let entry = byColor.get(colorKey);
        if (!entry) {
          entry = {shapes: new Set(), color};
          byColor.set(colorKey, entry);
        }
        entry.shapes.add(shape);
      }
    }
  }
  return [...byColor.values()].reverse();
}

/** Returns the meshes and points in `objects` and their descendants. */
export function collectShapes(
  objects: Iterable<three.Object3D>,
): Set<three.Object3D> {
  const shapes = new Set<three.Object3D>();
  for (const object of objects) {
    object.traverse((child) => {
      if (isMesh(child) || isPoints(child)) {
        shapes.add(child);
      }
    });
  }
  return shapes;
}
