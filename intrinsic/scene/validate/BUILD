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

package(default_visibility = ["//visibility:public"])

cc_library(
    name = "joint_sweep_collision",
    srcs = ["joint_sweep_collision.cc"],
    hdrs = ["joint_sweep_collision.h"],
    implementation_deps = [
        "//intrinsic/scene/proto/v1:entity_cc_proto",
        "//intrinsic/util/status:status_macros",
        "//intrinsic/world/proto:kinematics_component_cc_proto",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/strings:string_view",
    ],
    tags = ["clang-tidy"],
    visibility = ["//visibility:private"],
    deps = [
        ":scene_object_collision_evaluator",
        "//intrinsic/geometry/storage:geometry_deserializer",
        "//intrinsic/scene/proto/v1:scene_object_cc_proto",
        "//intrinsic/scene/scene_object:scene_object_view",
        "@abseil-cpp//absl/base:nullability",
        "@abseil-cpp//absl/status:statusor",
    ],
)

cc_library(
    name = "large_mesh",
    srcs = ["large_mesh.cc"],
    hdrs = ["large_mesh.h"],
    tags = ["clang-tidy"],
    deps = [
        "//intrinsic/eigenmath",
        "//intrinsic/geometry/api:axis_aligned_bounding_box_3d",
        "//intrinsic/geometry/api:compute_axis_aligned_bounding_box_3d",
        "//intrinsic/geometry/api:geometry",
        "//intrinsic/util/status:status_macros",
        "//intrinsic/world/hashing",
        "@abseil-cpp//absl/container:flat_hash_map",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/strings",
    ],
)

cc_library(
    name = "scene_object_collision_evaluator",
    srcs = ["scene_object_collision_evaluator.cc"],
    hdrs = ["scene_object_collision_evaluator.h"],
    implementation_deps = [
        "//intrinsic/geometry/api:affine_transform_of_geometry",
        "//intrinsic/geometry/api:io",
        "//intrinsic/math:pose3",
        "//intrinsic/scene/proto/v1:collision_rules_cc_proto",
        "//intrinsic/scene/proto/v1:entity_cc_proto",
        "//intrinsic/scene/proto/v1:scene_object_cc_proto",
        "//intrinsic/util/status:status_macros",
        "//intrinsic/world:geometry_types",
        "//intrinsic/world/proto:geometry_component_cc_proto",
        "//intrinsic/world/proto:kinematics_component_cc_proto",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/strings",
        "@coal",
    ],
    visibility = ["//visibility:private"],
    deps = [
        "//intrinsic/geometry/coal:coal_conversion",
        "//intrinsic/geometry/storage:geometry_deserializer",
        "//intrinsic/scene/scene_object:scene_object_view",
        "@abseil-cpp//absl/base:nullability",
        "@abseil-cpp//absl/container:flat_hash_map",
        "@abseil-cpp//absl/log:absl_check",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings:str_format",
        "@abseil-cpp//absl/strings:string_view",
    ],
)

cc_library(
    name = "scene_object_validation",
    srcs = ["scene_object_validation.cc"],
    hdrs = ["scene_object_validation.h"],
    deps = [
        "//intrinsic/kinematics/types:cartesian_limits",
        "//intrinsic/math:pose3",
        "//intrinsic/math:proto_conversion",
        "//intrinsic/scene:constants",
        "//intrinsic/scene/conversion:object_properties_conversion",
        "//intrinsic/scene/conversion:scene_object_model_utils",
        "//intrinsic/scene/proto/v1:collision_rules_cc_proto",
        "//intrinsic/scene/proto/v1:entity_cc_proto",
        "//intrinsic/scene/proto/v1:object_properties_cc_proto",
        "//intrinsic/scene/proto/v1:scene_object_cc_proto",
        "//intrinsic/util/status:status_macros",
        "//intrinsic/world/proto:kinematics_component_cc_proto",
        "@abseil-cpp//absl/container:flat_hash_map",
        "@abseil-cpp//absl/container:flat_hash_set",
        "@abseil-cpp//absl/log",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/types:span",
        "@com_google_protobuf//:protobuf",
    ],
)

cc_library(
    name = "scene_object_validate_geo",
    srcs = ["scene_object_validate_geo.cc"],
    hdrs = ["scene_object_validate_geo.h"],
    tags = ["clang-tidy"],
    deps = [
        "//intrinsic/eigenmath",
        "//intrinsic/geometry/api:apply_material_properties",
        "//intrinsic/geometry/api:geometry",
        "//intrinsic/geometry/api:renderable",
        "//intrinsic/geometry/api:validate_mesh",
        "//intrinsic/geometry/proto/v1:geometric_transform_cc_proto",
        "//intrinsic/geometry/proto/v1:geometry_cc_proto",
        "//intrinsic/geometry/proto/v1:transformed_geometry_cc_proto",
        "//intrinsic/geometry/storage:geometry_deserializer",
        "//intrinsic/math:proto_conversion",
        "//intrinsic/scene/proto/v1:entity_cc_proto",
        "//intrinsic/scene/proto/v1:scene_object_cc_proto",
        "//intrinsic/util/status:status_macros",
        "//intrinsic/world/proto:geometry_component_cc_proto",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/strings",
    ],
)
