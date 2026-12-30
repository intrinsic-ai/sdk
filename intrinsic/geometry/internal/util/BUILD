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

""" Intrinsic package geometry/internal/util. """

load("@rules_cc//cc:cc_library.bzl", "cc_library")

package(default_visibility = [
    "//intrinsic/geometry:__subpackages__",
])

cc_library(
    name = "eigen_serialization",
    srcs = [
        "eigen_serialization.cc",
    ],
    hdrs = [
        "eigen_serialization.h",
    ],
    tags = ["clang-tidy"],
    deps = [
        "//intrinsic/eigenmath",
        "//intrinsic/eigenmath:pose2",
        "//intrinsic/marshal:riegeli_coder",
        "//intrinsic/math:pose3",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/log:check",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@com_google_riegeli//riegeli/records:record_reader",
        "@com_google_riegeli//riegeli/records:record_writer",
    ],
)

cc_library(
    name = "scale_shape",
    srcs = ["scale_shape.cc"],
    hdrs = ["scale_shape.h"],
    visibility = [
        "//intrinsic/geometry:__subpackages__",
        "//intrinsic/intrinsic_simulation/intrinsic/simulation/world:__pkg__",
        "//intrinsic/perception:__subpackages__",
        "//intrinsic/scene/sdf:__pkg__",
        "//intrinsic/world:__subpackages__",
    ],
    deps = [
        "//intrinsic/eigenmath",
        "//intrinsic/geometry/api:exact_geometry",
        "//intrinsic/geometry/shapes",
        "//intrinsic/geometry/shapes:geometry_shape",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
    ],
)

cc_library(
    name = "export_as_gltf",
    srcs = ["export_as_gltf.cc"],
    hdrs = ["export_as_gltf.h"],
    visibility = [
        "//intrinsic/geometry:__subpackages__",
    ],
    deps = [
        "//intrinsic/eigenmath",
        "//intrinsic/geometry/api:exact_geometry",
        "//intrinsic/geometry/api:material",
        "//intrinsic/geometry/internal/mesh/io:mesh_to_ai_scene",
        "//intrinsic/geometry/internal/point_cloud:pts_to_ai_scene",
        "//intrinsic/geometry/mesh",
        "//intrinsic/util/object_store:object_ref",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/log",
        "@abseil-cpp//absl/log:check",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@assimp",
        "@com_gitlab_libeigen_eigen//:eigen",
        "@or_tools//ortools/base:path",
    ],
)

cc_library(
    name = "timeout_predicate",
    srcs = ["timeout_predicate.cc"],
    hdrs = ["timeout_predicate.h"],
    tags = ["clang-tidy"],
    deps = [
        "//intrinsic/marshal:riegeli_coder",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/log:check",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/time",
        "@com_google_riegeli//riegeli/records:record_reader",
        "@com_google_riegeli//riegeli/records:record_writer",
    ],
)
