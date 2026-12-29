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
 * @file The ground grid of a world viewer.
 */
import * as three from 'three';
import {
  abs,
  color,
  float,
  fract,
  fwidth,
  max,
  min,
  positionWorld,
  smoothstep,
  uniform,
} from 'three/tsl';
import {MeshBasicNodeMaterial} from 'three/webgpu';

import * as colors from '../colors';

/** Color of the grid lines: a medium slate gray. */
const GRID_LINE_COLOR = new three.Color(0x5f6672);

/** Options for the ground grid of a world viewer (see `createGrid`). */
export class GroundGridOptions {
  /** Side length of the square grid, centered on the origin, in meters. */
  readonly size: number;
  /** Distance between the grid lines, in meters. */
  readonly spacing: number;

  /**
   * @param options Overrides of the defaults: a 10m x 10m grid with lines every
   *     25cm.
   * @throws If `size` or `spacing` isn't a positive, finite number.
   */
  constructor(options: Partial<GroundGridOptions> = {}) {
    this.size = options.size ?? 10;
    this.spacing = options.spacing ?? 0.25;
    // The grid shader divides by the spacing, so it must not be zero.
    for (const [name, value] of [
      ['size', this.size],
      ['spacing', this.spacing],
    ] as const) {
      if (!Number.isFinite(value) || value <= 0) {
        throw new Error(
          `GroundGridOptions: ${name} must be a positive number, got ${value}`,
        );
      }
    }
  }
}

// Passes each fragment's world position to the fragment shader, which draws the
// grid lines from it (so the lines stay fixed in the world, wherever the plane
// is drawn).
const GRID_VERTEX_SHADER = `
varying vec3 vWorldPosition;

void main() {
  vec4 worldPosition = modelMatrix * vec4(position, 1.0);
  vWorldPosition = worldPosition.xyz;
  gl_Position = projectionMatrix * viewMatrix * worldPosition;
}`;

// Draws anti-aliased grid lines, about 1px wide, on the ground plane (z = 0).
// For each pixel, it computes the distance to the nearest grid line in screen
// pixels and turns that into the line's coverage of the pixel (its opacity).
// The lines fade out where they get too dense to read, e.g. when seen from far
// away or at a grazing angle. See `createGrid` for the overall approach.
const GRID_FRAGMENT_SHADER = `
uniform vec3 uColor;
// Distance between the grid lines, in meters.
uniform float uSpacing;
varying vec3 vWorldPosition;

void main() {
  // Position in grid units: the lines are at the integer coordinates.
  vec2 coord = vWorldPosition.xy / uSpacing;

  // How many grid units this pixel spans along each axis (the screen-space
  // rate of change of coord). Dividing by it converts grid units to pixels,
  // which keeps the lines the same width on screen at any zoom or angle.
  vec2 derivative = fwidth(coord);

  // Distance to the nearest line along each axis, in pixels. fract(coord - 0.5)
  // - 0.5 is the signed offset from the nearest integer, in [-0.5, 0.5).
  vec2 grid = abs(fract(coord - 0.5) - 0.5) / derivative;
  // Distance to the nearest line in either direction.
  float line = min(grid.x, grid.y);

  // Fraction of the pixel covered by a 1px-wide line: 1 on the line, falling
  // linearly to 0 one pixel away. This ramp is the anti-aliasing: pixels that
  // the line only partially covers get partial opacity.
  float coverage = 1.0 - min(line / 1.0, 1.0);

  // Fades out the lines where they are too close together on screen, which
  // would otherwise blur into a solid sheet or moire patterns. Lines are fully
  // visible when at least 10px apart (derivative <= 0.1) and gone when ~3px
  // apart (derivative >= 0.35).
  float densityFade =
      1.0 - smoothstep(0.1, 0.35, max(derivative.x, derivative.y));

  // 0.45 is the lines' base opacity, which keeps them subtle against the scene.
  float alpha = coverage * 0.45 * densityFade;
  // Skips the blending for pixels with no visible line (most of the plane).
  if (alpha <= 0.001) discard;
  gl_FragColor = vec4(uColor, alpha);
  // ShaderMaterial doesn't apply the renderer's tone mapping and output color
  // space by default; these keep the grid consistent with the rest of the scene.
  #include <tonemapping_fragment>
  #include <colorspace_fragment>
}`;

