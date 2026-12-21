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

import type {Injector} from '@angular/core';
import {Observable, Subject, merge} from 'rxjs';
import {takeUntil} from 'rxjs/operators';
import * as three from 'three';

import {AssetDepot} from '../../loaders/asset_depot';
import * as worldIdUtils from '../../model/world_ids';
import {WorldModel} from '../../model/world_model';
import * as mathUtils from '../../utils/math';
import {
  type EffectRef,
  type Signal,
  explicitEffect,
} from '../../utils/reactivity';
import {isMesh} from '../../utils/three_typechecks';
import * as colors from '../colors';
import {ObjectStateManager} from '../object_state_manager';
import {PickerManager} from '../picker_manager';
import type {Highlight} from '../rendering/render_effects';
import {MarginShape} from '../shapes/margin_shape';
import {SceneHelper} from '../shapes/scene_helper';
import {SceneUpdater} from './scene_updater';
import {
  IntrEntityNode,
  IntrFrameNode,
  IntrKinematicRootEntityNode,
  IntrRootEntityNode,
} from './world_scene_nodes';

/** Dependencies and inputs of a WorldRootNode. */
export interface WorldRootNodeDeps {
  // The world to display.
  worldId: Signal<string>;
  // The WorldModel to display. Expected to be the model for `worldId`.
  worldModel: Signal<WorldModel | undefined>;

  assetDepot: AssetDepot;
  pickerManager: PickerManager;
  // Source of the hidden objects, entity margins and collision geometry
  // visibility to display.
  objectStateManager: ObjectStateManager;
  // Injector used to create the node's effects.
  injector: Injector;
}

/** The color that the hovered object is highlighted with. */
export const HOVER_HIGHLIGHT_COLOR = colors.PRIMARY_LIGHT;

/**
 * WorldSceneRoot represents the root node of the scene graph for a specific
 * world. It provides a simple way to get object/frame/entity nodes by id, as
 * well as controls for visibility, and reacts to picker state changes.
 *
 * The owner is responsible for calling `teardown` once the node is no longer
 * needed.
 */
export class WorldRootNode extends IntrRootEntityNode {
  private readonly worldId: Signal<string>;
  private readonly worldModel: Signal<WorldModel | undefined>;
  private readonly sceneUpdater: SceneUpdater;

  // The ids of the objects whose shapes are outlined, i.e. the picked ones.
  private outlinedObjectIds: ReadonlySet<number> = new Set();
  // The id of the hovered object, which is highlighted.
  private hoveredObjectId = WorldModel.NULL_OBJECT_ID;
  // The id of the last picked or hovered entity. While an object is deep
  // picked, this entity is highlighted (if it belongs to the object).
  private highlightedEntityId = 0;

  // Emits (and completes) on teardown.
  private readonly destroyed = new Subject<void>();
  // The effects created by this node. Destroyed on teardown.
  private readonly effects: EffectRef[] = [];

  // Observable that notifies subscribers when any nodes in the scene are
  // updated in-place (such as changing poses, visibility, etc).
  protected readonly updatedSubject = new Subject<void>();
  readonly updated: Observable<void> = this.updatedSubject;

  // Observable that notifies subscribers when nodes are add/removed from the
  // scene graph.
  readonly mutated: Observable<void>;

  protected readonly assetDepot: AssetDepot;
  protected readonly pickerManager: PickerManager;
  protected readonly objectStateManager: ObjectStateManager;

  // Map of objects based on the object name.
  private deepPickedObjectId = WorldModel.NULL_OBJECT_ID;
  entitiesShowingMargin: ReadonlySet<number> = new Set<number>();
  collisionGeometryVisible = false;
  private readonly marginShapes = new Map<three.Mesh, MarginShape>();
  entityCollisionMarginValue = 0;
  hiddenObjects: ReadonlySet<string> = new Set<string>();
  private framesVisible = true;
  private pickedObjectIds: ReadonlySet<number> = new Set<number>();

