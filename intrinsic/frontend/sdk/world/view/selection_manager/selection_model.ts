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
 * @file The selection state of an app's world views.
 */
import {assumeExhaustive} from '@intrinsic-ai/core/typescript';
import {Observable, Subject} from 'rxjs';

import {type Signal, computed, signal, untracked} from '../../utils/reactivity';
import {
  SelectionItem,
  SelectionItemType,
  isItemOfType,
  isSameItemList,
  selectionKey,
} from './selection_item';

/**
 * How `SelectionModel.select` combines the given items with the selection:
 * - 'replace': Selects just the given items.
 * - 'add': Adds the given items.
 * - 'remove': Removes the given items.
 * - 'toggle': Removes the given items that are selected, adds the others.
 */
export type SelectionMode = 'replace' | 'add' | 'remove' | 'toggle';

/** Options of a selection change. */
export interface SelectionChangeOptions {
  /**
   * Identifies who makes the change, e.g. 'viewport' or 'world-tree'. Passed on
   * in `SelectionChange.source`, so that, for example, a component can ignore
   * the changes it made itself.
   */
  readonly source?: string;
}

/** Options of `SelectionModel.select`. */
export interface SelectOptions extends SelectionChangeOptions {
  /** Defaults to 'replace'. */
  readonly mode?: SelectionMode;
}

/** A change of the selection, see `SelectionModel.changes`. */
export interface SelectionChange {
  readonly previous: readonly SelectionItem[];
  readonly current: readonly SelectionItem[];
  /** Who made the change, see `SelectionChangeOptions.source`. */
  readonly source?: string;
}

/**
 * Returns the group of `item`. Only items of the same group can be selected
 * together, see `SelectionModelOptions.group`.
 */
export type SelectionGroupFn = (item: SelectionItem) => string;

/** Options of a `SelectionModel`. */
export interface SelectionModelOptions {
  /**
   * Returns the group of an item. Only items of the same group can be selected
   * together: adding an item of another group replaces the selection.
   * Defaults to `defaultSelectionGroup`.
   */
  readonly group?: SelectionGroupFn;
}

/**
 * The default selection groups: objects and frames can be selected together,
 * as can entities, and custom items of the same kind.
 */
export function defaultSelectionGroup(item: SelectionItem): string {
  switch (item.type) {
    case 'object':
    case 'frame':
      return 'world';
    case 'entity':
      return 'entity';
    case 'custom':
      return `custom:${item.kind}`;
    default:
      assumeExhaustive(item);
      throw new Error(`Unknown selection item: ${JSON.stringify(item)}`);
  }
}

const EMPTY: readonly SelectionItem[] = Object.freeze([]);

/**
 * The selection: an ordered list of distinct items (see `SelectionItem`), all
 * of the same group (see `SelectionModelOptions.group`). The last item is the
 * primary item, e.g. the one a properties panel shows.
 *
 * The model has no modes and makes no policy decisions: it applies every
 * change it is asked to make. Deciding what a click selects is up to the
 * caller.
 *
 * Changes (and the `changes` subscribers they notify) run untracked, so they
 * can be made from effects without making the effect depend on the
 * selection.
 *
 * Create one instance and pass it to every component that should share the
 * selection, e.g. several world viewers and a world tree.
 *
 * Usage:
 *
 * ```ts
 * const selection = new SelectionModel();
 * selection.select(objectItem(42));
 * selection.select(frameItem(7), {mode: 'add', source: 'world-tree'});
 *
 * // Read the selection reactively...
 * const pickedObjectIds = computed(() =>
 *   selection.ofType('object').map((item) => item.objectId),
 * );
 * // ...or react to every change.
 * selection.changes.subscribe(({current, source}) => {
 *   if (source !== 'world-tree') updateTree(current);
 * });
 * ```
 */
export class SelectionModel {
  private readonly group: SelectionGroupFn;
  private readonly itemsSignal = signal<readonly SelectionItem[]>(EMPTY, {
    equal: isSameItemList,
  });
  private readonly keys = computed<ReadonlySet<string>>(
    () => new Set(this.itemsSignal().map(selectionKey)),
  );
  private readonly changesSubject = new Subject<SelectionChange>();

  /** The selected items, in the order they were selected. */
  readonly items: Signal<readonly SelectionItem[]> =
    this.itemsSignal.asReadonly();

  /** The primary item, i.e. the one selected last, or undefined. */
  readonly primary: Signal<SelectionItem | undefined> = computed<
    SelectionItem | undefined
  >(() => {
    const items = this.itemsSignal();
    return items[items.length - 1];
  });

  /** Whether nothing is selected. */
  readonly isEmpty: Signal<boolean> = computed<boolean>(
    () => this.itemsSignal().length === 0,
  );

