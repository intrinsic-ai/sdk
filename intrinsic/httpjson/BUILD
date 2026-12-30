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

bzl_library(
    name = "go_grpc_http_library_bzl",
    srcs = ["go_grpc_http_library.bzl"],
    visibility = [
        "//visibility:private",
    ],
    deps = ["//bazel:go_macros"],
)

bzl_library(
    name = "intrinsic_http_image_bzl",
    srcs = ["intrinsic_http_image.bzl"],
    visibility = [
        "//visibility:private",
    ],
    deps = [
        "//bazel:go_macros",
        "//intrinsic/httpjson/private:gen_http_bridge_bzl",
        "//intrinsic/util/proto/build_defs:descriptor_set",
    ],
)
