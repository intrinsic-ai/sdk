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
    name = "credential",
    srcs = ["credential.go"],
    importpath = "intrinsic/tools/inctl/cmd/serviceaccount/credential",
    visibility = [
        "//intrinsic/tools/inctl:__subpackages__",
    ],
)

go_test(
    name = "credential_test",
    srcs = ["credential_test.go"],
    embed = [":credential"],
    importpath = "intrinsic/tools/inctl/cmd/serviceaccount/credential_test",
    deps = ["@com_github_google_go_cmp//cmp:go_default_library"],
)
