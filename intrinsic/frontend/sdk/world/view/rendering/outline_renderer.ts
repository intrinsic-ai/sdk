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

import {isMesh, isPoints} from '../../utils/three_typechecks';
import * as colors from '../colors';
import type {RenderEffects} from './render_effects';

const QUAD_VERTEX_SHADER = `
varying vec2 vUv;

void main() {
  vUv = uv;
  gl_Position = vec4(position, 1.0);
}`;

// Draws the outline (and a faint fill) of the shapes in the mask. A pixel is
// on the outline if any of its 3x3 neighbors differs from it: inside the mask
// (a shape) or outside of it.
const OUTLINE_FRAGMENT_SHADER = `
uniform sampler2D tMask;
uniform vec3 uOutlineColor;
varying vec2 vUv;
out vec4 pc_FragColor;

void main() {
  vec2 texel = 1.0 / vec2(textureSize(tMask, 0));
  float inside = step(0.001, texture(tMask, vUv).a);

  float edge = 0.0;
  for (int i = -1; i <= 1; i++) {
    for (int j = -1; j <= 1; j++) {
      float neighbor = step(0.001, texture(tMask, vUv + vec2(i, j) * texel).a);
      edge += abs(neighbor - inside);
    }
  }

  pc_FragColor = vec4(uOutlineColor, edge * 0.25 + inside * 0.125);
}`;

// Adds a colored glow to the shapes in the mask (composited with
// AdditiveBlending so highlights brighten surfaces like emitted light).
const TINT_FRAGMENT_SHADER = `
uniform sampler2D tMask;
uniform vec3 uColor;
uniform float uStrength;
varying vec2 vUv;
out vec4 pc_FragColor;

void main() {
  // The mask is multisampled, so its edges are partially covered.
  float coverage = clamp(texture(tMask, vUv).a * 2.0, 0.0, 1.0);
  // uColor is in linear working space; convert to the renderer's output color
  // space (sRGB) before compositing directly onto the framebuffer.
  vec3 color = linearToOutputTexel(vec4(uColor, 1.0)).rgb;
  pc_FragColor = vec4(color, coverage * uStrength);
}`;

/** How strongly a highlight brightens its objects. */
const HIGHLIGHT_STRENGTH = 0.15;
/** How strongly dimming fades inactive objects toward a soft neutral grey. */
const DIM_STRENGTH = 0.55;
const DIM_COLOR = new three.Color(0xdcdcdc);

/**
 * Renders a scene, and effects for sets of its objects (see `RenderEffects`).
 *
 * The scene is rendered normally. The objects of each effect are then also
 * rendered, on their own, into a mask, and a fullscreen pass draws the effect
 * of the mask on top:
 *
 * - The outline is drawn on top of everything, so it also shows outlined
 *   objects that are hidden behind others. Like three.js's `OutlinePass`, it
 *   draws the outline of the mask, but a simple, sharp one (without blurring)
 *   in a single extra pass.
 * - Highlights tint and dimming fades only the visible parts of their objects.
 *   Their masks are depth-tested against the depth of the scene's other shapes.
 *
 * The objects are rendered with their own materials, so that e.g. hidden
 * materials (`Material.visible`) are respected.
 */
export class OutlineRenderer {
  private readonly outlineMask = new three.WebGLRenderTarget(1, 1);
  private readonly highlightMask = new three.WebGLRenderTarget(1, 1, {
    samples: 4,
  });
  private readonly outlineQuad: three.Mesh;
  private readonly tintQuad: three.Mesh<
    three.PlaneGeometry,
    three.ShaderMaterial
  >;
  // Writes only depth, for the depth of the scene in the highlight mask. Both
  // sides, since e.g. open CAD surfaces are seen from both sides.
  private readonly depthOnlyMaterial = new three.MeshBasicMaterial({
    colorWrite: false,
    side: three.DoubleSide,
  });
  private readonly quadCamera = new three.OrthographicCamera(
    -1,
    1,
    1,
    -1,
    0,
    1,
  );
  private readonly transparent = new three.Color(0, 0, 0);

  constructor(private readonly renderer: three.WebGLRenderer) {
    this.outlineQuad = createQuad(OUTLINE_FRAGMENT_SHADER, {
      'tMask': {value: this.outlineMask.texture},
      'uOutlineColor': {value: colors.PRIMARY_LIGHT},
    });
    this.tintQuad = createQuad(
      TINT_FRAGMENT_SHADER,
      {
        'tMask': {value: this.highlightMask.texture},
        'uColor': {value: new three.Color()},
        'uStrength': {value: HIGHLIGHT_STRENGTH},
      },
      three.AdditiveBlending,
    );
    const size = renderer.getDrawingBufferSize(new three.Vector2());
    this.setSize(size.x, size.y);
  }

