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
import {OutlineRenderer} from './outline_renderer';
import type {RenderEffects} from './render_effects';

/** Options that configure a `WorldRendererService`. */
export interface WorldRendererOptions {
  /**
   * Disables WebGL rendering entirely, e.g. in environments without a GPU.
   * Defaults to `false`.
   */
  readonly suppressRendering?: boolean;
  /**
   * Fails instead of falling back to software (CPU) rendering.
   * Defaults to `false`.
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
 * one actual webgl context being created.
 */
export class WorldRendererService {
  private readonly offscreenCanvas = new OffscreenCanvas(1, 1);
  private readonly renderer?: three.WebGLRenderer;
  private readonly outlineRenderer?: OutlineRenderer;
  private clearColor = colors.VIEWER_BACKGROUND_COLOR_LIGHT;
  private clearAlpha = 1;
  // Size of the drawing buffer in CSS pixels.
  private readonly capacity = new three.Vector2();
  // Device pixel ratio that the drawing buffer was allocated for.
  private capacityPixelRatio = 0;
  private defaultEnvMap?: three.Texture;

  constructor(private readonly options: WorldRendererOptions = {}) {
    if (this.options.suppressRendering) {
      this.renderer = undefined;
      return;
    }

    try {
      this.renderer = createWebGLRenderer(
        this.offscreenCanvas,
        this.options.noSoftwareRendering,
      );
      this.outlineRenderer = new OutlineRenderer(this.renderer);
      const size = this.renderer.getSize(new three.Vector2());
      this.setSize(size.x, size.y);
    } catch (e) {
      // Ignore
    }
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
    this.maybeResize(context);

    this.renderer?.setClearColor(this.clearColor, this.clearAlpha);
    this.outlineRenderer?.render(scene, camera, effects);
    // Do not call transferFromImageBitmap if there is no renderer
    // or some frontend components crash and do not render correctly.
    if (this.renderer) {
      context.transferFromImageBitmap(
        this.offscreenCanvas.transferToImageBitmap(),
      );
    }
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
    if (!this.renderer) {
      return;
    }
    width = Math.max(1, width);
    height = Math.max(1, height);
    const ratio = window.devicePixelRatio;
    this.renderer.setPixelRatio(ratio);
    this.renderer.setSize(width, height, false);
    const buffer = this.renderer.getDrawingBufferSize(new three.Vector2());
    this.outlineRenderer?.setSize(buffer.x, buffer.y);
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
   * all clients, or `null` when rendering is suppressed.
   */
  getDefaultEnvironmentMap(): three.Texture | null {
    if (this.defaultEnvMap) {
      return this.defaultEnvMap;
    }
    if (!this.renderer) {
      return null;
    }
    const gen = new three.PMREMGenerator(this.renderer);
    const room = new RoomEnvironment();
    this.defaultEnvMap = gen.fromScene(room, ROOM_ENVIRONMENT_BLUR, 0.1, 100, {
      size: ROOM_ENVIRONMENT_SIZE,
    }).texture;
    // The room's geometries/materials and the generator's shaders/intermediate
    // targets are no longer needed once prefiltered.
    room.dispose();
    gen.dispose();
    return this.defaultEnvMap;
  }

  logRenderingStatsPeriodically() {
    const renderer = this.renderer;
    if (!renderer) {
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
      const {memory, programs} = renderer.info;
      stats_msg += `Render Stats: geos=${memory.geometries}, textures=${memory.textures}, programs=${programs ? programs.length : 'NA'}`;
      console.log(stats_msg);
    }, 3000);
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

  // Handle WebGL context loss and restore events.
  canvas.addEventListener('contextlost', (event: Event) => {
    event.preventDefault();
    setTimeout(() => {
      renderer.forceContextRestore();
    }, 3000);
  });
  return renderer;
}
