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
    name = "kvstore",
    srcs = [
        "key_validation.go",
        "kvstore.go",
    ],
    importpath = "intrinsic/platform/pubsub/golang/kvstore/v1",
    deps = [
        "//intrinsic/platform/pubsub:storage_location_go_proto",
        "//intrinsic/platform/pubsub/golang:kvstore",
        "//intrinsic/platform/pubsub/golang/internal/kvstorev1",
        "@com_github_golang_glog//:go_default_library",
        "@org_golang_google_protobuf//proto",
        "@org_golang_google_protobuf//types/known/anypb",
        "@org_golang_x_time//rate",
    ],
)

go_test(
    name = "kvstore_test",
    size = "small",
    srcs = ["kvstore_test.go"],
    importpath = "intrinsic/platform/pubsub/golang/kvstore/v1_test",
    deps = [
        ":kvstore",
        "//intrinsic/platform/common/proto:workcell_info_go_proto",
        "//intrinsic/platform/pubsub/golang:kvstore",
        "//intrinsic/platform/pubsub/golang/internal/kvstorev1",
        "//intrinsic/platform/pubsub/golang/kvstore/v1/fakekvstore",
        "@org_golang_google_protobuf//proto",
        "@org_golang_google_protobuf//reflect/protoreflect",
        "@org_golang_google_protobuf//types/dynamicpb",
        "@org_golang_google_protobuf//types/known/anypb",
        "@org_golang_google_protobuf//types/known/wrapperspb",
    ],
)
