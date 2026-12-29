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

import type * as three from 'three';

import type {RenderEffects} from './render_effects';

/** Memory and rendering stats of a `RenderBackend`, for debugging. */
export interface RenderStats {
  readonly geometries: number;
  readonly textures: number;
  /** The number of compiled shader programs, if the backend reports it. */
  readonly programs?: number;
}

/**
 * The three.js renderer behind `WorldRendererService`, e.g. the WebGL backend.
 *
 * A backend draws into the service's offscreen canvas. The service owns the
 * canvas, sizes it to fit the largest view, and copies each rendered frame to
 * the canvas of the view that rendered it. Everything that depends on the
 * kind of three.js renderer (effects, environment maps, stats) lives in the
 * backend, so that the service can switch between backends.
 */
export interface RenderBackend {
  /**
   * Initializes the renderer. The other methods may only be called once the
   * returned promise resolves.
   */
  init(): Promise<void>;

  /**
   * Returns a human-readable name of the renderer, e.g. `'WebGL'`, for
   * logging. Only valid once the backend is initialized.
   */
  getName(): string;

  /**
   * Resizes the drawing buffer to `width` x `height` CSS pixels at the given
   * device pixel ratio.
   */
  setSize(width: number, height: number, pixelRatio: number): void;

  /** Sets the color that the drawing buffer is cleared with. */
  setClearColor(color: three.Color, alpha: number): void;

  /** Renders `scene` from `camera` with the `effects` on top. */
  render(
    scene: three.Scene,
    camera: three.Camera,
    effects: RenderEffects,
  ): void;

  /**
   * Prefilters `scene` (e.g. three.js's `RoomEnvironment`) into an
   * environment map for lighting, blurred by `sigma` radians, with cube faces
   * of `size` x `size` pixels.
   */
  createEnvironmentMap(
    scene: three.Scene,
    sigma: number,
    size: number,
  ): three.Texture;

  /** Returns memory and rendering stats, for debugging. */
  getStats(): RenderStats;
}
