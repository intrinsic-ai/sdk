# Copyright 2026 Intrinsic Innovation LLC
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     https://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

load("@aspect_rules_esbuild//esbuild:defs.bzl", "esbuild")
load("@aspect_rules_js//js:defs.bzl", "js_test")
load("@aspect_rules_ts//ts:defs.bzl", "ts_project")

package(default_visibility = ["//visibility:public"])

ts_project(
    name = "lib",
    srcs = [
        "src/behavior_tree_lookup.ts",
        "src/behavior_tree_visitor.ts",
        "src/client.ts",
        "src/errors.ts",
        "src/index.ts",
        "src/operation_event_applier.ts",
        "src/operation_snapshot.ts",
        "src/synced_operation.ts",
    ],
    declaration = True,
    declaration_map = True,
    out_dir = "dist",
    root_dir = "src",
    source_map = True,
    transpiler = "tsc",
    tsconfig = "//intrinsic/frontend/sdk/core:tsconfig",
    deps = [
        "//intrinsic/frontend/sdk/core:node_modules/@bufbuild/protobuf",
        "//intrinsic/frontend/sdk/core:node_modules/@intrinsic-ai/types",
        "//intrinsic/frontend/sdk/core/typescript:lib",
    ],
)

ts_project(
    name = "test_lib",
    testonly = True,
    srcs = ["src/client_test.ts"],
    declaration = True,
    declaration_map = True,
    extends = "//intrinsic/frontend/sdk/core:tsconfig",
    out_dir = "dist",
    root_dir = "src",
    source_map = True,
    transpiler = "tsc",
    tsconfig = {
        "compilerOptions": {
            "rootDirs": [
                "src",
                "dist",
            ],
            "types": ["node"],
        },
        "include": [],
    },
    deps = [
        ":lib",
        "//intrinsic/frontend/sdk:node_modules/@types/node",
        "//intrinsic/frontend/sdk/core:node_modules/@bufbuild/protobuf",
        "//intrinsic/frontend/sdk/core:node_modules/@intrinsic-ai/types",
    ],
)

esbuild(
    name = "client_test_bundle",
    testonly = True,
    entry_point = "dist/client_test.js",
    format = "esm",
    output = "client_test_bundle.mjs",
    platform = "node",
    target = "node24",
    deps = [":test_lib"],
)

js_test(
    name = "client_test",
    data = [":client_test_bundle"],
    entry_point = "client_test_bundle.mjs",
    node_options = [
        "--enable-source-maps",
        "--test",
    ],
)
