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

# Python wrapper for the intrinsic pubsub c++ library.

load("@pybind11_bazel//:build_defs.bzl", "PYBIND_DEPS", "pybind_extension")
load("@rules_cc//cc:cc_library.bzl", "cc_library")
load("@rules_python//python:defs.bzl", "py_library", "py_test")

package(default_visibility = ["//visibility:public"])

py_library(
    name = "fake_pubsub",
    srcs = ["fake_pubsub.py"],
    deps = [
        "@com_google_protobuf//:protobuf_python",
        "@pybind11_abseil//pybind11_abseil:import_status_module",
    ],
)

py_test(
    name = "fake_pubsub_test",
    srcs = ["fake_pubsub_test.py"],
    deps = [
        ":fake_pubsub",
        "//intrinsic/platform/common/proto:test_py_pb2",
        "@com_google_absl_py//absl/testing:absltest",
        "@com_google_protobuf//:protobuf_python",
        "@pybind11_abseil//pybind11_abseil:import_status_module",
    ],
)

pybind_extension(
    name = "pubsub",
    srcs = ["pubsub.cc"],
    deps = [
        ":gil_aware_pubsub",
        "//intrinsic/middleware/buffers:buffer_factory",
        "//intrinsic/middleware/buffers:immutable_buffer",
        "//intrinsic/middleware/buffers:mutable_buffer",
        "//intrinsic/middleware/buffers/allocators:buffer_allocator",
        "//intrinsic/middleware/buffers/allocators:heap_buffer_allocator",
        "//intrinsic/middleware/buffers/allocators:pooled_heap_buffer_allocator",
        "//intrinsic/platform/pubsub",
        "//intrinsic/platform/pubsub:kvstore",
        "//intrinsic/platform/pubsub:liveliness_query",
        "//intrinsic/platform/pubsub:publisher",
        "//intrinsic/platform/pubsub:subscription",
        "//intrinsic/platform/pubsub/zenoh_util:zenoh_handle",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/base:core_headers",
        "@abseil-cpp//absl/cleanup",
        "@abseil-cpp//absl/container:flat_hash_map",
        "@abseil-cpp//absl/flags:parse",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/status:statusor",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/strings:str_format",
        "@abseil-cpp//absl/synchronization",
        "@abseil-cpp//absl/time",
        "@com_google_protobuf//:protobuf",
        "@pybind11_abseil//pybind11_abseil:absl_casters",
        "@pybind11_abseil//pybind11_abseil:no_throw_status",
        "@pybind11_abseil//pybind11_abseil:status_casters",
        "@pybind11_protobuf//pybind11_protobuf:native_proto_caster",
    ],
)

cc_library(
    name = "gil_aware_pubsub",
    srcs = ["gil_aware_pubsub.cc"],
    hdrs = ["gil_aware_pubsub.h"],
    deps = PYBIND_DEPS + [
        "//intrinsic/middleware/buffers/allocators:pooled_heap_buffer_allocator",
        "//intrinsic/platform/pubsub",
        "//intrinsic/platform/pubsub/zenoh_util:zenoh_handle",
        "@abseil-cpp//absl/base:core_headers",
        "@abseil-cpp//absl/strings",
        "@abseil-cpp//absl/synchronization",
    ],
)

pybind_extension(
    name = "fake_kvstore",
    testonly = True,
    srcs = ["fake_kvstore.cc"],
    deps = [
        "//intrinsic/platform/pubsub:fake_kvstore",
        "//intrinsic/platform/pubsub:kvstore",
    ],
)

py_test(
    name = "pubsub_test",
    srcs = ["pubsub_test.py"],
    tags = [
        "noasan",
        "nomsan",
    ],
    deps = [
        ":pubsub",
        "//intrinsic/platform/common/proto:test_cc_proto",
        "//intrinsic/platform/common/proto:test_py_pb2",
        "//intrinsic/solutions/testing:compare",
        "@com_google_absl_py//absl/testing:absltest",
        "@com_google_absl_py//absl/testing:parameterized",
        "@com_google_protobuf//:protobuf_python",
    ],
)

py_test(
    name = "kvstore_test",
    srcs = ["kvstore_test.py"],
    tags = [
        "noasan",
        "nomsan",
    ],
    deps = [
        ":fake_kvstore",
        ":pubsub",
        "@ai_intrinsic_sdks_pip_deps//numpy",
        "@com_google_absl_py//absl/testing:absltest",
        "@com_google_absl_py//absl/testing:parameterized",
        "@com_google_protobuf//:protobuf_python",
    ],
)

py_test(
    name = "fake_kvstore_test",
    srcs = ["fake_kvstore_test.py"],
    tags = [
        "noasan",
        "nomsan",
    ],
    deps = [
        ":fake_kvstore",
        ":pubsub",
        "//intrinsic/platform/common/proto:test_cc_proto",
        "//intrinsic/platform/common/proto:test_py_pb2",
        "@com_google_absl_py//absl/testing:absltest",
    ],
)

py_test(
    name = "callback_exception_test",
    srcs = ["callback_exception_test.py"],
    deps = [
        ":pubsub",
        "//intrinsic/platform/common/proto:test_cc_proto",
        "//intrinsic/platform/common/proto:test_py_pb2",
        "@com_google_absl_py//absl/testing:absltest",
        "@com_google_protobuf//:protobuf_python",
    ],
)
