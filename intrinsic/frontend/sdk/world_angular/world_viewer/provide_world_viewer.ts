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
  EnvironmentInjector,
  EnvironmentProviders,
  InjectionToken,
  NgZone,
  inject,
  makeEnvironmentProviders,
} from '@angular/core';
import {AssetDepot} from '@intrinsic-ai/world/loaders';
import {BasicAssetDepot} from '@intrinsic-ai/world/loaders/basic_asset_depot';
import {
  HttpGeometryService,
  HttpObjectWorldService,
  HttpTransport,
  xsrfMiddleware,
} from '@intrinsic-ai/world/services';
import {
  DEFAULT_WORLD_VIEWER_OPTIONS,
  GeometryLoaderService,
  GeometryServiceShapeLoader,
  ObjectStateManager,
  PickerManager,
  WorldRendererService,
  type WorldViewerOptions,
  WorldWorkspaceService,
} from '@intrinsic-ai/world/view';
import {SelectionManager} from '@intrinsic-ai/world/view/selection_manager';

/**
 * The options of the app's world viewers. Provide it to override the defaults,
 * e.g. `{provide: WORLD_VIEWER_OPTIONS, useValue: {...DEFAULT_WORLD_VIEWER_OPTIONS, showFps: true}}`.
 */
export const WORLD_VIEWER_OPTIONS = new InjectionToken<WorldViewerOptions>(
  'WorldViewerOptions',
  {providedIn: 'root', factory: () => DEFAULT_WORLD_VIEWER_OPTIONS},
);

/**
 * Provides the app-level dependencies of the `<world-viewer>` component, shared
 * by all world viewers of the app. They're the classes of `@intrinsic-ai/world`,
 * set up to use the platform's HTTP APIs. Add it to the providers of the
 * application:
 *
 * ```ts
 * bootstrapApplication(App, {providers: [provideWorldViewer()]});
 * ```
 *
 * The `@intrinsic-ai/world` classes aren't Angular services, so they're
 * provided with factories. To configure the viewers, provide
 * `WORLD_VIEWER_OPTIONS`. To show a world, open it in the
 * `WorldWorkspaceService` first.
 */
export function provideWorldViewer(): EnvironmentProviders {
  return makeEnvironmentProviders([
    // Sends the requests to the platform's HTTP APIs. The requests have
    // relative urls (`api/...`), so they go to the server that serves the app.
    {
      provide: HttpTransport,
      useFactory: () =>
        new HttpTransport([xsrfMiddleware({headerName: 'X-XSRF-TOKEN'})]),
    },
    {
      provide: HttpObjectWorldService,
      useFactory: () => new HttpObjectWorldService(inject(HttpTransport)),
    },
    {
      provide: HttpGeometryService,
      useFactory: () => new HttpGeometryService(inject(HttpTransport)),
    },
    // Loads the geometry of the world's objects from the geometry service.
    {
      provide: AssetDepot,
      useFactory: () => {
        // Parse geometry outside of Angular, so that it doesn't trigger change
        // detection.
        const ngZone = inject(NgZone);
        return new BasicAssetDepot(
          new GeometryServiceShapeLoader(
            inject(HttpGeometryService),
            new GeometryLoaderService((fn) => ngZone.runOutsideAngular(fn)),
          ),
        );
      },
    },
    // A single manager shared by all world viewers of the app, so that e.g.
    // hidden objects are the same everywhere.
    {provide: ObjectStateManager, useFactory: () => new ObjectStateManager()},
    // Shared so that the selection is the same in all world viewers.
    {provide: SelectionManager, useFactory: () => new SelectionManager()},
    {
      provide: PickerManager,
      useFactory: () => new PickerManager(inject(SelectionManager)),
    },
    // Shared so that all world viewers render with a single WebGL context
    // (browsers limit the number of WebGL contexts).
    {
      provide: WorldRendererService,
      useFactory: () => new WorldRendererService(inject(WORLD_VIEWER_OPTIONS)),
    },
    // Holds the open worlds, by world id.
    {
      provide: WorldWorkspaceService,
      useFactory: () => new WorldWorkspaceService(inject(EnvironmentInjector)),
    },
  ]);
}
