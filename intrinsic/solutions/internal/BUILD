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

# Solution building Python libraries.

load("@ai_intrinsic_sdks_pip_deps//:requirements.bzl", "requirement")
load("@com_google_protobuf//bazel:proto_library.bzl", "proto_library")
load("@com_google_protobuf//bazel:py_proto_library.bzl", "py_proto_library")
load("@rules_python//python:defs.bzl", "py_library", "py_test")

package(default_visibility = ["//intrinsic/solutions:__subpackages__"])

py_library(
    name = "process_providing",
    srcs = ["process_providing.py"],
    deps = [
        ":referenced_assets",
        "//intrinsic/assets:id_utils_py",
        "//intrinsic/assets/install:installed_assets_client",
        "//intrinsic/assets/processes/proto:process_asset_py_pb2",
        "//intrinsic/assets/proto:asset_type_py_pb2",
        "//intrinsic/assets/proto:installed_assets_py_pb2",
        "//intrinsic/assets/proto:metadata_py_pb2",
        "//intrinsic/assets/proto:view_py_pb2",
        "//intrinsic/executive/proto:behavior_tree_py_pb2",
        "//intrinsic/frontend/solution_service/proto:solution_service_py_pb2",
        "//intrinsic/frontend/solution_service/proto:solution_service_py_pb2_grpc",
        "//intrinsic/solutions:behavior_tree",
        "//intrinsic/solutions:providers",
        "//intrinsic/util/grpc:error_handling",
        requirement("grpcio"),
        "@com_google_protobuf//:protobuf_python",
    ],
)

py_test(
    name = "process_providing_test",
    srcs = ["process_providing_test.py"],
    deps = [
        ":behavior_call",
        ":process_providing",
        ":referenced_assets",
        "//intrinsic/assets/install:installed_assets_client",
        "//intrinsic/assets/processes/proto:process_asset_py_pb2",
        "//intrinsic/assets/proto:asset_type_py_pb2",
        "//intrinsic/assets/proto:id_py_pb2",
        "//intrinsic/assets/proto:installed_assets_py_pb2",
        "//intrinsic/assets/proto:metadata_py_pb2",
        "//intrinsic/assets/proto:view_py_pb2",
        "//intrinsic/assets/proto/v1:reference_py_pb2",
        "//intrinsic/executive/proto:behavior_tree_py_pb2",
        "//intrinsic/frontend/solution_service/proto:solution_service_py_pb2",
        "//intrinsic/skills/proto:skills_py_pb2",
        "//intrinsic/solutions:behavior_tree",
        requirement("grpcio"),
        "@com_google_absl_py//absl/testing:absltest",
        "@com_google_googleapis//google/rpc:code_py_proto",
        "@com_google_googleapis//google/rpc:status_py_proto",
        "@com_google_protobuf//:protobuf_python",
    ],
)

py_library(
    name = "referenced_assets",
    srcs = ["referenced_assets.py"],
    deps = [
        "//intrinsic/assets:id_utils_py",
        "//intrinsic/assets/install:installed_assets_client",
        "//intrinsic/assets/processes/proto:process_asset_py_pb2",
        "//intrinsic/assets/proto:asset_type_py_pb2",
        "//intrinsic/assets/proto:installed_assets_py_pb2",
        "//intrinsic/assets/proto:view_py_pb2",
        "//intrinsic/assets/proto/v1:reference_py_pb2",
        "//intrinsic/executive/proto:behavior_tree_py_pb2",
        "//intrinsic/executive/py:behavior_tree_visitor",
        "//intrinsic/solutions:behavior_tree",
        requirement("grpcio"),
    ],
)

py_test(
    name = "referenced_assets_test",
    srcs = ["referenced_assets_test.py"],
    deps = [
        ":referenced_assets",
        "//intrinsic/assets:id_utils_py",
        "//intrinsic/assets/install:installed_assets_client",
        "//intrinsic/assets/processes/proto:process_asset_py_pb2",
        "//intrinsic/assets/proto:asset_type_py_pb2",
        "//intrinsic/assets/proto:id_py_pb2",
        "//intrinsic/assets/proto:installed_assets_py_pb2",
        "//intrinsic/assets/proto:metadata_py_pb2",
        "//intrinsic/assets/proto:view_py_pb2",
        "//intrinsic/assets/proto/v1:reference_py_pb2",
        "//intrinsic/executive/proto:behavior_call_py_pb2",
        "//intrinsic/executive/proto:behavior_tree_py_pb2",
        "//intrinsic/solutions:behavior_tree",
        requirement("grpcio"),
        "@com_google_absl_py//absl/testing:absltest",
    ],
)