  constructor(deps: WorldRootNodeDeps) {
    super(
      worldIdUtils.ROOT_ENTITY_ID,
      WorldModel.ROOT_OBJECT_ID,
      'Root',
      'root',
    );
    this.worldId = deps.worldId;
    this.worldModel = deps.worldModel;
    this.assetDepot = deps.assetDepot;
    this.pickerManager = deps.pickerManager;
    this.objectStateManager = deps.objectStateManager;
    const effectOptions = {injector: deps.injector};

    // Create the SceneUpdater, which handles updating the IntrEntity tree rooted
    // at this node to match the WorldModel.
    this.sceneUpdater = new SceneUpdater(this, this.model, this.assetDepot);
    this.mutated = this.sceneUpdater.mutated;

    // We forward the SceneUpdater events to our own events (which are more general).
    this.sceneUpdater.updated.pipe(takeUntil(this.destroyed)).subscribe(() => {
      this.updatedSubject.next();
    });

    const modelEffect = explicitEffect(
      [this.worldModel],
      ([model], onCleanup) => {
        if (!model) return;
        this.sceneUpdater.setModel(model);
        // Ask the model for live updates while we display it. How (and
        // whether) these are fetched is up to the model's backend, e.g. it may
        // poll, subscribe to a stream, or do nothing for static worlds.
        const pollingSub = model
          .poll()
          .pipe(takeUntil(this.destroyed))
          .subscribe();
        const updatedSub = model.updated
          .pipe(takeUntil(this.destroyed))
          .subscribe(() => {
            this.updateSceneFromModel();
          });
        const updatedStateSub = model.updatedState
          .pipe(takeUntil(this.destroyed))
          .subscribe(() => {
            this.updateSceneFromModel(true);
          });
        this.updateSceneFromModel();
        onCleanup(() => {
          pollingSub.unsubscribe();
          updatedSub.unsubscribe();
          updatedStateSub.unsubscribe();
        });
      },
      effectOptions,
    );
    this.effects.push(modelEffect);

    // Collision geometry visibility is stored per world, so this needs to
    // react to both the visibility and the current worldId.
    const collisionGeometryVisibilityEffect = explicitEffect(
      [this.objectStateManager.collisionGeometryVisibility, this.worldId],
      ([visibilityMap, worldId]) => {
        const visible = !!visibilityMap.get(worldId);
        this.setShowCollisionGeometry(visible);
        for (const rootEntity of this.traverseObjectRoots()) {
          for (const entity of rootEntity.traverseOwnEntities()) {
            for (const node of entity.collisionNode.children) {
              node.visible = visible;
            }
          }
        }
        this.updatedSubject.next();
      },
      effectOptions,
    );
    this.effects.push(collisionGeometryVisibilityEffect);

    // Nodes are recreated when the scene graph is rebuilt (e.g. when the model
    // changes or another world is shown), which drops their hidden and margin
    // state. Re-apply the current state afterwards.
    this.mutated.pipe(takeUntil(this.destroyed)).subscribe(() => {
      this.reapplyHiddenObjectsAndMargins();
    });

    // Unpick the objects that were removed from the model.
    this.mutated.pipe(takeUntil(this.destroyed)).subscribe(() => {
      for (const oid of this.pickedObjectIds) {
        if (!this.model?.hasObjectOrFrame(oid)) {
          this.pickerManager.removePickedObjectId(oid);
        }
      }
    });

    // Entity margin visibility (along with matching collision geo)
    const entityMarginEffect = explicitEffect(
      [this.objectStateManager.entitiesShowingMargin],
      ([entityMarginVisible]) => {
        let sceneChanged = false;
        // Go through all entities showing their margin and if they are not in
        // our visible set yet, show them.
        for (const id of entityMarginVisible) {
          const entityNode = this.getNodeByEntityId(id);
          if (entityNode && !this.entitiesShowingMargin.has(id)) {
            this.showMarginShape(entityNode);
            sceneChanged = true;
          }
        }
        // Vice versa, if they are in our local set, but not in the manager's,
        // they need to become invisible.
        for (const id of this.entitiesShowingMargin) {
          const entityNode = this.getNodeByEntityId(id);
          if (entityNode && !entityMarginVisible.has(id)) {
            this.hideMarginShape(entityNode);
            sceneChanged = true;
          }
        }
        this.entitiesShowingMargin = entityMarginVisible;
        if (sceneChanged) {
          this.updatedSubject.next();
        }
      },
      effectOptions,
    );
    this.effects.push(entityMarginEffect);
    // Object and frame visibility
    const hiddenObjectsEffect = explicitEffect(
      [this.objectStateManager.hiddenObjectsOrFrames],
      ([hiddenObjectsOrFrames]) => {
        let sceneChanged = false;
        // Go through all hidden objects and hide them.
        for (const ref of hiddenObjectsOrFrames) {
          const node = this.getNodeByObjectOrFrameReference(ref);
          if (node) {
            node.setVisible(false);
            sceneChanged = true;
          }
        }
        // Vice versa, if they are in our local set, but not hidden anymore,
        // they need to become visible.
        for (const ref of this.hiddenObjects) {
          const node = this.getNodeByObjectOrFrameReference(ref);
          if (node && !hiddenObjectsOrFrames.has(ref)) {
            // Handle frames specially so we still respect the root node's
            // global `framesVisible` state.
            const visible =
              !(node instanceof IntrFrameNode) || this.framesVisible;
            node.setVisible(visible);
            sceneChanged = true;
          }
        }
        this.hiddenObjects = hiddenObjectsOrFrames;
        if (sceneChanged) {
          this.updatedSubject.next();
        }
      },
      effectOptions,
    );
    this.effects.push(hiddenObjectsEffect);

    // Object picking
    this.pickerManager.newPick
      .pipe(takeUntil(this.destroyed))
      .subscribe((picked: ReadonlySet<number>) => {
        this.pickedObjectIds = picked;
        this.outlineObjects([...picked.values()]);
      });

    this.pickerManager.newHoverPick
      .pipe(takeUntil(this.destroyed))
      .subscribe((oid: number) => {
        this.hoveredObjectId = oid;
      });

    // Deep object picking
    this.pickerManager.deepPick
      .pipe(takeUntil(this.destroyed))
      .subscribe((objectId) => {
        this.deepPickedObjectId = objectId;
        // Remove the outline effect if it exists.
        this.outlineObjects([]);
      });

    // Entity picking
    merge(
      this.pickerManager.newEntityPick,
      this.pickerManager.newHoverEntityPick,
    )
      .pipe(takeUntil(this.destroyed))
      .subscribe((eid: number) => {
        this.highlightedEntityId = eid;
      });
  }

