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

import * as three from 'three';
import {
  abs,
  clamp,
  float,
  step,
  texture,
  uniform,
  uv,
  vec2,
  vec4,
} from 'three/tsl';
import {
  type Node,
  NodeMaterial,
  QuadMesh,
  type WebGPURenderer,
} from 'three/webgpu';

import * as colors from '../colors';
import {
  DIM_COLOR,
  DIM_STRENGTH,
  HIGHLIGHT_STRENGTH,
  collectShapes,
  hideNonOccluders,
  renderShapes,
  resolveHighlights,
} from './render_effect_utils';
import type {RenderEffects} from './render_effects';

/**
 * Renders a scene, and effects for sets of its objects (see `RenderEffects`),
 * with `WebGPURenderer`.
 *
 * Works like the WebGL `OutlineRenderer` (see there for the details): the
 * objects of each effect are rendered on their own into a mask, and a
 * fullscreen pass, written in TSL, draws the effect of the mask on top.
 */
export class WebGPUEffectsRenderer {
  private readonly outlineMask = new three.RenderTarget(1, 1);
  private readonly highlightMask = new three.RenderTarget(1, 1, {samples: 4});
  // The size of a pixel of the masks, in texture coordinates.
  private readonly texelSize = uniform(new three.Vector2(1, 1));
  private readonly tintColor = uniform(new three.Color());
  private readonly tintStrength = uniform(HIGHLIGHT_STRENGTH);
  private readonly outlineQuad: QuadMesh;
  private readonly tintMaterial: NodeMaterial;
  private readonly tintQuad: QuadMesh;
  // Writes only depth, for the depth of the scene in the highlight mask. Both
  // sides, since e.g. open CAD surfaces are seen from both sides.
  private readonly depthOnlyMaterial = new three.MeshBasicMaterial({
    colorWrite: false,
    side: three.DoubleSide,
  });
  private readonly transparent = new three.Color(0, 0, 0);

  constructor(private readonly renderer: WebGPURenderer) {
    this.outlineQuad = new QuadMesh(this.createOutlineMaterial());
    this.tintMaterial = this.createTintMaterial();
    this.tintQuad = new QuadMesh(this.tintMaterial);
  }

  /** Resizes the masks to `width` x `height` device pixels. */
  setSize(width: number, height: number) {
    width = Math.max(1, width);
    height = Math.max(1, height);
    this.outlineMask.setSize(width, height);
    this.highlightMask.setSize(width, height);
    this.texelSize.value.set(1 / width, 1 / height);
  }

  /**
   * Renders `scene` from `camera`, clearing with the renderer's clear color,
   * and renders the `effects` on top.
   */
  render(
    scene: three.Scene,
    camera: three.Camera,
    effects: RenderEffects = {},
  ) {
    this.renderer.setRenderTarget(null);
    this.renderer.clear();
    this.renderer.render(scene, camera);

    const dimmed = collectShapes(effects.dimmed ?? []);
    const highlights = resolveHighlights(effects.highlights ?? []);
    const outlined = collectShapes(effects.outlined ?? []);
    if (dimmed.size === 0 && highlights.length === 0 && outlined.size === 0) {
      return;
    }

    // The masks mark the covered pixels with a non-zero alpha.
    const background = scene.background;
    scene.background = null;
    const clearColor = this.renderer.getClearColor(new three.Color());
    const clearAlpha = this.renderer.getClearAlpha();
    this.renderer.setClearColor(this.transparent, 0);

    if (dimmed.size > 0 || highlights.length > 0) {
      this.renderDepthTestedTints(scene, camera, dimmed, highlights);
    }
    if (outlined.size > 0) {
      this.renderOutlines(scene, camera, outlined);
    }

    this.renderer.setClearColor(clearColor, clearAlpha);
    scene.background = background;
    this.renderer.setRenderTarget(null);
  }

  /** Renders the outline (and faint fill) of `outlined` on top of the scene. */
  private renderOutlines(
    scene: three.Scene,
    camera: three.Camera,
    outlined: ReadonlySet<three.Object3D>,
  ) {
    this.renderer.setRenderTarget(this.outlineMask);
    this.renderer.clear();
    renderShapes(this.renderer, scene, camera, outlined);
    this.renderer.setRenderTarget(null);
    this.outlineQuad.render(this.renderer);
  }

