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
 * @file Typed references to the things a user can select or hover in an app:
 * objects, frames and entities of the world, and app-defined custom items.
 */
import {assumeExhaustive} from '@intrinsic-ai/core/typescript';

import {
  EntityId,
  FrameId,
  NULL_ENTITY_ID,
  NULL_OBJECT_ID,
  ObjectId,
} from '../../model/world_ids';

/** A world object. */
export interface ObjectItem {
  readonly type: 'object';
  readonly objectId: ObjectId;
}

/** A frame of the world. */
export interface FrameItem {
  readonly type: 'frame';
  readonly frameId: FrameId;
}

/**
 * An entity, i.e. a part of the object `objectId`. Entity ids are unique within
 * a world, so `entityId` alone identifies the entity; `objectId` is included
 * for convenience, e.g. to check whether the entity belongs to an object.
 */
export interface EntityItem {
  readonly type: 'entity';
  readonly objectId: ObjectId;
  readonly entityId: EntityId;
}

/**
 * An app-defined item, e.g. an asset type or an entry of a list. Use this to
 * let users select things other than world items, so that these selections
 * interact properly with world selections.
 *
 * Custom items are identified by `kind` and `key`: two custom items with the
 * same kind and key are the same item, regardless of their `value`.
 */
export interface CustomItem<V = unknown> {
  readonly type: 'custom';
  /** The kind of item, e.g. 'service'. */
  readonly kind: string;
  /** Identifies the item among the items of its kind. */
  readonly key: string;
  /** Optional data about the item, for the app's convenience. */
  readonly value?: V;
}

/** Something the user can select or hover. */
export type SelectionItem = ObjectItem | FrameItem | EntityItem | CustomItem;

/** The type of a selection item. */
export type SelectionItemType = SelectionItem['type'];

/** Returns an item for the object `objectId`. Throws for the null id. */
export function objectItem(objectId: ObjectId): ObjectItem {
  checkId(objectId !== NULL_OBJECT_ID, 'object', objectId);
  return {type: 'object', objectId};
}

/** Returns an item for the frame `frameId`. Throws for the null id. */
export function frameItem(frameId: FrameId): FrameItem {
  checkId(frameId !== NULL_OBJECT_ID, 'frame', frameId);
  return {type: 'frame', frameId};
}

/**
 * Returns an item for the entity `entityId` of the object `objectId`. Throws
 * for null ids.
 */
export function entityItem(objectId: ObjectId, entityId: EntityId): EntityItem {
  checkId(objectId !== NULL_OBJECT_ID, 'object', objectId);
  checkId(entityId !== NULL_ENTITY_ID, 'entity', entityId);
  return {type: 'entity', objectId, entityId};
}

/** Returns a custom item. Throws if `kind` or `key` is empty. */
export function customItem<V = unknown>(
  kind: string,
  key: string,
  value?: V,
): CustomItem<V> {
  if (!kind || !key) {
    throw new Error(
      `A custom item needs a kind and a key, got '${kind}' and '${key}'.`,
    );
  }
  return value === undefined
    ? {type: 'custom', kind, key}
    : {type: 'custom', kind, key, value};
}

/**
 * Returns a string that identifies `item`: two items are the same item if and
 * only if they have the same key.
 */
export function selectionKey(item: SelectionItem): string {
  switch (item.type) {
    case 'object':
      return `object:${item.objectId}`;
    case 'frame':
      return `frame:${item.frameId}`;
    case 'entity':
      // Entity ids are unique within a world, so the object id isn't needed.
      return `entity:${item.entityId}`;
    case 'custom':
      return `custom:${item.kind}:${item.key}`;
    default:
      assumeExhaustive(item);
      throw new Error(`Unknown selection item: ${JSON.stringify(item)}`);
  }
}

/** Returns whether `a` and `b` are the same item. */
export function isSameItem(
  a: SelectionItem | undefined,
  b: SelectionItem | undefined,
): boolean {
  if (a === b) return true;
  if (a === undefined || b === undefined) return false;
  return selectionKey(a) === selectionKey(b);
}

/** Returns whether `a` and `b` are the same items in the same order. */
export function isSameItemList(
  a: readonly SelectionItem[],
  b: readonly SelectionItem[],
): boolean {
  if (a === b) return true;
  if (a.length !== b.length) return false;
  return a.every((item, i) => isSameItem(item, b[i]));
}

/** Narrows `item` to the given type. */
export function isItemOfType<T extends SelectionItemType>(
  item: SelectionItem | undefined,
  type: T,
): item is Extract<SelectionItem, {type: T}> {
  return item?.type === type;
}

function checkId(valid: boolean, what: string, id: number) {
  if (!valid) {
    throw new Error(`Invalid ${what} id for a selection item: ${id}.`);
  }
}
