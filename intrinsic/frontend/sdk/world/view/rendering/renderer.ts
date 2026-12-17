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
 * @file Shared camera, environment orientation, and glTF export utilities for
 * the world viewer.
 */
import * as three from 'three';
import {GLTFExporter} from 'three/examples/jsm/exporters/GLTFExporter.js';

/** Default camera near plane distance. */
export const CAMERA_NEAR_PLANE = 0.1;
/** Default camera far plane distance. */
export const CAMERA_FAR_PLANE = 1000.0;
/**
 * Rotation from the y-up convention of equirectangular environment maps to the
 * z-up world. Rotates the map's +Y (sky) to +Z.
 */
export const ENVIRONMENT_ROTATION: Readonly<three.Euler> = new three.Euler(
  Math.PI / 2,
  0,
  0,
);

/**
 * Exports the scene to gltf format.
 */
export async function sceneToGlb(
  scene: three.Object3D,
  filename: string,
): Promise<File> {
  const exporter = new GLTFExporter();
  return new Promise((resolve, reject) => {
    exporter.parse(
      scene,
      (result: object | ArrayBuffer) => {
        // passing 'binary: true' should always generate an ArrayBuffer.
        resolve(new File([result as ArrayBuffer], filename));
      },
      (error: ErrorEvent) => {
        reject(error);
      },
      {binary: true, embedImages: true},
    );
  });
}