  // Map of objects based on the entity id.
  protected get entityNodeMap(): ReadonlyMap<number, IntrEntityNode> {
    return this.sceneUpdater.getEntityNodeMap();
  }
  // Map of objects based on the object name.
  protected get objectNodesByName(): ReadonlyMap<string, IntrRootEntityNode> {
    return this.sceneUpdater.getObjectNodesByName();
  }
  // Map of entity nodes based on the generated TF name for the entity.
  protected get entityNodesByTFName(): ReadonlyMap<string, IntrEntityNode> {
    return this.sceneUpdater.getEntityNodesByTFName();
  }

  setShowCollisionGeometry(show: boolean): void {
    this.sceneUpdater.setShowCollisionGeometry(show);
  }

  /** Returns the id of the world currently displayed by this node. */
  getWorldId(): string {
    return this.worldId();
  }

  /**
   * Destroys the node's effects, stops all of its subscriptions and detaches
   * it from its parent. The node should not be used afterwards.
   */
  teardown(): void {
    for (const effectRef of this.effects) {
      effectRef.destroy();
    }
    this.destroyed.next();
    this.destroyed.complete();
    this.removeFromParent();
  }

  // The WorldModel currently displayed by this node.
  protected get model(): WorldModel | undefined {
    return this.worldModel();
  }

