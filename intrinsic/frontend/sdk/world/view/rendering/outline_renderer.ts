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

import * as colors from '../colors';

/** Layers for use in OutlineRenderer. Layers control what objects get rendered */
export enum RenderLayers {
  NO_OUTLINE = 0,
  OUTLINE = 1,
}

const EDGE_KERNEL_VERTEX_SHADER = `
varying vec2 vUv;

void main() {
  vUv = uv;
  gl_Position = vec4( position, 1.0 );
}`;

// A simpler modified sobel-ish shader that sums the total neighboring pixels
// that don't match the center of the kernel; rather than computing a gradient.
const EDGE_KERNEL_FRAGMENT_SHADER = `
uniform sampler2D tDepth;
uniform vec3 uOutlineColor;
varying vec2 vUv;
out vec4 pc_FragColor;

void main() {
  vec2 invSize = 1.0 / vec2(textureSize(tDepth, 0));
  vec2 texelCoord = vec2(gl_FragCoord.xy);

  // Use texture2D instead of texelFetch for get sampler wrapping support
  float center = texture2D(tDepth, texelCoord * invSize).r;

  // get the center of the kernel
  float ref = float(center == 1.0);

  // A very naive 3x3 image kernel. Larger kernels should be smarter
  int edge = 0;
  for (int i=-1; i <= 1; i++) {
    for (int j=-1; j <= 1; j++) {
      float texel = texture2D(tDepth, (texelCoord + vec2(i, j)) * invSize).r;
      // sum the texels that don't match
      edge += int(floor(texel) != ref);
    }
  }

  float fill = float(center < 1.0);
  pc_FragColor = vec4(uOutlineColor, float(edge) * 0.25 + fill * 0.125);
}`;

type CompositeMaterialProperties = three.MeshBasicMaterialParameters & {
  depthMap: three.Texture;
};

class CompositeMaterial extends three.MeshBasicMaterial {
  depthMap: three.Texture;

  constructor(args: CompositeMaterialProperties) {
    const {depthMap, ...baseArgs} = args;
    super(baseArgs);
    this.depthMap = depthMap;
  }

  override onBeforeCompile(shader: three.ShaderLibShader) {
    shader.uniforms['tDepth'] = {value: this.depthMap};

    shader.fragmentShader = shader.fragmentShader.replace(
      '#include <common>',
      ['#include <common>', 'uniform sampler2D tDepth;'].join('\n'),
    );

    shader.fragmentShader = shader.fragmentShader.replace(
      '#include <opaque_fragment>',
      [
        '#include <opaque_fragment>',
        'gl_FragDepth = texelFetch(tDepth, ivec2(gl_FragCoord.xy), 0).r;',
      ].join('\n'),
    );
  }
}

/**
 * Renders a scene with outlines around the objects in the `OUTLINE` render
 * layer, using a fast custom outline shader.
 */
export class OutlineRenderer {
  private readonly target: three.WebGLRenderTarget;
  private readonly outlineScene = new three.Scene();
  private readonly copyScene = new three.Scene();
  private readonly orthoCamera = new three.OrthographicCamera(
    -1,
    1,
    1,
    -1,
    0,
    1,
  );

  constructor(private readonly renderer: three.WebGLRenderer) {
    const size = renderer.getDrawingBufferSize(new three.Vector2());
    this.target = createRenderTarget(size.x, size.y);
    const depthTexture = this.target.depthTexture;
    if (!depthTexture) {
      throw new Error('OutlineRenderer: target.depthTexture is null');
    }

    const outlineMaterial = new three.ShaderMaterial({
      vertexShader: EDGE_KERNEL_VERTEX_SHADER,
      fragmentShader: EDGE_KERNEL_FRAGMENT_SHADER,
      uniforms: {
        'tDepth': {value: depthTexture},
        'uOutlineColor': {value: colors.PRIMARY_LIGHT},
      },
      glslVersion: three.GLSL3,
      toneMapped: false,
      transparent: true,
      blending: three.NormalBlending,
      depthWrite: false,
      depthTest: false,
    });

    const plane = new three.PlaneGeometry(2, 2);

    this.outlineScene.add(
      new three.Group().add(new three.Mesh(plane, outlineMaterial)),
    );

    this.copyScene.add(
      new three.Mesh(
        plane,
        new CompositeMaterial({
          map: this.target.texture,
          depthMap: depthTexture,
          transparent: true,
          toneMapped: true,
          depthWrite: true,
          depthTest: true,
        }),
      ),
    );
  }

  /** Resizes the offscreen target to `width` x `height` device pixels. */
  setSize(width: number, height: number) {
    this.target.setSize(Math.max(1, width), Math.max(1, height));
  }

  /** Restricts rendering to the given region, in CSS pixels. */
  setScissor(x: number, y: number, width: number, height: number) {
    this.target.scissor
      .set(x, y, Math.max(1, width), Math.max(1, height))
      .multiplyScalar(window.devicePixelRatio);
  }

  /** Renders `scene`, clearing with the renderer's clear color. */
  render(scene: three.Scene, camera: three.Camera) {
    // Draw only the objects to be outlined
    // We traverse the camera in case there are attached lights
    camera.traverse((n) => {
      n.layers.set(RenderLayers.OUTLINE);
    });

    // Render the outlined object to a secondary buffer
    this.renderer.setRenderTarget(this.target);
    this.renderer.clear(true, true, false);
    this.renderer.render(scene, camera);

    // Do a poor man's blit to the main buffer (three.js doesn't support blits???)
    this.renderer.setRenderTarget(null);
    this.renderer.clear(true, true, false);
    this.renderer.render(this.copyScene, this.orthoCamera);

    // Draw the rest of the objects
    camera.traverse((n) => {
      n.layers.set(RenderLayers.NO_OUTLINE);
    });
    // Render the rest of the scene
    this.renderer.setRenderTarget(null);
    this.renderer.render(scene, camera);
    // Draw the outline
    this.renderer.render(this.outlineScene, this.orthoCamera);
  }
}

function createRenderTarget(
  width: number,
  height: number,
): three.WebGLRenderTarget {
  width = Math.max(1, width);
  height = Math.max(1, height);
  const options = {
    depthTexture: new three.DepthTexture(width, height, three.UnsignedIntType),
  };

  return new three.WebGLRenderTarget(width, height, options);
}