/**
 * Creates the ground grid (see `GroundGridOptions`), with an axes helper
 * marking its origin.
 *
 * Pass `useNodeMaterial` when rendering with `WebGPURenderer`, which only
 * renders node materials: the grid is then drawn by a node material with the
 * same shading, written in TSL. Otherwise it's drawn by a WebGL
 * `ShaderMaterial`.
 *
 * The grid is a single transparent quad whose fragment shader draws the lines
 * procedurally: for each pixel, it computes the distance to the nearest line,
 * converts it to screen pixels with screen-space derivatives (`fwidth`), and
 * uses it as the line's anti-aliased coverage of the pixel. This is the
 * standard technique for rendering high-quality grids, used by the editor grids
 * of e.g. Blender, Unity, Unreal and Godot (see also Ben Golus's "The Best Darn
 * Grid Shader (Yet)").
 *
 * We do this instead of drawing three.js lines (e.g. `three.GridHelper` or
 * `three.LineSegments`) because WebGL draws lines as hard-edged 1px lines
 * (`linewidth` is ignored), which alias, shimmer when the camera moves, form
 * moire patterns in the distance and at grazing angles, and vary in weight
 * depending on where they fall on the pixel grid. The shader approach instead
 * gives:
 * - consistently thin, smooth lines at any zoom level or viewing angle;
 * - a fade-out where the lines get too dense, instead of moire patterns;
 * - a cheap, fixed cost (one quad), regardless of the number of lines.
 */
export function createGrid(
  options: GroundGridOptions,
  useNodeMaterial: boolean,
): three.Object3D {
  const grid = new three.Mesh(
    // Extends the plane by a fraction of the spacing, so that the lines at the
    // grid's edges are drawn in full.
    new three.PlaneGeometry(
      options.size + options.spacing * 0.02,
      options.size + options.spacing * 0.02,
    ),
    useNodeMaterial
      ? createGridNodeMaterial(options.spacing)
      : createGridShaderMaterial(options.spacing),
  );
  grid.name = 'grid';
  // Moves the grid up to avoid z-fighting with ground surfaces at z = 0.
  const DELTA_Z = 0.0001;
  grid.position.z = DELTA_Z;
  // The grid isn't a pickable part of the scene.
  grid.raycast = () => {};

  const axesHelper = new three.AxesHelper(1);
  axesHelper.setColors(colors.X_AXIS, colors.Y_AXIS, colors.Z_AXIS);
  // Avoids z-fighting with the grid.
  axesHelper.renderOrder = 1;
  grid.add(axesHelper);
  grid.updateMatrixWorld(true);
  return grid;
}

/**
 * Creates the WebGL material of the grid (see `GRID_FRAGMENT_SHADER`).
 *
 * TODO(b/601252765): Remove once the transition to `WebGPURenderer` is done.
 */
function createGridShaderMaterial(spacing: number): three.ShaderMaterial {
  return new three.ShaderMaterial({
    vertexShader: GRID_VERTEX_SHADER,
    fragmentShader: GRID_FRAGMENT_SHADER,
    uniforms: {
      'uColor': {value: GRID_LINE_COLOR},
      'uSpacing': {value: spacing},
    },
    transparent: true,
    depthWrite: false,
    side: three.DoubleSide,
  });
}

/**
 * Creates the node material of the grid, for `WebGPURenderer`. Draws the same
 * lines as `GRID_FRAGMENT_SHADER` (see there for the details), written in TSL.
 * Unlike the shader material, node materials apply the renderer's tone mapping
 * and output color space by themselves.
 */
function createGridNodeMaterial(spacing: number): three.Material {
  const material = new MeshBasicNodeMaterial({
    transparent: true,
    depthWrite: false,
    side: three.DoubleSide,
  });
  material.colorNode = color(GRID_LINE_COLOR);
  // Position in grid units: the lines are at the integer coordinates.
  const coord = positionWorld.xy.div(uniform(spacing));
  // How many grid units this pixel spans along each axis.
  const derivative = fwidth(coord);
  // Distance to the nearest line along each axis, in pixels.
  const grid = abs(fract(coord.sub(0.5)).sub(0.5)).div(derivative);
  // Fraction of the pixel covered by a 1px-wide line.
  const coverage = float(1).sub(min(min(grid.x, grid.y), 1));
  // Fades out the lines where they are too close together on screen.
  const densityFade = float(1).sub(
    smoothstep(0.1, 0.35, max(derivative.x, derivative.y)),
  );
  material.opacityNode = coverage.mul(0.45).mul(densityFade);
  // Skips the pixels with no visible line, like the shader's `discard`.
  material.alphaTest = 0.001;
  return material;
}

/** Releases the GPU resources of a grid created with `createGrid`. */
export function disposeGrid(grid: three.Object3D) {
  grid.traverse((object) => {
    if (object instanceof three.Mesh || object instanceof three.LineSegments) {
      object.geometry.dispose();
      const materials: three.Material[] = Array.isArray(object.material)
        ? object.material
        : [object.material];
      for (const material of materials) {
        material.dispose();
      }
    }
  });
}
