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
 * A reactive value. Call it to read the current value.
 *
 * IMPORTANT: This interface provides a framework-agnostic way to represent
 * a value that you can subscribe to for changes. A ReactiveValue
 * will -not- automatically be tracked by a given framework's change detection
 * mechanisms, such as Angular's `computed` or `effect`. In order to make that
 * work, the ReactiveValue must be converted to the specific framework's primitives,
 * such as by converting a ReactiveValue to an Angular Signal.
 */
export interface ReactiveValue<T> {
  /**
   * Returns the current value.
   *
   * NOTE: Calling this does not trigger automatic dependency tracking in external frameworks
   * such as Angular.
   * @returns The current value.
   */
  (): T;

  /**
   * Calls `fn` synchronously with the current value, and again whenever the
   * value changes.
   *
   * Subsequent change notifications may be delivered synchronously or
   * batched/deferred depending on the underlying implementation.
   * @param fn Callback invoked with the current value and on each subsequent
   *   change.
   * @returns A function that ends the subscription.
   */
  subscribe(fn: (value: T) => void): () => void;
}
