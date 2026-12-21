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
import {ReplaySubject, Subscription, merge} from 'rxjs';
import type * as three from 'three';

import type {WorldEditor} from '../editor/world_editor';
import {AssetDepot} from '../loaders/asset_depot';
import {WorldModel} from '../model/world_model';
import {
  type EffectCleanupRegisterFn,
  type EffectRef,
  type Signal,
  type WritableSignal,
  computed,
  explicitEffect,
  signal,
  untracked,
} from '../utils/reactivity';
import type {IntrinsicCamera} from './camera';
import {UserInputModeManager} from './input/user_input_mode_manager';
import {ObjectStateManager} from './object_state_manager';
import {PickerManager} from './picker_manager';
import {WorldRendererService} from './rendering/world_renderer_service';
import type {RunOutsideChangeDetection} from './run_outside_change_detection';
import {WorldScene} from './scene/world_scene';
import {IntrEntityNode, IntrFrameNode} from './scene/world_scene_nodes';
import {GroundGridOptions} from './shapes/ground_grid';
import {SceneHelper} from './shapes/scene_helper';
import {RigidObjectTarget} from './transformer/rigid_object_target';
import type {Transformer} from './transformer/transformer';
import type {EnvironmentOptions, NodePickEvent} from './view_controller';
import {ViewController, createDefaultCamera} from './view_controller';
import type {WorldViewerPlugin} from './world_viewer_plugin';
import {
  CONTAINER_CLASS,
  registerWorldViewerStyles,
} from './world_viewer_styles';
import {WorldWorkspaceService} from './world_workspace_service';

/**
 * Representation of a camera view.
 */
export interface CameraView {
  pos: three.Vector3;
  target: three.Vector3;
}

/**
 * Dependencies and initial settings of a `WorldViewer`.
 *
 * The settings (`worldId` through `camera`) are initial values: they can be
 * changed later with the viewer's setters (e.g. `setEditable`).
 */
export interface WorldViewerDeps {
  // The element that the viewer fills. It renders the world into it.
  container: HTMLElement;
  // The world to display. Defaults to '' (no world).
  worldId?: string;
  // Whether the world can be edited, e.g. by moving objects with the
  // transformer. Defaults to false.
  editable?: boolean;
  // Key under which the view is registered with the WorldWorkspaceService
  // when `init` is called. Empty (the default) to not register it.
  viewNamespace?: string;
  // The ground grid, or null for no grid. Defaults to the default
  // `GroundGridOptions` (a 10m grid with lines every 25cm).
  groundGrid?: GroundGridOptions | null;
  // Whether to show the orientation gimbal. Defaults to true.
  showGimbal?: boolean;
  // Whether to show frames. Defaults to true.
  showFrames?: boolean;
  // Whether to show a frames-per-second counter over the view. Defaults to
  // false.
  showFps?: boolean;
  // Whether objects can be picked (hovered and selected) with the pointer.
  // Defaults to true.
  pickingEnabled?: boolean;
  // Whether the user can move the camera with the pointer. Defaults to true.
  cameraControlsEnabled?: boolean;
  // The camera used to render the world. Pass the same camera to several
  // viewers to share it between them. Defaults to a new default camera.
  camera?: IntrinsicCamera;
  // Holds the workspaces (WorldModel, WorldEditor) of the open worlds, and the
  // registered views.
  worldWorkspaceService: WorldWorkspaceService;
  // Holds per-object view and edit flags, e.g. which objects are hidden or
  // locked.
  objectStateManager: ObjectStateManager;
  // Holds the hovered and selected (picked) objects.
  pickerManager: PickerManager;
  // Loads the geometry and other assets of the world's objects.
  assetDepot: AssetDepot;
  // Shared offscreen renderer, so all views share one WebGL context.
  worldRendererService: WorldRendererService;
  // Initial environment lighting configuration. Defaults to a generic room
  // environment.
  environment?: EnvironmentOptions;
  // If set, runs rendering and other continuous work outside of the host app's
  // change detection, see `RunOutsideChangeDetection`. Defaults to running it
  // directly.
  runOutsideChangeDetection?: RunOutsideChangeDetection;
  // Injector used to create the viewer's effects.
  injector: Injector;
}

