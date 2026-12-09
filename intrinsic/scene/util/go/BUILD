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

go_library(
    name = "gzffile",
    srcs = ["gzffile.go"],
    importpath = "intrinsic/scene/util/go/gzffile",
    visibility = ["//intrinsic/assets/scene_objects:__pkg__"],
    deps = [
        "//intrinsic/scene/proto/v1:scene_object_go_proto",
        "@org_golang_google_protobuf//proto",
    ],
)

go_library(
    name = "sceneobjectdirectory",
    srcs = ["sceneobjectdirectory.go"],
    importpath = "intrinsic/scene/util/go/sceneobjectdirectory",
    visibility = ["//visibility:private"],
    deps = [
        "//intrinsic/scene/proto/v1:scene_object_go_proto",
        "//intrinsic/util/proto:registryutil",
        "@org_golang_google_protobuf//encoding/prototext:go_default_library",
        "@org_golang_google_protobuf//types/descriptorpb:go_default_library",
    ],
)

go_test(
    name = "sceneobjectdirectory_test",
    size = "small",
    srcs = ["sceneobjectdirectory_test.go"],
    embed = [":sceneobjectdirectory"],
    importpath = "intrinsic/scene/util/go/sceneobjectdirectory_test",
    deps = [
        "//intrinsic/scene/proto/v1:entity_go_proto",
        "//intrinsic/scene/proto/v1:scene_object_go_proto",
        "@com_github_google_go_cmp//cmp:go_default_library",
        "@org_golang_google_protobuf//encoding/prototext:go_default_library",
        "@org_golang_google_protobuf//proto",
        "@org_golang_google_protobuf//reflect/protodesc:go_default_library",
        "@org_golang_google_protobuf//reflect/protoreflect:go_default_library",
        "@org_golang_google_protobuf//reflect/protoregistry:go_default_library",
        "@org_golang_google_protobuf//testing/protocmp:go_default_library",
        "@org_golang_google_protobuf//types/descriptorpb:go_default_library",
        "@org_golang_google_protobuf//types/dynamicpb:go_default_library",
        "@org_golang_google_protobuf//types/known/anypb",
    ],
)
