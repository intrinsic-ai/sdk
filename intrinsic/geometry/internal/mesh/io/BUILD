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

""" Intrinsic package geometry/internal/legacy/mesh/io. """

load("@rules_cc//cc:cc_library.bzl", "cc_library")
load("@rules_cc//cc:cc_test.bzl", "cc_test")

package(default_visibility = [
    "//intrinsic/geometry:__subpackages__",
])

cc_library(
    name = "ai_scene_to_mesh",
    srcs = ["ai_scene_to_mesh.cc"],
    hdrs = ["ai_scene_to_mesh.h"],
    deps = [
        "//intrinsic/geometry/internal/mesh",
        "//intrinsic/geometry/internal/mesh:concatenate_meshes",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/types:span",
        "@assimp",
    ],
)

cc_library(
    name = "load_ai_scene_from_buffer",
    srcs = ["load_ai_scene_from_buffer.cc"],
    hdrs = ["load_ai_scene_from_buffer.h"],
    deps = [
        ":check_gltf_binary_header",
        ":restrict_importer",
        "//intrinsic/eigenmath",
        "//intrinsic/geometry/internal/point_cloud:pts_to_ai_scene",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/log",
        "@abseil-cpp//absl/log:check",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/strings:string_view",
        "@assimp",
    ],
)

cc_library(
    name = "check_gltf_binary_header",
    srcs = ["check_gltf_binary_header.cc"],
    hdrs = ["check_gltf_binary_header.h"],
    visibility = [
    ],
    deps = [
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/strings:string_view",
    ],
)

cc_test(
    name = "check_gltf_binary_header_test",
    srcs = ["check_gltf_binary_header_test.cc"],
    deps = [
        ":check_gltf_binary_header",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:status_matchers",
        "@abseil-cpp//absl/strings:string_view",
        "@com_google_googletest//:gtest_main",
    ],
)

cc_test(
    name = "load_ai_scene_from_buffer_test",
    srcs = ["load_ai_scene_from_buffer_test.cc"],
    deps = [
        ":load_ai_scene_from_buffer",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:status_matchers",
        "@com_google_googletest//:gtest_main",
    ],
)

cc_library(
    name = "restrict_importer",
    srcs = ["restrict_importer.cc"],
    hdrs = ["restrict_importer.h"],
    deps = [
        "@abseil-cpp//absl/strings",
        "@assimp",
    ],
)

cc_library(
    name = "load_ai_scene_from_file",
    srcs = ["load_ai_scene_from_file.cc"],
    hdrs = ["load_ai_scene_from_file.h"],
    deps = [
        ":restrict_importer",
        "//intrinsic/eigenmath",
        "//intrinsic/geometry/internal/point_cloud:pts_to_ai_scene",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/log",
        "@abseil-cpp//absl/log:check",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@assimp",
        "@or_tools//ortools/base:file",
        "@or_tools//ortools/base:path",
    ],
)

cc_library(
    name = "load_mesh_from_file",
    srcs = ["load_mesh_from_file.cc"],
    hdrs = ["load_mesh_from_file.h"],
    visibility = [
        "//intrinsic/geometry/benchmarks:__pkg__",
        "//intrinsic/geometry/internal/distance:__pkg__",
        "//intrinsic/geometry/internal/legacy/mesh:__pkg__",
        "//intrinsic/geometry/internal/mesh:__pkg__",
        "//intrinsic/geometry/internal/testing:__pkg__",
        "//intrinsic/intrinsic_runtime/intrinsic/geometry/internal/distance_3:__pkg__",
        "//intrinsic/scene/sdf:__pkg__",
    ],
    deps = [
        ":ai_scene_to_mesh",
        ":load_ai_scene_from_file",
        "//intrinsic/eigenmath",
        "//intrinsic/geometry/internal/mesh",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/log",
        "@abseil-cpp//absl/log:check",
        "@abseil-cpp//absl/status:statusor",
        "@assimp",
    ],
)

cc_library(
    name = "mesh_to_ai_scene",
    srcs = ["mesh_to_ai_scene.cc"],
    hdrs = ["mesh_to_ai_scene.h"],
    deps = [
        "//intrinsic/geometry/api:material",
        "//intrinsic/geometry/internal/mesh",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/types:span",
        "@assimp",
        "@com_gitlab_libeigen_eigen//:eigen",
    ],
)

cc_test(
    name = "restrict_importer_test",
    srcs = ["restrict_importer_test.cc"],
    deps = [
        ":restrict_importer",
        "@assimp",
        "@com_google_googletest//:gtest_main",
    ],
)

cc_library(
    name = "save_mesh_to_obj_file",
    srcs = ["save_mesh_to_obj_file.cc"],
    hdrs = ["save_mesh_to_obj_file.h"],
    deps = [
        "//intrinsic/geometry/internal/mesh",
        "//intrinsic/util:full_precision",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/log:check",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/strings",
        "@com_gitlab_libeigen_eigen//:eigen",
        "@or_tools//ortools/base:file",
    ],
)

cc_library(
    name = "save_mesh_to_stl_file",
    srcs = ["save_mesh_to_stl_file.cc"],
    hdrs = ["save_mesh_to_stl_file.h"],
    visibility = [
        "//intrinsic/simulation/world:__pkg__",
    ],
    deps = [
        "//intrinsic/geometry/internal/mesh",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/base:core_headers",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/strings",
        "@com_gitlab_libeigen_eigen//:eigen",
        "@or_tools//ortools/base:file",
    ],
)
