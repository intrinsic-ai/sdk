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

load("@aspect_rules_js//npm:defs.bzl", "npm_package")
load("@aspect_rules_ts//ts:defs.bzl", "ts_config")
load("@bazel_skylib//rules:copy_file.bzl", "copy_file")
load("@npm//:defs.bzl", "npm_link_all_packages")
load("@npm//intrinsic/frontend/sdk/world_angular:@angular/compiler-cli/package_json.bzl", compiler_cli = "bin")
load("@rules_pkg//pkg:tar.bzl", "pkg_tar")
load("//intrinsic/frontend/sdk:stamped_package_json.bzl", "stamped_package_json")

copy_file(
    name = "license",
    src = "//intrinsic/frontend/sdk:LICENSE",
    out = "LICENSE",
)

stamped_package_json(
    name = "package",
    stamp_dependencies = ["@intrinsic-ai/world"],
    stamp_var = "STABLE_SEMVER",
)

npm_link_all_packages(name = "node_modules")

# The Angular compiler and its config, used to compile the subpackages (in
# partial mode, as required for Angular libraries).
compiler_cli.ngc_binary(
    name = "ngc",
    visibility = ["//intrinsic/frontend/sdk/world_angular:__subpackages__"],
)

ts_config(
    name = "tsconfig",
    src = "tsconfig.json",
    visibility = ["//intrinsic/frontend/sdk/world_angular:__subpackages__"],
    deps = ["//intrinsic/frontend/sdk:tsconfig"],
)

# Not publishable yet, like @intrinsic-ai/world. See the "private" field in
# package.json.
npm_package(
    name = "world_angular_package",
    srcs = [
        ":license",
        ":package",
        "//intrinsic/frontend/sdk/world_angular/world_viewer:lib",
    ],
    package = "@intrinsic-ai/world-angular",
    publishable = False,
)

alias(
    name = "pkg",
    actual = ":world_angular_package",
    visibility = ["//intrinsic:internal_api_users"],
)

pkg_tar(
    name = "intrinsic-ai-world-angular",
    srcs = [":world_angular_package"],
    extension = "tgz",
    package_dir = "package",
    strip_prefix = "world_angular_package",
)

alias(
    name = "pack",
    actual = ":intrinsic-ai-world-angular",
    visibility = ["//intrinsic:internal_api_users"],
)
