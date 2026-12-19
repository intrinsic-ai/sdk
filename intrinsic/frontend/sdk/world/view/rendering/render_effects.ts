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

import type * as three from 'three';

/** A set of objects that are tinted with a color, e.g. the hovered object. */
export interface Highlight {
  /** The objects to tint. Their descendants are tinted too. */
  readonly objects: Iterable<three.Object3D>;
  readonly color: three.Color;
}

/**
 * The effects that are rendered on top of a scene, for sets of its objects.
 *
 * Custom visual effects (such as highlighting, outlining, and dimming) should
 * be implemented as post-processing render effects rather than by subclassing
 * or mutating three.js materials. Third-party users may bring their own objects
 * with arbitrary material subclasses, so the viewer should not assume or
 * require specific material subclasses.
 */
export interface RenderEffects {
  /**
   * The objects to outline (and their descendants). The outline also shows
   * the parts of the objects that are hidden behind others.
   */
  readonly outlined?: Iterable<three.Object3D>;
  /** The highlights. Only the visible parts of the objects are tinted. */
  readonly highlights?: Iterable<Highlight>;
  /**
   * The objects to dim (and their descendants). Only the visible parts of
   * the objects are dimmed.
   */
  readonly dimmed?: Iterable<three.Object3D>;
}
