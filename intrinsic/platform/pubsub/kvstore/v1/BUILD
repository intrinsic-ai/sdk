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

load("@rules_cc//cc:cc_library.bzl", "cc_library")
load("@rules_cc//cc:cc_test.bzl", "cc_test")

package(default_visibility = ["//visibility:public"])

cc_library(
    name = "key_validation",
    srcs = ["key_validation.cc"],
    hdrs = ["key_validation.h"],
    visibility = ["//intrinsic/platform/pubsub/kvstore/v1:__pkg__"],
    deps = [
        "@abseil-cpp//absl/base:core_headers",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/strings:string_view",
    ],
)

cc_test(
    name = "key_validation_test",
    srcs = ["key_validation_test.cc"],
    deps = [
        ":key_validation",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:status_matchers",
        "@abseil-cpp//absl/strings:string_view",
        "@com_google_googletest//:gtest_main",
    ],
)

cc_library(
    name = "validation",
    srcs = ["validation.cc"],
    hdrs = ["validation.h"],
    deps = [
        ":key_validation",
        "//intrinsic/platform/pubsub:storage_location_cc_proto",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings:string_view",
    ],
)

cc_test(
    name = "validation_test",
    srcs = ["validation_test.cc"],
    deps = [
        ":validation",
        "//intrinsic/platform/pubsub:storage_location_cc_proto",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:status_matchers",
        "@abseil-cpp//absl/strings:string_view",
        "@com_google_googletest//:gtest_main",
    ],
)

cc_library(
    name = "kvstore",
    srcs = ["kvstore.cc"],
    hdrs = [
        "kvstore.h",
        "store_backend.h",
    ],
    deps = [
        ":key_validation",
        "//intrinsic/middleware/buffers:buffer_factory",
        "//intrinsic/middleware/buffers:immutable_buffer",
        "//intrinsic/middleware/buffers:mutable_buffer",
        "//intrinsic/middleware/buffers/allocators:buffer_allocator",
        "//intrinsic/middleware/buffers/allocators:heap_buffer_allocator",
        "//intrinsic/platform/common/proto:workcell_info_cc_proto",
        "//intrinsic/platform/pubsub",
        "//intrinsic/platform/pubsub:kvstore",
        "//intrinsic/platform/pubsub:pubsub_callbacks",
        "//intrinsic/platform/pubsub:storage_location_cc_proto",
        "//intrinsic/platform/pubsub:subscription",
        "//intrinsic/platform/pubsub:topic_config",
        "//intrinsic/platform/pubsub:zenoh_pubsub_data",
        "//intrinsic/util/status:status_macros",
        "//intrinsic/util/time:deadline_timeout",
        "@abseil-cpp//absl/base:core_headers",
        "@abseil-cpp//absl/container:flat_hash_map",
        "@abseil-cpp//absl/functional:function_ref",
        "@abseil-cpp//absl/functional:overload",
        "@abseil-cpp//absl/log",
        "@abseil-cpp//absl/memory",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/strings:string_view",
        "@abseil-cpp//absl/time",
        "@com_google_protobuf//:protobuf",
    ],
)

cc_library(
    name = "fake_kvstore",
    srcs = ["fake_kvstore.cc"],
    hdrs = ["fake_kvstore.h"],
    deps = [
        ":key_validation",
        ":kvstore",
        "//intrinsic/middleware/buffers:buffer_factory",
        "//intrinsic/middleware/buffers:immutable_buffer",
        "//intrinsic/middleware/buffers/allocators:buffer_allocator",
        "//intrinsic/platform/common/proto:workcell_info_cc_proto",
        "//intrinsic/platform/pubsub/zenoh_util:zenoh_helpers",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/base:core_headers",
        "@abseil-cpp//absl/cleanup",
        "@abseil-cpp//absl/container:flat_hash_map",
        "@abseil-cpp//absl/log:check",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/strings:string_view",
        "@abseil-cpp//absl/synchronization",
        "@abseil-cpp//absl/types:span",
        "@com_google_protobuf//:protobuf",
    ],
)

cc_test(
    name = "fake_kvstore_test",
    srcs = ["fake_kvstore_test.cc"],
    deps = [
        ":fake_kvstore",
        ":kvstore",
        "//intrinsic/middleware/buffers:buffer_factory",
        "//intrinsic/middleware/buffers:immutable_buffer",
        "//intrinsic/middleware/buffers:mutable_buffer",
        "//intrinsic/middleware/buffers/allocators:pooled_heap_buffer_allocator",
        "//intrinsic/platform/common/proto:workcell_info_cc_proto",
        "//intrinsic/platform/pubsub:storage_location_cc_proto",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/container:flat_hash_map",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:status_matchers",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings:string_view",
        "@abseil-cpp//absl/synchronization",
        "@abseil-cpp//absl/time",
        "@com_google_cel_cpp//internal:testing_no_main",
        "@com_google_googletest//:gtest_main",
        "@com_google_protobuf//:protobuf",
    ],
)