/**
 * This class is the main world-viewer component. It takes as input a world to
 * visualize and displays a live 3d rendering of it using threejs. Internally,
 * it listens for updates to the world through the WorldModel interface and updates
 * the threejs scene to keep it in sync with the model.
 *
 * Overview of subcomponents:
 * - ViewController: Contains methods to get and manipulate the camera, frame objects, pick objects, etc.
 * - WorldScene: this is our wrapper around a threejs Scene.
 * - WorldRootNode: The root threejs object of the WorldScene. Contains nodes for all links, joints, frames, etc.
 *  It updates dynamically as the world changes. See `world_scene_nodes.ts` for the different node types and
 * for how to traverse the node tree.
 * - PickerManager: Manages node selection state. Used for reacting to click and hover events.
 *
 * Plugin system:
 * The WorldViewer has a simple plugin system for extending its functionality. See
 * the `registerPlugin`/`unregisterPlugin` methods below. This is useful for adding overlays,
 * visual markers, etc.
 *
 * NOTE:
 * The WorldViewer component and related subcomponents should be kept as minimal as possible.
 * This is the main component of the third-party world-viewer-sdk. Any code here will become a dependency
 * for anyone using the SDK. Avoid depending on backend services, and, whenever possible, add new
 * functionality as optional plugins (see WorldViewPlugin) instead of adding it here.
 *
 * NOTE: The WorldViewer is intentionally not an Angular component. It is meant
 * to hook into a given container element in a generic way so that third-party
 * users may use it with whatever frontend framework they prefer. We currently
 * have Angular dependencies for signals and effects but the goal is to
 * gradually remove these and be fully framework-agnostic (b/544815723).
 * Angular apps use it through the `<world-viewer>` component in
 * `world_viewer/angular`.
 *
 * Usage:
 *
 * ```ts
 * const viewer = new WorldViewer({
 *   container,  // The element to render into.
 *   worldId: 'world',
 *   editable: false,
 *   ...  // Other settings and services, see WorldViewerDeps.
 * });
 * // Once the container is attached to the document:
 * viewer.init();
 * // Settings can be changed at any time:
 * viewer.setEditable(true);
 * ...
 * // When done with the viewer:
 * viewer.dispose();
 * ```
 */
export class WorldViewer {
  // The settings of the viewer. They are stored as signals, so that the
  // viewer reacts to changes, and exposed through plain getters and setters
  // (see below). The getters read the settings untracked, so calling them in
  // a reactive context (e.g. a computed) doesn't depend on them.
  private readonly worldIdSignal: WritableSignal<string>;
  private readonly editableSignal: WritableSignal<boolean>;
  private readonly viewNamespaceSignal: WritableSignal<string>;
  private readonly groundGridSignal: WritableSignal<GroundGridOptions | null>;
  private readonly showGimbalSignal: WritableSignal<boolean>;
  private readonly showFramesSignal: WritableSignal<boolean>;
  private readonly showFpsSignal: WritableSignal<boolean>;
  private readonly pickingEnabledSignal: WritableSignal<boolean>;
  private readonly cameraControlsEnabledSignal: WritableSignal<boolean>;
  private readonly cameraSignal: WritableSignal<IntrinsicCamera>;

  // For compatibility with the old non-signals interface, we expose this
  // signal through a public getter.
  protected readonly sceneSignal: Signal<WorldScene> = computed(
    () => this.viewController.scene,
  );
  get scene(): WorldScene {
    return this.sceneSignal();
  }

  getSceneSignal(): Signal<WorldScene> {
    return this.sceneSignal;
  }

  // Dependencies:
  private readonly worldWorkspaceService: WorldWorkspaceService;
  private readonly objectStateManager: ObjectStateManager;
  readonly pickerManager: PickerManager;
  private readonly injector: Injector;

  // Manages this viewer's user input modes, e.g. the measurement tool.
  private readonly userInputModeManager: UserInputModeManager;

  loaded = new ReplaySubject<boolean>(1);
  private viewInitialized = false;

  // NOTE we assert the properties below out of laziness to due to
  // initialization occurring in the view init hook.  It's generally safe as
  // WorldViewers won't be available to most components until the `loaded`
  // subject emits once.

  // Actor that supports undo-redoable actions to mutate a world.
  // This needs to remain private. Only access editors though
  // WorldWorkspaceService.getEditorAsync(..).
  editor!: WorldEditor;
  get model(): WorldModel {
    // eslint-disable-next-line @typescript-eslint/no-non-null-assertion
    return this.worldModelSignal()!;
  }

