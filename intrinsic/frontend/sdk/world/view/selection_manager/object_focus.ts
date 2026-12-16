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
 * @file The object a user focuses for closer inspection and editing.
 */
import {assumeExhaustive} from '@intrinsic-ai/core/typescript';
import {Observable, Subject} from 'rxjs';

import {NULL_OBJECT_ID, ObjectId} from '../../model/world_ids';
import {type Signal, signal, untracked} from '../../utils/reactivity';
import {SelectionItem} from './selection_item';
import {SelectionChangeOptions} from './selection_model';

/** A change of the focused object, see `ObjectFocus.changes`. */
export interface FocusChange {
  readonly previous: ObjectId | undefined;
  readonly current: ObjectId | undefined;
  /** Who made the change, see `SelectionChangeOptions.source`. */
  readonly source?: string;
}

/**
 * Returns whether `item` can be selected or hovered while `focusedObjectId` is
 * focused (or nothing is focused, if undefined):
 * - Without focus, objects and frames are in scope.
 * - With an object in focus, the entities of that object are in scope.
 * - Custom items are always in scope.
 */
export function isInFocusScope(
  item: SelectionItem,
  focusedObjectId: ObjectId | undefined,
): boolean {
  switch (item.type) {
    case 'object':
    case 'frame':
      return focusedObjectId === undefined;
    case 'entity':
      return item.objectId === focusedObjectId;
    case 'custom':
      return true;
    default:
      assumeExhaustive(item);
      throw new Error(`Unknown selection item: ${JSON.stringify(item)}`);
  }
}

/**
 * The object the user focuses for closer inspection and editing, e.g. in an
 * object editor, if any. Focus is an editing scope, not a selection: while an
 * object is focused, the user works with the entities of that object.
 *
 * Usually used as part of a `SelectionManager`, which keeps the selection and
 * hover state in the scope of the focus (see `isInFocusScope`).
 */
export class ObjectFocus {
  private readonly objectIdSignal = signal<ObjectId | undefined>(undefined);
  private readonly changesSubject = new Subject<FocusChange>();

  /** The focused object, or undefined. */
  readonly objectId: Signal<ObjectId | undefined> =
    this.objectIdSignal.asReadonly();

  /**
   * Emits every change of the focus, synchronously. See
   * `SelectionModel.changes` for changes made by subscribers.
   */
  readonly changes: Observable<FocusChange> =
    this.changesSubject.asObservable();

  /** Focuses the object `objectId`. Throws for the null id. */
  focus(objectId: ObjectId, options: SelectionChangeOptions = {}) {
    if (objectId === NULL_OBJECT_ID) {
      throw new Error(`Can't focus the null object id.`);
    }
    this.set(objectId, options);
  }

  /** Clears the focus. */
  clear(options: SelectionChangeOptions = {}) {
    this.set(undefined, options);
  }

  private set(objectId: ObjectId | undefined, options: SelectionChangeOptions) {
    untracked(() => {
      const previous = this.objectIdSignal();
      if (previous === objectId) return;
      this.objectIdSignal.set(objectId);
      this.changesSubject.next({
        previous,
        current: objectId,
        source: options.source,
      });
    });
  }
}
