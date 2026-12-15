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
  assertInInjectionContext,
  assertNotInReactiveContext,
  effect,
  inject,
  untracked,
} from '@angular/core';
import type {ReactiveValue} from '@intrinsic-ai/core/reactivity';

/** Options for {@link toReactiveValue}. */
export interface ToReactiveValueOptions {
  /**
   * The `Injector` whose destruction stops subscriptions to the Angular
   * signal. Defaults to the current injection context.
   */
  injector?: Injector;
}

/**
 * Returns a `ReactiveValue` that follows the given Angular `Signal`.
 *
 * Reads go directly to `source` (untracked), and each subscription uses an
 * Angular `effect` that is cleaned up when unsubscribed or when the owning
 * injection context (or `options.injector`) is destroyed.
 *
 * @param source The Angular signal to follow.
 * @param options Optional injector configuration.
 * @returns A `ReactiveValue` tracking `source`.
 */
export function toReactiveValue<T>(
  source: Signal<T>,
  options?: ToReactiveValueOptions,
): ReactiveValue<T> {
  assertNotInReactiveContext(toReactiveValue);
  if (!options?.injector) {
    assertInInjectionContext(toReactiveValue);
  }
  const injector = options?.injector ?? inject(Injector);
  const destroyRef = injector.get(DestroyRef);

  const read = (): T => untracked(source);
  const subscribe = (fn: (value: T) => void): (() => void) => {
    // We call `fn` synchronously with the current value, to satisy the contract
    // of `subscribe`.
    const initial = untracked(source);
    fn(initial);
    // If the owning injector has already been destroyed, don't create an
    // effect (which would throw NG0205); no further updates will be delivered.
    if (destroyRef.destroyed) {
      return () => {};
    }

    // For subsequent updates, the user's `fn` is called asynchronously. This
    // is because Angular's underlying reactivity for `computed` and `effect`
    // work this way.
    // Angular effects always run once on the next flush to track dependencies.
    // Skip notifying on that first run unless `source` already changed since
    // the synchronous `fn(initial)` call above.
    let firstRun = true;
    const effectRef = untracked(() =>
      effect(
        () => {
          const value = source();
          if (firstRun) {
            firstRun = false;
            if (Object.is(value, initial)) {
              return;
            }
          }
          untracked(() => {
            fn(value);
          });
        },
        {injector},
      ),
    );
    return () => {
      effectRef.destroy();
    };
  };

  return Object.assign(read, {subscribe});
}