  // We set this signal when the `model` loads, and expose it through
  // `getWorldModelSignal`.
  protected readonly worldModelSignal = signal<WorldModel | undefined>(
    undefined,
  );

  // Transformer enables rigid transform of a particular object in the scene.
  private transformer?: Transformer;

  private pickedObjectIds: number[] = [];

  // ViewController contains access to the canvas and camera controls. It is
  // disposed together with the WorldViewer.
  readonly viewController: ViewController;
  private readonly container: HTMLElement;

  // The effects and subscriptions of this viewer. Ended on dispose.
  private readonly effects: EffectRef[] = [];
  private readonly subscriptions = new Subscription();
  private disposed = false;

  // Plugins registered on this WorldViewer, for extending its functionality.
  // The list is in order of registration. Plugins are unregistered in reverse order
  // on cleanup.
  private readonly plugins: WorldViewerPlugin[] = [];
  // Plugins whose registration was requested before view initialization.
  // We defer registering plugins until the view is initialized to ensure that
  // the WorldViewer is in a known-good state before plugins access and/or modify it.
  private readonly deferredPlugins: WorldViewerPlugin[] = [];

  constructor(deps: WorldViewerDeps) {
    this.worldIdSignal = signal(deps.worldId ?? '');
    this.editableSignal = signal(deps.editable ?? false);
    this.viewNamespaceSignal = signal(deps.viewNamespace ?? '');
    this.groundGridSignal = signal(
      deps.groundGrid === undefined ? new GroundGridOptions() : deps.groundGrid,
    );
    this.showGimbalSignal = signal(deps.showGimbal ?? true);
    this.showFramesSignal = signal(deps.showFrames ?? true);
    this.showFpsSignal = signal(deps.showFps ?? false);
    this.pickingEnabledSignal = signal(deps.pickingEnabled ?? true);
    this.cameraControlsEnabledSignal = signal(
      deps.cameraControlsEnabled ?? true,
    );
    this.cameraSignal = signal(deps.camera ?? createDefaultCamera());
    this.worldWorkspaceService = deps.worldWorkspaceService;
    this.objectStateManager = deps.objectStateManager;
    this.pickerManager = deps.pickerManager;
    this.injector = deps.injector;
    this.container = deps.container;
    this.container.classList.add(CONTAINER_CLASS);

    this.viewController = new ViewController({
      container: this.container,
      worldId: this.worldIdSignal.asReadonly(),
      worldModel: this.worldModelSignal,
      viewNamespace: this.viewNamespaceSignal.asReadonly(),
      showGimbal: this.showGimbalSignal.asReadonly(),
      // Input modes that handle pointer input themselves consume it before
      // picking does (see `UserInputMode`).
      pickingEnabled: this.pickingEnabledSignal.asReadonly(),
      cameraControlsEnabled: this.cameraControlsEnabledSignal.asReadonly(),
      camera: this.cameraSignal.asReadonly(),
      assetDepot: deps.assetDepot,
      pickerManager: this.pickerManager,
      objectStateManager: this.objectStateManager,
      worldRendererService: deps.worldRendererService,
      environment: deps.environment,
      showFps: this.showFpsSignal.asReadonly(),
      runOutsideChangeDetection: deps.runOutsideChangeDetection,
      injector: this.injector,
    });

    this.userInputModeManager = new UserInputModeManager(
      this.viewController,
      this.injector,
    );

    this.addEffect([this.worldIdSignal], async ([worldId]) => {
      // No world to load yet, e.g. until a wrapper sets the id.
      if (!worldId) return;
      const model =
        await this.worldWorkspaceService.getWorldModelAsync(worldId);
      this.worldModelSignal.set(model);
      this.editor = await this.worldWorkspaceService.getEditorAsync(worldId);
      this.checkAndEmitLoaded();
    });

    this.addEffect([this.objectStateManager.lockedObjectsOrFrames], () => {
      const unlockedPickedObjectIds = this.pickedObjectIds.filter(
        (ofid) => !this.isLocked(ofid),
      );
      // Only re-attach the transformer if a picked object got locked. The
      // locks are re-synced whenever the world changes, and re-attaching
      // would reset the current transform target (e.g. a robot being posed).
      if (unlockedPickedObjectIds.length === this.pickedObjectIds.length) {
        return;
      }
      this.pickedObjectIds = unlockedPickedObjectIds;
      this.attachTransformerToObjects(this.pickedObjectIds);
    });

    this.addEffect([this.editableSignal], () => {
      this.updateEditable();
    });

    this.addEffect(
      [this.showFramesSignal, this.sceneSignal],
      ([showFrames, scene]) => {
        scene.setFramesVisible(showFrames);
      },
    );

    this.addEffect(
      [this.groundGridSignal, this.sceneSignal],
      ([grid, scene]) => {
        scene.setGrid(grid);
      },
    );
  }

