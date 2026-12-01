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

/**
 * A custom user-defined selection type. Use this if you want to allow the user
 * to pick things other than objects/entities in your app and have it interact
 * properly with the rest of the picker state. For example, you may want to allow
 * the user to pick asset types, an item from a list, etc.
 *
 * The PickerManager handles keeping this selection mutually exclusive with picking
 * regular objects and entities. Prefer using this rather than extending PickerManager to support
 * custom selection types.
 *
 * Usage:
 *
 * ```ts
 * // Define your selection type(s), each with a unique `kind`.
 * class ServiceSelection implements CustomSelection {
 *   readonly kind = 'service';
 *
 *   constructor(readonly id: string) {}
 * }
 *
 * // Set the selection. This clears any picked objects.
 * pickerManager.setCustomSelection(new ServiceSelection('my-service'));
 *
 * // Check the current selection, or subscribe to changes. Picking an object
 * // clears the selection, which then emits undefined.
 * const current = pickerManager.getCustomSelection();
 * if (current instanceof ServiceSelection) {
 *   console.log(current.id);
 * }
 * pickerManager.newCustomSelection.subscribe((selection) => {
 *   const serviceId =
 *     selection instanceof ServiceSelection ? selection.id : undefined;
 * });
 *
 * // Clear the selection (together with any picked objects and entities).
 * pickerManager.clearAllPicks();
 * ```
 */
export interface CustomSelection {
  readonly kind: string;
}

/**
 * The complete picker state.
 *
 * Invariants, upheld by every transition in `PickerManager`:
 * - At most one of `pickedObjectIds`, `pickedEntityId` and `customSelection`
 *   is non-empty: they are mutually exclusive.
 * - While an object is deep picked, no objects are picked or hovered.
 * - While no object is deep picked, no entity is picked or hovered.
 */
interface PickerState {
  readonly enabled: boolean;
  readonly pickedObjectIds: ReadonlySet<number>;
  readonly hoverPickedObjectId: number;
  readonly pickedEntityId: number;
  readonly hoverPickedEntityId: number;
  readonly deepPickedObjectId: number;
  readonly customSelection: CustomSelection | undefined;
}

const NO_OBJECTS: ReadonlySet<number> = new Set<number>();

const INITIAL_STATE: PickerState = {
  enabled: true,
  pickedObjectIds: NO_OBJECTS,
  hoverPickedObjectId: NULL_OBJECT_ID,
  pickedEntityId: NULL_ENTITY_ID,
  hoverPickedEntityId: NULL_ENTITY_ID,
  deepPickedObjectId: NULL_OBJECT_ID,
  customSelection: undefined,
};

/** The part of the state that is cleared when a new selection is made. */
const NO_SELECTION = {
  pickedObjectIds: NO_OBJECTS,
  pickedEntityId: NULL_ENTITY_ID,
  customSelection: undefined,
} as const;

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

/**
 * The PickerManager centralizes selection state, selection subscriptions, and
 * selection logic for the FlowState application. The global picker uses the
 * pickerManager to apply changes to the selection lists and to notify
 * subscribers of selection changes.
 *
 * This manager handles picking objects, entities (while an object is deep
 * picked) and custom selections (see `CustomSelection`). The three are mutually
 * exclusive: making one kind of selection clears the others.
 *
 * Deep picking:
 * Certain components like the object instance editor and type editor
 * set the "deep-picked" object. Deep-picking loosely means that we want to
 * select/focus a specific object for more fine-grained editing (usually at the
 * entity level). While an object is deep picked, only entities can be picked
 * and hovered; otherwise, only objects can be picked and hovered. Requests that
 * don't fit the current mode are ignored. Custom selections may be made in
 * either mode.
 *
 * Disabling:
 * While the picker is disabled (e.g. while the user drags the transformer),
 * all requests other than `setEnabled` are ignored.
 *
 * Observables:
 * All observables replay the current value on subscription, and then emit
 * whenever that value changes. Updates made from within a subscriber are
 * queued, so that every subscriber sees the values in the order they were set.
 */
export class PickerManager {
  private state: PickerState = INITIAL_STATE;
  /** Whether `emitChanges` is running, see `setState`. */
  private emitting = false;

  private readonly pickedObjectIdsSubject = new BehaviorSubject(
    this.state.pickedObjectIds,
  );
  private readonly hoverPickedObjectIdSubject = new BehaviorSubject(
    this.state.hoverPickedObjectId,
  );
  private readonly pickedEntityIdSubject = new BehaviorSubject(
    this.state.pickedEntityId,
  );
  private readonly hoverPickedEntityIdSubject = new BehaviorSubject(
    this.state.hoverPickedEntityId,
  );
  private readonly deepPickedObjectIdSubject = new BehaviorSubject(
    this.state.deepPickedObjectId,
  );
  private readonly customSelectionSubject = new BehaviorSubject(
    this.state.customSelection,
  );

