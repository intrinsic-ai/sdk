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

load("//bazel:go_macros.bzl", "go_library", "go_test")

package(default_visibility = ["//visibility:public"])

go_library(
    name = "assetcmd",
    srcs = ["assetcmd.go"],
    importpath = "intrinsic/assets/inctl/assetcmd",
    deps = [
        ":getreleased",
        ":install",
        ":list",
        ":listreleased",
        ":listreleasedversions",
        ":release",
        ":uninstall",
        ":updatereleasemetadata",
        "//intrinsic/assets/inctl/catalog",
        "//intrinsic/assets/inctl/instance",
        "//intrinsic/tools/inctl/cmd:root",
        "//intrinsic/tools/inctl/util:cobrautil",
    ],
)

go_library(
    name = "assetviews",
    srcs = ["assetviews.go"],
    importpath = "intrinsic/assets/inctl/assetviews",
    deps = [
        "//intrinsic/assets:idutils",
        "//intrinsic/assets/proto:metadata_go_proto",
        "@org_golang_google_protobuf//proto",
    ],
)

go_test(
    name = "assetviews_test",
    srcs = ["assetviews_test.go"],
    embed = [":assetviews"],
    importpath = "intrinsic/assets/inctl/assetviews_test",
    deps = [
        "//intrinsic/assets/catalog/proto/v1:asset_catalog_go_proto",
        "//intrinsic/assets/proto:asset_type_go_proto",
        "//intrinsic/assets/proto:id_go_proto",
        "//intrinsic/assets/proto:installed_assets_go_proto",
        "//intrinsic/assets/proto:metadata_go_proto",
        "@com_github_google_go_cmp//cmp:go_default_library",
        "@org_golang_google_protobuf//proto",
    ],
)

go_library(
    name = "bazeltarget",
    srcs = ["bazeltarget.go"],
    importpath = "intrinsic/assets/inctl/bazeltarget",
    visibility = ["//visibility:private"],
    deps = ["@com_github_bazelbuild_buildtools//labels:go_default_library"],
)

go_test(
    name = "bazeltarget_test",
    size = "small",
    srcs = ["bazeltarget_test.go"],
    embed = [":bazeltarget"],
    importpath = "intrinsic/assets/inctl/bazeltarget_test",
)

go_library(
    name = "buildutil",
    srcs = ["buildutil.go"],
    importpath = "intrinsic/assets/inctl/buildutil",
    visibility = ["//visibility:private"],
    deps = ["@com_github_bazelbuild_buildtools//build:go_default_library"],
)

go_test(
    name = "buildutil_test",
    size = "small",
    srcs = ["buildutil_test.go"],
    embed = [":buildutil"],
    importpath = "intrinsic/assets/inctl/buildutil_test",
    deps = [
        "@com_github_bazelbuild_buildtools//build:go_default_library",
        "@com_github_google_go_cmp//cmp:go_default_library",
    ],
)

go_library(
    name = "catalogfds",
    srcs = ["catalogfds.go"],
    importpath = "intrinsic/assets/inctl/catalogfds",
    visibility = ["//visibility:private"],
    deps = [
        "//intrinsic/assets:idutils",
        "//intrinsic/assets/proto:id_go_proto",
        "//intrinsic/assets/proto:installed_assets_go_proto",
        "//intrinsic/assets/proto:view_go_proto",
        "@org_golang_google_protobuf//types/descriptorpb:go_default_library",
    ],
)

go_test(
    name = "catalogfds_test",
    size = "small",
    srcs = ["catalogfds_test.go"],
    embed = [":catalogfds"],
    importpath = "intrinsic/assets/inctl/catalogfds_test",
    deps = [
        "//intrinsic/assets/proto:id_go_proto",
        "//intrinsic/assets/proto:installed_assets_go_proto",
        "//intrinsic/assets/proto:metadata_go_proto",
        "//intrinsic/assets/proto:view_go_proto",
        "@com_github_google_go_cmp//cmp:go_default_library",
        "@org_golang_google_grpc//:go_default_library",
        "@org_golang_google_protobuf//testing/protocmp:go_default_library",
        "@org_golang_google_protobuf//types/descriptorpb:go_default_library",
    ],
)

