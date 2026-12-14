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
load("@rules_cc//cc:cc_library.bzl", "cc_library")
load("@rules_cc//cc:cc_test.bzl", "cc_test")
load("@rules_python//python:defs.bzl", "py_library", "py_test")
load("//bazel:go_macros.bzl", "go_library", "go_test")

go_library(
    name = "utils",
    srcs = ["utils.go"],
    importpath = "intrinsic/assets/dependencies/utils",
    visibility = ["//intrinsic:public_api_users"],
    deps = [
        "//intrinsic/assets/data/proto/v1:data_assets_go_proto",
        "//intrinsic/assets/instances/connect",
        "//intrinsic/assets/proto:field_metadata_go_proto",
        "//intrinsic/assets/proto/v1:grpc_connection_go_proto",
        "//intrinsic/assets/proto/v1:resolved_dependency_go_proto",
        "@com_github_golang_glog//:go_default_library",
        "@org_golang_google_grpc//:go_default_library",
        "@org_golang_google_grpc//credentials/insecure:go_default_library",
        "@org_golang_google_protobuf//proto",
        "@org_golang_google_protobuf//reflect/protoreflect:go_default_library",
        "@org_golang_google_protobuf//types/descriptorpb:go_default_library",
        "@org_golang_google_protobuf//types/known/anypb",
    ],
)

go_test(
    name = "utils_test",
    srcs = ["utils_test.go"],
    embed = [":utils"],
    importpath = "intrinsic/assets/dependencies/utils_test",
    deps = [
        "//intrinsic/assets/data:fakedataassets",
        "//intrinsic/assets/data/proto/v1:data_asset_go_proto",
        "//intrinsic/assets/dependencies/testing:test_configs_go_proto",
        "//intrinsic/assets/instances/connect/testing:test_service_go_proto",
        "//intrinsic/assets/proto:asset_type_go_proto",
        "//intrinsic/assets/proto:id_go_proto",
        "//intrinsic/assets/proto:metadata_go_proto",
        "//intrinsic/assets/proto/v1:grpc_connection_go_proto",
        "//intrinsic/assets/proto/v1:resolved_dependency_go_proto",
        "//intrinsic/testing:grpctest",
        "//intrinsic/util/proto:descriptor",
        "//intrinsic/util/proto/testing:prototestutil",
        "@com_github_google_go_cmp//cmp:go_default_library",
        "@org_golang_google_grpc//:go_default_library",
        "@org_golang_google_grpc//metadata:go_default_library",
        "@org_golang_google_protobuf//reflect/protoreflect:go_default_library",
        "@org_golang_google_protobuf//testing/protocmp:go_default_library",
        "@org_golang_google_protobuf//types/known/anypb",
        "@org_golang_google_protobuf//types/known/emptypb",
    ],
)

cc_library(
    name = "channel_factory_cc",
    srcs = ["channel_factory.cc"],
    hdrs = ["channel_factory.h"],
    visibility = ["//intrinsic:public_api_users"],
    deps = [
        ":utils_cc",
        "//intrinsic/assets/proto/v1:resolved_dependency_cc_proto",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/strings:string_view",
        "@abseil-cpp//absl/types:span",
        "@com_github_grpc_grpc//:grpc++",
    ],
)

cc_library(
    name = "fake_channel_factory_cc",
    testonly = True,
    srcs = ["fake_channel_factory.cc"],
    hdrs = ["fake_channel_factory.h"],
    visibility = ["//intrinsic:public_api_users"],
    deps = [
        ":channel_factory_cc",
        ":utils_cc",
        "//intrinsic/assets/proto/v1:resolved_dependency_cc_proto",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/container:flat_hash_map",
        "@abseil-cpp//absl/log:check",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/strings:string_view",
        "@abseil-cpp//absl/types:span",
        "@com_github_grpc_grpc//:grpc++",
    ],
)

cc_test(
    name = "channel_factory_test_cc",
    srcs = ["channel_factory_test.cc"],
    deps = [
        ":channel_factory_cc",
        ":fake_channel_factory_cc",
        "//intrinsic/assets/instances/connect/testing:test_service_cc_grpc_proto",
        "//intrinsic/assets/proto/v1:resolved_dependency_cc_proto",
        "//intrinsic/util/proto:parse_text_proto",
        "@abseil-cpp//absl/container:flat_hash_map",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:status_matchers",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/strings:str_format",
        "@abseil-cpp//absl/strings:string_view",
        "@abseil-cpp//absl/types:span",
        "@com_github_grpc_grpc//:grpc++",
        "@com_github_grpc_grpc//:grpc_security_base",
        "@com_google_cel_cpp//internal:testing_no_main",
        "@com_google_googletest//:gtest_main",
    ],
)

