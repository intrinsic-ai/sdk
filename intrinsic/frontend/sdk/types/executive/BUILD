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

load("@aspect_rules_js//js:defs.bzl", "js_library")
load("@intrinsic_js_rules//:defs.bzl", "js_library")

package(default_visibility = ["//visibility:public"])

js_library(
    name = "executive",
    deps = [
        "//intrinsic/executive/proto:any_with_assignments_jspb_proto",
        "//intrinsic/executive/proto:behavior_call_jspb_proto",
        "//intrinsic/executive/proto:behavior_tree_jspb_proto",
        "//intrinsic/executive/proto:blackboard_service_jspb_proto",
        "//intrinsic/executive/proto:code_execution_info_service_jspb_proto",
        "//intrinsic/executive/proto:code_execution_jspb_proto",
        "//intrinsic/executive/proto:executive_events_jspb_proto",
        "//intrinsic/executive/proto:executive_execution_mode_jspb_proto",
        "//intrinsic/executive/proto:executive_service_jspb_proto",
        "//intrinsic/executive/proto:log_items_jspb_proto",
        "//intrinsic/executive/proto:proto_builder_jspb_proto",
        "//intrinsic/executive/proto:run_metadata_jspb_proto",
        "//intrinsic/executive/proto:run_response_jspb_proto",
    ],
)
