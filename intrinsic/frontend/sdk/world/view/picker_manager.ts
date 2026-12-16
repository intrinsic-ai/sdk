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

import {BehaviorSubject, Observable} from 'rxjs';

import {NULL_ENTITY_ID, NULL_OBJECT_ID} from '../model/world_ids';
import {untracked} from '../utils/reactivity';
import {HoverModel} from './selection_manager/hover_model';
import {ObjectFocus} from './selection_manager/object_focus';
import {
  CustomItem,
  SelectionItem,
  customItem,
  entityItem,
  objectItem,
} from './selection_manager/selection_item';
import {SelectionManager} from './selection_manager/selection_manager';
import {SelectionModel} from './selection_manager/selection_model';

/**
 * A custom user-defined selection type for `PickerManager`.
 *
 * Legacy: new code should select a `CustomItem` (see `customItem`) on the
 * `selection` of a `SelectionManager` instead.
 */
export interface CustomSelection {
  readonly kind: string;
}

/** The parts of the state that `PickerManager` exposes as observables. */
interface LegacyState {
  readonly pickedObjectIds: ReadonlySet<number>;
  readonly hoverPickedObjectId: number;
  readonly pickedEntityId: number;
  readonly hoverPickedEntityId: number;
  readonly deepPickedObjectId: number;
  readonly customSelection: CustomSelection | undefined;
}

function setsEqual<T>(first: ReadonlySet<T>, second: ReadonlySet<T>): boolean {
  if (first.size !== second.size) return false;
  for (const item of first) {
    if (!second.has(item)) return false;
  }
  return true;
}

/**
 * Emits `value` on `subject` unless it already holds an equal value. Returns
 * whether it emitted.
 */
function emitIfChanged<T>(
  subject: BehaviorSubject<T>,
  value: T,
  equal: (a: T, b: T) => boolean = (a, b) => a === b,
): boolean {
  if (equal(subject.value, value)) return false;
  subject.next(value);
  return true;
}

function isObjectOrFrame(item: SelectionItem, id: number): boolean {
  return (
    (item.type === 'object' && item.objectId === id) ||
    (item.type === 'frame' && item.frameId === id)
  );
}

/**
 * The legacy picking API, implemented on top of a `SelectionManager`. New code
 * should use the `SelectionManager` directly; `PickerManager` will be removed
 * once all callers have migrated.
 *
 * Differences to the `SelectionManager`:
 * - Objects and frames are identified by bare ids. Ids picked through this
 *   class are selected as object items, even if they refer to frames.
 * - Deep picking (`ObjectFocus`) is a mode: while an object is deep picked,
 *   only its entities can be picked and hovered; otherwise, only objects can.
 *   Requests that don't fit the current mode are ignored.
 * - While disabled (see `setEnabled`), all requests other than `setEnabled`
 *   are ignored. This doesn't affect changes made on the `SelectionManager`
 *   directly.
 *
 * The observables replay the current value on subscription, and then emit
 * whenever that value changes, including when it is changed on the
 * `SelectionManager` directly.
 */
export class PickerManager {
  private readonly selection: SelectionModel;
  private readonly hover: HoverModel;
  private readonly focus: ObjectFocus;

  private enabled = true;
  /** Whether `sync` is running, and whether it needs to run again. */
  private syncing = false;
  private syncPending = false;
  /** Custom selections by their custom item key. */
  private readonly customSelections = new Map<string, CustomSelection>();
  private nextCustomKey = 1;

  private readonly pickedObjectIdsSubject: BehaviorSubject<ReadonlySet<number>>;
  private readonly hoverPickedObjectIdSubject: BehaviorSubject<number>;
  private readonly pickedEntityIdSubject: BehaviorSubject<number>;
  private readonly hoverPickedEntityIdSubject: BehaviorSubject<number>;
  private readonly deepPickedObjectIdSubject: BehaviorSubject<number>;
  private readonly customSelectionSubject: BehaviorSubject<
    CustomSelection | undefined
  >;