py_library(
    name = "actions",
    srcs = ["actions.py"],
    deps = [
        "//intrinsic/executive/proto:behavior_call_py_pb2",
        "//intrinsic/solutions:blackboard_value",
        "//intrinsic/solutions:utils",
    ],
)

py_library(
    name = "code_execution",
    srcs = ["code_execution.py"],
    deps = [
        ":skill_utils",
        "//intrinsic/executive/proto:code_execution_py_pb2",
        "//intrinsic/solutions:blackboard_value",
        "//intrinsic/solutions:proto_building",
    ],
)

py_test(
    name = "code_execution_test",
    srcs = ["code_execution_test.py"],
    deps = [
        ":code_execution",
        "//intrinsic/executive/proto:code_execution_py_pb2",
        "//intrinsic/solutions:cel",
        "//intrinsic/solutions:proto_building",
        "//intrinsic/solutions/testing:compare",
        "@com_google_absl_py//absl/testing:absltest",
        "@com_google_protobuf//:protobuf_python",
    ],
)

py_library(
    name = "code_execution_client",
    srcs = ["code_execution_client.py"],
    deps = [
        "//intrinsic/executive/proto:code_execution_info_service_py_pb2",
        "//intrinsic/executive/proto:code_execution_info_service_py_pb2_grpc",
        "//intrinsic/executive/proto:code_execution_py_pb2",
        "//intrinsic/solutions:behavior_tree",
        "//intrinsic/util/grpc:error_handling",
        requirement("grpcio"),
    ],
)

py_test(
    name = "code_execution_client_test",
    srcs = ["code_execution_client_test.py"],
    deps = [
        ":code_execution_client",
        "//intrinsic/executive/proto:behavior_call_py_pb2",
        "//intrinsic/executive/proto:code_execution_info_service_py_pb2",
        "//intrinsic/executive/proto:code_execution_py_pb2",
        "//intrinsic/solutions:behavior_tree",
        "//intrinsic/solutions:proto_building",
        requirement("grpcio"),
        "@com_google_absl_py//absl/testing:absltest",
        "@com_google_protobuf//:protobuf_python",
    ],
)

py_library(
    name = "behavior_call",
    srcs = ["behavior_call.py"],
    deps = [
        ":actions",
        "//intrinsic/executive/proto:behavior_call_py_pb2",
        "//intrinsic/solutions:blackboard_value",
    ],
)

py_test(
    name = "behavior_call_test",
    srcs = ["behavior_call_test.py"],
    data = [
        "//intrinsic/solutions/testing:test_skill_params_proto_descriptors",
    ],
    deps = [
        ":actions",
        ":behavior_call",
        "//intrinsic/executive/proto:behavior_call_py_pb2",
        "//intrinsic/solutions/testing:compare",
        "@com_google_absl_py//absl/testing:absltest",
        "@com_google_protobuf//:protobuf_python",
    ],
)

py_library(
    name = "blackboard",
    srcs = ["blackboard.py"],
    deps = [
        ":skill_utils",
        "//intrinsic/executive/proto:blackboard_service_py_pb2",
        "//intrinsic/executive/proto:blackboard_service_py_pb2_grpc",
        "//intrinsic/proto_tools/registry:proto_registry_client",
        "//intrinsic/solutions:blackboard_value",
        "//intrinsic/solutions:ipython",
        "//intrinsic/solutions:utils",
        "//intrinsic/util/grpc:error_handling",
        "//intrinsic/util/status:extended_status_py_pb2",
        "@com_google_protobuf//:protobuf_python",
    ],
)

