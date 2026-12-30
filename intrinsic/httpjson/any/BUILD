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
load("//bazel:go_macros.bzl", "go_library", "go_test")
load("//intrinsic/util/proto/build_defs:descriptor_set.bzl", "proto_source_code_info_transitive_descriptor_set")

package(default_visibility = ["//visibility:public"])

proto_source_code_info_transitive_descriptor_set(
    name = "test_messages_descriptors",
    deps = ["//intrinsic/httpjson/any:test_messages_proto"],
)

go_library(
    name = "any",
    srcs = [
        "anyresolver.go",
        "filedescriptorsetresolver.go",
        "greedyresolver.go",
        "installedassetsresolver.go",
        "protoregistryresolver.go",
        "resolver.go",
    ],
    importpath = "intrinsic/httpjson/any",
    visibility = ["//intrinsic:public_api_users"],
    deps = [
        "//intrinsic/assets/dependencies:utils",
        "//intrinsic/assets/proto:id_go_proto",
        "//intrinsic/assets/proto:installed_assets_go_proto",
        "//intrinsic/assets/proto:view_go_proto",
        "//intrinsic/assets/proto/v1:resolved_dependency_go_proto",
        "//intrinsic/proto_tools/proto:proto_registry_go_proto",
        "//intrinsic/util/proto:registryutil",
        "@io_bazel_rules_go//go/runfiles:go_default_library",
        "@org_golang_google_grpc//:grpc",
        "@org_golang_google_grpc//codes:go_default_library",
        "@org_golang_google_grpc//credentials/insecure",
        "@org_golang_google_grpc//status:go_default_library",
        "@org_golang_google_protobuf//encoding/protojson:go_default_library",
        "@org_golang_google_protobuf//proto",
        "@org_golang_google_protobuf//reflect/protodesc:go_default_library",
        "@org_golang_google_protobuf//reflect/protoreflect:go_default_library",
        "@org_golang_google_protobuf//reflect/protoregistry:go_default_library",
        "@org_golang_google_protobuf//types/descriptorpb:go_default_library",
        "@org_golang_google_protobuf//types/known/anypb:go_default_library",
    ],
)

go_test(
    name = "any_test",
    srcs = [
        "anyresolver_test.go",
        "fakeserver.go",
        "filedescriptorsetresolver_test.go",
        "greedyresolver_test.go",
        "installedassetsresolver_test.go",
        "protoregistryresolver_test.go",
    ],
    data = [
        ":test_messages_descriptors",
    ],
    embed = [":any"],
    importpath = "intrinsic/httpjson/any_test",
    deps = [
        "//intrinsic/assets/proto:id_go_proto",
        "//intrinsic/assets/proto:installed_assets_go_proto",
        "//intrinsic/assets/proto:metadata_go_proto",
        "//intrinsic/assets/proto/v1:grpc_connection_go_proto",
        "//intrinsic/assets/proto/v1:resolved_dependency_go_proto",
        "//intrinsic/httpjson/proto/v1:intrinsic_http_image_config_go_proto",
        "//intrinsic/proto_tools/proto:proto_registry_go_proto",
        "//intrinsic/util/proto:descriptor",
        "//intrinsic/util/proto/testing:prototestutil",
        "@com_github_google_go_cmp//cmp:go_default_library",
        "@org_golang_google_grpc//:grpc",
        "@org_golang_google_grpc//codes:go_default_library",
        "@org_golang_google_grpc//metadata",
        "@org_golang_google_grpc//status:go_default_library",
        "@org_golang_google_protobuf//encoding/protojson:go_default_library",
        "@org_golang_google_protobuf//proto",
        "@org_golang_google_protobuf//reflect/protodesc:go_default_library",
        "@org_golang_google_protobuf//reflect/protoreflect:go_default_library",
        "@org_golang_google_protobuf//reflect/protoregistry:go_default_library",
        "@org_golang_google_protobuf//testing/protocmp:go_default_library",
        "@org_golang_google_protobuf//types/descriptorpb:go_default_library",
        "@org_golang_google_protobuf//types/dynamicpb:go_default_library",
        "@org_golang_google_protobuf//types/known/anypb:go_default_library",
    ],
)

proto_library(
    name = "test_messages_proto",
    srcs = ["test_messages.proto"],
)
