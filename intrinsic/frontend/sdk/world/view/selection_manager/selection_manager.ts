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
 * @file The selection, hover state and focus of an app's world views.
 */
import {HoverModel} from './hover_model';
import {FocusChange, ObjectFocus, isInFocusScope} from './object_focus';
import {SelectionItem} from './selection_item';
import {SelectionModel, SelectionModelOptions} from './selection_model';

/** Options of a `SelectionManager`. */
export type SelectionManagerOptions = SelectionModelOptions;

/**
 * Holds what the user selects, hovers and focuses in an app's world views:
 *
 * - `selection`: The selected items (see `SelectionModel`).
 * - `hover`: The hovered item, if any (see `HoverModel`).
 * - `focus`: The object the user focuses for editing, if any (see
 *   `ObjectFocus`).
 *
 * Items are typed references to objects, frames, entities or app-defined
 * custom items (see `SelectionItem`).
 *
 * The manager keeps the three consistent: when the focus changes, it
 * deselects and unhovers the items that are out of the new focus scope (see
 * `isInFocusScope`), before the focus change is emitted.
 *
 * Create one instance and pass it to every component that should share the
 * selection, e.g. several world viewers, a world tree and a properties panel.
 *
 * Usage:
 *
 * ```ts
 * const selectionManager = new SelectionManager();
 * selectionManager.selection.select(objectItem(42), {source: 'world-tree'});
 * selectionManager.hover.set(frameItem(7));
 * selectionManager.focus.focus(42); // Deselects object 42 and unhovers frame 7.
 * ```
 */
export class SelectionManager {
  /** The selected items. */
  readonly selection: SelectionModel;
  /** The hovered item, if any. */
  readonly hover = new HoverModel();
  /** The focused object, if any. */
  readonly focus = new ObjectFocus();

  constructor(options: SelectionManagerOptions = {}) {
    this.selection = new SelectionModel(options);
    // We subscribe to focus changes so that we can update the selection and
    // hover to be restricted to the scope of what is focused.
    this.focus.changes.subscribe((change) => {
      this.keepSelectionInFocusScope(change);
    });
  }

  /** Deselects and unhovers the items that are out of the focus scope. */
  private keepSelectionInFocusScope({current, source}: FocusChange) {
    const outOfScope = (item: SelectionItem) => !isInFocusScope(item, current);
    this.selection.deselectWhere(outOfScope, {source});
    const hovered = this.hover.item();
    if (hovered && outOfScope(hovered)) {
      this.hover.clear({source});
    }
  }
}