  getModel(): WorldModel | undefined {
    return this.worldModel();
  }

  private updateSceneFromModel(posesOnly = false) {
    this.sceneUpdater.updateSceneFromModel(posesOnly);
  }

  *getHelpers(): Generator<SceneHelper> {
    for (const root of this.traverseObjectRoots()) {
      for (const child of root.children) {
        if (child instanceof SceneHelper) {
          yield child;
        }
      }
    }
  }

  // Return the scene node given an object/frame id.
  getNodeById(rid: number): IntrEntityNode | undefined {
    return this.getNodeByObjectId(rid) ?? this.getNodeByEntityId(rid);
  }

  getNodeByObjectOrFrameReference(ref: string): IntrEntityNode | undefined {
    const objectOrFrame = this.model?.getObjectOrFrameByReference(ref);
    if (!objectOrFrame) return;
    return this.getNodeById(objectOrFrame.id);
  }

  getKinematicNodeById(rid: number): IntrKinematicRootEntityNode | undefined {
    const node = this.getNodeById(rid);
    if (node instanceof IntrKinematicRootEntityNode) {
      return node;
    }
    return undefined;
  }

  // Return the node given an entity's id.
  getNodeByEntityId(eid: number): IntrEntityNode | undefined {
    return this.entityNodeMap.get(eid);
  }

  getNodeByTFName(name: string): IntrEntityNode | undefined {
    return this.entityNodesByTFName.get(name);
  }

  getNodeByObjectId(oid: number): IntrRootEntityNode | undefined {
    const eid = this.model?.getObject(oid)?.getRootEntity().id;
    if (eid) {
      const node = this.entityNodeMap.get(eid);
      if (node instanceof IntrRootEntityNode) {
        return node;
      }
    }
    return undefined;
  }

  getNodeByObjectName(name: string): IntrRootEntityNode | undefined {
    return this.objectNodesByName.get(name);
  }

  getTFNames(): string[] {
    return Array.from(this.entityNodesByTFName.keys());
  }

  getObjectNames(): string[] {
    return Array.from(this.objectNodesByName.keys());
  }

  async sync() {
    if (!this.model) return;
    await this.model.sync();
  }

  private outlineObjects(oids: number[]) {
    this.outlinedObjectIds = new Set(oids);
  }

  /**
   * Returns the highlight of the hovered object or frame in this world (or,
   * while an object is deep picked, its picked or hovered entity).
   */
  *getHighlights(): Generator<Highlight> {
    const objects = [...this.getHighlightedObjects()];
    if (objects.length > 0) {
      yield {objects, color: HOVER_HIGHLIGHT_COLOR};
    }
  }

  /**
   * Yields the nodes to highlight. Behavior differs depending on whether we
   * are deep picking (an object is focused): while deep picking, only the
   * picked/hovered entity belonging to the focused object is highlighted;
   * otherwise, the hovered frame or all own entities of the hovered object
   * are highlighted.
   */
  private *getHighlightedObjects(): Generator<three.Object3D> {
    if (this.deepPickedObjectId !== WorldModel.NULL_OBJECT_ID) {
      // Only the entity is highlighted, not its whole subtree.
      const entity = this.getNodeByEntityId(this.highlightedEntityId);
      if (entity && entity.parentObjectId === this.deepPickedObjectId) {
        yield entity.getVisualObject();
      }
      return;
    }
    const node = this.getNodeById(this.hoveredObjectId);
    if (node) {
      // Like the outline, this skips phantoms and attached objects.
      yield* node.getVisualObjects();
    }
  }

