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
# `@intrinsic-ai/rxjs`

Custom RxJS operators and helpers, for code that uses RxJS observables.

**Published to npm:** not yet.

## Dependencies

- **Peer deps:** `rxjs`.

## Subpackages

| Subpackage | Description |
|---|---|
| `operators` | Custom operators: `retryBackoff`, `concatOrExhaustMap`, `exhaustMapBuffer`, ... |
| `polling` | `createPoll`: repeatedly runs a function, with optional exponential backoff. |
| `testing` | Helpers for testing observables: `collectValue`, `collectValues`, `emits`, `completes`. |

## What goes here

**What goes here:** generic helpers for code that uses RxJS, whatever its framework.

**What doesn't:** anything that doesn't need RxJS (put it in `core` instead, so that apps that don't
use RxJS don't need it), and anything that imports Angular or another UI framework.