  /** The set of picked object (and frame) ids. */
  readonly newPick: Observable<ReadonlySet<number>>;
  /** The hover-picked object id, or `NULL_OBJECT_ID`. */
  readonly newHoverPick: Observable<number>;
  /** The picked entity id, or `NULL_ENTITY_ID`. */
  readonly newEntityPick: Observable<number>;
  /** The hover-picked entity id, or `NULL_ENTITY_ID`. */
  readonly newHoverEntityPick: Observable<number>;
  /** The deep-picked object id, or `NULL_OBJECT_ID`. */
  readonly deepPick: Observable<number>;
  /** The custom selection, or undefined. */
  readonly newCustomSelection: Observable<CustomSelection | undefined>;

  /**
   * Creates a picker manager on top of the given selection manager, or a new
   * one. Pass the selection manager that other components share to keep them
   * in sync.
   */
  constructor(readonly selectionManager = new SelectionManager()) {
    this.selection = selectionManager.selection;
    this.hover = selectionManager.hover;
    this.focus = selectionManager.focus;

    const state = this.readState();
    this.pickedObjectIdsSubject = new BehaviorSubject(state.pickedObjectIds);
    this.hoverPickedObjectIdSubject = new BehaviorSubject(
      state.hoverPickedObjectId,
    );
    this.pickedEntityIdSubject = new BehaviorSubject(state.pickedEntityId);
    this.hoverPickedEntityIdSubject = new BehaviorSubject(
      state.hoverPickedEntityId,
    );
    this.deepPickedObjectIdSubject = new BehaviorSubject(
      state.deepPickedObjectId,
    );
    this.customSelectionSubject = new BehaviorSubject(state.customSelection);

    this.newPick = this.pickedObjectIdsSubject;
    this.newHoverPick = this.hoverPickedObjectIdSubject;
    this.newEntityPick = this.pickedEntityIdSubject;
    this.newHoverEntityPick = this.hoverPickedEntityIdSubject;
    this.deepPick = this.deepPickedObjectIdSubject;
    this.newCustomSelection = this.customSelectionSubject;

    // The selection manager is created with or shared by its owners, so these
    // subscriptions don't need to be torn down separately.
    this.selection.changes.subscribe(() => {
      this.sync();
    });
    this.hover.changes.subscribe(() => {
      this.sync();
    });
    this.focus.changes.subscribe(() => {
      this.sync();
    });
  }

  // ---------------------------------------------------------------------------
  // Getters
  // ---------------------------------------------------------------------------

  isEnabled(): boolean {
    return this.enabled;
  }

  getPickedObjectIds(): ReadonlySet<number> {
    // Return the emitted set while it is up to date, so that the getter and
    // the observable agree on the instance.
    const ids = this.readState().pickedObjectIds;
    const emitted = this.pickedObjectIdsSubject.value;
    return setsEqual(ids, emitted) ? emitted : ids;
  }

  getHoverPickedObjectId(): number {
    return this.readState().hoverPickedObjectId;
  }

  getPickedEntityId(): number {
    return this.readState().pickedEntityId;
  }

  getHoverPickedEntityId(): number {
    return this.readState().hoverPickedEntityId;
  }

  getDeepPickedObjectId(): number {
    return this.readState().deepPickedObjectId;
  }

  getCustomSelection(): CustomSelection | undefined {
    return this.readState().customSelection;
  }

  // ---------------------------------------------------------------------------
  // Enabling
  // ---------------------------------------------------------------------------

  /** Enables or disables the picker. See the class docs. */
  setEnabled(enabled: boolean) {
    this.enabled = enabled;
  }

  // ---------------------------------------------------------------------------
  // Objects
  // ---------------------------------------------------------------------------

  /**
   * Picks just the given object. Ignored for the null id and while an object
   * is deep picked.
   */
  setPickedObjectId(oid: number) {
    if (!this.canPickObject(oid)) return;
    this.selection.select(objectItem(oid));
  }

