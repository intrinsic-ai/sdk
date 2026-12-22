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

load("@rules_cc//cc:cc_library.bzl", "cc_library")

package(default_visibility = ["//visibility:private"])

cc_library(
    name = "clean_mesh",
    srcs = ["clean_mesh.cc"],
    hdrs = ["clean_mesh.h"],
    visibility = [
        "//intrinsic/geometry:__subpackages__",
    ],
    deps = [
        ":mesh",
        "//intrinsic/eigenmath",
        "@abseil-cpp//absl/container:flat_hash_map",
        "@abseil-cpp//absl/container:flat_hash_set",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings:str_format",
    ],
)

cc_library(
    name = "compute_mesh_stats",
    srcs = ["compute_mesh_stats.cc"],
    hdrs = ["compute_mesh_stats.h"],
    visibility = [
        "//intrinsic/geometry:__subpackages__",
    ],
    deps = [
        ":mesh",
        ":mesh_stats",
        "//intrinsic/eigenmath",
        "//intrinsic/geometry/api:axis_aligned_bounding_box_3d",
        "//intrinsic/geometry/api:exact_geometry",
        "//intrinsic/geometry/api:geometry",
        "//intrinsic/geometry/internal/mesh:mesh_volume",
        "//intrinsic/geometry/internal/mesh:remove_duplicate_vertices_from_mesh",
        "//intrinsic/geometry/shapes",
        "//intrinsic/util:demangle",
        "//intrinsic/util/object_store:memoize",
        "//intrinsic/util/object_store:object_ref",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/log",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
    ],
)

cc_library(
    name = "mesh",
    srcs = ["mesh.cc"],
    hdrs = ["mesh.h"],
    visibility = [
        "//intrinsic/geometry:__subpackages__",
        "//intrinsic/scene/service:__pkg__",
        "//intrinsic/scene/usd:__subpackages__",
    ],
    deps = [
        "//intrinsic/eigenmath",
        "//intrinsic/geometry/api:triangle",
        "//intrinsic/geometry/internal/util:eigen_serialization",
        "//intrinsic/geometry/proto:mesh_cc_proto",
        "//intrinsic/geometry/proto:triangle_mesh_cc_proto",
        "//intrinsic/geometry/proto/v1:exact_geometry_cc_proto",
        "//intrinsic/geometry/proto/v1:triangle_mesh_cc_proto",
        "//intrinsic/marshal:riegeli_proto_coder",
        "//intrinsic/math:pose3",
        "@abseil-cpp//absl/algorithm:container",
        "@abseil-cpp//absl/log:check",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings:str_format",
        "@abseil-cpp//absl/types:span",
    ],
)

cc_library(
    name = "mesh_stats",
    srcs = ["mesh_stats.cc"],
    hdrs = ["mesh_stats.h"],
    visibility = [
        "//intrinsic/geometry:__subpackages__",
        "//intrinsic/scene/conversion:__pkg__",
    ],
    deps = [
        "//intrinsic/eigenmath",
        "//intrinsic/geometry/api:axis_aligned_bounding_box_3d",
        "//intrinsic/marshal:riegeli_coder",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@com_google_riegeli//riegeli/records:record_reader",
        "@com_google_riegeli//riegeli/records:record_writer",
    ],
)
