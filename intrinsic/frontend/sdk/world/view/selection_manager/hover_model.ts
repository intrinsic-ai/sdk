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
 * @file The hover state of an app's world views.
 */
import {Observable, Subject} from 'rxjs';

import {type Signal, signal, untracked} from '../../utils/reactivity';
import {SelectionItem, isSameItem} from './selection_item';
import {SelectionChangeOptions} from './selection_model';

/** A change of the hovered item, see `HoverModel.changes`. */
export interface HoverChange {
  readonly previous: SelectionItem | undefined;
  readonly current: SelectionItem | undefined;
  /** Who made the change, see `SelectionChangeOptions.source`. */
  readonly source?: string;
}

/**
 * The item the user hovers, e.g. in a world viewer or a tree, if any.
 *
 * Hover is separate from the selection (see `SelectionModel`): it is
 * transient, holds at most one item, and doesn't affect what is selected.
 *
 * Create one instance and pass it to every component that should share the
 * hover state, e.g. a world viewer and a world tree that highlight the item
 * hovered in either of them.
 */
export class HoverModel {
  private readonly itemSignal = signal<SelectionItem | undefined>(undefined, {
    equal: isSameItem,
  });
  private readonly changesSubject = new Subject<HoverChange>();

  /** The hovered item, or undefined. */
  readonly item: Signal<SelectionItem | undefined> =
    this.itemSignal.asReadonly();

  /**
   * Emits every change of the hovered item, synchronously. See
   * `SelectionModel.changes` for changes made by subscribers.
   */
  readonly changes: Observable<HoverChange> =
    this.changesSubject.asObservable();

  /** Returns whether `item` is hovered. Reactive when read in a signal context. */
  isHovered(item: SelectionItem): boolean {
    return isSameItem(this.itemSignal(), item);
  }

  /** Sets the hovered item. Pass undefined to clear it. */
  set(item: SelectionItem | undefined, options: SelectionChangeOptions = {}) {
    untracked(() => {
      const previous = this.itemSignal();
      if (isSameItem(previous, item)) return;
      this.itemSignal.set(item);
      this.changesSubject.next({
        previous,
        current: item,
        source: options.source,
      });
    });
  }

  /** Clears the hovered item. */
  clear(options: SelectionChangeOptions = {}) {
    this.set(undefined, options);
  }
}
