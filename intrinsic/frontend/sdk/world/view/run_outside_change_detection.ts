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
 * Runs `fn` outside of the host app's change detection, and returns its
 * result.
 *
 * The world viewer renders continuously (e.g. `requestAnimationFrame` loops)
 * and does heavy asynchronous work (e.g. parsing geometry). In apps whose
 * change detection is triggered by async work, like Angular apps with zone.js,
 * that work should run outside of change detection. Pass e.g.
 * `(fn) => ngZone.runOutsideAngular(fn)` in such apps. Other apps don't need
 * to pass anything: by default, `fn` runs directly (`runDirectly`).
 */
export type RunOutsideChangeDetection = <T>(fn: () => T) => T;

/** Runs `fn` directly. The default `RunOutsideChangeDetection`. */
export const runDirectly: RunOutsideChangeDetection = (fn) => fn();