  /** Resizes the masks to `width` x `height` device pixels. */
  setSize(width: number, height: number) {
    this.outlineMask.setSize(Math.max(1, width), Math.max(1, height));
    this.highlightMask.setSize(Math.max(1, width), Math.max(1, height));
  }

  /**
   * Renders `scene` from `camera`, clearing with the renderer's clear color,
   * and renders the `effects` on top.
   *
   * TODO(b/592811073): This rendering code will be simplified once we migrate
   * to WebGPURenderer
   */
  render(
    scene: three.Scene,
    camera: three.Camera,
    effects: RenderEffects = {},
  ) {
    // 1. Render the base scene normally directly into the main framebuffer.
    this.renderer.setRenderTarget(null);
    this.renderer.clear(true, true, false);
    this.renderer.render(scene, camera);

    // 2. Expand each effect's objects into the concrete meshes/points that will
    // be rendered into offscreen masks. Skip the mask passes entirely when no
    // effects are active.
    const dimmed = collectShapes(effects.dimmed ?? []);
    const highlights = resolveHighlights(effects.highlights ?? []);
    const outlined = collectShapes(effects.outlined ?? []);
    if (dimmed.size === 0 && highlights.length === 0 && outlined.size === 0) {
      return;
    }

    // 3. Mask passes identify covered pixels via non-zero alpha, so temporarily
    // clear the scene background and switch to a transparent clear color.
    const background = scene.background;
    scene.background = null;
    const clearColor = this.renderer.getClearColor(new three.Color());
    const clearAlpha = this.renderer.getClearAlpha();
    this.renderer.setClearColor(this.transparent, 0);

    // 4. Composite effects onto the main framebuffer: dimming and highlights
    // first (depth-tested so occluded parts aren't faded/tinted), then outlines
    // on top so outlined objects remain visible even behind occluders.
    if (dimmed.size > 0 || highlights.length > 0) {
      this.renderDepthTestedTints(scene, camera, dimmed, highlights);
    }
    if (outlined.size > 0) {
      this.renderOutlines(scene, camera, outlined);
    }

    // 5. Restore the scene and renderer state for subsequent renders/clients.
    this.renderer.setClearColor(clearColor, clearAlpha);
    scene.background = background;
  }

  /** Renders the outline (and faint fill) of `outlined` on top of the scene. */
  private renderOutlines(
    scene: three.Scene,
    camera: three.Camera,
    outlined: ReadonlySet<three.Object3D>,
  ) {
    this.renderer.setRenderTarget(this.outlineMask);
    this.renderer.clear(true, true, false);
    renderOnly(this.renderer, scene, camera, outlined);
    this.renderer.setRenderTarget(null);
    this.renderer.render(this.outlineQuad, this.quadCamera);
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
    this.renderer.clear(true, true, false);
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
    renderOnly(this.renderer, scene, camera, shapes);
    this.tintQuad.material.uniforms['uColor'].value.copy(color);
    this.tintQuad.material.uniforms['uStrength'].value = strength;
    this.tintQuad.material.blending = blending;
    this.renderer.setRenderTarget(null);
    this.renderer.render(this.tintQuad, this.quadCamera);
  }

  /** Renders the depth of the scene's opaque shapes into the current target. */
  private renderSceneDepth(scene: three.Scene, camera: three.Camera) {
    // Shapes that don't write depth (e.g. helpers drawn on top of everything)
    // or that are transparent don't hide the highlights behind them.
    const hidden: three.Object3D[] = [];
    scene.traverseVisible((object) => {
      if (isShape(object) && !occludes(object)) {
        hidden.push(object);
      }
    });
    for (const object of hidden) {
      object.visible = false;
    }
    const overrideMaterial = scene.overrideMaterial;
    scene.overrideMaterial = this.depthOnlyMaterial;
    this.renderer.render(scene, camera);
    scene.overrideMaterial = overrideMaterial;
    for (const object of hidden) {
      object.visible = true;
    }
  }
}

/** Renders only `shapes` of `scene`, hiding its other shapes. */
function renderOnly(
  renderer: three.WebGLRenderer,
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
  renderer.render(scene, camera);
  for (const object of hidden) {
    object.visible = true;
  }
}

/** Creates a fullscreen quad that draws with `fragmentShader`. */
function createQuad(
  fragmentShader: string,
  uniforms: Record<string, three.IUniform>,
  blending: three.Blending = three.NormalBlending,
): three.Mesh<three.PlaneGeometry, three.ShaderMaterial> {
  return new three.Mesh(
    new three.PlaneGeometry(2, 2),
    new three.ShaderMaterial({
      vertexShader: QUAD_VERTEX_SHADER,
      fragmentShader,
      uniforms,
      glslVersion: three.GLSL3,
      toneMapped: false,
      transparent: true,
      blending,
      depthWrite: false,
      depthTest: false,
    }),
  );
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
function resolveHighlights(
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
function collectShapes(objects: Iterable<three.Object3D>): Set<three.Object3D> {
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