  /** Creates an effect that is destroyed when this viewer is disposed. */
  private addEffect<Values>(
    dependencies: Parameters<typeof explicitEffect<Values>>[0],
    fn: (values: Values, onCleanup: EffectCleanupRegisterFn) => void,
  ) {
    this.effects.push(
      explicitEffect(dependencies, fn, {injector: this.injector}),
    );
  }

  /**
   * Finishes setting up the viewer once its container is attached to the
   * document: registers the styles and the view controller, reacts to picking
   * and the transformer, and registers any deferred plugins.
   */
  init() {
    // The container is attached by now: register the styles of the view's
    // canvas and overlays with its document or shadow root.
    registerWorldViewerStyles(this.container);
    // The container is laid out by now too: size the view to it right away, so
    // that the first frame (and any framing of the scene) uses the right size.
    this.viewController.refreshSize();
    if (this.viewController.getNamespace()) {
      this.worldWorkspaceService.registerViewController(this.viewController);
    }

    this.subscriptions.add(
      this.viewController.nodeClicked.subscribe((pick: NodePickEvent) => {
        if (pick.event.shiftKey) return;
        const node = pick.node;
        if (node instanceof IntrEntityNode) {
          this.handleEntityPick(pick, node);
        } else if (node instanceof SceneHelper) {
          // Handled by plugins (e.g. RobotPosingPlugin) or scene helpers.
        } else {
          this.pickerManager.clearAllPicks();
        }
      }),
    );

    this.subscriptions.add(
      this.viewController.nodeHovered.subscribe((pick: NodePickEvent) => {
        const node = pick.node;
        if (node instanceof IntrEntityNode) {
          // We allow hovering objects or frames in the scene. Typically, hovering
          // an entity should trigger a hover of its parent object. Frames are an
          // exception. Hovering a frame should just hover the frame itself, since
          // we allow picking+moving frames without picking+moving their whole parent.
          const oid =
            node instanceof IntrFrameNode ? node.entityId : node.parentObjectId;
          // Do not allow hover-pick of locked objects
          if (!this.isLocked(oid)) {
            // Hover behavior: normally, hovering any node of an object
            // will hover-pick the whole object. But if we have an object
            // deep-picked, hovering an entity hover-picks just that entity.
            const deepPickedObjectId =
              this.pickerManager.getDeepPickedObjectId();
            if (deepPickedObjectId !== WorldModel.NULL_OBJECT_ID) {
              if (deepPickedObjectId === oid) {
                this.pickerManager.setHoverPickedEntityId(node.entityId);
              } else {
                this.pickerManager.clearHoverPickedEntity();
              }
            } else {
              this.pickerManager.setHoverPickedObjectId(oid);
            }
          }
        } else {
          this.pickerManager.clearHoverPicked();
        }
      }),
    );

    this.transformer = this.viewController.getTransformer();

    this.registerTransformerSubscriptions(this.transformer);

    this.subscriptions.add(
      this.pickerManager.deepPick.subscribe((deepPickedObjectId: number) => {
        const node = this.sceneSignal().getNodeByObjectId(deepPickedObjectId);
        if (!node) return;
        this.viewController.saveView('deep_pick');
        // We frame the deep-picked object every time a deep pick is made,
        // such as when opening the object instance editor.
        this.viewController.frameObjects([node]);
        this.viewController.requestNewFrame();
      }),
    );

    this.subscriptions.add(
      this.pickerManager.newPick.subscribe(
        (pickedObjectIds: ReadonlySet<number>) => {
          this.pickedObjectIds = [...pickedObjectIds];
          this.updateTransformer();
          this.sceneSignal().setHelpersVisible(true);
        },
      ),
    );

    this.subscriptions.add(
      merge(this.sceneSignal().updated, this.sceneSignal().mutated).subscribe(
        () => {
          this.viewController.requestNewFrame();
        },
      ),
    );

    // Make sure the frames' size scale as view zoom changes.
    this.subscriptions.add(
      this.viewController.cameraChanged.subscribe(() => {
        // Scale the frames based on distance so it does not become too small when
        // view is zoomed out. The scaling is square root instead of linear
        // to also avoid the frames become too dominant at a far zoom.
        const scale = Math.max(
          1.0,
          Math.sqrt(this.viewController.getDistance()),
        );
        const pageZoom = window.outerWidth / window.innerWidth;
        // Also scale by the page zoom that user set, which is an
        // accessibility feature user can take advantage off.
        this.sceneSignal().setFrameScale(scale * pageZoom);
      }),
    );

    // Call editable/active setters so that controllers are initially disabled.
    this.updateEditable();
    this.viewInitialized = true;
    this.checkAndEmitLoaded();

    // Register any plugins that were deferred prior to view initialization now
    // that the WorldViewer is in a known-good state.
    while (this.deferredPlugins.length > 0) {
      const plugin = this.deferredPlugins.shift();
      if (plugin) {
        this.registerPlugin(plugin);
      }
    }
  }

