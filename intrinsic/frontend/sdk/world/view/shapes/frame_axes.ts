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
 * @file The helper that shows a frame as three axes.
 */
import * as three from 'three';

import {isMesh} from '../../utils/three_typechecks';
import * as colors from '../colors';
import * as materials from '../materials';
import {createCapsule} from './primitives';

const FRAME_AXIS_LENGTH = 0.04;

/**
 * A frame represented by three axes in red/x, green/y, blue/z.
 * Also adds a scaled up, invisible representation of each axis to make
 * click-picking of frames easier.
 */
export class FrameAxes extends three.Object3D {
  // A static instance that wraps a singleton of the actual GPU data that avoids re-instantiating GPU resources.
  private static readonly inst = FrameAxes.init();

  // FrameAxes should not be constructed directly, but instead created by cloning.
  private constructor() {
    super();
  }

  override clone(): this {
    const clone = super.clone();
    // Ensure material objects are unique.
    clone.traverse((n: three.Object3D) => {
      if (isMesh(n)) {
        if (Array.isArray(n.material)) {
          n.material = n.material.map((m) => m.clone());
        } else {
          n.material = n.material.clone();
        }
      }
    });
    return clone;
  }

  // Use separate init logic so that cloning doesn't re-create GPU resources in the constructor.
  private static init(): FrameAxes {
    const inst = new FrameAxes();
    const diameter = 0.05 * FRAME_AXIS_LENGTH;
    const red = createCapsule(FRAME_AXIS_LENGTH, diameter, colors.X_AXIS);
    const green = createCapsule(FRAME_AXIS_LENGTH, diameter, colors.Y_AXIS);
    const blue = createCapsule(FRAME_AXIS_LENGTH, diameter, colors.Z_AXIS);

    const pointAtX = new three.Vector3(1, 0, 0);
    red.lookAt(pointAtX);
    red.updateMatrixWorld(true);

    const pointAtY = new three.Vector3(0, 1, 0);
    green.lookAt(pointAtY);
    green.updateMatrixWorld(true);

    inst.add(red, green, blue);

    // Create the collision geometry
    const collX = createCapsule(FRAME_AXIS_LENGTH, diameter * 3, colors.X_AXIS);
    const collY = createCapsule(FRAME_AXIS_LENGTH, diameter * 3, colors.Y_AXIS);
    const collZ = createCapsule(FRAME_AXIS_LENGTH, diameter * 3, colors.Z_AXIS);
    collX.lookAt(pointAtX);
    collX.updateMatrixWorld(true);
    collY.lookAt(pointAtY);
    collY.updateMatrixWorld(true);
    collX.visible = false;
    collY.visible = false;
    collZ.visible = false;
    inst.add(collX, collY, collZ);
    return inst;
  }

  enableHighlight(enabled: boolean) {
    this.traverse((n: three.Object3D) => {
      if (isMesh(n) && n.material instanceof materials.IntrBasicMaterial) {
        n.material.enableHighlight(enabled);
      }
    });
  }

  enableDimming(disabled: boolean) {
    this.traverse((n: three.Object3D) => {
      if (isMesh(n) && n.material instanceof materials.IntrBasicMaterial) {
        n.material.enableDimming(disabled);
      }
    });
  }

  makeInvisible(enabled: boolean) {
    this.traverse((n: three.Object3D) => {
      if (isMesh(n) && n.material instanceof materials.IntrBasicMaterial) {
        n.material.makeInvisible(enabled);
      }
    });
  }

  isInvisible(): boolean {
    let invisible = false;
    this.traverse((n: three.Object3D) => {
      if (isMesh(n) && n.material instanceof materials.IntrBasicMaterial) {
        invisible ||= n.material.isInvisible();
      }
    });
    return invisible;
  }

  static create(): FrameAxes {
    // Cloning prevents allocating/uploading new vertex data to the GPU, but instead re-uses existing buffers.
    return FrameAxes.inst.clone();
  }
}
