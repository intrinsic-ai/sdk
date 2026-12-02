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
 * @file The reactivity primitives (signals, computeds and effects) of
 * `@intrinsic-ai/world`. All code of the package uses them through this
 * module instead of importing a signals library directly, so that the
 * implementation can be swapped in one place.
 */
export {
  computed,
  effect,
  signal,
  untracked,
  type EffectCleanupRegisterFn,
  type EffectRef,
  type Signal,
  type WritableSignal,
} from '@angular/core';
export {explicitEffect} from '@intrinsic-ai/angular/signals';
