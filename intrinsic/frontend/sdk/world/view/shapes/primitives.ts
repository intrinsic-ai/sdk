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
 * @file Functions that create primitive shapes and geometries.
 */
import * as three from 'three';

import * as colors from '../colors';
import * as materials from '../materials';
import {createCircleSpriteMaterial} from '../materials';

/** Creates a grid with a axes helper marking it's origin. */
export function createGrid(size: number, divisions: number): three.Object3D {
  // NOTE: Threejs uses a right handed system, with Y point up and Z pointing
  // out of the screen.

  const gridHelper = new three.GridHelper(size, divisions);
  // Rotates the grid around X-axis to make it align with the ground plane.
  gridHelper.rotateX(Math.PI / 2);
  // Moves the grid up (along Y-axis) to avoid z-fighting with ground surface at
  // z = 0.
  const DELTA_Z = 0.0001;
  gridHelper.translateY(DELTA_Z);

  const axesHelper = new three.AxesHelper(1);
  axesHelper.setColors(colors.X_AXIS, colors.Y_AXIS, colors.Z_AXIS);
  // Rotates the axes clockwise by 90 deg. (i.e. negative) so that Z points up.
  axesHelper.rotateX(-Math.PI / 2);
  // Avoids z-fighting with the grid.
  axesHelper.renderOrder = 1;
  gridHelper.add(axesHelper);
  gridHelper.updateMatrixWorld(true);
  return gridHelper;
}

/**
 * Create an arrow with given spec.
 * @param baseLength The length of the rod of the arrow.
 * @param tipLength The length of the arrow-shaped tip.
 * @param width The diameter of the rod of the arrow.
 * @param material The material to apply to the arrow.
 */
export function createArrow(
  baseLength: number,
  tipLength: number,
  width: number,
  material: three.Material,
): three.Object3D;

/**
 * Create an arrow with given spec.
 * @param baseLength The length of the rod of the arrow.
 * @param tipLength The length of the arrow-shaped tip.
 * @param width The diameter of the rod of the arrow.
 * @param color The color of the arrow as a hex number.
 * @param alpha If not specified, object will be opaque, otherwise it means the
 *     opacity.
 */
export function createArrow(
  baseLength: number,
  tipLength: number,
  width: number,
  color: number | three.Color,
  alpha?: number,
): three.Object3D;

export function createArrow(
  baseLength: number,
  tipLength: number,
  width: number,
  colorOrMaterial: number | three.Color | three.Material,
  alpha?: number,
): three.Object3D {
  const arrow = new three.Object3D();
  const baseGeometry = new three.CylinderGeometry(
    0.5 * width,
    0.5 * width,
    baseLength,
    16,
  ).rotateX(Math.PI / 2);

  let material: three.Material;
  let color: number | three.Color;

  if (colorOrMaterial instanceof three.Material) {
    material = colorOrMaterial;
    color = (material as three.MeshBasicMaterial).color ?? new three.Color();
  } else {
    color = colorOrMaterial;
    material = new three.MeshBasicMaterial({
      color,
      transparent: true,
      opacity: alpha ?? 1,
      toneMapped: false,
      depthTest: false,
    });
  }

  const base = new three.Mesh(baseGeometry, material);
  const tipGeometry = new three.CylinderGeometry(
    0,
    2 * width,
    tipLength,
    12,
  ).rotateX(Math.PI / 2);
  const tip = new three.Mesh(tipGeometry, material);
  const roundStartPoint = createSphere(
    2 * width,
    new three.MeshBasicMaterial({
      color,
      toneMapped: false,
    }),
  );
  base.translateZ(baseLength / 2);
  arrow.add(base);
  tip.translateZ(baseLength);
  tip.renderOrder = Infinity;
  arrow.add(tip);
  roundStartPoint.renderOrder = Infinity;
  arrow.add(roundStartPoint);

  arrow.updateMatrixWorld(true);
  return arrow;
}

/**
 * Create a hemisphere with given spec.
 * @param radius The radius of the sphere.
 *
 */
