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

"""Helper utilities for applications using grpc."""

load("@ai_intrinsic_sdks_pip_deps//:requirements.bzl", "requirement")
load("@rules_cc//cc:cc_library.bzl", "cc_library")
load("@rules_python//python:defs.bzl", "py_library", "py_test")
load("//bazel:go_macros.bzl", "go_library", "go_test")

package(
    default_visibility = ["//visibility:public"],
)

cc_library(
    name = "channel_interface",
    srcs = ["channel_interface.cc"],
    hdrs = ["channel_interface.h"],
    deps = [
        ":grpc",
        "@com_github_grpc_grpc//:grpc++",
    ],
)

cc_library(
    name = "auth",
    srcs = ["auth.cc"],
    hdrs = ["auth.h"],
    deps = [
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@com_github_nlohmann_json//:json",
    ],
)

py_library(
    name = "auth_py",
    srcs = ["auth.py"],
    deps = [
        ":userconfig",
        "//intrinsic/kubernetes/acl/py:jwt",
        "@ai_intrinsic_sdks_pip_deps//retrying",
        requirement("grpcio"),
    ],
)

py_test(
    name = "auth_test",
    srcs = ["auth_test.py"],
    deps = [
        ":auth_py",
        ":userconfig",
        "@com_google_absl_py//absl/testing:absltest",
    ],
)

py_library(
    name = "dialerutil",
    srcs = ["dialerutil.py"],
    deps = [
        ":auth_py",
        "//intrinsic/frontend/cloud/api/v1:solutiondiscovery_api_py_pb2",
        "//intrinsic/frontend/cloud/api/v1:solutiondiscovery_api_py_pb2_grpc",
        "//intrinsic/kubernetes/acl/py:identity",
        "//intrinsic/kubernetes/acl/py:jwt",
        requirement("grpcio"),
    ],
)

py_test(
    name = "dialerutil_test",
    srcs = ["dialerutil_test.py"],
    deps = [
        ":auth_py",
        ":dialerutil",
        requirement("grpcio"),
        "@com_google_absl_py//absl/testing:absltest",
    ],
)

cc_library(
    name = "channel",
    srcs = ["channel.cc"],
    hdrs = ["channel.h"],
    deps = [
        ":auth",
        ":channel_interface",
        ":connection_params",
        ":grpc",
        "//intrinsic/connect/cc/grpc:channel",
        "//intrinsic/frontend/cloud/api/v1:solutiondiscovery_api_cc_grpc_proto",
        "//intrinsic/frontend/cloud/api/v1:solutiondiscovery_api_cc_proto",
        "//intrinsic/kubernetes/acl/cc:cookie_names",
        "//intrinsic/kubernetes/acl/cc:header_names",
        "//intrinsic/util/status:status_conversion_grpc",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/time",
        "@com_github_grpc_grpc//:grpc++",
    ],
)

cc_library(
    name = "connection_params",
    srcs = ["connection_params.cc"],
    hdrs = ["connection_params.h"],
    deps = [
        "@abseil-cpp//absl/strings:str_format",
    ],
)

cc_library(
    name = "generic_channel_cache",
    hdrs = ["generic_channel_cache.h"],
    visibility = [
        "//intrinsic/assets/dependencies:__pkg__",
        "//intrinsic/util/grpc:__pkg__",
    ],
    deps = [
        "//third_party/simple_lru_cache",
        "@abseil-cpp//absl/base:core_headers",
        "@abseil-cpp//absl/hash",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/synchronization",
        "@abseil-cpp//absl/time",
        "@com_github_grpc_grpc//:grpc++",
    ],
)

cc_library(
    name = "channel_cache",
    srcs = ["channel_cache.cc"],
    hdrs = ["channel_cache.h"],
    deps = [
        ":channel",
        ":connection_params",
        ":generic_channel_cache",
        "//intrinsic/connect/cc/grpc:channel",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/time",
        "@com_github_grpc_grpc//:grpc++",
    ],
)

py_library(
    name = "connection",
    srcs = [
        "connection.py",
    ],
)

cc_library(
    name = "grpc",
    srcs = ["grpc.cc"],
    hdrs = ["grpc.h"],
    visibility = ["//intrinsic:public_api_users"],
    deps = [
        ":limits",
        "//intrinsic/util/thread",
        "@abseil-cpp//absl/log",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/strings:str_format",
        "@abseil-cpp//absl/synchronization",
        "@abseil-cpp//absl/time",
        "@com_github_grpc_grpc//:grpc++",
        "@com_github_grpc_grpc//:grpc_security_base",
        "@com_github_grpc_grpc//src/proto/grpc/health/v1:health_cc_proto",
    ],
)

cc_library(
    name = "limits",
    hdrs = ["limits.h"],
    visibility = ["//intrinsic:public_api_users"],
)

