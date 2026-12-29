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
import * as threeWebGPU from 'three/webgpu';

import * as colors from '../colors';
import type {RenderBackend, RenderStats} from './render_backend';
import type {RenderEffects} from './render_effects';
import {WebGPUEffectsRenderer} from './webgpu_effects_renderer';

/** Options of a `WebGPURenderBackend`. */
export interface WebGPURenderBackendOptions {
  /**
   * Uses three.js's WebGL 2 backend of `WebGPURenderer` even if WebGPU is
   * supported, e.g. for tests in headless browsers. Defaults to `false`.
   */
  readonly forceWebGL?: boolean;
}

/**
 * Renders with three.js's `WebGPURenderer`. It uses WebGPU where available, and
 * otherwise falls back to its WebGL 2 backend.
 *
 * It draws the `RenderEffects` (outlines, highlights, dimming) with a
 * `WebGPUEffectsRenderer`.
 *
 * TODO(b/601252765): Experimental: this backend doesn't render shapes with
 * custom WebGL shaders (`ShaderMaterial` or `onBeforeCompile`) yet, except for
 * the ground grid.
 */
export class WebGPURenderBackend implements RenderBackend {
  private readonly renderer: threeWebGPU.WebGPURenderer;
  private readonly effectsRenderer: WebGPUEffectsRenderer;

  constructor(
    canvas: OffscreenCanvas,
    options: WebGPURenderBackendOptions = {},
  ) {
    this.renderer = new threeWebGPU.WebGPURenderer({
      canvas,
      alpha: true,
      antialias: true,
      forceWebGL: options.forceWebGL ?? false,
    });
    // Unlike `WebGLRenderer`, `WebGPURenderer` always applies the clipping
    // planes of materials (`localClippingEnabled`).
    this.renderer.outputColorSpace = three.SRGBColorSpace;
    this.renderer.setClearColor(colors.VIEWER_BACKGROUND_COLOR_LIGHT);
    // Same tone mapping as the WebGL backend (see `WebGLRenderBackend`).
    this.renderer.toneMapping = three.NeutralToneMapping;
    // We have to manage our own clears.
    this.renderer.autoClear = false;
    this.effectsRenderer = new WebGPUEffectsRenderer(this.renderer);
  }

  async init(): Promise<void> {
    await this.renderer.init();
  }

  getName(): string {
    return this.isWebGPU() ? 'WebGPU' : 'WebGPU (WebGL 2 fallback)';
  }

  setSize(width: number, height: number, pixelRatio: number) {
    this.renderer.setPixelRatio(pixelRatio);
    this.renderer.setSize(width, height, false);
    const buffer = this.renderer.getDrawingBufferSize(new three.Vector2());
    this.effectsRenderer.setSize(buffer.x, buffer.y);
  }

  setClearColor(color: three.Color, alpha: number) {
    this.renderer.setClearColor(color, alpha);
  }

  render(scene: three.Scene, camera: three.Camera, effects: RenderEffects) {
    this.effectsRenderer.render(scene, camera, effects);
  }

  createEnvironmentMap(
    scene: three.Scene,
    sigma: number,
    size: number,
  ): three.Texture {
    const generator = new threeWebGPU.PMREMGenerator(this.renderer);
    const texture = generator.fromScene(scene, sigma, 0.1, 100, {size}).texture;
    generator.dispose();
    return texture;
  }

  getStats(): RenderStats {
    const {memory} = this.renderer.info;
    return {
      geometries: memory.geometries,
      textures: memory.textures,
      programs: memory.programs,
    };
  }

  /** Whether the renderer uses WebGPU, rather than its WebGL 2 fallback. */
  isWebGPU(): boolean {
    return 'isWebGPUBackend' in this.renderer.backend;
  }
}
