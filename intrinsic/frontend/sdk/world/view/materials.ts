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
 * @file Utility functions to create some threejs materials
 */
import * as three from 'three';

import * as colors from './colors';

/**
 * Creates a texture with a colored, outlined circle.
 * The texture is light gray with a darker outline.
 * @param size Size of the canvas used for the sprite texture.
 * @returns texture Created threejs Texture
 */
export function createReachabilityPointTexture(size: number) {
  const canvas = document.createElement('canvas');
  canvas.width = size;
  canvas.height = size;

  const context = canvas.getContext('2d');
  if (context !== null) {
    context.beginPath();
    // Fill the center of the circle with very light gray
    context.arc(
      canvas.width * 0.5,
      canvas.width * 0.5,
      canvas.width * 0.5,
      0,
      2 * Math.PI,
    );
    context.closePath();
    context.fillStyle = `rgb(
      230,
      230,
      230)`;

    context.fill();

    // Draw darker, thick outline.
    const outlineWidth = 3;
    context.lineWidth = outlineWidth;
    context.strokeStyle = `rgb(
      64,
      64,
      64)`;
    context.beginPath();
    context.arc(
      canvas.width * 0.5,
      canvas.width * 0.5,
      canvas.width * 0.5 - outlineWidth * 0.5,
      0,
      2 * Math.PI,
    );
    context.stroke();
  }

  return new three.CanvasTexture(canvas);
}

/**
 * Texture to which we can write text using ABCDiatype font
 * Text can be updated after initial creation.
 */
export class TextDisplayTexture extends three.CanvasTexture {
  constructor() {
    const canvas = document.createElement('canvas');
    canvas.width = 64;
    canvas.height = 64;
    super(canvas);
    return this;
  }

  update(newText: string) {
    const context = this.image.getContext('2d');
    if (!context) {
      return;
    }
    context.clearRect(0, 0, this.image.width, this.image.height);
    context.fillStyle = colors.PRIMARY_LIGHT.getStyle(); //new three.Color(0x000000).getStyle();
    context.beginPath();
    context.roundRect(0, 18, 64, 26, 4);
    context.fill();
    context.fillStyle = `rgb(
    255,
    255,
    255)`;
    context.font = '16px ABCDiatype';
    context.fillText(newText, 10, 36);
  }
}

/**
 * Font families providing Material Symbols, in order of preference. These match
 * the families registered in
 * google3/intrinsic/frontend/shared/components/styles/_icons.scss: the CDN
 * subset first, then the locally served full font used as offline fallback.
 */
const MATERIAL_SYMBOLS_FONT_FAMILIES = [
  'Material Symbols Outlined',
  'Material Symbols Outlined Local',
];

/**
 * Returns the first Material Symbols font family that has a loaded font face,
 * or null if none is loaded yet.
 *
 * Note that `document.fonts.check()` cannot be used for this since it returns
 * true for families without any registered font face, which would lead to the
 * icon name being rendered as plain text in a fallback font.
 */