  /** The set of picked object ids. */
  readonly newPick: Observable<ReadonlySet<number>> =
    this.pickedObjectIdsSubject;
  /** The hover-picked object id, or `NULL_OBJECT_ID`. */
  readonly newHoverPick: Observable<number> = this.hoverPickedObjectIdSubject;
  /** The picked entity id, or `NULL_ENTITY_ID`. */
  readonly newEntityPick: Observable<number> = this.pickedEntityIdSubject;
  /** The hover-picked entity id, or `NULL_ENTITY_ID`. */
  readonly newHoverEntityPick: Observable<number> =
    this.hoverPickedEntityIdSubject;
  /** The deep-picked object id, or `NULL_OBJECT_ID`. */
  readonly deepPick: Observable<number> = this.deepPickedObjectIdSubject;
  /** The custom selection, or undefined. */
  readonly newCustomSelection: Observable<CustomSelection | undefined> =
    this.customSelectionSubject;

  // If you were thinking of adding a constructor parameter here, you should
  // _probably_ reconsider.

  // ---------------------------------------------------------------------------
  // Getters
  // ---------------------------------------------------------------------------

  isEnabled(): boolean {
    return this.state.enabled;
  }

  getPickedObjectIds(): ReadonlySet<number> {
    return this.state.pickedObjectIds;
  }

  getHoverPickedObjectId(): number {
    return this.state.hoverPickedObjectId;
  }

  getPickedEntityId(): number {
    return this.state.pickedEntityId;
  }

  getHoverPickedEntityId(): number {
    return this.state.hoverPickedEntityId;
  }

  getDeepPickedObjectId(): number {
    return this.state.deepPickedObjectId;
  }

  getCustomSelection(): CustomSelection | undefined {
    return this.state.customSelection;
  }

  // ---------------------------------------------------------------------------
  // Enabling
  // ---------------------------------------------------------------------------

  /** Enables or disables the picker. See the class docs. */
  setEnabled(enabled: boolean) {
    this.state = {...this.state, enabled};
  }

  // ---------------------------------------------------------------------------
  // Objects
  // ---------------------------------------------------------------------------

  /**
   * Picks just the given object, e.g. when the user clicks an object in the
   * scene or in a list/tree of objects. Ignored for the null id and while an
   * object is deep picked.
   */
  setPickedObjectId(oid: number) {
    if (!this.canPickObject(oid)) return;
    this.update({...NO_SELECTION, pickedObjectIds: new Set([oid])});
  }

  /**
   * Adds the given object to the picked objects. Ignored for the null id and
   * while an object is deep picked.
   */
  addPickedObjectId(oid: number) {
    if (!this.canPickObject(oid)) return;
    if (this.state.pickedObjectIds.has(oid)) return;
    this.update({
      ...NO_SELECTION,
      pickedObjectIds: new Set([...this.state.pickedObjectIds, oid]),
    });
  }

  /** Removes the given object from the picked objects, if it is picked. */
  removePickedObjectId(oid: number) {
    if (!this.state.pickedObjectIds.has(oid)) return;
    const pickedObjectIds = new Set(this.state.pickedObjectIds);
    pickedObjectIds.delete(oid);
    this.update({pickedObjectIds});
  }

  /** Clears the picked objects and the picked entity. */
  clearAllPickedObjects() {
    this.update({
      pickedObjectIds: NO_OBJECTS,
      pickedEntityId: NULL_ENTITY_ID,
    });
  }

  /**
   * Sets the hover-picked object. Ignored while an object is deep picked.
   * Use `NULL_OBJECT_ID` or `clearHoverPicked` to clear it.
   */
  setHoverPickedObjectId(oid: number) {
    if (this.isDeepPicking()) return;
    this.update({hoverPickedObjectId: oid});
  }

  // ---------------------------------------------------------------------------
  // Entities
  // ---------------------------------------------------------------------------

  /**
   * Picks the given entity. Ignored unless an object is deep picked. Use
   * `NULL_ENTITY_ID` or `clearPickedEntity` to clear it.
   */
  setPickedEntityId(eid: number) {
    if (!this.isDeepPicking()) return;
    if (eid === NULL_ENTITY_ID) {
      this.clearPickedEntity();
      return;
    }
    this.update({...NO_SELECTION, pickedEntityId: eid});
  }

  /** Clears the picked entity. */
  clearPickedEntity() {
    this.update({pickedEntityId: NULL_ENTITY_ID});
  }

