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
load("//bazel:container.bzl", "container_image")
load("//intrinsic/assets/services/build_defs:services.bzl", "intrinsic_service")

package(default_visibility = ["//visibility:public"])

cc_library(
    name = "versioned",
    srcs = ["versioned.cc"],
    hdrs = ["versioned.h"],
    deps = [
        "//intrinsic/assets/services/examples/versioned/v1:versioned_cc_grpc_proto",
        "//intrinsic/assets/services/examples/versioned/v1:versioned_cc_proto",
        "//intrinsic/assets/services/examples/versioned/v2:versioned_cc_grpc_proto",
        "//intrinsic/assets/services/examples/versioned/v2:versioned_cc_proto",
        "//intrinsic/assets/services/examples/versioned/v3alpha:versioned_cc_grpc_proto",
        "//intrinsic/assets/services/examples/versioned/v3alpha:versioned_cc_proto",
        "//intrinsic/util/status:status_macros_grpc",
        "@abseil-cpp//absl/log",
        "@abseil-cpp//absl/status:statusor",
        "@com_github_grpc_grpc//:grpc++",
    ],
)

cc_binary(
    name = "versioned_main",
    srcs = ["versioned_main.cc"],
    deps = [
        ":versioned",
        "//intrinsic/icon/release:file_helpers",
        "//intrinsic/icon/release/portable:init_intrinsic",
        "//intrinsic/resources/proto:runtime_context_cc_proto",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/log",
        "@abseil-cpp//absl/log:check",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/strings:string_view",
        "@com_github_grpc_grpc//:grpc++",
        "@com_github_grpc_grpc//:grpc_security_base",
    ],
)

container_image(
    name = "versioned-image",
    base = "@distroless_base",
    cmd = ["intrinsic/assets/services/examples/versioned/versioned_main"],
    data_path = "/",
    files = [":versioned_main"],
)

intrinsic_service(
    name = "versioned_service",
    images = [
        ":versioned-image.tar",
    ],
    manifest = ":versioned_manifest.textproto",
    deps = [
        "//intrinsic/assets/services/examples/versioned/v1:versioned_proto",
        "//intrinsic/assets/services/examples/versioned/v2:versioned_proto",
        "//intrinsic/assets/services/examples/versioned/v3alpha:versioned_proto",
    ],
)
