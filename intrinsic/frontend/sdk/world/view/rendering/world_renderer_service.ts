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
import {RoomEnvironment} from 'three/examples/jsm/environments/RoomEnvironment.js';

import * as colors from '../colors';
import type {RenderBackend} from './render_backend';
import type {RenderEffects} from './render_effects';
import {WebGLRenderBackend} from './webgl_render_backend';
import {WebGPURenderBackend} from './webgpu_render_backend';

/**
 * The three.js renderer that renders the world viewers:
 *
 * - `'webgl'`: three.js's `WebGLRenderer`.
 * - `'webgpu'` (experimental): three.js's `WebGPURenderer`, which uses WebGPU
 *   where available and otherwise falls back to WebGL 2.
 *   TODO(b/601252765): It doesn't render outlines, highlights and dimming
 *   yet.
 */
export type WorldRendererBackend = 'webgl' | 'webgpu';

/** Options that configure a `WorldRendererService`. */
export interface WorldRendererOptions {
  /** The renderer to render with. Defaults to `'webgl'`. */
  readonly backend?: WorldRendererBackend;
  /**
   * Disables GPU rendering entirely, e.g. in environments without a GPU.
   * Defaults to `false`.
   */
  readonly suppressRendering?: boolean;
  /**
   * Fails instead of falling back to software (CPU) rendering.
   * Defaults to `false`. Only applies to the WebGL renderer
   * (`backend: 'webgl'`) for now.
   */
  readonly noSoftwareRendering?: boolean;
}

/** The blur of the room environment map, as recommended by three.js. */
const ROOM_ENVIRONMENT_BLUR = 0.04;

/**
 * Cubemap face resolution for the prefiltered room environment. Because the
 * room is blurred with `ROOM_ENVIRONMENT_BLUR` (~2.3°), 64x64 per face (the
 * same resolution three.js derives from a 256x128 HDR map) is visually
 * indistinguishable from 256x256 while cutting GPU memory and GGX prefiltering
 * time (notably under software WebGL in tests) by over 10x.
 */
const ROOM_ENVIRONMENT_SIZE = 64;

/**
 * Default intensity for three.js's `RoomEnvironment`. Unscaled, its irradiance
 * washes out white/light-gray surfaces against the light viewer background
 * under `NeutralToneMapping`.
 */
export const DEFAULT_ROOM_ENVIRONMENT_INTENSITY = 0.7;

/**
 * RendererClient is the public, non-constructible interface for
 * RendererClientImpl. RendererClientImpl is responsible for requesting image
 * buffers from the main rendering service.
 */
export interface RendererClient {
  canvas: HTMLCanvasElement;

  /** Renders `scene` from `camera`, with the `effects` on top. */
  render(
    scene: three.Scene,
    camera: three.Camera,
    effects?: RenderEffects,
  ): void;
  setClearColor(color: three.Color, alpha: number): void;
  setSize(width: number, height: number): void;
}

class RendererClientImpl implements RendererClient {
  context: ImageBitmapRenderingContext;
  private clearColor = colors.VIEWER_BACKGROUND_COLOR_LIGHT;
  private clearAlpha = 1;
  // The latest frame requested before the renderer was ready.
  private pendingFrame?: {
    scene: three.Scene;
    camera: three.Camera;
    effects: RenderEffects;
  };

  constructor(
    private readonly rendererService: WorldRendererService,
    readonly canvas: HTMLCanvasElement,
  ) {
    const context = canvas.getContext('bitmaprenderer');
    if (!context) {
      throw new Error('bitmaprenderer unsupported');
    }
    this.context = context;
  }

  render(
    scene: three.Scene,
    camera: three.Camera,
    effects: RenderEffects = {},
  ) {
    if (!this.rendererService.isReady()) {
      // Render the latest frame once the renderer is ready, since the view
      // may not request another one by itself.
      const firstRequest = !this.pendingFrame;
      this.pendingFrame = {scene, camera, effects};
      if (firstRequest) {
        void this.rendererService.ready.then(() => {
          const frame = this.pendingFrame;
          this.pendingFrame = undefined;
          if (frame) this.render(frame.scene, frame.camera, frame.effects);
        });
      }
      return;
    }
    // We always have to set the properties before rendering as other clients
    // may have overwritten them.
    this.rendererService.setClearColor(this.clearColor, this.clearAlpha);
    this.rendererService.renderToClientContext(
      this.context,
      scene,
      camera,
      effects,
    );
  }

  setClearColor(color: three.Color, alpha: number) {
    this.clearColor = color;
    this.clearAlpha = alpha;
  }

  setSize(width: number, height: number) {
    this.canvas.width = width;
    this.canvas.height = height;
  }
}

/**
 * A renderer that renders threejs scenes to an offscreen canvas. The offscreen
 * canvas permits us to de-duplicate GPU resources as all vertex/texture data
 * will be instantiated once for a given three.js resource UUID as there's only
 * one actual GPU context being created.
 *
 * The rendering itself is done by a `RenderBackend`, chosen with the
 * `backend` option.
 */
export class WorldRendererService {
  private readonly offscreenCanvas = new OffscreenCanvas(1, 1);
  private backend?: RenderBackend;
  private clearColor = colors.VIEWER_BACKGROUND_COLOR_LIGHT;
  private clearAlpha = 1;
  // Size of the drawing buffer in CSS pixels.
  private readonly capacity = new three.Vector2();
  // Device pixel ratio that the drawing buffer was allocated for.
  private capacityPixelRatio = 0;
  private defaultEnvMap?: three.Texture;
  // Whether initialization finished (see `ready` and `isReady`). Also true if
  // it failed or rendering is suppressed, in which case `backend` is
  // undefined and nothing is rendered.
  private backendReady = false;

