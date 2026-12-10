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
# `@intrinsic-ai/world`

The world model and the world viewer: loads a world from a backend, keeps it in sync, and renders it
to an interactive 3D viewer with three.js.

**Published to npm:** not yet.

## Dependencies

- **Deps:** `@intrinsic-ai/core`, `@intrinsic-ai/rxjs`, `@intrinsic-ai/types`,
  `@intrinsic-ai/angular`, `@bufbuild/protobuf`, `three-mesh-bvh`.
- **Peer deps:** `@angular/core`, `rxjs`, `three`.

## Subpackages

| Subpackage | Description |
|---|---|
| `math` | `Pose`, `ReadonlyPose`, and pose precision constants (using three.js vectors and quaternions). |
| `utils` | Generic helpers: async cache, bounding volumes, transforms, three.js type checks. |
| `model` | `WorldModel`: the live world (objects, entities, geometry, ids) and the `WorldBackend` interface. |
| `editor` | `WorldEditor`: the interface all changes to a `WorldModel` go through. |
| `loaders` | `AssetDepot`: fetches remote geometry as three.js objects, and a default caching implementation. |
| `service_interfaces` | Interfaces for the platform services the package uses (object world, geometry). |
| `services` | HTTP implementations of `service_interfaces`. |
| `backends` | `WorldBackend` implementations that load a `WorldModel`, for example from the object world service. |
| `view` | `WorldViewer`: renders a `WorldModel` with three.js and handles user input; selection state. |

## What goes here

**What goes here:** the world model, its backends, and the viewer. `model` is backend-agnostic, and
the viewer talks to it and to services through interfaces, so apps can swap backends and transports.

**What doesn't:** bindings for a particular UI framework. Those belong in a separate package, such
as `world-angular`.
