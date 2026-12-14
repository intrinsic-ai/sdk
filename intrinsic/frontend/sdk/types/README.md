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
# `@intrinsic-ai/types`

Generated [protobuf-es](https://github.com/bufbuild/protobuf-es) TypeScript types and schemas for
the Intrinsic APIs (world, geometry, assets, executive, pubsub, ...) and the Google APIs they use.
Import them by proto path, for example `@intrinsic-ai/types/world/proto/object_world_service_pb` or
`@intrinsic-ai/types/google/longrunning/operations_pb`.

**Published to npm:** yes ([`@intrinsic-ai/types`](https://www.npmjs.com/package/@intrinsic-ai/types)).

## Dependencies

- **Deps:** `@bufbuild/protobuf`.

## Subpackages

| Subpackage | Description |
|---|---|
| `executive` | Groups the Executive service protos that ship in the package. |

## What goes here

**What goes here:** generated code only. Add a proto to the package by adding its generated target
to `BUILD`.

**What doesn't:** handwritten helpers for these types. Those belong in `core` or `world`.
