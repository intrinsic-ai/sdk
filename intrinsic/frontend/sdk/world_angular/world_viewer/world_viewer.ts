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
  AfterViewInit,
  Component,
  ElementRef,
  Injector,
  NgZone,
  OnDestroy,
  effect,
  inject,
  input,
} from '@angular/core';
import {AssetDepot} from '@intrinsic-ai/world/loaders';
import {
  GroundGridOptions,
  type IntrinsicCamera,
  ObjectStateManager,
  PickerManager,
  WorldRendererService,
  WorldViewer,
  WorldWorkspaceService,
  createDefaultCamera,
} from '@intrinsic-ai/world/view';

/**
 * The `<world-viewer>` component: an Angular wrapper around a `WorldViewer`
 * from `@intrinsic-ai/world`, which renders a world in 3D.
 *
 * It passes its inputs and the injected dependencies (see
 * `provideWorldViewer`) to the `WorldViewer`, and ties the viewer's lifecycle
 * to the component's. The world must be open in the `WorldWorkspaceService`.
 *
 * ```html
 * <world-viewer worldId="world" [editable]="false" viewNamespace="main" />
 * ```
 *
 * The component also provides its `WorldViewer`, so that directives on the
 * `<world-viewer>` element (e.g. plugins) can `inject(WorldViewer)`.
 */
@Component({
  selector: 'world-viewer',
  template: '',
  styles: `
    :host {
      display: block;
      position: relative;
      overflow: hidden;
    }
  `,
  providers: [
    // Exposes the wrapped (non-Angular) viewer to DI, so that directives on
    // this element can `inject(WorldViewer)`.
    {
      provide: WorldViewer,
      useFactory: () => inject(WorldViewerComponent).viewer,
    },
  ],
})
export class WorldViewerComponent implements AfterViewInit, OnDestroy {
  /** The id of the world to show. */
  readonly worldId = input.required<string>();
  /** Whether objects can be moved with the transformer. */
  readonly editable = input.required<boolean>();
  /**
   * The key under which the viewer is registered with the
   * WorldWorkspaceService. Empty to not register it.
   */
  readonly viewNamespace = input.required<string>();

  /**
   * The ground grid, or `null` for no grid. Defaults to a 10m grid with lines
   * every 25cm (see `GroundGridOptions`).
   */
  readonly groundGrid = input<GroundGridOptions | null>(
    new GroundGridOptions(),
  );
  readonly showGimbal = input<boolean>(true);
  readonly showFrames = input<boolean>(true);
  /** Whether to show a frames-per-second counter over the view. */
  readonly showFps = input<boolean>(false);

  /** Whether objects can be hovered and selected with the pointer. */
  readonly pickingEnabled = input<boolean>(true);
  /** Whether the user can move the camera with the pointer. */
  readonly cameraControlsEnabled = input<boolean>(true);

  /**
   * The camera used to render the world. Pass the same camera to several
   * viewers to share it between them.
   */
  readonly camera = input<IntrinsicCamera>(createDefaultCamera());

  private readonly ngZone = inject(NgZone);

  /** The wrapped viewer. Its settings follow the inputs (see `syncInputs`). */
  readonly viewer = new WorldViewer({
    container: inject<ElementRef<HTMLElement>>(ElementRef).nativeElement,
    worldWorkspaceService: inject(WorldWorkspaceService),
    objectStateManager: inject(ObjectStateManager),
    pickerManager: inject(PickerManager),
    assetDepot: inject(AssetDepot),
    worldRendererService: inject(WorldRendererService),
    // Render outside of Angular, so that it doesn't trigger change detection.
    runOutsideChangeDetection: (fn) => this.ngZone.runOutsideAngular(fn),
    injector: inject(Injector),
  });

  constructor() {
    // Passes the inputs to the viewer whenever they change. As a component
    // effect, its first run happens during the first change detection, before
    // ngAfterViewInit, so the viewer has its inputs (e.g. the view namespace)
    // by the time it is initialized.
    effect(() => {
      this.syncInputs();
    });
  }

  ngAfterViewInit(): void {
    // The container is in the document now.
    this.viewer.init();
  }

  ngOnDestroy(): void {
    this.viewer.dispose();
  }

  /** Passes the current inputs to the viewer. */
  private syncInputs() {
    const viewer = this.viewer;
    viewer.setWorldId(this.worldId());
    viewer.setEditable(this.editable());
    viewer.setViewNamespace(this.viewNamespace());
    viewer.setGroundGrid(this.groundGrid());
    viewer.setShowGimbal(this.showGimbal());
    viewer.setShowFrames(this.showFrames());
    viewer.setShowFps(this.showFps());
    viewer.setPickingEnabled(this.pickingEnabled());
    viewer.setCameraControlsEnabled(this.cameraControlsEnabled());
    viewer.setCamera(this.camera());
  }
}
