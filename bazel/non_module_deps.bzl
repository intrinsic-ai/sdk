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

"""
Module extension for non-module dependencies
"""

load("@bazel_tools//tools/build_defs/repo:http.bzl", "http_archive")

def _non_module_deps_impl(ctx):
    http_archive(
        name = "coal",
        build_file = Label("//third_party/coal:coal.BUILD.bazel"),
        sha256 = "136d7f809fccd0027265dead58abb57798fc7631f1a3331f139a74bed92066cc",
        strip_prefix = "coal-1.0.1",
        urls = ["https://github.com/torresl-google/coal/archive/refs/tags/v1.0.1.tar.gz"],
    )

    # Chrome for Testing Headless Shell, used for frontend unit tests.
    # Find new versions at https://googlechromelabs.github.io/chrome-for-testing/
    http_archive(
        name = "chrome_headless_shell_linux",
        build_file_content = """exports_files(["chrome-headless-shell"])

filegroup(
    name = "all",
    srcs = glob(["**"], exclude = ["**/*.log"]),
    visibility = ["//visibility:public"],
)""",
        sha256 = "175781202ddace36fc99c5f7ea3d610bb43a6e0bebe318ac61fd4480b0d3f693",
        strip_prefix = "chrome-headless-shell-linux64",
        urls = [
            "https://storage.googleapis.com/chrome-for-testing-public/159.0.8154.59/linux64/chrome-headless-shell-linux64.zip",
        ],
    )

    # The set of generated repos is deterministic and does not depend on the environment, so
    # there is no need to store this extension in the lockfile. This statement also ensures
    # that the function stays valid if copybara strips everything else out of it.
    return ctx.extension_metadata(reproducible = True)

non_module_deps_ext = module_extension(implementation = _non_module_deps_impl)
