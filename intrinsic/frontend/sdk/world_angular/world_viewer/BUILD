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

load("@aspect_rules_ts//ts:defs.bzl", "ts_project")

ts_project(
    name = "lib",
    srcs = [
        "index.ts",
        "provide_world_viewer.ts",
        "world_viewer.ts",
    ],
    declaration = True,
    declaration_map = True,
    source_map = True,
    supports_workers = 0,
    transpiler = "tsc",
    tsc = "//intrinsic/frontend/sdk/world_angular:ngc",
    tsconfig = "//intrinsic/frontend/sdk/world_angular:tsconfig",
    visibility = [
        "//intrinsic/frontend/sdk/world_angular:__pkg__",
    ],
    deps = [
        "//intrinsic/frontend/sdk/world_angular:node_modules/@angular/core",
        "//intrinsic/frontend/sdk/world_angular:node_modules/@intrinsic-ai/world",
    ],
)
