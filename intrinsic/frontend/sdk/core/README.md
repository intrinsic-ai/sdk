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
# `@intrinsic-ai/core`

Framework-agnostic building blocks: API clients and small, dependency-free helpers.

**Published to npm:** not yet.

## Dependencies

- **Deps:** `@intrinsic-ai/types`, `@bufbuild/protobuf`.
- **Peer deps (optional):** `three`, only needed by `core/math`.

## Subpackages

| Subpackage | Description |
|---|---|
| `executive` | `ExecutiveClient`: HTTP client for the Executive service. |
| `pubsub` | `PubSubClient`: publish and subscribe to topics, over WebSocket signaling and a WebRTC data plane. |
| `math` | `Pose`, precision constants, and numeric helpers (`clamp`, `degToRad`, ...). |
| `hash` | `cyrb53`: a fast, non-cryptographic string hash. |
| `typescript` | Language-level helpers: `assumeExhaustive`, `isRecord`. |

## What goes here

**What goes here:** code that any Intrinsic frontend could use, whatever its framework: API clients,
math, and generic TypeScript helpers. RxJS helpers go in `@intrinsic-ai/rxjs`.

**What doesn't:** anything that imports Angular or another UI framework, and anything specific to
the 3D world (put it in `world`). Keep the third-party deps of each subpackage minimal: an app that
only needs `core/hash` shouldn't need `three`.
