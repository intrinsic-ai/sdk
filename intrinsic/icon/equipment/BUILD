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

load("@ai_intrinsic_sdks_pip_deps//:requirements.bzl", "requirement")
load("@com_google_protobuf//bazel:cc_proto_library.bzl", "cc_proto_library")
load("@com_google_protobuf//bazel:proto_library.bzl", "proto_library")
load("@com_google_protobuf//bazel:py_proto_library.bzl", "py_proto_library")
load("@intrinsic_js_rules//:defs.bzl", "js_library")
load("@io_bazel_rules_go//proto:def.bzl", "go_proto_library")
load("@rules_cc//cc:cc_library.bzl", "cc_library")
load("@rules_python//python:defs.bzl", "py_library")

package(default_visibility = ["//visibility:public"])

cc_library(
    name = "channel_factory",
    srcs = ["channel_factory.cc"],
    hdrs = ["channel_factory.h"],
    deps = [
        "//intrinsic/connect/cc/grpc:channel",
        "//intrinsic/util/grpc:channel",
        "//intrinsic/util/grpc:channel_interface",
        "//intrinsic/util/grpc:connection_params",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/time",
    ],
)

cc_library(
    name = "equipment_utils",
    srcs = ["equipment_utils.cc"],
    hdrs = ["equipment_utils.h"],
    deps = [
        ":channel_factory",
        "//intrinsic/connect/cc/grpc:channel",
        "//intrinsic/icon/equipment:icon_equipment_cc_proto",
        "//intrinsic/skills/cc:equipment_pack",
        "//intrinsic/skills/cc:skill_utils",
        "//intrinsic/skills/proto:equipment_cc_proto",
        "//intrinsic/util/grpc:channel_interface",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/time",
    ],
)

cc_library(
    name = "resolved_dependency_utils",
    srcs = ["resolved_dependency_utils.cc"],
    hdrs = ["resolved_dependency_utils.h"],
    deps = [
        "//intrinsic/assets:interface_utils",
        "//intrinsic/assets/dependencies:channel_factory_cc",
        "//intrinsic/assets/proto/v1:resolved_dependency_cc_proto",
        "//intrinsic/connect/cc/grpc:channel",
        "//intrinsic/icon/control/parts/hal/force_torque_sensor_part:hal_force_torque_sensor_part_config_cc_proto",
        "//intrinsic/icon/equipment:force_control_settings_cc_proto",
        "//intrinsic/icon/proto/v1:service_cc_grpc_proto",
        "//intrinsic/icon/proto/v1:service_cc_proto",
        "//intrinsic/icon/proto/v1:types_cc_proto",
        "//intrinsic/util/grpc:channel",
        "//intrinsic/util/grpc:channel_interface",
        "//intrinsic/util/status:status_conversion_grpc",
        "//intrinsic/util/status:status_macros",
        "//intrinsic/world/objects:kinematic_object",
        "//intrinsic/world/objects:object_world_client",
        "//intrinsic/world/objects:object_world_ids",
        "//intrinsic/world/proto:object_world_refs_cc_proto",
        "//intrinsic/world/util:object_reference_utils",
        "@abseil-cpp//absl/container:flat_hash_map",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/time",
        "@com_github_grpc_grpc//:grpc++",
    ],
)

js_library(
    name = "icon_equipment_jspb_proto",
    deps = ["//intrinsic/icon/equipment:icon_equipment_proto"],
)

js_library(
    name = "force_control_settings_jspb_proto",
    deps = ["//intrinsic/icon/equipment:force_control_settings_proto"],
)

py_library(
    name = "equipment_utils_py",
    srcs = ["equipment_utils.py"],
    deps = [
        "//intrinsic/icon/equipment:icon_equipment_py_pb2",
        "//intrinsic/icon/python:icon",
        "//intrinsic/resources/proto:resource_handle_py_pb2",
        "//intrinsic/skills/proto:equipment_py_pb2",
        "//intrinsic/util/grpc:connection",
        "@com_google_absl_py//absl/logging",
    ],
)

py_library(
    name = "resolved_dependency_utils_py",
    srcs = ["resolved_dependency_utils.py"],
    deps = [
        "//intrinsic/assets:interface_utils_py",
        "//intrinsic/assets/dependencies:utils_py",
        "//intrinsic/assets/proto/v1:resolved_dependency_py_pb2",
        "//intrinsic/icon/control/parts/hal/force_torque_sensor_part:hal_force_torque_sensor_part_config_py_pb2",
        "//intrinsic/icon/equipment:force_control_settings_py_pb2",
        "//intrinsic/icon/proto/v1:service_py_pb2",
        "//intrinsic/icon/proto/v1:service_py_pb2_grpc",
        "//intrinsic/icon/proto/v1:types_py_pb2",
        "//intrinsic/icon/python:icon",
        "//intrinsic/world/proto:object_world_refs_py_pb2",
        "//intrinsic/world/python:object_world_client",
        "//intrinsic/world/python:object_world_ids",
        "//intrinsic/world/python:object_world_resources",
        requirement("grpcio"),
    ],
)

proto_library(
    name = "force_control_settings_proto",
    srcs = ["force_control_settings.proto"],
    deps = ["//intrinsic/icon/proto:cart_space_proto"],
)

cc_proto_library(
    name = "force_control_settings_cc_proto",
    deps = [":force_control_settings_proto"],
)

go_proto_library(
    name = "force_control_settings_go_proto",
    importpath = "intrinsic/icon/equipment/force_control_settings_go_proto",
    protos = [":force_control_settings_proto"],
    deps = [
        "//intrinsic/icon/proto:cart_space_go_proto",
    ],
)

py_proto_library(
    name = "force_control_settings_py_pb2",
    deps = [":force_control_settings_proto"],
)

proto_library(
    name = "icon_equipment_proto",
    srcs = ["icon_equipment.proto"],
    deps = [
        ":force_control_settings_proto",
        "//intrinsic/hardware/gpio:gpio_service_equipment_proto",
    ],
)

cc_proto_library(
    name = "icon_equipment_cc_proto",
    deps = [":icon_equipment_proto"],
)

go_proto_library(
    name = "icon_equipment_go_proto",
    importpath = "intrinsic/icon/equipment/icon_equipment_go_proto",
    protos = [":icon_equipment_proto"],
    deps = [
        ":force_control_settings_go_proto",
        "//intrinsic/hardware/gpio:gpio_service_equipment_go_proto",
    ],
)

py_proto_library(
    name = "icon_equipment_py_pb2",
    deps = [":icon_equipment_proto"],
)