  /**
   * Resolves once the renderer is initialized (or failed to initialize, or
   * rendering is suppressed). Until then, clients don't render and
   * `getDefaultEnvironmentMap` returns `null`. Initialization is always
   * asynchronous; see `isReady` to check synchronously.
   */
  readonly ready: Promise<void>;

  constructor(private readonly options: WorldRendererOptions = {}) {
    this.ready = this.initBackend();
  }

  /** Whether the renderer is initialized (see `ready`). */
  isReady(): boolean {
    return this.backendReady;
  }

  private async initBackend(): Promise<void> {
    let backend: RenderBackend | undefined;
    if (!this.options.suppressRendering) {
      try {
        backend = this.createBackend();
        await backend.init();
        console.info(`World viewer renderer: ${backend.getName()}`);
      } catch (e) {
        console.error('Failed to initialize the world renderer', e);
        backend = undefined;
      }
    }
    this.backend = backend;
    this.backendReady = true;
    this.setSize(this.offscreenCanvas.width, this.offscreenCanvas.height);
  }

  private createBackend(): RenderBackend {
    if (this.options.backend === 'webgpu') {
      return new WebGPURenderBackend(this.offscreenCanvas);
    }
    return new WebGLRenderBackend(this.offscreenCanvas, {
      noSoftwareRendering: this.options.noSoftwareRendering,
    });
  }

  createClient(canvas: HTMLCanvasElement): RendererClient {
    return new RendererClientImpl(this, canvas);
  }

  renderToClientContext(
    context: ImageBitmapRenderingContext,
    scene: three.Scene,
    camera: three.Camera,
    effects: RenderEffects = {},
  ) {
    // Do not call transferFromImageBitmap if there is no renderer
    // or some frontend components crash and do not render correctly.
    if (!this.backend || !this.backendReady) {
      return;
    }
    this.maybeResize(context);
    this.backend.setClearColor(this.clearColor, this.clearAlpha);
    this.backend.render(scene, camera, effects);
    context.transferFromImageBitmap(
      this.offscreenCanvas.transferToImageBitmap(),
    );
  }

  private maybeResize(context: ImageBitmapRenderingContext) {
    // Client canvas sizes are in CSS pixels.
    const width = context.canvas.width;
    const height = context.canvas.height;
    this.ensureCapacity(width, height);
  }

  /**
   * Resizes the drawing buffer to `width` x `height` CSS pixels at the current
   * device pixel ratio.
   */
  private setSize(width: number, height: number) {
    if (!this.backend || !this.backendReady) {
      return;
    }
    width = Math.max(1, width);
    height = Math.max(1, height);
    const ratio = window.devicePixelRatio;
    this.backend.setSize(width, height, ratio);
    this.capacity.set(width, height);
    this.capacityPixelRatio = ratio;
  }

  /**
   * Grows the drawing buffer to fit the given CSS pixel size, if needed. The
   * buffer never shrinks, so that it can serve the largest client, and it is
   * reallocated when the device pixel ratio changes.
   */
  private ensureCapacity(width: number, height: number) {
    if (
      width <= this.capacity.x &&
      height <= this.capacity.y &&
      this.capacityPixelRatio === window.devicePixelRatio
    ) {
      return;
    }
    this.setSize(
      Math.max(width, this.capacity.x),
      Math.max(height, this.capacity.y),
    );
  }

  setClearColor(color: three.Color, alpha: number) {
    this.clearColor = color.clone();
    this.clearAlpha = alpha;
  }

  /**
   * Returns a prefiltered default room environment texture for scenes that
   * don't set their own environment map. Computed once lazily and shared across
   * all clients, or `null` when rendering is suppressed or the renderer isn't
   * ready yet (see `ready`).
   */
  getDefaultEnvironmentMap(): three.Texture | null {
    if (this.defaultEnvMap) {
      return this.defaultEnvMap;
    }
    if (!this.backend || !this.backendReady) {
      return null;
    }
    const room = new RoomEnvironment();
    this.defaultEnvMap = this.backend.createEnvironmentMap(
      room,
      ROOM_ENVIRONMENT_BLUR,
      ROOM_ENVIRONMENT_SIZE,
    );
    // The room's geometries/materials are no longer needed once prefiltered.
    room.dispose();
    return this.defaultEnvMap;
  }

  /**
   * Whether the renderer renders node materials (TSL) rather than WebGL shader
   * materials. Shapes with custom shaders (e.g. the ground grid) use the
   * matching kind of material. Known right away, from the `backend` option:
   * `WebGPURenderer` renders node materials even on its WebGL 2 fallback.
   */
  usesNodeMaterials(): boolean {
    return this.options.backend === 'webgpu';
  }

  logRenderingStatsPeriodically() {
    const backend = this.backend;
    if (!backend) {
      return;
    }
    // Logs stats on overall memory use and renderer-specific stats every couple seconds, for debugging
    setInterval(() => {
      // Overall JS stats (note - perf.memory is not available on all browsers)
      let stats_msg = '';
      const perf = performance as Performance & {
        memory?: {usedJSHeapSize: number; jsHeapSizeLimit: number};
      };
      if (perf.memory) {
        const {usedJSHeapSize, jsHeapSizeLimit} = perf.memory;
        const usedSizeMB = (usedJSHeapSize / 1024 / 1024).toFixed(0);
        const limitSizeMB = (jsHeapSizeLimit / 1024 / 1024).toFixed(0);
        stats_msg += `Memory Used: ${usedSizeMB} MB (limit=${limitSizeMB} MB)\n`;
      }

      // Renderer stats
      const {geometries, textures, programs} = backend.getStats();
      stats_msg += `Render Stats: geos=${geometries}, textures=${textures}, programs=${programs ?? 'NA'}`;
      console.log(stats_msg);
    }, 3000);
  }
}
