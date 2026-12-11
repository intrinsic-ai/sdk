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
    name = "serviceaccount",
    srcs = [
        "create_key.go",
        "delete.go",
        "keys.go",
        "list.go",
        "register.go",
        "rename.go",
        "serviceaccount.go",
    ],
    importpath = "intrinsic/tools/inctl/cmd/serviceaccount/serviceaccount",
    visibility = [
        "//intrinsic/tools/inctl:__pkg__",
    ],
    deps = [
        "//intrinsic/kubernetes/accounts/service/api/resourcemanager/v1:resourcemanager_go_proto",
        "//intrinsic/tools/inctl/cmd:root",
        "//intrinsic/tools/inctl/cmd/serviceaccount/credential",
        "//intrinsic/tools/inctl/util:cobrautil",
        "//intrinsic/tools/inctl/util:orgutil",
        "//intrinsic/tools/inctl/util:printer",
        "//intrinsic/tools/inctl/util:viperutil",
        "//intrinsic/tools/inctl/util/accounts",
        "@com_github_spf13_cobra//:go_default_library",
        "@com_github_spf13_viper//:go_default_library",
        "@org_golang_google_grpc//codes:go_default_library",
        "@org_golang_google_grpc//status:go_default_library",
        "@org_golang_google_protobuf//proto",
        "@org_golang_google_protobuf//types/known/fieldmaskpb",
        "@org_golang_google_protobuf//types/known/timestamppb",
    ],
)

go_test(
    name = "serviceaccount_test",
    srcs = [
        "create_key_test.go",
        "delete_test.go",
        "keys_test.go",
        "list_test.go",
        "register_test.go",
        "rename_test.go",
        "serviceaccount_test.go",
    ],
    embed = [":serviceaccount"],
    importpath = "intrinsic/tools/inctl/cmd/serviceaccount/serviceaccount_test",
    deps = [
        "//intrinsic/kubernetes/accounts/service/api/resourcemanager/v1:resourcemanager_go_proto",
        "//intrinsic/tools/inctl/cmd/serviceaccount/credential",
        "//intrinsic/tools/inctl/util:orgutil",
        "//intrinsic/tools/inctl/util/accounts",
        "@com_github_google_go_cmp//cmp:go_default_library",
        "@com_github_spf13_cobra//:go_default_library",
        "@com_github_spf13_viper//:go_default_library",
        "@com_google_cloud_go_longrunning//autogen/longrunningpb",
        "@org_golang_google_genproto_googleapis_rpc//status",
        "@org_golang_google_grpc//:go_default_library",
        "@org_golang_google_grpc//codes:go_default_library",
        "@org_golang_google_grpc//status:go_default_library",
        "@org_golang_google_protobuf//testing/protocmp:go_default_library",
        "@org_golang_google_protobuf//types/known/emptypb",
        "@org_golang_google_protobuf//types/known/fieldmaskpb",
        "@org_golang_google_protobuf//types/known/timestamppb",
    ],
)