  /**
   * Adds the given object to the picked objects. Ignored for the null id and
   * while an object is deep picked.
   */
  addPickedObjectId(oid: number) {
    if (!this.canPickObject(oid)) return;
    if (this.getPickedObjectIds().has(oid)) return;
    this.selection.select(objectItem(oid), {mode: 'add'});
  }

  /** Removes the given object from the picked objects, if it is picked. */
  removePickedObjectId(oid: number) {
    if (!this.enabled) return;
    this.selection.deselectWhere((item) => isObjectOrFrame(item, oid));
  }

  /** Clears the picked objects and the picked entity. */
  clearAllPickedObjects() {
    if (!this.enabled) return;
    this.selection.deselectWhere((item) => item.type !== 'custom');
  }

  /**
   * Sets the hover-picked object. Ignored while an object is deep picked.
   * Use `NULL_OBJECT_ID` or `clearHoverPicked` to clear it.
   */
  setHoverPickedObjectId(oid: number) {
    if (!this.enabled || this.isDeepPicking()) return;
    this.hover.set(oid === NULL_OBJECT_ID ? undefined : objectItem(oid));
  }

  // ---------------------------------------------------------------------------
  // Entities
  // ---------------------------------------------------------------------------

  /**
   * Picks the given entity of the deep-picked object. Ignored unless an object
   * is deep picked. Use `NULL_ENTITY_ID` or `clearPickedEntity` to clear it.
   */
  setPickedEntityId(eid: number) {
    const focused = untracked(this.focus.objectId);
    if (!this.enabled || focused === undefined) return;
    if (eid === NULL_ENTITY_ID) {
      this.clearPickedEntity();
      return;
    }
    this.selection.select(entityItem(focused, eid));
  }

  /** Clears the picked entity. */
  clearPickedEntity() {
    if (!this.enabled) return;
    this.selection.deselectWhere((item) => item.type === 'entity');
  }

  /**
   * Sets the hover-picked entity of the deep-picked object. Ignored unless an
   * object is deep picked. Use `NULL_ENTITY_ID` or `clearHoverPickedEntity` to
   * clear it.
   */
  setHoverPickedEntityId(eid: number) {
    const focused = untracked(this.focus.objectId);
    if (!this.enabled || focused === undefined) return;
    this.hover.set(
      eid === NULL_ENTITY_ID ? undefined : entityItem(focused, eid),
    );
  }

  /** Clears the hover-picked entity. */
  clearHoverPickedEntity() {
    if (!this.enabled) return;
    if (untracked(this.hover.item)?.type === 'entity') {
      this.hover.clear();
    }
  }

  /** Clears both the hover-picked object and the hover-picked entity. */
  clearHoverPicked() {
    if (!this.enabled) return;
    this.hover.clear();
  }

  // ---------------------------------------------------------------------------
  // Deep picking
  // ---------------------------------------------------------------------------

  /**
   * Deep picks (focuses) the given object. See `ObjectFocus`. Deep picking the
   * null id is the same as `clearDeepPick`.
   */
  setDeepPickObjectId(oid: number) {
    if (!this.enabled) return;
    if (oid === NULL_OBJECT_ID) {
      this.focus.clear();
    } else {
      this.focus.focus(oid);
    }
  }

  /** Clears the deep pick (focus). See `ObjectFocus`. */
  clearDeepPick() {
    if (!this.enabled) return;
    this.focus.clear();
  }

  // ---------------------------------------------------------------------------
  // Custom selection
  // ---------------------------------------------------------------------------

  /**
   * Sets the custom selection (e.g. a service picked in an app panel).
   * This clears the picked objects and the picked entity.
   */
  setCustomSelection(selection: CustomSelection) {
    if (!this.enabled) return;
    if (selection === this.getCustomSelection()) {
      // Still clear any other selection, like re-selecting would.
      this.selection.deselectWhere((item) => item.type !== 'custom');
      return;
    }
    // Each custom selection object is a distinct item.
    const key = `legacy-${this.nextCustomKey++}`;
    this.customSelections.set(key, selection);
    this.selection.select(
      customItem(selection.kind || 'legacy', key, selection),
    );
  }