export function createHemisphere(radius: number): three.Mesh {
  const geom = new three.SphereGeometry(
    radius,
    32,
    32,
    0,
    Math.PI * 2,
    0,
    Math.PI / 2,
  );
  const mat = new three.MeshBasicMaterial({
    color: colors.PRIMARY_LIGHT,
    transparent: true,
    opacity: 0.5,
    side: three.DoubleSide,
    toneMapped: false,
  });
  return new three.Mesh(geom, mat);
}

/**
 * Non-default settings for creating a three.SphereGeometry.
 */
export interface SphereGeometryOptions {
  widthSegments?: number;
  heightSegments?: number;
  phiStart?: number;
  phiLength?: number;
  thetaStart?: number;
  thetaLength?: number;
}

/**
 * Create a ellipsoid with given spec.
 * @param radii The radii of the ellipsoid.
 * @param material The optional material applied to the mesh.
 * @param geometryOptions The optional sphere geometry parameters applied to the
 * mesh.
 */
export function createEllipsoid(
  radii: three.Vector3,
  material?: three.Material,
  geometryOptions?: SphereGeometryOptions,
): three.Mesh {
  const geometry = new three.SphereGeometry(
    /*radius=*/ 1.0,
    geometryOptions?.widthSegments ?? 32,
    geometryOptions?.heightSegments ?? 32,
    geometryOptions?.phiStart ?? 0,
    geometryOptions?.phiLength ?? Math.PI * 2,
    geometryOptions?.thetaStart ?? 0,
    geometryOptions?.thetaLength ?? Math.PI * 2,
  );
  geometry.scale(radii.x, radii.y, radii.z);
  return new three.Mesh(geometry, material);
}

/**
 * Create a sphere with given spec.
 * @param radius The radius of the sphere.
 * @param material The optional material applied to the mesh.
 * @param geometryOptions The optional sphere geometry parameters applied to the
 * mesh.
 */
export function createSphere(
  radius: number,
  material?: three.Material,
  geometryOptions?: SphereGeometryOptions,
): three.Mesh {
  return createEllipsoid(
    new three.Vector3(radius, radius, radius),
    material,
    geometryOptions,
  );
}

/**
 * Create a cylinder (centered at the origin) with given spec.
 * @param radius The radius of the sphere.
 * @param length The length of the cylinder.
 * @param material The optional material applied to the mesh.
 */
export function createCylinder(
  radius: number,
  length: number,
  material?: three.Material,
): three.Mesh {
  // Convert from one "up" convention to the one used in the geo service
  const quat = new three.Quaternion().setFromUnitVectors(
    new three.Vector3(0, 1, 0),
    new three.Vector3(0, 0, 1),
  );
  const geometry = new three.CylinderGeometry(
    radius,
    radius,
    length,
    64,
    1,
  ).applyQuaternion(quat);
  return new three.Mesh(geometry, material);
}

/**
 * Create a cylinder (centered at the origin) with given spec.
 * @param dimensions Vector containing the desired dimensions fo the box.
 * @param material The optional material applied to the mesh.
 */
export function createBox(
  dimensions: three.Vector3,
  material?: three.Material,
): three.Mesh {
  const geometry = new three.BoxGeometry(
    dimensions.x,
    dimensions.y,
    dimensions.z,
  );
  return new three.Mesh(geometry, material);
}

/**
 * Create a ring geometry with given spec.
 * @param radius The radius of the ring.
 * @param segments The number of segments in the ring.
 */
export function createRingGeometry(
  radius: number,
  segments: number,
): three.BufferGeometry {
  const geometry = new three.BufferGeometry();
  const vertices = [];
  const theta = (2 * Math.PI) / segments;
  for (let i = 0; i < segments; i++) {
    const x = radius * Math.cos(i * theta);
    const y = radius * Math.sin(i * theta);
    const z = 0;
    vertices.push(x, y, z);
  }
  geometry.setAttribute(
    'position',
    new three.Float32BufferAttribute(vertices, 3),
  );
  return geometry;
}

/**
 * Creates a frustum BufferGeometry given the frustum parameters.
 * The frustum is centered at the origin and extends along the positive Z axis.
 * @param minZ The minimum Z distance of the frustum.
 * @param maxZ The maximum Z distance of the frustum.
 * @param xAngle The x axis field of view angle of the frustum in radians.
 * @param yAngle The y axis field of view angle of the frustum in radians.
 */
