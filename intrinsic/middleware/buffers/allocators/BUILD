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
    name = "buffer_allocator",
    hdrs = [
        "buffer_allocator.h",
    ],
    deps = [
        "//intrinsic/middleware/buffers:mutable_buffer",
        "@abseil-cpp//absl/status:statusor",
    ],
)

cc_library(
    name = "heap_buffer_allocator",
    srcs = [
        "heap_buffer_allocator.cc",
    ],
    hdrs = [
        "heap_buffer_allocator.h",
    ],
    deps = [
        ":buffer_allocator",
        "//intrinsic/middleware/buffers:buffer_internal",
        "//intrinsic/middleware/buffers:mutable_buffer",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
    ],
)

cc_test(
    name = "heap_buffer_allocator_test",
    srcs = ["heap_buffer_allocator_test.cc"],
    deps = [
        ":buffer_allocator",
        ":heap_buffer_allocator",
        "//intrinsic/middleware/buffers:mutable_buffer",
        "@com_google_cel_cpp//internal:testing_no_main",
        "@com_google_googletest//:gtest_main",
    ],
)

cc_library(
    name = "pooled_heap_buffer_allocator",
    srcs = [
        "pooled_heap_buffer_allocator.cc",
    ],
    hdrs = [
        "pooled_heap_buffer_allocator.h",
    ],
    deps = [
        ":buffer_allocator",
        ":heap_buffer_allocator",
        "//intrinsic/middleware/buffers:buffer_internal",
        "//intrinsic/middleware/buffers:mutable_buffer",
        "@abseil-cpp//absl/base:config",
        "@abseil-cpp//absl/base:core_headers",
        "@abseil-cpp//absl/base:nullability",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/synchronization",
        "@abseil-cpp//absl/time",
    ],
)

cc_library(
    name = "pooled_heap_buffer_allocator_test_peer",
    testonly = True,
    hdrs = ["pooled_heap_buffer_allocator_test_peer.h"],
    visibility = ["//visibility:private"],
    deps = [
        ":pooled_heap_buffer_allocator",
        "//intrinsic/middleware/buffers:mutable_buffer",
        "@abseil-cpp//absl/time",
        "@com_google_googletest//:gtest",
    ],
)

cc_test(
    name = "pooled_heap_buffer_allocator_test",
    srcs = ["pooled_heap_buffer_allocator_test.cc"],
    deps = [
        ":buffer_allocator",
        ":heap_buffer_allocator",
        ":pooled_heap_buffer_allocator",
        ":pooled_heap_buffer_allocator_test_peer",
        "//intrinsic/middleware/buffers:buffer_factory",
        "//intrinsic/middleware/buffers:immutable_buffer",
        "//intrinsic/middleware/buffers:mutable_buffer",
        "@abseil-cpp//absl/base:config",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/synchronization",
        "@abseil-cpp//absl/time",
        "@com_google_cel_cpp//internal:testing_no_main",
        "@com_google_googletest//:gtest_main",
    ],
)

cc_test(
    name = "pooled_heap_buffer_allocator_model_test",
    srcs = ["pooled_heap_buffer_allocator_model_test.cc"],
    deps = [
        ":pooled_heap_buffer_allocator",
        ":pooled_heap_buffer_allocator_test_peer",
        "//intrinsic/middleware/buffers:buffer_factory",
        "//intrinsic/middleware/buffers:immutable_buffer",
        "//intrinsic/middleware/buffers:mutable_buffer",
        "@abseil-cpp//absl/base:core_headers",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/synchronization",
        "@abseil-cpp//absl/time",
        "@com_google_cel_cpp//internal:testing_no_main",
        "@com_google_googletest//:gtest_main",
    ],
)

cc_library(
    name = "shm_buffer_allocator",
    srcs = [
        "shm_buffer_allocator.cc",
    ],
    hdrs = [
        "shm_buffer_allocator.h",
    ],
    deps = [
        ":buffer_allocator",
        "//intrinsic/middleware:imw_interface",
        "//intrinsic/middleware/buffers:mutable_buffer",
        "//intrinsic/middleware/zenoh:imw_zenoh",
        "@abseil-cpp//absl/log",
        "@abseil-cpp//absl/memory",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
    ],
)

cc_test(
    name = "shm_buffer_allocator_test",
    size = "small",
    srcs = ["shm_buffer_allocator_test.cc"],
    deps = [
        ":buffer_allocator",
        ":shm_buffer_allocator",
        "//intrinsic/middleware:imw_interface",
        "//intrinsic/middleware/buffers:buffer_factory",
        "//intrinsic/middleware/buffers:immutable_buffer",
        "//intrinsic/middleware/buffers:mutable_buffer",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:status_matchers",
        "@abseil-cpp//absl/status:statusor",
        "@com_google_cel_cpp//internal:testing_no_main",
        "@com_google_googletest//:gtest_main",
    ],
)
