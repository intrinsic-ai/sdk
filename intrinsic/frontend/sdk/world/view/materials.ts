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

import type {MaterialProperties} from '../model/material_properties';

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

/**
 * Extracts `MaterialProperties` from a standard three.js material (or the first
 * material in an array), returning `undefined` for unsupported material types.
 */
export function extractMaterialProperties(
  material: three.Material | three.Material[],
): MaterialProperties | undefined {
  const mat = Array.isArray(material) ? material[0] : material;
  if (!mat) return undefined;
  if (mat instanceof three.MeshStandardMaterial) {
    return {
      color: `#${mat.color.getHexString()}`,
      metalness: Number(mat.metalness.toFixed(2)),
      roughness: Number(mat.roughness.toFixed(2)),
      transmission:
        mat instanceof three.MeshPhysicalMaterial
          ? Number(mat.transmission.toFixed(2))
          : 0,
    };
  }
  if ('color' in mat && mat.color instanceof three.Color) {
    return {
      color: `#${mat.color.getHexString()}`,
      metalness: 0,
      roughness: 1,
      transmission: 0,
    };
  }
  return undefined;
}
