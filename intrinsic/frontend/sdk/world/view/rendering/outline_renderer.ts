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

/**
 * Renders a scene and outlines a set of its objects.
 *
 * The scene is rendered normally. The outlined objects are then also rendered,
 * on their own, into a mask, and a fullscreen pass draws the outline of the
 * mask on top. Like three.js's `OutlinePass`, it hides the other objects while
 * rendering the mask, but it draws a simple, sharp outline (without blurring)
 * in a single extra pass. The outline is drawn on top of everything, so it also
 * shows outlined objects that are hidden behind others.
 */
export class OutlineRenderer {
  private readonly mask = new three.WebGLRenderTarget(1, 1);
  private readonly outlineQuad: three.Mesh;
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
    this.outlineQuad = new three.Mesh(
      new three.PlaneGeometry(2, 2),
      new three.ShaderMaterial({
        vertexShader: QUAD_VERTEX_SHADER,
        fragmentShader: OUTLINE_FRAGMENT_SHADER,
        uniforms: {
          'tMask': {value: this.mask.texture},
          'uOutlineColor': {value: colors.PRIMARY_LIGHT},
        },
        glslVersion: three.GLSL3,
        toneMapped: false,
        transparent: true,
        depthWrite: false,
        depthTest: false,
      }),
    );
    const size = renderer.getDrawingBufferSize(new three.Vector2());
    this.setSize(size.x, size.y);
  }

  /** Resizes the mask to `width` x `height` device pixels. */
  setSize(width: number, height: number) {
    this.mask.setSize(Math.max(1, width), Math.max(1, height));
  }

  /**
   * Renders `scene` from `camera`, clearing with the renderer's clear color,
   * and outlines the meshes and points in `outlined` (and their descendants).
   */
  render(
    scene: three.Scene,
    camera: three.Camera,
    outlined: Iterable<three.Object3D>,
  ) {
    this.renderer.setRenderTarget(null);
    this.renderer.clear(true, true, false);
    this.renderer.render(scene, camera);

    const shapes = collectShapes(outlined);
    if (shapes.size === 0) {
      return;
    }
    this.renderMask(scene, camera, shapes);
    this.renderer.setRenderTarget(null);
    this.renderer.render(this.outlineQuad, this.quadCamera);
  }

  /** Renders only `shapes` into the mask. */
  private renderMask(
    scene: three.Scene,
    camera: three.Camera,
    shapes: ReadonlySet<three.Object3D>,
  ) {
    // Hide the other shapes (and the background) while rendering the mask.
    const hidden: three.Object3D[] = [];
    scene.traverseVisible((object) => {
      if (isShape(object) && !shapes.has(object)) {
        hidden.push(object);
      }
    });
    for (const object of hidden) {
      object.visible = false;
    }
    const background = scene.background;
    scene.background = null;
    const clearColor = this.renderer.getClearColor(new three.Color());
    const clearAlpha = this.renderer.getClearAlpha();

    this.renderer.setRenderTarget(this.mask);
    this.renderer.setClearColor(this.transparent, 0);
    this.renderer.clear(true, true, false);
    this.renderer.render(scene, camera);

    this.renderer.setClearColor(clearColor, clearAlpha);
    scene.background = background;
    for (const object of hidden) {
      object.visible = true;
    }
  }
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
