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

/// <reference types="jasmine" />

/** Options for {@link useMockClock} and {@link useAutoTick}. */
export interface MockClockOptions {
  /** Starting date of the mocked clock. Defaults to the current time. */
  date?: Date;
}

/**
 * Installs a mocked Jasmine clock in `beforeEach` and uninstalls it in
 * `afterEach`. Also mocks `Date` so it advances with the clock, which RxJS
 * operators like `debounceTime` rely on.
 *
 * Call this inside a `describe` block (before `cleanState` if setup creates
 * timers or dates), not inside `it`. Advance time manually with
 * `jasmine.clock().tick()`.
 *
 * Do not call this in a nested `describe` when an outer `describe` already
 * mocks the clock, because Jasmine throws if the clock is installed twice.
 */
export function useMockClock(options: MockClockOptions = {}): void {
  installClockForEachTest(options, /* autoTick= */ false);
}

/**
 * Like {@link useMockClock}, but the clock fast-forwards to pending timers
 * whenever the test is waiting. `jasmine.clock().tick()` still works when
 * synchronous stepping is needed.
 *
 * Call this inside a `describe` block (before `cleanState` if setup creates
 * timers or dates), not inside `it`. Do not call this in a nested `describe`
 * when an outer `describe` already mocks the clock, because Jasmine throws if
 * the clock is installed twice. Requires Jasmine 5.7 or newer.
 */
export function useAutoTick(options: MockClockOptions = {}): void {
  installClockForEachTest(options, /* autoTick= */ true);
}

function installClockForEachTest(
  {date}: MockClockOptions,
  autoTick: boolean,
): void {
  beforeEach(() => {
    jasmine.clock().install();
    jasmine.clock().mockDate(date);
    if (autoTick) {
      jasmine.clock().autoTick();
    }
  });
  afterEach(() => {
    jasmine.clock().uninstall();
  });
}

/**
 * Advances the mocked clock by `ms` and lets promises settle between timers.
 *
 * Async counterpart of `tick(ms)` in Angular's `fakeAsync`. Unlike the
 * synchronous `jasmine.clock().tick(ms)`, also fires timers that a promise
 * schedules after an earlier timer, such as the next step of a polling loop.
 *
 * Requires {@link useAutoTick}. Without a mocked clock, waits `ms` in real
 * time.
 */
export async function tickAsync(ms: number): Promise<void> {
  await new Promise<void>((resolve) => {
    setTimeout(resolve, ms);
  });
  // Timers for the same time fire in creation order. Waiting once more also
  // runs timers that earlier timers scheduled for exactly `ms`.
  await new Promise<void>((resolve) => {
    setTimeout(resolve);
  });
}
