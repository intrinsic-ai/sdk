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

package(default_visibility = ["//visibility:public"])

cc_library(
    name = "coal_conversion",
    srcs = ["coal_conversion.cc"],
    hdrs = ["coal_conversion.h"],
    implementation_deps = [
        "//intrinsic/eigenmath",
        "//intrinsic/geometry/api:exact_geometry",
        "//intrinsic/geometry/api:triangle",
        "//intrinsic/geometry/internal/mesh",
        "//intrinsic/geometry/internal/util:scale_shape",
        "//intrinsic/geometry/shapes",
        "//intrinsic/geometry/shapes:geometry_shape",
        "//intrinsic/util:eigen",
        "//intrinsic/util/object_store:object_ref",
        "//intrinsic/util/status:status_macros",
        "@abseil-cpp//absl/status",
    ],
    deps = [
        "//intrinsic/geometry/api:affine_transform_of_geometry",
        "//intrinsic/math:pose3",
        "@abseil-cpp//absl/status:statusor",
        "@coal",
    ],
)