export function frustumBufferGeometry(
  minZ: number,
  maxZ: number,
  xAngle: number,
  yAngle: number,
): three.BufferGeometry {
  const tanX = Math.tan(xAngle * 0.5);
  const tanY = Math.tan(yAngle * 0.5);
  const minX = minZ * tanX;
  const maxX = maxZ * tanX;
  const minY = minZ * tanY;
  const maxY = maxZ * tanY;
  const vertices = new Float32Array([
    // Min plane
    -minX,
    -minY,
    minZ,
    minX,
    -minY,
    minZ,
    minX,
    minY,
    minZ,
    -minX,
    minY,
    minZ,
    // Max plane
    -maxX,
    -maxY,
    maxZ,
    maxX,
    -maxY,
    maxZ,
    maxX,
    maxY,
    maxZ,
    -maxX,
    maxY,
    maxZ,
  ]);
  const indices = new Uint16Array([
    // MinZ face
    0, 1, 2, 0, 2, 3,
    // MaxZ face
    4, 7, 6, 4, 6, 5,
    // Sides
    0, 1, 5, 0, 5, 4, 1, 2, 6, 1, 6, 5, 2, 3, 7, 2, 7, 6, 3, 0, 4, 3, 4, 7,
  ]);
  const frustumGeometry = new three.BufferGeometry();
  frustumGeometry.setIndex(new three.BufferAttribute(indices, 1));
  frustumGeometry.setAttribute(
    'position',
    new three.BufferAttribute(vertices, 3),
  );
  frustumGeometry.computeVertexNormals();
  return frustumGeometry;
}

/**
 * Create a capsule with given spec. The capsule's central axis is aligned with the z Axis.
 * @param length The length of the rod of the capsule.
 * @param diameter The diameter of the rod of the capsule.
 * @param color The color of the capsule as a threejs Color object.
 * @param alpha If not specified, object will be opaque, otherwise it means
 *     the opacity.
 */
export function createCapsule(
  length: number,
  diameter: number,
  color: three.Color,
  alpha?: number,
): three.Object3D {
  const capsule = new three.Object3D();
  const baseGeometry = new three.CapsuleGeometry(
    0.5 * diameter,
    length,
    6,
    16,
  ).rotateX(Math.PI / 2);
  const material = new materials.IntrBasicMaterial({
    color,
    transparent: !!alpha,
    opacity: alpha ?? 1,
    toneMapped: false,
  });
  const base = new three.Mesh(baseGeometry, material);
  base.translateZ(length / 2);
  capsule.add(base);
  capsule.updateMatrixWorld(true);
  return capsule;
}

/**
 * Create a torus object formed by 4 subobjects of the geometry type torus
 * occupying PI/2 of the circumference. Subobjects will alternate between full
 * opacity and an alternating opacity value passed in as input. To indicate
 * the rotation direction, there is 2 arrows in opposite sides of the circle.
 * @param radius The diameter of the torus.
 * @param width The diameter of the cylinder.
 * @param color The color of the torus as a hex number.
 * @param alpha If not specified, object will be opaque, otherwise it means
 *     the opacity.
 * @param alternateAlpha If specified, alternate rings will have this opacity
 *     value instead
 * @param toneMapped Whether to render the object with the scene's default
 *     color scheme if true or with a flat shading if false
 */