cc_library(
    name = "utils_cc",
    srcs = ["utils.cc"],
    hdrs = ["utils.h"],
    visibility = ["//intrinsic:public_api_users"],
    deps = [
        "//intrinsic/assets/data/proto/v1:data_assets_cc_grpc_proto",
        "//intrinsic/assets/instances/connect:connect_cc",
        "//intrinsic/assets/proto:field_metadata_cc_proto",
        "//intrinsic/assets/proto/v1:dependency_cc_proto",
        "//intrinsic/assets/proto/v1:grpc_connection_cc_proto",
        "//intrinsic/assets/proto/v1:resolved_dependency_cc_proto",
        "//intrinsic/util/status:status_conversion_grpc",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/container:flat_hash_map",
        "@abseil-cpp//absl/container:flat_hash_set",
        "@abseil-cpp//absl/log",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/strings:string_view",
        "@abseil-cpp//absl/types:span",
        "@com_github_grpc_grpc//:grpc++",
        "@com_google_protobuf//:protobuf",
    ],
)

cc_test(
    name = "utils_test_cc",
    srcs = ["utils_test.cc"],
    deps = [
        ":utils_cc",
        "//intrinsic/assets/data:fake_data_assets_cc",
        "//intrinsic/assets/data/proto/v1:data_asset_cc_proto",
        "//intrinsic/assets/dependencies/testing:test_configs_cc_proto",
        "//intrinsic/assets/instances/connect/testing:test_service_cc_grpc_proto",
        "//intrinsic/assets/proto/v1:grpc_connection_cc_proto",
        "//intrinsic/assets/proto/v1:resolved_dependency_cc_proto",
        "//intrinsic/util/proto:parse_text_proto",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/log:check",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:status_matchers",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/strings:str_format",
        "@com_github_grpc_grpc//:grpc++",
        "@com_github_grpc_grpc//:grpc_security_base",
        "@com_github_inazarenko_protobuf_matchers//protobuf-matchers",
        "@com_google_cel_cpp//internal:testing_no_main",
        "@com_google_googletest//:gtest_main",
        "@com_google_protobuf//:protobuf",
    ],
)

py_library(
    name = "utils_py",
    srcs = ["utils.py"],
    visibility = ["//intrinsic:public_api_users"],
    deps = [
        "//intrinsic/assets/data/proto/v1:data_assets_py_pb2",
        "//intrinsic/assets/data/proto/v1:data_assets_py_pb2_grpc",
        "//intrinsic/assets/instances/connect:connect_py",
        "//intrinsic/assets/proto/v1:grpc_connection_py_pb2",
        "//intrinsic/assets/proto/v1:resolved_dependency_py_pb2",
        requirement("grpcio"),
        "@com_google_absl_py//absl/logging",
        "@com_google_protobuf//:protobuf_python",
    ],
)

py_test(
    name = "utils_py_test",
    srcs = ["utils_test.py"],
    main = "utils_test.py",
    deps = [
        ":utils_py",
        "//intrinsic/assets/data:fake_data_assets_py",
        "//intrinsic/assets/data/proto/v1:data_asset_py_pb2",
        "//intrinsic/assets/instances/connect/testing:test_service_py_grpc_proto",
        "//intrinsic/assets/instances/connect/testing:test_service_py_pb2",
        "//intrinsic/assets/proto:asset_type_py_pb2",
        "//intrinsic/assets/proto:id_py_pb2",
        "//intrinsic/assets/proto:metadata_py_pb2",
        "//intrinsic/assets/proto/v1:grpc_connection_py_pb2",
        "//intrinsic/assets/proto/v1:resolved_dependency_py_pb2",
        requirement("grpcio"),
        "@com_google_absl_py//absl/testing:absltest",
        "@com_google_absl_py//absl/testing:parameterized",
        "@com_google_protobuf//:protobuf_python",
    ],
)

go_library(
    name = "platform",
    srcs = ["platform.go"],
    importpath = "intrinsic/assets/dependencies/platform",
    visibility = [
        "//intrinsic:__subpackages__",
    ],
    deps = [
        "//intrinsic/assets:idutils",
        "//intrinsic/assets:interfaceutils",
        "//intrinsic/assets/hardware_devices/proto/v1:hardware_device_manifest_go_proto",
        "//intrinsic/assets/proto:id_go_proto",
        "//intrinsic/assets/proto:metadata_go_proto",
        "//intrinsic/assets/services/proto:service_manifest_go_proto",
        "//intrinsic/assets/services/proto/v1:dynamic_reconfiguration_go_proto",
        "//intrinsic/assets/services/proto/v1:service_state_go_proto",
        "//intrinsic/skills/proto:processed_skill_manifest_go_proto",
        "//intrinsic/skills/proto:skill_manifest_go_proto",
        "@org_golang_google_grpc//codes:go_default_library",
        "@org_golang_google_grpc//status:go_default_library",
    ],
)

cc_library(
    name = "platform_cc",
    hdrs = ["platform.h"],
    visibility = [
        "//intrinsic:__subpackages__",
    ],
    deps = [
        "@abseil-cpp//absl/strings:string_view",
    ],
)

py_library(
    name = "platform_py",
    srcs = ["platform.py"],
    visibility = [
        "//intrinsic:__subpackages__",
    ],
)