py_test(
    name = "blackboard_test",
    srcs = ["blackboard_test.py"],
    deps = [
        ":blackboard",
        ":skill_providing",
        ":skill_utils",
        "//intrinsic/executive/proto:blackboard_service_py_pb2",
        "//intrinsic/solutions:blackboard_value",
        "//intrinsic/solutions/testing:skill_test_utils",
        "//intrinsic/solutions/testing:test_message_py_pb2",
        "//intrinsic/util/proto:descriptors_py",
        "//intrinsic/util/status:extended_status_py_pb2",
        "@com_google_absl_py//absl/testing:absltest",
        "@com_google_protobuf//:protobuf_python",
    ],
)

py_library(
    name = "resources",
    srcs = ["resources.py"],
    deps = [
        "//intrinsic/resources/client:resource_registry_client",
        "//intrinsic/resources/proto:resource_handle_py_pb2",
        "//intrinsic/solutions:provided",
        "//intrinsic/solutions:providers",
    ],
)

py_test(
    name = "resources_test",
    srcs = ["resources_test.py"],
    deps = [
        ":resources",
        "//intrinsic/resources/proto:resource_handle_py_pb2",
        "//intrinsic/solutions:provided",
        "@com_google_absl_py//absl/testing:absltest",
    ],
)

py_library(
    name = "skill_utils",
    srcs = ["skill_utils.py"],
    deps = [
        "//intrinsic/assets/proto/v1:resolved_dependency_py_pb2",
        "//intrinsic/icon/proto:joint_space_py_pb2",
        "//intrinsic/math/proto:pose_py_pb2",
        "//intrinsic/math/python:data_types",
        "//intrinsic/math/python:proto_conversion",
        "//intrinsic/math/python:ros_proto_conversion",
        "//intrinsic/motion_planning/proto:motion_target_py_pb2",
        "//intrinsic/perception/proto/v1:pose_estimator_id_py_pb2",
        "//intrinsic/resources/proto:resource_handle_py_pb2",
        "//intrinsic/skills/client:skill_registry_client",
        "//intrinsic/solutions:blackboard_value",
        "//intrinsic/solutions:cel",
        "//intrinsic/solutions:pose_estimation",
        "//intrinsic/solutions:provided",
        "//intrinsic/solutions:utils",
        "//intrinsic/solutions:worlds",
        "//intrinsic/util/proto:descriptors_py",
        "//intrinsic/world/proto:collision_settings_py_pb2",
        "//intrinsic/world/proto:object_world_refs_py_pb2",
        "//intrinsic/world/proto:robot_payload_py_pb2",
        "//intrinsic/world/python:object_world_resources",
        "//intrinsic/world/robot_payload/python:robot_payload",
        "//third_party/ros2/ros_interfaces/jazzy/geometry_msgs/msg:pose_py_pb2",
        requirement("grpcio"),
        "@com_google_protobuf//:protobuf_python",
    ],
)

py_test(
    name = "skill_utils_external_test",
    srcs = ["skill_utils_external_test.py"],
    deps = [
        ":skill_utils",
        "//intrinsic/icon/proto:joint_space_py_pb2",
        "//intrinsic/solutions:worlds",
        "//intrinsic/solutions/testing:compare",
        "//intrinsic/solutions/testing:test_skill_params_py_pb2",
        "//intrinsic/world/proto:collision_settings_py_pb2",
        "//intrinsic/world/proto:object_world_service_py_pb2",
        "//intrinsic/world/python:object_world_resources",
        "@com_google_absl_py//absl/testing:absltest",
    ],
)

py_library(
    name = "skill_generation",
    srcs = ["skill_generation.py"],
    deps = [
        ":skill_utils",
        "//intrinsic/assets:id_utils_py",
        "//intrinsic/assets/configuration:asset_configuration_client",
        "//intrinsic/assets/proto:id_py_pb2",
        "//intrinsic/executive/proto:behavior_call_py_pb2",
        "//intrinsic/skills/proto:equipment_py_pb2",
        "//intrinsic/solutions:blackboard_value",
        "//intrinsic/solutions:cel",
        "//intrinsic/solutions:provided",
        "//intrinsic/solutions:utils",
        requirement("grpcio"),
        "@com_google_protobuf//:protobuf_python",
    ],
)

