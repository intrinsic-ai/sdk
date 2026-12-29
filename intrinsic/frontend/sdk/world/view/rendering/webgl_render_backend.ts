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

import * as colors from '../colors';
import {OutlineRenderer} from './outline_renderer';
import type {RenderBackend, RenderStats} from './render_backend';
import type {RenderEffects} from './render_effects';

/** Options of a `WebGLRenderBackend`. */
export interface WebGLRenderBackendOptions {
  /**
   * Fails instead of falling back to software (CPU) rendering.
   * Defaults to `false`.
   */
  readonly noSoftwareRendering?: boolean;
}

/**
 * Renders with three.js's `WebGLRenderer`, and draws the effects with an
 * `OutlineRenderer`.
 */
export class WebGLRenderBackend implements RenderBackend {
  private readonly renderer: three.WebGLRenderer;
  private readonly outlineRenderer: OutlineRenderer;

  /** Throws if the WebGL renderer can't be created. */
  constructor(
    canvas: OffscreenCanvas,
    options: WebGLRenderBackendOptions = {},
  ) {
    this.renderer = createWebGLRenderer(canvas, options.noSoftwareRendering);
    this.outlineRenderer = new OutlineRenderer(this.renderer);
  }

  init(): Promise<void> {
    // The WebGL renderer is ready as soon as it is created.
    return Promise.resolve();
  }

  getName(): string {
    return 'WebGL';
  }

  setSize(width: number, height: number, pixelRatio: number) {
    this.renderer.setPixelRatio(pixelRatio);
    this.renderer.setSize(width, height, false);
    const buffer = this.renderer.getDrawingBufferSize(new three.Vector2());
    this.outlineRenderer.setSize(buffer.x, buffer.y);
  }

  setClearColor(color: three.Color, alpha: number) {
    this.renderer.setClearColor(color, alpha);
  }

  render(scene: three.Scene, camera: three.Camera, effects: RenderEffects) {
    this.outlineRenderer.render(scene, camera, effects);
  }

  createEnvironmentMap(
    scene: three.Scene,
    sigma: number,
    size: number,
  ): three.Texture {
    const generator = new three.PMREMGenerator(this.renderer);
    const texture = generator.fromScene(scene, sigma, 0.1, 100, {size}).texture;
    // The generator's shaders and intermediate targets are no longer needed
    // once the scene is prefiltered.
    generator.dispose();
    return texture;
  }

  getStats(): RenderStats {
    const {memory, programs} = this.renderer.info;
    return {
      geometries: memory.geometries,
      textures: memory.textures,
      programs: programs?.length,
    };
  }
}

/** Creates the WebGL renderer that renders all world viewers. */
function createWebGLRenderer(
  canvas: OffscreenCanvas,
  failIfMajorPerformanceCaveat = false,
): three.WebGLRenderer {
  const renderer = new three.WebGLRenderer({
    alpha: true,
    antialias: true,
    canvas,
    failIfMajorPerformanceCaveat,
  });
  renderer.localClippingEnabled = true;
  renderer.outputColorSpace = three.SRGBColorSpace;
  renderer.setClearColor(colors.VIEWER_BACKGROUND_COLOR_LIGHT);
  // Use Khronos PBR Neutral tone mapping at the default exposure (1.0). It is
  // the modern glTF/CAD viewer standard: it preserves authored asset colors
  // without filmic hue shifts and works predictably with user-supplied HDR
  // environment maps and assets.
  renderer.toneMapping = three.NeutralToneMapping;
  // We have to manage our own clears.
  renderer.autoClear = false;
  renderer.setPixelRatio(window.devicePixelRatio);
  return renderer;
}