go_library(
    name = "sceneobjectexport",
    srcs = ["sceneobjectexport.go"],
    importpath = "intrinsic/assets/inctl/sceneobjectexport",
    visibility = ["//visibility:private"],
    deps = [
        "//intrinsic/scene/proto/v1:export_go_proto",
        "//intrinsic/scene/proto/v1:scene_object_export_go_proto",
        "//intrinsic/scene/proto/v1:scene_object_go_proto",
        "@org_golang_google_protobuf//proto",
        "@org_golang_google_protobuf//types/descriptorpb:go_default_library",
    ],
)

go_test(
    name = "sceneobjectexport_test",
    size = "small",
    srcs = ["sceneobjectexport_test.go"],
    embed = [":sceneobjectexport"],
    importpath = "intrinsic/assets/inctl/sceneobjectexport_test",
    deps = [
        "//intrinsic/scene/proto/v1:export_go_proto",
        "//intrinsic/scene/proto/v1:scene_object_export_go_proto",
        "//intrinsic/scene/proto/v1:scene_object_go_proto",
        "@com_github_google_go_cmp//cmp:go_default_library",
        "@org_golang_google_grpc//:go_default_library",
        "@org_golang_google_protobuf//testing/protocmp:go_default_library",
        "@org_golang_google_protobuf//types/descriptorpb:go_default_library",
    ],
)

go_library(
    name = "getreleased",
    srcs = ["getreleased.go"],
    importpath = "intrinsic/assets/inctl/getreleased",
    deps = [
        "//intrinsic/assets:clientutils",
        "//intrinsic/assets:cmdutils",
        "//intrinsic/assets:idutils",
        "//intrinsic/assets/catalog/proto/v1:asset_catalog_go_proto",
        "//intrinsic/tools/inctl/cmd:root",
        "//intrinsic/tools/inctl/util:printer",
        "@com_github_spf13_cobra//:go_default_library",
    ],
)

go_library(
    name = "install",
    srcs = ["install.go"],
    importpath = "intrinsic/assets/inctl/install",
    deps = [
        "//intrinsic/assets:bundle",
        "//intrinsic/assets:clientutils",
        "//intrinsic/assets:cmdutils",
        "//intrinsic/assets:idutils",
        "//intrinsic/assets:imagetransfer",
        "//intrinsic/assets:referenceddata",
        "//intrinsic/assets:throttle",
        "//intrinsic/assets/errors:report",
        "//intrinsic/assets/proto:installed_assets_go_proto",
        "//intrinsic/assets/proto/v1:asset_artifacts_go_proto",
        "//intrinsic/assets/proto/v1:reference_go_proto",
        "//intrinsic/assets/scene_objects:gzfprocessor",
        "//intrinsic/assets/services:bundleimages",
        "//intrinsic/skills/tools/skill/cmd/directupload",
        "//intrinsic/tools/inctl/util:color",
        "//intrinsic/util/grpc:lroutil",
        "//intrinsic/util/status:extstatus",
        "@com_github_spf13_cobra//:go_default_library",
        "@com_google_cloud_go_longrunning//autogen/longrunningpb",
    ],
)

go_library(
    name = "list",
    srcs = ["list.go"],
    importpath = "intrinsic/assets/inctl/list",
    deps = [
        ":assetviews",
        "//intrinsic/assets:clientutils",
        "//intrinsic/assets:cmdutils",
        "//intrinsic/assets/proto:installed_assets_go_proto",
        "//intrinsic/assets/proto/v1:search_go_proto",
        "//intrinsic/tools/inctl/cmd:root",
        "//intrinsic/tools/inctl/util:printer",
        "@com_github_spf13_cobra//:go_default_library",
    ],
)

