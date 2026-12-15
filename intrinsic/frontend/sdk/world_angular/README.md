<!--
Copyright 2026 Intrinsic Innovation LLC

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    https://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
-->
# `@intrinsic-ai/world-angular`

Angular bindings for `@intrinsic-ai/world`: wraps the framework-agnostic world viewer and its
dependencies for Angular apps.

**Published to npm:** not yet.

## Dependencies

- **Peer deps:** `@angular/core`, `@intrinsic-ai/world`.

## Subpackages

| Subpackage | Description |
|---|---|
| [`world-viewer`](world_viewer/) | `WorldViewerComponent` (`<world-viewer>`), `provideWorldViewer`, and `WORLD_VIEWER_OPTIONS`: Angular component and DI providers for `WorldViewer`. |

## What goes here

**What goes here:** Angular-specific bindings for `@intrinsic-ai/world` — components, directives, DI
providers, and Angular interop helpers.

**What doesn't:** framework-agnostic world logic (put it in `@intrinsic-ai/world`) or generic
Angular utilities that don't depend on `@intrinsic-ai/world` (put them in `@intrinsic-ai/angular`).
