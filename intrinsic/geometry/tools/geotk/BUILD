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

load("@rules_cc//cc:cc_binary.bzl", "cc_binary")
load("@rules_cc//cc:cc_library.bzl", "cc_library")

package(default_visibility = ["//visibility:private"])

cc_library(
    name = "geotk_cli",
    srcs = ["geotk_cli.cc"],
    hdrs = ["geotk_cli.h"],
    copts = ["-fexceptions"],
    features = ["-use_header_modules"],
    implementation_deps = ["@cli11"],
    deps = ["@abseil-cpp//absl/types:span"],
)

cc_binary(
    name = "geotk",
    srcs = ["geotk_main.cc"],
    deps = [
        ":geotk_cli",
        "//intrinsic/icon/release/portable:init_intrinsic",
        "@abseil-cpp//absl/types:span",
    ],
)
