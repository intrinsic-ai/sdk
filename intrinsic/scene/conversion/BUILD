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

# Libraries for conversion to Scene Object data structures.

load("@rules_cc//cc:cc_library.bzl", "cc_library")

package(default_visibility = ["//visibility:public"])

cc_library(
    name = "mesh_stats_conversion",
    srcs = ["mesh_stats_conversion.cc"],
    hdrs = ["mesh_stats_conversion.h"],
    tags = ["clang-tidy"],
    deps = [
        "//intrinsic/eigenmath",
        "//intrinsic/geometry/api:axis_aligned_bounding_box_3d",
        "//intrinsic/geometry/mesh:mesh_stats",
        "//intrinsic/math/proto:point_cc_proto",
        "//intrinsic/math/proto:vector3_cc_proto",
        "//intrinsic/scene/proto/v1:geometry_stats_cc_proto",
        "@abseil-cpp//absl/status:statusor",
    ],
)

cc_library(
    name = "object_properties_conversion",
    srcs = ["object_properties_conversion.cc"],
    hdrs = ["object_properties_conversion.h"],
    tags = ["clang-tidy"],
    visibility = [
        "//intrinsic/scene/sdf:__pkg__",
        "//intrinsic/scene/sdf:__subpackages__",
        "//intrinsic/scene/util:__subpackages__",
        "//intrinsic/scene/validate:__pkg__",
        "//intrinsic/world:__subpackages__",
    ],
    deps = [
        "//intrinsic/icon/proto:eigen_conversion",
        "//intrinsic/kinematics/types:cartesian_limits",
        "//intrinsic/scene/proto/v1:object_properties_cc_proto",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
    ],
)

cc_library(
    name = "scene_object_model_utils",
    srcs = ["scene_object_model_utils.cc"],
    hdrs = ["scene_object_model_utils.h"],
    deps = [
        "//intrinsic/eigenmath",
        "//intrinsic/math:pose3",
        "//intrinsic/math:proto_conversion",
        "//intrinsic/scene/proto/v1:entity_cc_proto",
        "//intrinsic/util/status:status_macros",
        "//intrinsic/world/proto:kinematics_component_cc_proto",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
    ],
)

cc_library(
    name = "scene_object_to_glb",
    srcs = ["scene_object_to_glb.cc"],
    hdrs = ["scene_object_to_glb.h"],
    tags = ["clang-tidy"],
    deps = [
        "//intrinsic/eigenmath",
        "//intrinsic/geometry/api:apply_material_properties",
        "//intrinsic/geometry/api:geometric_transform",
        "//intrinsic/geometry/api:geometry",
        "//intrinsic/geometry/api:io",
        "//intrinsic/geometry/api:renderable",
        "//intrinsic/geometry/api:renderable_generation",
        "//intrinsic/geometry/gltf:gltf_io",
        "//intrinsic/geometry/gltf:gltf_materials",
        "//intrinsic/geometry/gltf:gltf_merge",
        "//intrinsic/geometry/gltf:unpack_renderable",
        "//intrinsic/geometry/proto/v1:geometry_cc_proto",
        "//intrinsic/geometry/proto/v1:material_cc_proto",
        "//intrinsic/geometry/proto/v1:transformed_geometry_cc_proto",
        "//intrinsic/geometry/storage:geometry_library",
        "//intrinsic/math:pose3",
        "//intrinsic/scene/proto/v1:entity_cc_proto",
        "//intrinsic/scene/proto/v1:scene_object_cc_proto",
        "//intrinsic/scene/scene_object:scene_object_view",
        "//intrinsic/util/status:status_macros",
        "//intrinsic/world:geometry_types",
        "//intrinsic/world/proto:geometry_component_cc_proto",
        "@abseil-cpp//absl/container:flat_hash_map",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@tinygltf",
    ],
)

cc_library(
    name = "user_data",
    srcs = ["user_data.cc"],
    hdrs = ["user_data.h"],
    tags = ["clang-tidy"],
    deps = [
        "//intrinsic/scene/proto/v1:scene_object_cc_proto",
        "//intrinsic/util/proto:descriptors",
        "//intrinsic/util/proto:dynamic_message_parser",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@com_google_protobuf//:protobuf",
    ],
)