  /** Fades dimmed shapes and tints highlighted shapes (visible parts only). */
  private renderDepthTestedTints(
    scene: three.Scene,
    camera: three.Camera,
    dimmed: ReadonlySet<three.Object3D>,
    highlights: ReadonlyArray<{
      shapes: ReadonlySet<three.Object3D>;
      color: three.Color;
    }>,
  ) {
    this.renderer.setRenderTarget(this.highlightMask);
    this.renderer.clear();
    this.renderSceneDepth(scene, camera);
    if (dimmed.size > 0) {
      this.renderTint(
        scene,
        camera,
        dimmed,
        DIM_COLOR,
        DIM_STRENGTH,
        three.NormalBlending,
      );
    }
    for (const {shapes, color} of highlights) {
      this.renderTint(
        scene,
        camera,
        shapes,
        color,
        HIGHLIGHT_STRENGTH,
        three.AdditiveBlending,
      );
    }
  }

  /** Renders `shapes` into the depth-tested mask and tints them on screen. */
  private renderTint(
    scene: three.Scene,
    camera: three.Camera,
    shapes: ReadonlySet<three.Object3D>,
    color: three.Color,
    strength: number,
    blending: three.Blending,
  ) {
    // Keep the scene's depth, so that the hidden parts of the shapes fail
    // the depth test. The visible parts have the same depth, and pass.
    this.renderer.setRenderTarget(this.highlightMask);
    this.renderer.clear(true, false, false);
    renderShapes(this.renderer, scene, camera, shapes);
    this.tintColor.value.copy(color);
    this.tintStrength.value = strength;
    if (this.tintMaterial.blending !== blending) {
      this.tintMaterial.blending = blending;
      this.tintMaterial.needsUpdate = true;
    }
    this.renderer.setRenderTarget(null);
    this.tintQuad.render(this.renderer);
  }

  /** Renders the depth of the scene's opaque shapes into the current target. */
  private renderSceneDepth(scene: three.Scene, camera: three.Camera) {
    const restoreNonOccluders = hideNonOccluders(scene);
    const overrideMaterial = scene.overrideMaterial;
    scene.overrideMaterial = this.depthOnlyMaterial;
    try {
      this.renderer.render(scene, camera);
    } finally {
      scene.overrideMaterial = overrideMaterial;
      restoreNonOccluders();
    }
  }

  /**
   * Draws the outline (and a faint fill) of the shapes in the outline mask. A
   * pixel is on the outline if any of its 3x3 neighbors differs from it: inside
   * the mask (a shape) or outside of it.
   */
  private createOutlineMaterial(): NodeMaterial {
    const mask = this.outlineMask.texture;
    const covered = (offsetX: number, offsetY: number) =>
      step(
        0.001,
        texture(mask, uv().add(vec2(offsetX, offsetY).mul(this.texelSize))).a,
      );
    const inside = covered(0, 0);
    let edge: Node<'float'> = float(0);
    for (let i = -1; i <= 1; i++) {
      for (let j = -1; j <= 1; j++) {
        edge = edge.add(abs(covered(i, j).sub(inside)));
      }
    }
    const material = createQuadMaterial(three.NormalBlending);
    material.fragmentNode = vec4(
      uniform(colors.PRIMARY_LIGHT),
      edge.mul(0.25).add(inside.mul(0.125)),
    );
    return material;
  }

  /**
   * Adds a colored glow (or, with normal blending, a fade) to the shapes in
   * the highlight mask.
   */
  private createTintMaterial(): NodeMaterial {
    // The mask is multisampled, so its edges are partially covered.
    const coverage = clamp(texture(this.highlightMask.texture).a.mul(2), 0, 1);
    const material = createQuadMaterial(three.AdditiveBlending);
    material.fragmentNode = vec4(
      this.tintColor,
      coverage.mul(this.tintStrength),
    );
    return material;
  }
}

/** Creates the material of a fullscreen quad that is drawn over the scene. */
function createQuadMaterial(blending: three.Blending): NodeMaterial {
  const material = new NodeMaterial();
  material.transparent = true;
  material.blending = blending;
  material.depthTest = false;
  material.depthWrite = false;
  return material;
}
