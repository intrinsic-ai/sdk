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
# Intrinsic frontend SDK

Open-source TypeScript packages for working with the Intrinsic platform. These packages are
primarily for building HMIs and other frontend tools that interact with Intrinsic Core. This
directory is a pnpm workspace with one directory per npm package:

| npm package | Directory | Published to npm | What it is |
|---|---|---|---|
| `@intrinsic-ai/types` | [`types/`](types/) | yes | Generated protobuf types for the Intrinsic APIs |
| `@intrinsic-ai/core` | [`core/`](core/) | not yet | Framework-agnostic clients and helpers |
| `@intrinsic-ai/rxjs` | [`rxjs/`](rxjs/) | not yet | Custom RxJS operators and helpers |
| `@intrinsic-ai/angular` | [`angular/`](angular/) | not yet | Small Angular utilities |
| `@intrinsic-ai/world` | [`world/`](world/) | not yet | World model and three.js world viewer |
| `@intrinsic-ai/world-angular` | [`world_angular/`](world_angular/) | not yet | Angular bindings for `@intrinsic-ai/world` |
| `@intrinsic-ai/testing` | [`testing/`](testing/) | never | Test helpers for the SDK's own tests |
| `@intrinsic-ai/testing-jasmine` | [`testing_jasmine/`](testing_jasmine/) | never | Jasmine helpers for the SDK's own tests |

Each package has its own README with its subpackages, dependencies, and what goes in it.

## Package graph

```mermaid
flowchart BT
  types["@intrinsic-ai/types"]
  core["@intrinsic-ai/core"]
  rxjs["@intrinsic-ai/rxjs"]
  angular["@intrinsic-ai/angular"]
  world["@intrinsic-ai/world"]
  world_angular["@intrinsic-ai/world-angular"]
  core --> types
  angular --> core
  world --> core
  world --> rxjs
  world --> types
  world --> angular
  world_angular --> world
```

## What goes where?

In short: the `core` package is for framework-agnostic, dependency-free functions. Think things like
math utils. If your code doesn't match this, it probably belongs in some more specific package
outside of `core`.

For code that depends on a particular framework, such as Angular bindings for the `world` package,
we recommend a separate package like `world-angular` specifically for those bindings. This keeps
heavy dependencies out of the main packages, which are meant to stay framework-agnostic.

Note that the organization here is a work in progress, so you may see some existing packages that
don't yet meet these guidelines.

## Thinking about dependencies

To be as useful as possible to third-party developers, packages should minimize their external
dependencies. There is a strong preference in the developer community for small, fast packages with
few (or no) dependencies. It minimizes application bloat (reducing load time) and has security and
maintenance implications.

In particular, packages should not assume that a third-party developer uses a particular framework
for UI (Angular), state management, reactivity, etc. The preferred pattern is to make the main
package framework-agnostic and provide bindings in a separate package (such as `world` and
`world-angular`).

**Internal vs. peer dependencies:** In npm, a project that exposes the types of a certain package in
its public interface generally needs to list that dependency as a "peer dependency" instead of a
regular dependency. This tells npm to install a single copy of this dependency, to avoid mixing
multiple different versions in the user's project. Peer dependencies impose some version
requirements on the user's project, so they should be minimized when possible. If a particular
package is only used for internal implementation, it should be a regular, non-peer dependency and
its types should not be exported to the public API.

## Building

Each npm package has a `:pkg` target (the npm package) and a `:pack` target (a `.tgz`), for example:

```bash
bazel build //intrinsic/frontend/sdk/world:pack
```

With `--stamp`, the version is set from the release version, and the `workspace:*` dependencies
between the SDK packages are replaced with that version.

## Adding a subpackage

1. Create a directory with an `index.ts` and a `BUILD` file with a `lib` target.
2. Add it to the npm package's `BUILD` and to the `exports` in its `package.json`.
3. Add it to the package's README, with what it contains.

**Package names with dashes:** directories use underscores, even when the npm package name has
dashes (for example, `@intrinsic-ai/testing-jasmine` lives in `testing_jasmine/`). For insrc to
resolve imports of such a package, also add an alias for it to the `paths` in the insrc
`tsconfig.json`. This is temporary, until insrc links these packages using regular pnpm workspace
links.