function findLoadedMaterialSymbolsFontFamily(): string | null {
  const loadedFamilies = new Set<string>();
  document.fonts.forEach((face) => {
    if (face.status === 'loaded') {
      loadedFamilies.add(face.family.replace(/^["']|["']$/g, ''));
    }
  });
  return (
    MATERIAL_SYMBOLS_FONT_FAMILIES.find((family) =>
      loadedFamilies.has(family),
    ) ?? null
  );
}

/**
 * Creates a texture with a colored circle and a mat-icon image.
 * @param size Size of the canvas used for the sprite texture.
 * @param matIconName Name of the material icon. e.g. 'mat-icon-close'
 * @returns texture Created threejs Texture, or null if the icon font is not
 *     loaded yet.
 */
export function createMaterialIconTexture(
  size: number,
  matIconName: string,
  options?: {
    backgroundStyle?: string | CanvasGradient | CanvasPattern;
    iconColor?: string | CanvasGradient | CanvasPattern;
    fontSize?: number;
  },
): three.CanvasTexture | null {
  const fontFamily = findLoadedMaterialSymbolsFontFamily();
  if (fontFamily === null) {
    return null;
  }
  const fontSize = options?.fontSize ?? size;
  const fontStyle = `${fontSize}px '${fontFamily}'`;
  const canvas = document.createElement('canvas');
  canvas.width = size;
  canvas.height = size;

  const context = canvas.getContext('2d');
  if (context !== null) {
    context.beginPath();
    // Fill the center of the circle with very light gray
    context.arc(
      canvas.width * 0.5,
      canvas.width * 0.5,
      canvas.width * 0.5,
      0,
      2 * Math.PI,
    );
    context.closePath();
    context.fillStyle =
      options?.backgroundStyle ??
      `rgb(
      230,
      230,
      230)`;

    context.fill();

    // Draw darker, thick checkmark.
    context.fillStyle =
      options?.iconColor ??
      `rgb(
      32,
      32,
      32)`;
    context.font = fontStyle;
    context.fillText(matIconName, (size - fontSize) / 2, (fontSize + size) / 2);
  }

  return new three.CanvasTexture(canvas);
}

/**
 * Creates a sprite material with a colored circle.
 * @param color Color of the material to create.
 * @returns material Created threejs SpriteMaterial
 */
export function createCircleSpriteMaterial(
  color: three.Color,
  label?: string,
  toneMapped = false,
  depthTest = true,
  sizeAttenuation = true,
) {
  const size = 64;
  const canvas = document.createElement('canvas');
  canvas.width = size;
  canvas.height = size;

  const context = canvas.getContext('2d');
  if (context !== null) {
    context.beginPath();
    // Size and position of the control points are proportional to size
    context.arc(
      canvas.width * 0.5,
      canvas.width * 0.5,
      canvas.width * 0.5,
      0,
      2 * Math.PI,
    );
    context.closePath();
    context.fillStyle = color.getStyle();
    context.fill();
    if (label) {
      context.font = '48px ABCDiatype';
      context.fillStyle = new three.Color(0xffffff).getStyle();
      context.fillText(label, 18, 48);
    }
  }

  const texture = new three.CanvasTexture(canvas);
  const material = new three.SpriteMaterial({
    map: texture,
    toneMapped,
    depthTest,
    sizeAttenuation,
  });
  return material;
}

// Three.js r134's GLTFLoader uses a custom, unexported material type.  We
// detect it so we can coerce it to a standard physical material;
interface CustomSpecGlossMat {
  color: three.Color;
  glossiness: number;
  glossinessMap: three.Texture | null;
  specular: three.Color;
  specularMap: three.Texture | null;
}

// Bespoke properties defined in GLTFMeshStandardSGMaterial
function isCustomSpecGlossMat(mat: object): mat is CustomSpecGlossMat {
  if (
    'glossiness' in mat &&
    'glossinessMap' in mat &&
    'specular' in mat &&
    'specularMap' in mat
  ) {
    return true;
  }
  return false;
}

interface IntrMaterial {
  enableDiffHighlight: (enabled: boolean) => void;
  enableHighlight: (enabled: boolean) => void;
  enableDimming: (enabled: boolean) => void;
  makeInvisible: (enabled: boolean) => void;
}

// The effects below use three.js material properties instead of custom shaders
// (or patching three.js's shaders), so that they work with any renderer.

/** How strongly a highlight color tints a material. */
const HIGHLIGHT_STRENGTH = 0.1;
/** How strongly a highlight color tints a points material. */
const POINTS_HIGHLIGHT_STRENGTH = 0.3;
/** The factor by which dimming darkens a material's light. */
const DIMMING_FACTOR = 0.25;

/**
 * Creates a custom mesh standard material that also supports a "highlighted" state.
 */
export class IntrVisualMaterial
  extends three.MeshPhysicalMaterial
  implements IntrMaterial
{
  private selectionHighlighted = false;
  private diffHighlighted = false;
  private colorHighlighted: three.Color | false = false;
  private dimmed = false;
  // The material's own values, which the highlight and dimming are applied on
  // top of.
  private readonly baseEmissive = new three.Color();
  private baseEmissiveIntensity = 1;
  private baseEnvMapIntensity = 1;

  constructor(parameters?: three.MeshPhysicalMaterialParameters) {
    super(parameters);
    this.captureBaseValues();
  }

  // We override copy to handle common materials generated by the GLTF loader.
  override copy(source: three.Material): this {
    if (source instanceof three.MeshPhysicalMaterial) {
      super.copy(source);
    } else if (source instanceof three.MeshStandardMaterial) {
      // gross hack because our version of threejs's MeshStandardMaterial
      // doesn't play well with MeshPhysicalMaterial's copy method, despite
      // being the parent class.  This calls the grandparent class's copy
      // method.
      three.MeshStandardMaterial.prototype.copy.call(this, source);
      if (isCustomSpecGlossMat(source)) {
        this.metalness = 0;
        this.roughness = 1 - source.glossiness;
        // Don't attempt to handle glossinessMap as it's non-trivial
        this.specularColor = source.specular;
        this.specularColorMap = source.specularMap;
      }
    } else if (source instanceof three.MeshBasicMaterial) {
      this.color.copy(source.color);
      this.map = source.map;
    }

    // The copied values replace the material's own values. The effects aren't
    // copied, so a copy of an IntrVisualMaterial gets its own values without
    // the effects.
    if (source instanceof IntrVisualMaterial) {
      this.baseEmissive.copy(source.baseEmissive);
      this.baseEmissiveIntensity = source.baseEmissiveIntensity;
      this.baseEnvMapIntensity = source.baseEnvMapIntensity;
    } else {
      this.captureBaseValues();
    }
    this.applyLightEffects();
    return this;
  }

  /** Takes the current emissive and environment light as the own values. */
  private captureBaseValues() {
    this.baseEmissive.copy(this.emissive);
    this.baseEmissiveIntensity = this.emissiveIntensity;
    this.baseEnvMapIntensity = this.envMapIntensity;
  }

  private getHighlightColor(): three.Color {
    const color = new three.Color(0, 0, 0);
    if (this.colorHighlighted instanceof three.Color) {
      color.copy(this.colorHighlighted);
    } else if (this.selectionHighlighted) {
      color.copy(colors.PRIMARY_LIGHT);
    } else if (this.diffHighlighted) {
      color.copy(colors.OVERLAY_DIFF.clone().multiplyScalar(0.5));
    }
    return color;
  }

  /**
   * Applies the highlight (as emitted light) and the dimming (by scaling the
   * environment and emitted light) on top of the material's own values.
   */
  private applyLightEffects() {
    const dimming = this.dimmed ? DIMMING_FACTOR : 1;
    this.emissive
      .copy(this.baseEmissive)
      .add(this.getHighlightColor().multiplyScalar(HIGHLIGHT_STRENGTH));
    this.emissiveIntensity = this.baseEmissiveIntensity * dimming;
    this.envMapIntensity = this.baseEnvMapIntensity * dimming;
  }

  enableDiffHighlight(enabled: boolean) {
    this.diffHighlighted = enabled;
    this.applyLightEffects();
  }

  enableHighlight(enabled: boolean) {
    this.selectionHighlighted = enabled;
    this.applyLightEffects();
  }

  enableColorHighlight(enabled: three.Color | false) {
    this.colorHighlighted = enabled;
    this.applyLightEffects();
  }

  enableDimming(enabled: boolean) {
    this.dimmed = enabled;
    this.applyLightEffects();
  }

  isInvisible(): boolean {
    return !this.visible;
  }

  makeInvisible(enabled: boolean) {
    // Hides only the meshes with this material, not their children (unlike
    // `Object3D.visible`).
    this.visible = !enabled;
  }
}

/**
 * Creates a custom mesh basic material that also supports a "highlighted" state.
 */
export class IntrBasicMaterial
  extends three.MeshBasicMaterial
  implements IntrMaterial
{
  private selectionHighlighted = false;
  private diffHighlighted = false;
  private dimmed = false;
  // The material's own color, which the highlight and dimming are applied on
  // top of.
  private readonly baseColor = new three.Color();

  constructor(parameters?: three.MeshBasicMaterialParameters) {
    super(parameters);
    this.baseColor.copy(this.color);
  }

  override copy(source: three.MeshBasicMaterial): this {
    super.copy(source);
    // The effects aren't copied, so a copy of an IntrBasicMaterial gets its
    // own values without the effects.
    if (source instanceof IntrBasicMaterial) {
      this.baseColor.copy(source.baseColor);
    } else {
      this.baseColor.copy(this.color);
    }
    this.applyColorEffects();
    return this;
  }

  private getHighlightColor(): three.Color {
    const color = new three.Color(0, 0, 0);
    if (this.selectionHighlighted) {
      color.copy(colors.PRIMARY_LIGHT);
    } else if (this.diffHighlighted) {
      color.copy(colors.OVERLAY_DIFF.clone().multiplyScalar(0.2));
    }
    return color;
  }

  /**
   * Applies the highlight (as an added color) and the dimming (by scaling the
   * color) on top of the material's own color.
   */
  private applyColorEffects() {
    this.color
      .copy(this.baseColor)
      .add(this.getHighlightColor().multiplyScalar(HIGHLIGHT_STRENGTH))
      .multiplyScalar(this.dimmed ? DIMMING_FACTOR : 1);
  }

  makeInvisible(enabled: boolean) {
    // Hides only the meshes with this material, not their children (unlike
    // `Object3D.visible`).
    this.visible = !enabled;
  }

  isInvisible(): boolean {
    return !this.visible;
  }

  enableDiffHighlight(enabled: boolean) {
    this.diffHighlighted = enabled;
    this.applyColorEffects();
  }

  enableHighlight(enabled: boolean) {
    this.selectionHighlighted = enabled;
    this.applyColorEffects();
  }

  enableDimming(enabled: boolean) {
    this.dimmed = enabled;
    this.applyColorEffects();
  }
}

/**
 * Creates a custom points material that also supports a "highlighted" state.
 */
export class IntrVisualPointsMaterial extends three.PointsMaterial {
  override size = 1;
  override vertexColors = true;
  override sizeAttenuation = false;

  /**
   * Tints the points with the highlight color. (The color multiplies the
   * points' vertex colors.)
   */
  enableHighlight(enabled: boolean) {
    this.color.set(0xffffff);
    if (enabled) {
      this.color.lerp(colors.PRIMARY_LIGHT, POINTS_HIGHLIGHT_STRENGTH);
    }
  }
}

/**
 * Material that uses a shader to deform a geometry to spherical coordinates
 * in order to create a spherical section.
 * Call setTheta to set the extend of the deformation, from 0 to 2PI degrees.
 * @param radius Radius of the deformation sphere.
 * @param firstConeVertexId Any vertex IDs >= this value will not be transformed
 * and forced to the local origin.
 */
export class SphericalDeformerMaterial extends three.MeshBasicMaterial {
  shader?: three.ShaderLibShader;
  theta = 0.0;
  linewidth = 3;
  setTheta(theta: number) {
    this.theta = theta;
    if (this.shader) {
      this.shader.uniforms['theta'].value = this.theta;
    }
  }
  constructor(
    args: three.MeshBasicMaterialParameters & {linewidth?: number},
    radius: number,
    firstConeVertexId: number,
  ) {
    const {linewidth, ...meshBasicArgs} = args;
    super(meshBasicArgs);
    if (linewidth !== undefined) {
      this.linewidth = linewidth;
    }
    this.onBeforeCompile = (shader: three.ShaderLibShader) => {
      // Patch the shader to avoid slowly recomputing the entire vertex buffer (host
      // side) every time we want to update the cone angle; See:
      // https://threejs.org/docs/#api/en/materials/Material.onBeforeCompile

      this.shader = shader;
      this.shader.uniforms['radius'] = {value: radius};
      this.shader.uniforms['firstConeVertexId'] = {
        value: firstConeVertexId,
      };
      this.shader.uniforms['theta'] = {
        value: this.theta,
      };

      // Append our margin uniform declaration
      this.shader.vertexShader = this.shader.vertexShader.replace(
        '#include <common>',
        [
          '#include <common>',
          'uniform float theta;',
          'uniform float radius;',
          'uniform int firstConeVertexId;',
          'vec3 toPolar(in vec3 position)',
          '{',
          '   vec3 pos = vec3(position.x + 0.5, position.y + 0.5, position.z);',
          '   float lon=PI * 2.0 * pos.x;',
          '   float lat=(pos.y * theta) - (PI * 0.5);',
          '   float x = radius * cos(lat) * cos(lon);',
          '   float y = radius * cos(lat) * sin(lon);',
          '   float z = radius * sin(lat);',
          '   return vec3(x, y, z);',
          '}',
        ].join('\n'),
      );

      this.shader.vertexShader = this.shader.vertexShader.replace(
        '#include <begin_vertex>',
        [
          'float sphericalPosScale = clamp(float(firstConeVertexId - gl_VertexID), 0.0, 1.0);',
          'vec3 transformed = toPolar(position) * sphericalPosScale;',
        ].join('\n'),
      );
    };
    this.needsUpdate = true;
  }
}