  /**
   * Returns the visual objects to dim: while an object is deep picked, all
   * other objects in this world are dimmed to keep focus on the deep-picked
   * object.
   */
  *getDimmedObjects(): Generator<three.Object3D> {
    if (this.deepPickedObjectId === WorldModel.NULL_OBJECT_ID) {
      return;
    }
    for (const rootNode of this.traverseObjectRoots()) {
      if (rootNode.parentObjectId !== this.deepPickedObjectId) {
        yield* rootNode.getVisualObjects();
      }
    }
  }

  /**
   * Returns the nodes whose shapes are outlined: the visual and collision
   * geometry nodes of the outlined (picked) objects' entities.
   */
  *getOutlinedObjects(): Generator<three.Object3D> {
    for (const oid of this.outlinedObjectIds) {
      // Phantoms (e.g. previews of a picked object) aren't outlined:
      // `getNodeByObjectId` returns the object's own node, and
      // `traverseOwnEntities` skips the phantoms in it.
      const objectNode = this.getNodeByObjectId(oid);
      for (const entity of objectNode?.traverseOwnEntities() ?? []) {
        yield entity.visualNode;
        yield entity.collisionNode;
      }
    }
  }

  /**
   * Controls global frame visibility while preserving individually hidden
   * frames from `ObjectStateManager`.
   */
  setFramesVisible(visible: boolean) {
    this.framesVisible = visible;
    const hiddenNodes = visible ? this.getHiddenNodes() : undefined;
    for (const frame of this.traverseFrames()) {
      frame.setVisible(visible && !hiddenNodes?.has(frame));
    }
    this.updatedSubject.next();
  }

  private getHiddenNodes(): Set<IntrEntityNode> {
    const hidden = new Set<IntrEntityNode>();
    for (const ref of this.hiddenObjects) {
      const node = this.getNodeByObjectOrFrameReference(ref);
      if (node) {
        hidden.add(node);
      }
    }
    return hidden;
  }

  /**
   * Reapplies the object visibility and entity margins to the nodes in the
   * scene.
   */
  private reapplyHiddenObjectsAndMargins() {
    if (!this.framesVisible) {
      for (const frame of this.traverseFrames()) {
        frame.setVisible(false);
      }
    }
    for (const ref of this.hiddenObjects) {
      this.getNodeByObjectOrFrameReference(ref)?.setVisible(false);
    }
    for (const id of this.entitiesShowingMargin) {
      const entityNode = this.getNodeByEntityId(id);
      if (entityNode) {
        this.showMarginShape(entityNode);
      }
    }
  }

  private showMarginShape(entityNode: IntrEntityNode) {
    entityNode?.collisionNode.traverse((node) => {
      node.visible = true;
      if (!node.parent) return;
      if (isMesh(node)) {
        let marginShape = this.marginShapes.get(node);
        if (!marginShape) {
          marginShape = new MarginShape(node);
          this.marginShapes.set(node, marginShape);
        }
        marginShape.removeFromParent();
        marginShape.setMargin(this.entityCollisionMarginValue);
        node.parent.add(marginShape);
        mathUtils.updateObjectLocalTransform(marginShape, node.matrix, true);
      }
    });
  }

  private hideMarginShape(entityNode: IntrEntityNode) {
    for (const shape of this.marginShapes.values()) {
      shape.removeFromParent();
    }
    for (const node of entityNode.collisionNode.children) {
      node.visible = this.collisionGeometryVisible;
    }
  }

  clearMarginShapes() {
    for (const shape of this.marginShapes.values()) {
      shape.removeFromParent();
      shape.geometry.dispose();
    }
    this.marginShapes.clear();
    this.entityCollisionMarginValue = 0;
  }

  updateMarginShapes(marginValue: number) {
    this.entityCollisionMarginValue = marginValue;
    for (const shape of this.marginShapes.values()) {
      shape.setMargin(marginValue);
    }
  }
}