  /**
   * Tears down the viewer: unregisters its plugins and its view controller, and
   * disposes the view controller. Safe to call more than once.
   */
  dispose() {
    if (this.disposed) return;
    this.disposed = true;
    // Unregister the plugins in reverse order, in case
    // plugins registered later depend on earlier plugins.
    // Also: unregister plugins before other teardown here. Plugins
    // assume in their `onUnregister` that the WorldViewer
    // is still is a good state.
    this.deferredPlugins.length = 0;
    while (this.plugins.length > 0) {
      const plugin = this.plugins.pop();
      plugin?.onUnregister(this);
    }
    this.worldWorkspaceService.unregisterViewController(this.viewController);
    for (const effectRef of this.effects) {
      effectRef.destroy();
    }
    this.effects.length = 0;
    this.subscriptions.unsubscribe();
    this.userInputModeManager.dispose();
    this.viewController.dispose();
    this.container.classList.remove(CONTAINER_CLASS);
  }

  /** Returns the id of the displayed world. */
  getWorldId(): string {
    return untracked(this.worldIdSignal);
  }

  /** Sets the id of the world to display. */
  setWorldId(worldId: string) {
    this.worldIdSignal.set(worldId);
  }

  /**
   * Returns whether the world can be edited, e.g. by moving objects with the
   * transformer.
   */
  isEditable(): boolean {
    return untracked(this.editableSignal);
  }

  /** Sets whether the world can be edited. */
  setEditable(editable: boolean) {
    this.editableSignal.set(editable);
  }

  /**
   * Returns the key under which the view is registered with the
   * WorldWorkspaceService when `init` is called, or '' if it isn't registered.
   *
   * TODO(b/595300699) - This is a legacy input that will be removed soon.
   */
  getViewNamespace(): string {
    return untracked(this.viewNamespaceSignal);
  }

  /**
   * Sets the key under which the view is registered with the
   * WorldWorkspaceService. Set it to '' to not register the view. Only takes
   * effect if called before `init`.
   */
  setViewNamespace(viewNamespace: string) {
    // The wrappers set all inputs whenever any of them changes, so only warn
    // when the namespace actually changes.
    if (
      this.viewInitialized &&
      viewNamespace !== untracked(this.viewNamespaceSignal)
    ) {
      console.warn(
        `WorldViewer: setViewNamespace('${viewNamespace}') was called after ` +
          'init, so it has no effect. Set the view namespace before init.',
      );
    }
    this.viewNamespaceSignal.set(viewNamespace);
  }

  /** Returns the options of the ground grid, or null if there's no grid. */
  getGroundGrid(): GroundGridOptions | null {
    return untracked(this.groundGridSignal);
  }

  /** Sets the options of the ground grid, or `null` for no grid. */
  setGroundGrid(groundGrid: GroundGridOptions | null) {
    this.groundGridSignal.set(groundGrid);
  }

  /** Returns whether the orientation gimbal is shown. */
  getShowGimbal(): boolean {
    return untracked(this.showGimbalSignal);
  }

  /** Sets whether to show the orientation gimbal. */
  setShowGimbal(show: boolean) {
    this.showGimbalSignal.set(show);
  }

