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
  Observable,
  ObservableInput,
  OperatorFunction,
  Subscription,
  from,
} from 'rxjs';

/**
 * Projects each source value to an Observable which is merged in the output
 * Observable only if the previous projected Observable has completed. The most
 * recent emission received from the source Observable while a projected
 * Observable is not yet complete is buffered, then immediately projected and
 * merged as soon as the previously projected Observable completes.
 */
export function exhaustMapBuffer<T, R>(
  project: (value: T) => ObservableInput<R>,
): OperatorFunction<T, R> {
  return (source) =>
    new Observable((destination) => {
      let innerSubscription: Subscription | null = null;
      let isActive = false;
      let isComplete = false;
      let buffered: {readonly value: T} | undefined = undefined;

      const projectAndSubscribe = (value: T) => {
        isActive = true;
        let currentSub: Subscription | null = null;
        currentSub = from(project(value)).subscribe({
          next(innerValue) {
            destination.next(innerValue);
          },
          error(error) {
            isActive = false;
            buffered = undefined;
            innerSubscription = null;
            destination.error(error);
          },
          complete() {
            currentSub?.unsubscribe();
            innerSubscription = null;
            if (buffered !== undefined) {
              const nextValue = buffered.value;
              buffered = undefined;
              projectAndSubscribe(nextValue);
            } else {
              isActive = false;
              if (isComplete) {
                destination.complete();
              }
            }
          },
        });
        // Only retain the inner subscription if it did not already complete
        // synchronously during `subscribe`.
        if (isActive && innerSubscription === null) {
          innerSubscription = currentSub;
        }
      };

      const subscription = source.subscribe({
        next(outerValue) {
          if (!isActive) {
            projectAndSubscribe(outerValue);
          } else {
            buffered = {value: outerValue};
          }
        },
        error(error) {
          buffered = undefined;
          destination.error(error);
        },
        complete() {
          isComplete = true;
          if (!isActive) {
            destination.complete();
          }
        },
      });

      // Finalization logic that is called when the source is unsubscribed,
      // completed or throws an error.
      return () => {
        isActive = false;
        buffered = undefined;
        subscription.unsubscribe();
        innerSubscription?.unsubscribe();
        innerSubscription = null;
      };
    });
}