export function createPartialRotationRing(
  radius: number,
  width: number,
  color: number | three.Color,
  alpha?: number,
  alternateAlpha?: number,
  toneMapped?: boolean,
): three.Object3D {
  const rotRing = new three.Object3D();
  const ringGeo1 = new three.TorusGeometry(
    0.5 * radius,
    0.5 * width,
    16,
    32,
    Math.PI / 2,
  );
  const ringGeo2 = ringGeo1.clone().rotateZ(Math.PI / 2);
  const ringGeo3 = ringGeo2.clone().rotateZ(Math.PI / 2);
  const ringGeo4 = ringGeo3.clone().rotateZ(Math.PI / 2);

  const material = new three.MeshBasicMaterial({
    color,
    transparent: !!alpha,
    opacity: alpha ?? 1,
    toneMapped,
    depthTest: false,
  });
  // Avoid z-fighting by disabling depth for the ring
  const alternateRingMaterial = material.clone();
  alternateRingMaterial.setValues({
    opacity: alternateAlpha ?? 1,
  });
  const ring1 = new three.Mesh(ringGeo1, material);
  const ring2 = new three.Mesh(ringGeo2, alternateRingMaterial);
  const ring3 = new three.Mesh(ringGeo3, material);
  const ring4 = new three.Mesh(ringGeo4, alternateRingMaterial);
  const originPoint = createSphere(2 * width, material);
  const arrowGeometry = new three.CylinderGeometry(0, 2 * width, 5 * width, 32);
  const arrow1 = new three.Mesh(arrowGeometry, material).rotateZ(Math.PI / 2);
  arrow1.translateX(radius / 2);
  arrow1.renderOrder = Infinity;
  const arrow2 = new three.Mesh(arrowGeometry, material).rotateZ(-Math.PI / 2);
  arrow2.translateX(radius / 2);
  arrow2.renderOrder = Infinity;

  rotRing.add(arrow1);
  rotRing.add(arrow2);
  rotRing.add(ring1);
  rotRing.add(ring2);
  rotRing.add(ring3);
  rotRing.add(ring4);
  rotRing.add(originPoint);
  rotRing.updateMatrixWorld(true);
  return rotRing;
}

/**
 * Create a line with a circle handle at start at end points.
 * @param startPoint 3d world space location where the line starts.
 * @param endPoint 3d world space location where the line ends.
 * @param color Color of line and handles as a hex number.
 * @param lineWidth Width of the line in pixels.
 * @param handleScale Scale of the handles. These are created as threejs
 *     sprites
 * which have a default size of 1.0.
 * @returns threejs objects for line, start point sprite, and end point sprite.
 */
export function createLineWithHandles(
  startPoint: three.Vector3,
  endPoint: three.Vector3,
  color: number,
  lineWidth: number,
  handleScale: number,
): [three.Line, three.Sprite, three.Sprite] {
  const colorObj = new three.Color(color);
  const lineGeometry = new three.BufferGeometry().setFromPoints([
    startPoint,
    endPoint,
  ]);
  const lineMaterial = new three.LineBasicMaterial({
    color: colorObj,
    linewidth: lineWidth,
    depthTest: false,
    depthWrite: true,
    toneMapped: false,
  });

  const line = new three.Line(lineGeometry, lineMaterial);
  const startHandle = new three.Sprite(
    createCircleSpriteMaterial(colorObj, undefined, false, false, false),
  );
  startHandle.scale.setScalar(handleScale);
  const endHandle = new three.Sprite(
    createCircleSpriteMaterial(colorObj, undefined, false, false, false),
  );
  endHandle.scale.setScalar(handleScale);

  line.renderOrder = Infinity;
  line.add(startHandle);
  line.add(endHandle);

  return [line, startHandle, endHandle];
}

/**
 * Create two opposite facing lines with given spec.
 * @param length The length of the rod of the lines.
 * @param width The diameter of the rod of the lines.
 * @param alpha If not specified, object will be opaque, otherwise it means
 *     the opacity.
 */
export function createOppositeLines(
  length: number,
  width: number,
  alpha?: number,
): three.Object3D {
  const lineGroup = new three.Object3D();
  const lineGeometry1 = new three.CylinderGeometry(
    0.5 * width,
    0.5 * width,
    length,
    16,
  ).rotateX(Math.PI / 2);
  const lineGeometry2 = new three.CylinderGeometry(
    0.5 * width,
    0.5 * width,
    -length,
    16,
  ).rotateX(Math.PI / 2);
  const lineMaterial = new three.MeshBasicMaterial({
    transparent: !!alpha,
    opacity: alpha ?? 1,
    depthTest: false,
    toneMapped: false,
  });

  const line1 = new three.Mesh(lineGeometry1, lineMaterial);
  line1.translateZ(length / 2);
  const line2 = new three.Mesh(lineGeometry2, lineMaterial);
  line2.translateZ(-length / 2);

  lineGroup.add(line1);
  lineGroup.add(line2);

  return lineGroup;
}