go_library(
    name = "listreleased",
    srcs = ["listreleased.go"],
    importpath = "intrinsic/assets/inctl/listreleased",
    deps = [
        "//intrinsic/assets:clientutils",
        "//intrinsic/assets:cmdutils",
        "//intrinsic/assets:idutils",
        "//intrinsic/assets:interfaceutils",
        "//intrinsic/assets:listutils",
        "//intrinsic/assets/catalog/proto/v1:asset_catalog_go_proto",
        "//intrinsic/assets/proto:view_go_proto",
        "//intrinsic/tools/inctl/cmd:root",
        "//intrinsic/tools/inctl/util:printer",
        "@com_github_spf13_cobra//:go_default_library",
        "@org_golang_google_protobuf//proto",
    ],
)

go_library(
    name = "listreleasedversions",
    srcs = ["listreleasedversions.go"],
    importpath = "intrinsic/assets/inctl/listreleasedversions",
    deps = [
        ":assetviews",
        "//intrinsic/assets:clientutils",
        "//intrinsic/assets:cmdutils",
        "//intrinsic/assets:listutils",
        "//intrinsic/assets/catalog/proto/v1:asset_catalog_go_proto",
        "//intrinsic/assets/proto:view_go_proto",
        "//intrinsic/tools/inctl/cmd:root",
        "//intrinsic/tools/inctl/util:printer",
        "@com_github_pkg_errors//:go_default_library",
        "@com_github_spf13_cobra//:go_default_library",
        "@org_golang_google_protobuf//proto",
    ],
)

go_library(
    name = "release",
    srcs = ["release.go"],
    importpath = "intrinsic/assets/inctl/release",
    deps = [
        "//intrinsic/assets:clientutils",
        "//intrinsic/assets:cmdutils",
        "//intrinsic/assets:imagetransfer",
        "//intrinsic/assets:imageutils",
        "//intrinsic/assets:throttle",
        "//intrinsic/assets/catalog:releaseasset",
        "//intrinsic/assets/catalog/proto/v1:asset_catalog_go_proto",
        "//intrinsic/assets/proto/v1:asset_artifacts_go_proto",
        "//intrinsic/skills/tools/skill/cmd/directupload",
        "//intrinsic/tools/inctl/cmd:root",
        "//intrinsic/tools/inctl/util:printer",
        "@com_github_spf13_cobra//:go_default_library",
        "@com_google_cloud_go_longrunning//autogen/longrunningpb",
    ],
)

go_library(
    name = "uninstall",
    srcs = ["uninstall.go"],
    importpath = "intrinsic/assets/inctl/uninstall",
    deps = [
        "//intrinsic/assets:clientutils",
        "//intrinsic/assets:cmdutils",
        "//intrinsic/assets:idutils",
        "//intrinsic/assets/errors:report",
        "//intrinsic/assets/proto:installed_assets_go_proto",
        "//intrinsic/assets/proto/v1:solution_validation_policy_go_proto",
        "//intrinsic/tools/inctl/util:color",
        "//intrinsic/util/grpc:lroutil",
        "//intrinsic/util/status:extstatus",
        "@com_github_spf13_cobra//:go_default_library",
        "@com_google_cloud_go_longrunning//autogen/longrunningpb",
    ],
)

go_library(
    name = "updatereleasemetadata",
    srcs = ["updatereleasemetadata.go"],
    importpath = "intrinsic/assets/inctl/updatereleasemetadata",
    deps = [
        "//intrinsic/assets:clientutils",
        "//intrinsic/assets:cmdutils",
        "//intrinsic/assets:idutils",
        "//intrinsic/assets/catalog/proto/v1:asset_catalog_go_proto",
        "//intrinsic/assets/catalog/proto/v1:release_metadata_go_proto",
        "//intrinsic/tools/inctl/cmd:root",
        "//intrinsic/tools/inctl/util:printer",
        "@com_github_spf13_cobra//:go_default_library",
        "@org_golang_google_protobuf//types/known/fieldmaskpb",
    ],
)