  /** Returns whether frames are shown. */
  getShowFrames(): boolean {
    return untracked(this.showFramesSignal);
  }

  /** Sets whether to show frames. */
  setShowFrames(show: boolean) {
    this.showFramesSignal.set(show);
  }

  /** Returns whether a frames-per-second counter is shown over the view. */
  getShowFps(): boolean {
    return untracked(this.showFpsSignal);
  }

  /** Sets whether to show a frames-per-second counter over the view. */
  setShowFps(show: boolean) {
    this.showFpsSignal.set(show);
  }

  /**
   * Returns whether objects can be picked (hovered and selected) with the
   * pointer.
   */
  isPickingEnabled(): boolean {
    return untracked(this.pickingEnabledSignal);
  }

  /** Sets whether objects can be picked with the pointer. */
  setPickingEnabled(enabled: boolean) {
    this.pickingEnabledSignal.set(enabled);
  }

  /** Returns whether the user can move the camera with the pointer. */
  isCameraControlsEnabled(): boolean {
    return untracked(this.cameraControlsEnabledSignal);
  }

  /** Sets whether the user can move the camera with the pointer. */
  setCameraControlsEnabled(enabled: boolean) {
    this.cameraControlsEnabledSignal.set(enabled);
  }

  /** Returns the camera used to render the world. */
  getCamera(): IntrinsicCamera {
    return untracked(this.cameraSignal);
  }

  /**
   * Sets the camera used to render the world. Set the same camera on several
   * viewers to share it between them.
   */
  setCamera(camera: IntrinsicCamera) {
    this.cameraSignal.set(camera);
  }

  private checkAndEmitLoaded() {
    if (this.viewInitialized && this.worldModelSignal() && this.editor) {
      this.loaded.next(true);
    }
  }

  getWorldModelSignal(): Signal<WorldModel | undefined> {
    return this.worldModelSignal.asReadonly();
  }

  /**
   * Returns a signal of the id of the displayed world, for callers that need
   * to react to changes of it. Prefer `getWorldId` otherwise.
   *
   * TODO(b/595300699) - Remove once callers (e.g. PosingControls) no longer need
   * to react to world id changes of a live viewer.
   */
  getWorldIdSignal(): Signal<string> {
    return this.worldIdSignal.asReadonly();
  }

  /**
   * Returns the transformer used for rigid transform of objects in the scene,
   * or undefined if not available yet.
   */
  getTransformer(): Transformer | undefined {
    return this.transformer;
  }

  /** Returns the object state manager used by this viewer. */
  getObjectStateManager(): ObjectStateManager {
    return this.objectStateManager;
  }

  /** Returns the user input mode manager owned by this viewer. */
  getUserInputModeManager(): UserInputModeManager {
    return this.userInputModeManager;
  }

  /**
   * Registers a plugin with this WorldViewer. If called before the view is
   * initialized, registration is deferred until the view is fully initialized
   * to ensure the WorldViewer is in a known-good state before plugins access
   * and/or modify it.
   */
  registerPlugin(plugin: WorldViewerPlugin): void {
    if (
      this.plugins.includes(plugin) ||
      this.deferredPlugins.includes(plugin)
    ) {
      return;
    }
    if (!this.viewInitialized) {
      // Defer registration until the view is fully initialized so the
      // WorldViewer is in a known-good state before the plugin accesses or
      // modifies it.
      this.deferredPlugins.push(plugin);
      return;
    }
    this.plugins.push(plugin);
    plugin.onRegister(this);
  }

  /**
   * Unregisters a plugin from this WorldViewer.
   */
  unregisterPlugin(plugin: WorldViewerPlugin): void {
    const deferredIndex = this.deferredPlugins.indexOf(plugin);
    if (deferredIndex !== -1) {
      this.deferredPlugins.splice(deferredIndex, 1);
      return;
    }
    const index = this.plugins.indexOf(plugin);
    if (index === -1) {
      return;
    }
    this.plugins.splice(index, 1);
    plugin.onUnregister(this);
  }

  /**
   * Returns a list of currently registered plugins.
   */
  getPlugins(): readonly WorldViewerPlugin[] {
    return this.plugins;
  }

