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

load("@com_google_protobuf//bazel:proto_library.bzl", "proto_library")
load("@com_google_protobuf//bazel:py_proto_library.bzl", "py_proto_library")
load("@rules_python//python:defs.bzl", "py_library", "py_test")
load("//intrinsic/util/proto/build_defs:descriptor_set.bzl", "proto_source_code_info_transitive_descriptor_set")

package(
    default_testonly = True,
    default_visibility = ["//visibility:public"],
)

proto_library(
    name = "test_message_proto",
    testonly = True,
    srcs = ["test_message.proto"],
    deps = [
        "@com_google_protobuf//:any_proto",
        "@com_google_protobuf//:duration_proto",
    ],
)

py_proto_library(
    name = "test_message_py_pb2",
    testonly = True,
    deps = [":test_message_proto"],
)

proto_library(
    name = "test_skill_params_proto",
    testonly = True,
    srcs = ["test_skill_params.proto"],
    deps = [
        ":test_message_proto",
        "//intrinsic/assets/proto/v1:resolved_dependency_proto",
        "//intrinsic/icon/proto:joint_space_proto",
        "//intrinsic/math/proto:pose_proto",
        "//intrinsic/motion_planning/proto:motion_target_proto",
        "//intrinsic/perception/proto/v1:pose_estimator_id_proto",
        "//intrinsic/world/proto:collision_settings_proto",
        "//intrinsic/world/proto:object_world_refs_proto",
        "//intrinsic/world/proto:robot_payload_proto",
        "//third_party/ros2/ros_interfaces/jazzy/geometry_msgs/msg:pose_proto",
        "@com_google_protobuf//:duration_proto",
    ],
)

py_proto_library(
    name = "test_skill_params_py_pb2",
    testonly = True,
    deps = [":test_skill_params_proto"],
)

proto_source_code_info_transitive_descriptor_set(
    name = "test_skill_params_proto_descriptors",
    testonly = True,
    visibility = ["//intrinsic/solutions:__subpackages__"],
    deps = [":test_skill_params_proto"],
)

py_library(
    name = "compare",
    srcs = ["compare.py"],
    visibility = ["//intrinsic:public_api_users"],
    deps = ["@com_google_protobuf//:protobuf_python"],
)

py_test(
    name = "compare_test",
    srcs = ["compare_test.py"],
    deps = [
        ":compare",
        ":test_message_py_pb2",
        "@com_google_absl_py//absl/testing:absltest",
        "@com_google_absl_py//absl/testing:parameterized",
    ],
)

py_library(
    name = "skill_test_utils",
    testonly = True,
    srcs = ["skill_test_utils.py"],
    visibility = ["//intrinsic:public_api_users"],
    deps = [
        "//intrinsic/assets:id_utils_py",
        "//intrinsic/assets/configuration:asset_configuration_client",
        "//intrinsic/assets/install:installed_assets_client",
        "//intrinsic/assets/processes/proto:process_asset_py_pb2",
        "//intrinsic/assets/proto:asset_tag_py_pb2",
        "//intrinsic/assets/proto:asset_type_py_pb2",
        "//intrinsic/assets/proto:documentation_py_pb2",
        "//intrinsic/assets/proto:id_py_pb2",
        "//intrinsic/assets/proto:installed_assets_py_pb2",
        "//intrinsic/assets/proto:metadata_py_pb2",
        "//intrinsic/assets/proto:view_py_pb2",
        "//intrinsic/assets/proto/v1:asset_configuration_py_pb2",
        "//intrinsic/executive/proto:behavior_tree_py_pb2",
        "//intrinsic/resources/client:resource_registry_client",
        "//intrinsic/resources/proto:resource_handle_py_pb2",
        "//intrinsic/resources/proto:resource_registry_py_pb2",
        "//intrinsic/skills/client:skill_registry_client",
        "//intrinsic/skills/proto:equipment_py_pb2",
        "//intrinsic/skills/proto:processed_skill_manifest_py_pb2",
        "//intrinsic/skills/proto:skill_registry_py_pb2",
        "//intrinsic/skills/proto:skills_py_pb2",
        "//intrinsic/util/proto:descriptors_py",
        "@com_google_protobuf//:protobuf_python",
    ],
)
