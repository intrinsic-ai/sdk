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

load("@bazel_skylib//:bzl_library.bzl", "bzl_library")
load("@com_google_protobuf//bazel:proto_library.bzl", "proto_library")
load("@com_google_protobuf//bazel:py_proto_library.bzl", "py_proto_library")
load("@io_bazel_rules_go//proto:def.bzl", "go_proto_library")
load("//bazel:go_macros.bzl", "go_binary", "go_library")

package(default_visibility = [
    "//visibility:public",
])

bzl_library(
    name = "asset_bzl",
    srcs = ["asset.bzl"],
    deps = [
        "//intrinsic/util/proto/build_defs:descriptor_set",
    ],
)

bzl_library(
    name = "solution_bzl",
    srcs = ["solution.bzl"],
    deps = [
        ":asset_bzl",
        "//intrinsic/util/path_resolver:paths_bzl",
    ],
)

go_binary(
    name = "assetlocalinfogen",
    srcs = ["assetlocalinfogen.go"],
    importpath = "intrinsic/assets/build_defs/assetlocalinfogen",
    deps = [
        "//intrinsic/assets:typeutils",
        "//intrinsic/assets/build_defs:asset_go_proto",
        "//intrinsic/assets/data/proto/v1:data_manifest_go_proto",
        "//intrinsic/assets/hardware_devices/proto/v1:hardware_device_manifest_go_proto",
        "//intrinsic/assets/processes/proto:process_manifest_go_proto",
        "//intrinsic/assets/proto:asset_type_go_proto",
        "//intrinsic/assets/proto:id_go_proto",
        "//intrinsic/assets/scene_objects/proto:scene_object_manifest_go_proto",
        "//intrinsic/assets/services/proto:service_manifest_go_proto",
        "//intrinsic/production:intrinsic",
        "//intrinsic/skills/proto:skill_manifest_go_proto",
        "//intrinsic/util:flag",
        "//intrinsic/util/proto:descriptor",
        "//intrinsic/util/proto:protoio",
        "//intrinsic/util/proto:registryutil",
        "@com_github_golang_glog//:go_default_library",
        "@org_golang_google_protobuf//types/descriptorpb:go_default_library",
    ],
)

go_binary(
    name = "assetcatalogrefinfogen",
    srcs = ["assetcatalogrefinfogen.go"],
    importpath = "intrinsic/assets/build_defs/assetcatalogrefinfogen",
    deps = [
        "//intrinsic/assets:idutils",
        "//intrinsic/assets:typeutils",
        "//intrinsic/assets/build_defs:asset_go_proto",
        "//intrinsic/assets/proto:asset_type_go_proto",
        "//intrinsic/assets/proto:id_go_proto",
        "//intrinsic/production:intrinsic",
        "//intrinsic/util:flag",
        "//intrinsic/util/proto:protoio",
        "//intrinsic/util/proto:registryutil",
        "@com_github_golang_glog//:go_default_library",
        "@org_golang_google_protobuf//types/descriptorpb:go_default_library",
    ],
)

go_binary(
    name = "assetinstancegen",
    srcs = ["assetinstancegen.go"],
    embedsrcs = ["instance_config.textproto.tmpl"],
    importpath = "intrinsic/assets/build_defs/assetinstancegen",
    deps = [
        "//intrinsic/assets/proto/v1:instance_config_go_proto",
        "//intrinsic/production:intrinsic",
        "@com_github_golang_glog//:go_default_library",
        "@org_golang_google_protobuf//encoding/prototext:go_default_library",
        "@org_golang_google_protobuf//reflect/protoreflect:go_default_library",
        "@org_golang_google_protobuf//reflect/protoregistry:go_default_library",
        "@org_golang_google_protobuf//types/known/emptypb",
    ],
)

go_library(
    name = "assetprocessor",
    srcs = ["assetprocessor.go"],
    importpath = "intrinsic/assets/build_defs/assetprocessor",
    deps = [
        "//intrinsic/assets:bundle",
        "//intrinsic/assets:idutils",
        "//intrinsic/assets:throttle",
        "//intrinsic/assets/build_defs:asset_go_proto",
        "//intrinsic/assets/proto:id_go_proto",
        "//intrinsic/assets/proto/v1:asset_go_proto",
        "//intrinsic/assets/proto/v1:asset_instances_go_proto",
        "//intrinsic/assets/proto/v1:instance_config_go_proto",
        "//intrinsic/assets/proto/v1:reference_go_proto",
        "//intrinsic/assets/proto/v1:solution_deployment_go_proto",
        "//intrinsic/assets/proto/v1:solution_go_proto",
        "//intrinsic/util/proto:registryutil",
        "@com_github_golang_glog//:go_default_library",
        "@io_opencensus_go//trace:go_default_library",
        "@org_golang_google_protobuf//encoding/prototext:go_default_library",
        "@org_golang_google_protobuf//reflect/protoregistry:go_default_library",
        "@org_golang_google_protobuf//types/descriptorpb:go_default_library",
    ],
)

go_library(
    name = "localsolution",
    srcs = ["localsolution.go"],
    importpath = "intrinsic/assets/build_defs/localsolution",
    deps = [
        "//intrinsic/assets:idutils",
        "//intrinsic/assets/build_defs:asset_go_proto",
        "//intrinsic/assets/proto/v1:instance_config_go_proto",
        "//intrinsic/config/proto:operation_mode_go_proto",
        "//intrinsic/util/proto:protoio",
        "//intrinsic/util/proto:registryutil",
        "//intrinsic/world/proto:object_world_updates_go_proto",
        "@org_golang_google_protobuf//reflect/protoregistry:go_default_library",
    ],
)

