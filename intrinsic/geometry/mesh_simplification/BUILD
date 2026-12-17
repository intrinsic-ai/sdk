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

"""Mesh simplification buffers, Hausdorff-bounded and appearance-preserving simplifiers."""

load("@rules_cc//cc:cc_library.bzl", "cc_library")

package(default_visibility = [
    "//intrinsic/geometry:__subpackages__",
])

cc_library(
    name = "meshopt_buffers",
    srcs = ["meshopt_buffers.cc"],
    hdrs = ["meshopt_buffers.h"],
    implementation_deps = [
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/strings:str_format",
    ],
    deps = [
        "//intrinsic/geometry/mesh",
        "@abseil-cpp//absl/status:statusor",
    ],
)

cc_library(
    name = "meshopt_simplification_helpers",
    srcs = ["meshopt_simplification_helpers.cc"],
    hdrs = ["meshopt_simplification_helpers.h"],
    implementation_deps = ["@meshoptimizer"],
    deps = [
        ":meshopt_buffers",
        "//intrinsic/eigenmath",
        "@abseil-cpp//absl/types:span",
    ],
)

cc_library(
    name = "meshopt_locality_simplifier",
    srcs = ["meshopt_locality_simplifier.cc"],
    hdrs = ["meshopt_locality_simplifier.h"],
    deps = [
        ":meshopt_buffers",
        ":meshopt_simplification_helpers",
        "//intrinsic/eigenmath",
        "//intrinsic/geometry/internal/util:timeout_predicate",
        "//intrinsic/util/thread:stop_token",
        "//third_party/meshoptimizer:simplifier",
        "@abseil-cpp//absl/functional:function_ref",
        "@abseil-cpp//absl/hash",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/types:span",
        "@meshoptimizer",
    ],
)

cc_library(
    name = "glb_appearance_simplifier",
    srcs = ["glb_appearance_simplifier.cc"],
    hdrs = ["glb_appearance_simplifier.h"],
    deps = [
        ":remapped_triangles",
        ":uv_seams",
        ":weld_vertices",
        "//intrinsic/geometry/gltf:gltf_accessor",
        "//intrinsic/geometry/gltf:gltf_buffer_reader",
        "//intrinsic/geometry/gltf:gltf_buffer_writer",
        "//intrinsic/geometry/gltf:gltf_constants",
        "//intrinsic/geometry/gltf:gltf_io",
        "//intrinsic/geometry/gltf:gltf_validation",
        "//intrinsic/geometry/gltf:unpack_renderable",
        "//intrinsic/util/status:status_macros",
        "//intrinsic/util/thread:stop_token",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings:string_view",
        "@abseil-cpp//absl/types:span",
        "@meshoptimizer",
        "@tinygltf",
    ],
)

cc_library(
    name = "remapped_triangles",
    hdrs = ["remapped_triangles.h"],
    visibility = ["//visibility:private"],
    deps = ["@abseil-cpp//absl/types:span"],
)

cc_library(
    name = "weld_vertices",
    srcs = ["weld_vertices.cc"],
    hdrs = ["weld_vertices.h"],
    visibility = ["//visibility:private"],
    deps = [
        ":remapped_triangles",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/strings:string_view",
        "@abseil-cpp//absl/types:span",
        "@meshoptimizer",
    ],
)

cc_library(
    name = "uv_seams",
    srcs = ["uv_seams.cc"],
    hdrs = ["uv_seams.h"],
    visibility = ["//visibility:private"],
    deps = [
        ":remapped_triangles",
        "@meshoptimizer",
    ],
)