  private handleEntityPick(pick: NodePickEvent, node: IntrEntityNode) {
    const deepPickedObjectId = this.pickerManager.getDeepPickedObjectId();
    if (deepPickedObjectId !== WorldModel.NULL_OBJECT_ID) {
      // When we have an object deep-picked, clicking an entity of that object
      // will pick just that entity (instead of the whole object).
      if (deepPickedObjectId === node.parentObjectId) {
        this.pickerManager.setPickedEntityId(node.entityId);
      } else {
        this.pickerManager.clearPickedEntity();
      }
    } else {
      // We allow picking objects or frames in the scene. Typically, clicking/picking
      // an entity of an object should pick its parent object. FrameEntities are an
      // exception. We allow picking a frame independently of its parent object
      // so that it may be moved with the transformer without moving its whole
      // parent object.
      const oid =
        node instanceof IntrFrameNode ? node.entityId : node.parentObjectId;
      // Do not allow pick of locked objects
      if (this.isLocked(oid)) return;
      // Add or remove object from picked set when Ctrl or Meta are pressed.
      if (
        pick.event.getModifierState('Control') ||
        pick.event.getModifierState('Meta')
      ) {
        if (this.pickedObjectIds.includes(oid)) {
          this.pickerManager.removePickedObjectId(oid);
        } else {
          this.pickerManager.addPickedObjectId(oid);
        }
      } else {
        this.pickerManager.setPickedObjectId(oid);
      }
    }
  }

  private registerTransformerSubscriptions(transformer: Transformer) {
    if (!transformer) {
      return;
    }
    this.subscriptions.add(
      transformer.enabledChanged.subscribe((enabled: boolean) => {
        // The transformer detaches when it gets disabled. Re-attach it to the
        // picked objects when it gets enabled again, e.g. after editing is
        // re-enabled or a user input mode (like the measurement tool) ends.
        if (enabled) {
          this.updateTransformer();
        }
      }),
    );
  }

  // Get the current view of the camera
  get cameraView(): CameraView {
    return {
      pos: this.viewController.camera().position.clone(),
      target: this.viewController.getTarget(),
    };
  }

  private updateEditable() {
    if (!this.sceneSignal().root) return;
    this.transformer?.setEnabled(this.editableSignal());
  }

  // attach the transformer to the TCP of the selected robot if we're on the robot.
  private updateTransformer() {
    this.attachTransformerToObjects(this.pickedObjectIds);
  }

  /**
   * Attaches the transformer to a `RigidObjectTarget` that moves the given
   * objects together, with the controls on the last of them. Locked objects,
   * attachment points and the root object are skipped. Detaches the
   * transformer if no object is left.
   */
  attachTransformerToObjects(objectIds: number[]) {
    const model = this.worldModelSignal();
    const transformer = this.transformer;
    if (!model || !transformer) return;
    const filteredObjectIds = objectIds.filter(
      (ofid: number) =>
        !this.isLocked(ofid) &&
        !model.hasAttachmentPoint(ofid) &&
        ofid !== WorldModel.NULL_OBJECT_ID &&
        ofid !== WorldModel.ROOT_OBJECT_ID,
    );
    const target =
      filteredObjectIds.length > 0
        ? RigidObjectTarget.create(this.sceneSignal(), {
            objectIds: filteredObjectIds,
            activeObjectId: filteredObjectIds[filteredObjectIds.length - 1],
            editor: this.editor,
          })
        : undefined;
    if (target) {
      transformer.attach(target);
    } else {
      transformer.detach();
    }
  }

  /**
   * Configures the environment lighting of this viewer's scene. Any omitted
   * field resets to its default (a generic room environment, intensity `1`, and
   * `ENVIRONMENT_ROTATION` for z-up scenes). Pass `null` or no argument to
   * reset all environment settings to their defaults.
   */
  setEnvironment(options?: EnvironmentOptions | null) {
    this.viewController.setEnvironment(options);
  }

  /**
   * Snaps the object that the transformer is attached to onto the closest
   * surface below it. No-op if the transformer is not attached to objects
   * (e.g. while posing a robot).
   */
  snapSelectedObjectToSurfaceBelow() {
    const target = this.transformer?.getTransformTarget();
    if (target instanceof RigidObjectTarget) {
      target.snapToSurfaceBelow();
    }
  }

  private isLocked(id: number): boolean {
    const ref = this.worldModelSignal()?.getReferenceString(id);
    if (!ref) return false;
    return this.objectStateManager.lockedObjectsOrFrames().has(ref);
  }
}