  /**
   * Sets the hover-picked entity. Ignored unless an object is deep picked. Use
   * `NULL_ENTITY_ID` or `clearHoverPickedEntity` to clear it.
   */
  setHoverPickedEntityId(eid: number) {
    if (!this.isDeepPicking()) return;
    this.update({hoverPickedEntityId: eid});
  }

  /** Clears the hover-picked entity. */
  clearHoverPickedEntity() {
    this.update({hoverPickedEntityId: NULL_ENTITY_ID});
  }

  /** Clears both the hover-picked object and the hover-picked entity. */
  clearHoverPicked() {
    this.update({
      hoverPickedObjectId: NULL_OBJECT_ID,
      hoverPickedEntityId: NULL_ENTITY_ID,
    });
  }

  // ---------------------------------------------------------------------------
  // Deep picking
  // ---------------------------------------------------------------------------

  /**
   * Deep picks the given object, e.g. when the user double clicks it. This
   * clears the picked and hovered objects, and any entity picked or hovered
   * in a previously deep-picked object. Deep picking the null id is the same
   * as `clearDeepPick`.
   */
  setDeepPickObjectId(oid: number) {
    if (oid === NULL_OBJECT_ID) {
      this.clearDeepPick();
      return;
    }
    if (oid === this.state.deepPickedObjectId) return;
    this.update({
      deepPickedObjectId: oid,
      pickedObjectIds: NO_OBJECTS,
      hoverPickedObjectId: NULL_OBJECT_ID,
      pickedEntityId: NULL_ENTITY_ID,
      hoverPickedEntityId: NULL_ENTITY_ID,
    });
  }

  /** Leaves deep pick mode. This clears the picked and hovered entities. */
  clearDeepPick() {
    this.update({
      deepPickedObjectId: NULL_OBJECT_ID,
      pickedEntityId: NULL_ENTITY_ID,
      hoverPickedEntityId: NULL_ENTITY_ID,
    });
  }

  // ---------------------------------------------------------------------------
  // Custom selection
  // ---------------------------------------------------------------------------

  /**
   * Sets the custom selection (e.g. a service picked in an app panel).
   * This clears the picked objects and the picked entity.
   */
  setCustomSelection(selection: CustomSelection) {
    this.update({...NO_SELECTION, customSelection: selection});
  }

  /** Clears the picked objects, the picked entity and the custom selection. */
  clearAllPicks() {
    this.update(NO_SELECTION);
  }

  // ---------------------------------------------------------------------------
  // Implementation
  // ---------------------------------------------------------------------------

  private isDeepPicking(): boolean {
    return this.state.deepPickedObjectId !== NULL_OBJECT_ID;
  }

  private canPickObject(oid: number): boolean {
    return oid !== NULL_OBJECT_ID && !this.isDeepPicking();
  }

  /**
   * Applies `changes` to the state and notifies subscribers, unless the picker
   * is disabled. Callers are responsible for keeping the state invariants.
   */
  private update(changes: Partial<Omit<PickerState, 'enabled'>>) {
    if (!this.state.enabled) return;
    this.state = {...this.state, ...changes};
    // A subscriber may update the state while we emit. Rather than emitting
    // from within the subscriber (which would interleave emissions and let
    // later subscribers see stale values), the running loop picks it up.
    if (this.emitting) return;
    this.emitting = true;
    try {
      let changed = true;
      while (changed) {
        changed = this.emitChanges();
      }
    } finally {
      this.emitting = false;
    }
  }

  /**
   * Emits each part of the state that differs from its subject's value.
   * Returns whether anything was emitted.
   */
  private emitChanges(): boolean {
    // Read `this.state` afresh for each subject, since subscribers of earlier
    // subjects may have changed it.
    let emitted = false;
    emitted =
      emitIfChanged(
        this.pickedObjectIdsSubject,
        this.state.pickedObjectIds,
        setsEqual,
      ) || emitted;
    emitted =
      emitIfChanged(
        this.hoverPickedObjectIdSubject,
        this.state.hoverPickedObjectId,
      ) || emitted;
    emitted =
      emitIfChanged(this.pickedEntityIdSubject, this.state.pickedEntityId) ||
      emitted;
    emitted =
      emitIfChanged(
        this.hoverPickedEntityIdSubject,
        this.state.hoverPickedEntityId,
      ) || emitted;
    emitted =
      emitIfChanged(
        this.deepPickedObjectIdSubject,
        this.state.deepPickedObjectId,
      ) || emitted;
    emitted =
      emitIfChanged(this.customSelectionSubject, this.state.customSelection) ||
      emitted;
    return emitted;
  }
}
