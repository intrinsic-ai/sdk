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

package(
    default_visibility = ["//visibility:private"],
)

go_library(
    name = "bundle",
    srcs = ["bundle.go"],
    importpath = "intrinsic/tools/inbuild/cmd/scene_object/bundle",
    deps = [
        "//intrinsic/assets/scene_objects/build_defs:sceneobjectgen",
        "//intrinsic/scene/gzfile:gzffile",
        "//intrinsic/scene/proto/v1:scene_object_go_proto",
        "//intrinsic/scene/util/go:sceneobjectdirectory",
        "@com_github_spf13_cobra//:go_default_library",
    ],
)

go_test(
    name = "bundle_test",
    size = "small",
    srcs = ["bundle_test.go"],
    embed = [":bundle"],
    importpath = "intrinsic/tools/inbuild/cmd/scene_object/bundle_test",
    deps = [
        "//intrinsic/assets/proto:documentation_go_proto",
        "//intrinsic/assets/proto:id_go_proto",
        "//intrinsic/assets/proto:vendor_go_proto",
        "//intrinsic/assets/scene_objects:sceneobjectbundle",
        "//intrinsic/assets/scene_objects:sceneobjectvalidate",
        "//intrinsic/assets/scene_objects/proto:scene_object_manifest_go_proto",
        "//intrinsic/scene/gzfile:gzffile",
        "@com_github_google_go_cmp//cmp:go_default_library",
        "@org_golang_google_protobuf//encoding/prototext:go_default_library",
        "@org_golang_google_protobuf//testing/protocmp:go_default_library",
    ],
)

go_library(
    name = "scene_object",
    srcs = ["scene_object.go"],
    importpath = "intrinsic/tools/inbuild/cmd/scene_object",
    visibility = ["//intrinsic/tools/inbuild/cmd:__pkg__"],
    deps = [
        ":bundle",
        "@com_github_spf13_cobra//:cobra",
    ],
)