py_library(
    name = "limits_py",
    srcs = ["limits.py"],
    visibility = ["//intrinsic:public_api_users"],
)

go_library(
    name = "grpclimits",
    srcs = ["limits.go"],
    importpath = "intrinsic/util/grpc/grpclimits",
    visibility = ["//intrinsic:public_api_users"],
)

py_library(
    name = "interceptor",
    srcs = ["interceptor.py"],
    deps = [
        "//intrinsic/util:decorators",
        requirement("grpcio"),
    ],
)

py_library(
    name = "error_handling",
    srcs = ["error_handling.py"],
    deps = [
        "//intrinsic/util/status:get_extended_status_py",
        "@ai_intrinsic_sdks_pip_deps//retrying",
        requirement("grpcio"),
        "@com_google_absl_py//absl/logging",
        "@com_google_googleapis//google/rpc:status_py_proto",
        "@com_google_protobuf//:protobuf_python",
    ],
)

py_test(
    name = "error_handling_test",
    srcs = ["error_handling_test.py"],
    deps = [
        ":error_handling",
        "//intrinsic/skills/proto:error_py_pb2",
        "//intrinsic/util/status:extended_status_py_pb2",
        requirement("grpcio"),
        "@com_google_absl_py//absl/testing:absltest",
        "@com_google_googleapis//google/rpc:status_py_proto",
    ],
)

go_library(
    name = "statusutil",
    srcs = ["status_util.go"],
    importpath = "intrinsic/util/grpc/statusutil",
    deps = [
        "@com_github_golang_glog//:go_default_library",
        "@org_golang_google_grpc//codes:go_default_library",
        "@org_golang_google_grpc//status:go_default_library",
    ],
)

go_test(
    name = "statusutil_test",
    srcs = ["status_util_test.go"],
    embed = [":statusutil"],
    importpath = "intrinsic/util/grpc/statusutil_test",
    deps = [
        "//intrinsic/testing:grpctest",
        "//intrinsic/util/grpc/testing:ping_go_proto",
        "@com_github_google_go_cmp//cmp:go_default_library",
        "@com_github_google_go_cmp//cmp/cmpopts:go_default_library",
        "@com_github_pkg_errors//:go_default_library",
        "@org_golang_google_grpc//:go_default_library",
        "@org_golang_google_grpc//codes:go_default_library",
        "@org_golang_google_grpc//credentials/local:go_default_library",
        "@org_golang_google_grpc//status:go_default_library",
        "@org_golang_google_protobuf//types/known/emptypb",
    ],
)

go_library(
    name = "lroutil",
    srcs = ["lro_util.go"],
    importpath = "intrinsic/util/grpc/lroutil",
    deps = [
        "@com_google_cloud_go_longrunning//autogen/longrunningpb",
        "@org_golang_google_grpc//:go_default_library",
        "@org_golang_google_grpc//status:go_default_library",
        "@org_golang_google_protobuf//types/known/durationpb",
    ],
)

go_test(
    name = "lroutil_test",
    srcs = ["lro_util_test.go"],
    embed = [":lroutil"],
    importpath = "intrinsic/util/grpc/lroutil_test",
    deps = [
        "//intrinsic/testing:grpctest",
        "@com_github_google_go_cmp//cmp:go_default_library",
        "@com_google_cloud_go_longrunning//autogen/longrunningpb",
        "@org_golang_google_grpc//:go_default_library",
        "@org_golang_google_grpc//codes:go_default_library",
        "@org_golang_google_grpc//credentials/local:go_default_library",
        "@org_golang_google_grpc//status:go_default_library",
        "@org_golang_google_protobuf//testing/protocmp:go_default_library",
        "@org_golang_google_protobuf//types/known/durationpb",
    ],
)

py_library(
    name = "grpc_utils",
    srcs = ["grpc_utils.py"],
    deps = [
        ":interceptor",
        "//intrinsic/kubernetes/acl/ipcidentity:ipcidentity_py",
        "//intrinsic/kubernetes/acl/ipcidentity/internal:metadata",
        "//intrinsic/kubernetes/acl/py:identity",
        requirement("grpcio"),
    ],
)

py_test(
    name = "grpc_utils_test",
    srcs = ["grpc_utils_test.py"],
    deps = [
        ":grpc_utils",
        "//intrinsic/kubernetes/acl/ipcidentity:ipcidentity_py",
        requirement("grpcio"),
        "@com_google_absl_py//absl/testing:absltest",
    ],
)

py_library(
    name = "userconfig",
    srcs = ["userconfig.py"],
)

py_test(
    name = "userconfig_test",
    srcs = ["userconfig_test.py"],
    deps = [
        ":userconfig",
        "@com_google_absl_py//absl/testing:absltest",
    ],
)