go_binary(
    name = "localsolutiongen",
    srcs = ["localsolutiongen.go"],
    importpath = "intrinsic/assets/build_defs/localsolutiongen",
    deps = [
        ":localsolution",
        "//intrinsic/assets/build_defs:asset_go_proto",
        "//intrinsic/config/proto:operation_mode_go_proto",
        "//intrinsic/production:intrinsic",
        "//intrinsic/util:flag",
        "//intrinsic/util/proto:protoio",
        "//intrinsic/world/proto:object_world_updates_go_proto",
        "@com_github_golang_glog//:go_default_library",
        "@org_golang_google_protobuf//reflect/protoregistry:go_default_library",
    ],
)

go_library(
    name = "offline",
    srcs = ["offline.go"],
    importpath = "intrinsic/assets/build_defs/offline",
    deps = [
        ":assetprocessor",
        "//intrinsic/assets:bundle",
        "//intrinsic/assets:imagetransfer",
        "//intrinsic/assets:referenceddata",
        "//intrinsic/assets:throttle",
        "//intrinsic/assets/build_defs:asset_go_proto",
        "//intrinsic/assets/proto/v1:solution_deployment_go_proto",
        "//intrinsic/assets/scene_objects:gzfprocessor",
        "//intrinsic/assets/services:bundleimages",
    ],
)

go_binary(
    name = "solutiongen",
    srcs = ["solutiongen.go"],
    importpath = "intrinsic/assets/build_defs/solutiongen",
    deps = [
        ":offline",
        "//intrinsic/assets/build_defs:asset_go_proto",
        "//intrinsic/production:intrinsic",
        "//intrinsic/util/proto:protoio",
        "@com_github_golang_glog//:go_default_library",
    ],
)

go_binary(
    name = "solution_update",
    srcs = ["solution_update.go"] + select({
        "//conditions:default": [],
    }),
    importpath = "intrinsic/assets/build_defs/solution_update",
    deps = [
        ":assetprocessor",
        "//intrinsic/assets:bundle",
        "//intrinsic/assets:clientutils",
        "//intrinsic/assets:cmdutils",
        "//intrinsic/assets:imagetransfer",
        "//intrinsic/assets:referenceddata",
        "//intrinsic/assets:throttle",
        "//intrinsic/assets/build_defs:asset_go_proto",
        "//intrinsic/assets/errors:report",
        "//intrinsic/assets/proto/v1:asset_artifacts_go_proto",
        "//intrinsic/assets/proto/v1:solution_deployment_go_proto",
        "//intrinsic/assets/proto/v1:solution_validation_policy_go_proto",
        "//intrinsic/assets/scene_objects:gzfprocessor",
        "//intrinsic/assets/services:bundleimages",
        "//intrinsic/config:operationmode",
        "//intrinsic/config/proto:operation_mode_go_proto",
        "//intrinsic/frontend/solution_service/proto:solution_service_go_proto",
        "//intrinsic/frontend/solution_service/proto:status_go_proto",
        "//intrinsic/production:intrinsic",
        "//intrinsic/skills/tools/skill/cmd/directupload",
        "//intrinsic/storage/content_addressable_storage/proto:cas_service_go_proto",
        "//intrinsic/tools/inctl/util:color",
        "//intrinsic/tools/inctl/util:introspection",
        "//intrinsic/tools/inctl/util:traceutil",
        "//intrinsic/util/grpc:lroutil",
        "//intrinsic/util/proto:protoio",
        "//intrinsic/util/status:extstatus",
        "@com_github_cenkalti_backoff_v4//:go_default_library",
        "@com_github_golang_glog//:go_default_library",
        "@com_github_pkg_errors//:go_default_library",
        "@com_github_spf13_cobra//:go_default_library",
        "@com_google_cloud_go_longrunning//autogen/longrunningpb",
        "@io_opencensus_go//trace:go_default_library",
        "@org_golang_google_grpc//:go_default_library",
        "@org_golang_google_grpc//codes:go_default_library",
        "@org_golang_google_grpc//status:go_default_library",
    ],
)

proto_library(
    name = "asset_proto",
    srcs = ["asset.proto"],
    deps = [
        "//intrinsic/assets/proto:asset_type_proto",
        "//intrinsic/assets/proto:id_proto",
        "//intrinsic/assets/proto/v1:instance_config_proto",
        "//intrinsic/config/proto:operation_mode_proto",
        "//intrinsic/world/proto:object_world_updates_proto",
        "@com_google_protobuf//:descriptor_proto",
    ],
)

py_proto_library(
    name = "asset_py_pb2",
    deps = [":asset_proto"],
)

go_proto_library(
    name = "asset_go_proto",
    importpath = "intrinsic/assets/build_defs/asset_go_proto",
    protos = [":asset_proto"],
    deps = [
        "//intrinsic/assets/proto:asset_type_go_proto",
        "//intrinsic/assets/proto:id_go_proto",
        "//intrinsic/assets/proto/v1:instance_config_go_proto",
        "//intrinsic/config/proto:operation_mode_go_proto",
        "//intrinsic/world/proto:object_world_updates_go_proto",
    ],
)
