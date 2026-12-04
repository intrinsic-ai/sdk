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
 * @file The shape that displays the margins of a mesh.
 */
import * as three from 'three';

import * as colors from '../colors';

class MarginMaterial extends three.LineBasicMaterial {
  shader?: three.ShaderLibShader;
  margin = 0;

  constructor(args: ConstructorParameters<typeof three.LineBasicMaterial>[0]) {
    super(args);
    this.onBeforeCompile = (shader: three.ShaderLibShader) => {
      this.patchShader(shader);
    };
  }

  setMargin(margin: number) {
    this.margin = margin;
    if (this.shader) {
      this.shader.uniforms['uMargin'].value = this.margin;
    }
  }

  // Patch the shader to avoid slowly recomputing the entire vertex buffer (host
  // side) every time we want to update the margin; instead simply let the gpu
  // do the extrusion. The idomatic way to extending materials in threejs
  // _appears_ to be string replacement of the templated shader:
  // https://threejs.org/docs/#api/en/materials/Material.onBeforeCompile
  private patchShader(shader: three.ShaderLibShader) {
    this.shader = shader;
    this.shader.uniforms['uMargin'] = {value: this.margin};

    // Append our margin uniform declaration
    this.shader.vertexShader = this.shader.vertexShader.replace(
      '#include <common>',
      ['#include <common>', 'uniform float uMargin;'].join('\n'),
    );

    // Because each line segment is a pair of points, we can use the vertex id
    // to conditionally extrude every other vertex along the normal by a
    // distance of <margin>.
    this.shader.vertexShader = this.shader.vertexShader.replace(
      '#include <begin_vertex>',
      [
        'vec3 transformed = (gl_VertexID % 2 == 1) ? vec3(position) + normal * max(uMargin, 0.0) : vec3(position);',
      ].join('\n'),
    );
  }
}

/**
 * Creates a mesh with extruded lines emanating from each triangle's barycenter.
 * @param mesh The mesh to show the margins of.
 */
export class MarginShape extends three.LineSegments {
  override material = new MarginMaterial({color: colors.PRIMARY_LIGHT});

  constructor(mesh: three.Mesh) {
    const margins = MarginShape.createMarginLines(mesh.geometry);
    super(margins);
  }

  private static createMarginLines(
    geometry: three.BufferGeometry,
  ): three.BufferGeometry {
    // After threejs r112, GL_TRIANGLES is the only supported topology.
    // Since we have triangles, make them un-indexed (i.e. no shared vertices)
    // and recompute the normals. This should give us flat shaded normals.
    const triangleSoup = geometry.toNonIndexed();
    triangleSoup.computeVertexNormals();
    const posAttr = triangleSoup.getAttribute('position');
    const normAttr = triangleSoup.getAttribute('normal');
    if (!posAttr || !normAttr || posAttr.count !== normAttr.count) {
      throw new Error('Invalid normals');
    }

    const barycenters: number[] = [];
    const normals: number[] = [];

    for (let i = 0; i < posAttr.count; i += 3) {
      // Compute the barycenter to extrude the line from
      const bary = new three.Vector3();
      bary.add(new three.Vector3().fromBufferAttribute(posAttr, i));
      bary.add(new three.Vector3().fromBufferAttribute(posAttr, i + 1));
      bary.add(new three.Vector3().fromBufferAttribute(posAttr, i + 2));
      bary.multiplyScalar(1 / 3);
      // Pick only the first normal as all three should be the same for each
      // triangle
      const normal = new three.Vector3().fromBufferAttribute(normAttr, i);
      // Place duplicate vertices at each barycenter, we will extrude the second
      // vertex of each pair.
      normals.push(normal.x, normal.y, normal.z, normal.x, normal.y, normal.z);
      barycenters.push(bary.x, bary.y, bary.z, bary.x, bary.y, bary.z);
    }

    const segments = new three.BufferGeometry();
    segments.setAttribute(
      'position',
      new three.BufferAttribute(new Float32Array(barycenters), 3),
    );
    segments.setAttribute(
      'normal',
      new three.BufferAttribute(new Float32Array(normals), 3),
    );

    return segments;
  }

  setMargin(margin: number) {
    this.material.setMargin(margin);
  }
}
