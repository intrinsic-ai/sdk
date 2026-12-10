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
# `@intrinsic-ai/testing`

Test utilities used by the SDK's internal tests: `cleanState` (fresh state for each test),
`deferPromise`, `settle`, and parameterized tests (`pdescribe`, `pit`). Helpers for testing
observables are in `@intrinsic-ai/rxjs/testing`.

**Published to npm:** never. It's exported with the SDK's source because the SDK's own internal tests
use it. The test utils here are not published to npm because they are likely not useful to
third-party users.

## Dependencies

None.

## Subpackages

None: everything is exported from `@intrinsic-ai/testing`.

## What goes here

**What goes here:** test utilities for the SDK's internal tests that don't depend on a particular
test framework.

**What doesn't:** helpers for a particular test framework (put Jasmine helpers in `testing-jasmine`),
and fakes and fixtures for third-party developers to use in their own tests. Those go in a
`testing/` subfolder of the relevant package instead.
