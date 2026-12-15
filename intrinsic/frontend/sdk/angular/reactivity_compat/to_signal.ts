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

import {
  DestroyRef,
  Injector,
  type Signal,
  type ValueEqualityFn,
  assertInInjectionContext,
  assertNotInReactiveContext,
  inject,
  signal,
} from '@angular/core';
import type {ReactiveValue} from '@intrinsic-ai/core/reactivity';

/** Options for {@link toSignal}. */
export interface ToSignalOptions<T> {
  /**
   * The `Injector` whose destruction ends the subscription to the
   * `ReactiveValue`. Defaults to the current injection context.
   */
  injector?: Injector;
  /**
   * A comparison function which defines equality for signal values.
   *
   * By default, every change notification from the `ReactiveValue` updates the
   * Angular signal, since the source is responsible for its own equality check
   * and may intentionally notify on in-place mutations.
   */
  equal?: ValueEqualityFn<T>;
}

/**
 * Returns an Angular `Signal` that follows the given `ReactiveValue`.
 *
 * Use `toSignal` before reading a `ReactiveValue` in Angular so that change
 * detection works within `computed`, `effect`, and templates (reading a
 * `ReactiveValue` directly is not tracked by Angular).
 *
 * Subscribes to `source`, updates the returned Angular signal on each change,
 * and unsubscribes when the owning injection context (or `options.injector`)
 * is destroyed.
 *
 * @example
 * ```ts
 * import {computed, type Signal} from '@angular/core';
 * import {toSignal} from '@intrinsic-ai/angular/reactivity-compat';
 *
 * readonly primary: Signal<SelectionItem | undefined> = toSignal(
 *   this.selection.primary,
 * );
 * readonly hasSelection = computed<boolean>(
 *   () => this.primary() !== undefined,
 * );
 * ```
 *
 * @param source The reactive value to follow.
 * @param options Optional injector and equality configuration.
 * @returns A read-only Angular signal tracking `source`.
 */
export function toSignal<T>(
  source: ReactiveValue<T>,
  options?: ToSignalOptions<T>,
): Signal<T> {
  assertNotInReactiveContext(toSignal);
  if (!options?.injector) {
    assertInInjectionContext(toSignal);
  }
  const destroyRef = options?.injector
    ? options.injector.get(DestroyRef)
    : inject(DestroyRef);

  // Explicitly default to `() => false` instead of Angular's default
  // `Object.is` so that every `subscribe` notification is passed through
  // transparently to the Signal (the source `ReactiveValue` owns its own
  // equality semantics, e.g. notifying on in-place mutations).
  const state = signal<T>(source(), {equal: options?.equal ?? (() => false)});
  const unsubscribe = source.subscribe((value) => {
    state.set(value);
  });
  destroyRef.onDestroy(unsubscribe);

  return state.asReadonly();
}