  /** Clears the picked objects, the picked entity and the custom selection. */
  clearAllPicks() {
    if (!this.enabled) return;
    this.selection.clear();
  }

  // ---------------------------------------------------------------------------
  // Implementation
  // ---------------------------------------------------------------------------

  private isDeepPicking(): boolean {
    return untracked(this.focus.objectId) !== undefined;
  }

  private canPickObject(oid: number): boolean {
    return this.enabled && oid !== NULL_OBJECT_ID && !this.isDeepPicking();
  }

  /**
   * Reads the legacy state from the models. Untracked, so that the legacy
   * getters stay non-reactive (like before), e.g. when called from effects.
   */
  private readState(): LegacyState {
    return untracked(() => this.readStateTracked());
  }

  private readStateTracked(): LegacyState {
    const pickedObjectIds = new Set<number>();
    let pickedEntityId = NULL_ENTITY_ID;
    let custom: CustomItem | undefined;
    for (const item of this.selection.items()) {
      switch (item.type) {
        case 'object':
          pickedObjectIds.add(item.objectId);
          break;
        case 'frame':
          pickedObjectIds.add(item.frameId);
          break;
        case 'entity':
          pickedEntityId = item.entityId;
          break;
        case 'custom':
          custom = item;
          break;
        default:
          break;
      }
    }
    const hovered = this.hover.item();
    return {
      pickedObjectIds,
      hoverPickedObjectId:
        hovered?.type === 'object'
          ? hovered.objectId
          : hovered?.type === 'frame'
            ? hovered.frameId
            : NULL_OBJECT_ID,
      pickedEntityId,
      hoverPickedEntityId:
        hovered?.type === 'entity' ? hovered.entityId : NULL_ENTITY_ID,
      deepPickedObjectId: this.focus.objectId() ?? NULL_OBJECT_ID,
      customSelection: custom ? this.toCustomSelection(custom) : undefined,
    };
  }

  /** Returns the legacy custom selection for a custom item. */
  private toCustomSelection(item: CustomItem): CustomSelection {
    const legacy = this.customSelections.get(item.key);
    if (legacy) return legacy;
    // Selected on the model directly: wrap it, once per item key.
    const wrapped: CustomSelection = {kind: item.kind};
    this.customSelections.set(item.key, wrapped);
    return wrapped;
  }

  /**
   * Emits each part of the state that changed on the models. Changes made by
   * subscribers while we emit are picked up by the running loop, so that no
   * subscriber sees stale values.
   */
  private sync() {
    if (this.syncing) {
      this.syncPending = true;
      return;
    }
    this.syncing = true;
    try {
      do {
        this.syncPending = false;
        this.emitChanges();
      } while (this.syncPending);
    } finally {
      this.syncing = false;
    }
  }

  private emitChanges() {
    // Read the state afresh for each subject, since subscribers of earlier
    // subjects may have changed it.
    emitIfChanged(
      this.pickedObjectIdsSubject,
      this.readState().pickedObjectIds,
      setsEqual,
    );
    emitIfChanged(
      this.hoverPickedObjectIdSubject,
      this.readState().hoverPickedObjectId,
    );
    emitIfChanged(this.pickedEntityIdSubject, this.readState().pickedEntityId);
    emitIfChanged(
      this.hoverPickedEntityIdSubject,
      this.readState().hoverPickedEntityId,
    );
    emitIfChanged(
      this.deepPickedObjectIdSubject,
      this.readState().deepPickedObjectId,
    );
    emitIfChanged(
      this.customSelectionSubject,
      this.readState().customSelection,
    );
    // Forget the custom selections that are no longer selected.
    const selectedKeys = new Set(
      this.selection.ofType('custom').map((item) => item.key),
    );
    for (const key of this.customSelections.keys()) {
      if (!selectedKeys.has(key)) this.customSelections.delete(key);
    }
  }
}