  /**
   * Emits every change of the selection, synchronously.
   *
   * A change made by a subscriber while it is notified is emitted right away,
   * before the remaining subscribers get the change being emitted. So if
   * subscribers may change the selection, use the signals (e.g. `items`) to
   * read the current state rather than the latest event.
   */
  readonly changes: Observable<SelectionChange> =
    this.changesSubject.asObservable();

  constructor(options: SelectionModelOptions = {}) {
    this.group = options.group ?? defaultSelectionGroup;
  }

  /** Returns whether `item` is selected. Reactive when read in a signal context. */
  has(item: SelectionItem): boolean {
    return this.keys().has(selectionKey(item));
  }

  /**
   * Returns the selected items of the given type. Reactive when read in a
   * signal context.
   */
  ofType<T extends SelectionItemType>(
    type: T,
  ): Array<Extract<SelectionItem, {type: T}>> {
    return this.itemsSignal().filter((item) => isItemOfType(item, type));
  }

  /**
   * Changes the selection according to `options.mode`, which defaults to
   * 'replace'.
   *
   * Throws if the given items are not all of the same group.
   */
  select(
    items: SelectionItem | readonly SelectionItem[],
    options: SelectOptions = {},
  ) {
    untracked(() => {
      this.applySelect(items, options);
    });
  }

  /** Deselects all items. */
  clear(options: SelectionChangeOptions = {}) {
    untracked(() => {
      this.commit(EMPTY, options);
    });
  }

  /**
   * Deselects the items for which `predicate` returns true, e.g. items that no
   * longer exist after the world changed.
   */
  deselectWhere(
    predicate: (item: SelectionItem) => boolean,
    options: SelectionChangeOptions = {},
  ) {
    untracked(() => {
      this.commit(
        this.itemsSignal().filter((item) => !predicate(item)),
        options,
      );
    });
  }

  private applySelect(
    items: SelectionItem | readonly SelectionItem[],
    options: SelectOptions,
  ) {
    const given = distinct(isItemList(items) ? items : [items]);
    this.checkSameGroup(given);
    const current = this.itemsSignal();
    switch (options.mode ?? 'replace') {
      case 'replace':
        this.commit(given, options);
        return;
      case 'add':
        this.commit(this.added(current, given), options);
        return;
      case 'remove':
        this.commit(without(current, given), options);
        return;
      case 'toggle': {
        const toRemove = given.filter((item) => this.has(item));
        const toAdd = given.filter((item) => !this.has(item));
        this.commit(this.added(without(current, toRemove), toAdd), options);
        return;
      }
      default:
        throw new Error(`Unknown selection mode: ${options.mode}`);
    }
  }

  /** Returns `current` with `given` added, see `SelectionModelOptions.group`. */
  private added(
    current: readonly SelectionItem[],
    given: readonly SelectionItem[],
  ): readonly SelectionItem[] {
    if (given.length === 0) return current;
    // Group exclusivity: all selected items share a group (see
    // `SelectionModelOptions.group`). Adding items of another group replaces
    // the selection instead of extending it.
    if (current.length > 0 && this.group(current[0]) !== this.group(given[0])) {
      return given;
    }
    return distinct([...current, ...given]);
  }

  private checkSameGroup(items: readonly SelectionItem[]) {
    if (items.length === 0) return;
    const group = this.group(items[0]);
    const other = items.find((item) => this.group(item) !== group);
    if (other) {
      throw new Error(
        `Items of different selection groups can't be selected together: ` +
          `'${selectionKey(items[0])}' and '${selectionKey(other)}'.`,
      );
    }
  }

  private commit(
    items: readonly SelectionItem[],
    options: SelectionChangeOptions,
  ) {
    const previous = this.itemsSignal();
    if (isSameItemList(previous, items)) return;
    const current = Object.freeze([...items]);
    this.itemsSignal.set(current);
    this.changesSubject.next({previous, current, source: options.source});
  }
}

/** Returns whether `items` is a list of items rather than a single item. */
function isItemList(
  items: SelectionItem | readonly SelectionItem[],
): items is readonly SelectionItem[] {
  return items instanceof Array;
}

/** Returns `items` without duplicates, keeping the first of each. */
function distinct(items: readonly SelectionItem[]): readonly SelectionItem[] {
  const seen = new Set<string>();
  return items.filter((item) => {
    const key = selectionKey(item);
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}

function without(
  items: readonly SelectionItem[],
  toRemove: readonly SelectionItem[],
): readonly SelectionItem[] {
  if (toRemove.length === 0) return items;
  const keys = new Set(toRemove.map(selectionKey));
  return items.filter((item) => !keys.has(selectionKey(item)));
}