py_library(
    name = "skill_providing",
    srcs = ["skill_providing.py"],
    visibility = [
        "//intrinsic/solutions:__subpackages__",
    ],
    deps = [
        ":resources",
        ":skill_generation",
        ":skill_utils",
        "//intrinsic/assets/configuration:asset_configuration_client",
        "//intrinsic/assets/install:installed_assets_client",
        "//intrinsic/assets/proto:asset_tag_py_pb2",
        "//intrinsic/assets/proto:asset_type_py_pb2",
        "//intrinsic/assets/proto:id_py_pb2",
        "//intrinsic/assets/proto:installed_assets_py_pb2",
        "//intrinsic/assets/proto:view_py_pb2",
        "//intrinsic/resources/client:resource_registry_client",
        "//intrinsic/skills/client:skill_registry_client",
        "//intrinsic/solutions:provided",
        "//intrinsic/solutions:providers",
        "//intrinsic/util/proto:descriptors_py",
    ],
)

py_test(
    name = "skill_providing_test",
    srcs = ["skill_providing_test.py"],
    data = [
        "//intrinsic/solutions/testing:test_skill_params_proto_descriptors",
    ],
    deps = [
        ":actions",
        ":skill_generation",
        ":skill_providing",
        ":skill_utils",
        "//intrinsic/assets/configuration:asset_configuration_client",
        "//intrinsic/assets/proto:id_py_pb2",
        "//intrinsic/executive/proto:behavior_call_py_pb2",
        "//intrinsic/math/proto:point_py_pb2",
        "//intrinsic/math/proto:pose_py_pb2",
        "//intrinsic/math/proto:quaternion_py_pb2",
        "//intrinsic/math/python:data_types",
        "//intrinsic/math/python:proto_conversion",
        "//intrinsic/resources/proto:resource_handle_py_pb2",
        "//intrinsic/skills/client:skill_registry_client",
        "//intrinsic/skills/proto:equipment_py_pb2",
        "//intrinsic/solutions:blackboard_value",
        "//intrinsic/solutions:cel",
        "//intrinsic/solutions:provided",
        "//intrinsic/solutions/testing:compare",
        "//intrinsic/solutions/testing:skill_test_utils",
        "//intrinsic/solutions/testing:test_message_py_pb2",
        "//intrinsic/solutions/testing:test_skill_params_py_pb2",
        "//third_party/ros2/ros_interfaces/jazzy/geometry_msgs/msg:point_py_pb2",
        "//third_party/ros2/ros_interfaces/jazzy/geometry_msgs/msg:pose_py_pb2",
        "//third_party/ros2/ros_interfaces/jazzy/geometry_msgs/msg:quaternion_py_pb2",
        requirement("grpcio"),
        "@com_google_absl_py//absl/testing:absltest",
        "@com_google_absl_py//absl/testing:parameterized",
        "@com_google_protobuf//:protobuf_python",
        "@rules_python//python/runfiles",
    ],
)

py_library(
    name = "stubs",
    srcs = ["stubs.py"],
    deps = [
        ":skill_generation",
        ":skill_utils",
        "//intrinsic/math/python:data_types",
        "//intrinsic/solutions:provided",
        "//intrinsic/solutions:providers",
        "@ai_intrinsic_sdks_pip_deps//black",
        "@ai_intrinsic_sdks_pip_deps//typing_extensions",
    ],
)

proto_library(
    name = "stubs_test_proto",
    testonly = True,
    srcs = ["stubs_test.proto"],
    deps = [
        "//intrinsic/math/proto:pose_proto",
        "//intrinsic/world/proto:object_world_refs_proto",
        "@com_google_protobuf//:duration_proto",
    ],
)

py_proto_library(
    name = "stubs_test_py_pb2",
    testonly = True,
    deps = [":stubs_test_proto"],
)

py_test(
    name = "stubs_test",
    srcs = ["stubs_test.py"],
    deps = [
        ":skill_providing",
        ":stubs",
        ":stubs_test_py_pb2",
        "//intrinsic/solutions/testing:skill_test_utils",
        "@com_google_absl_py//absl/testing:absltest",
        "@rules_python//python/runfiles",
    ],
)

py_library(
    name = "text_formatting",
    srcs = ["text_formatting.py"],
)

py_test(
    name = "text_formatting_test",
    srcs = ["text_formatting_test.py"],
    deps = [
        ":text_formatting",
        "@com_google_absl_py//absl/testing:absltest",
    ],
)
