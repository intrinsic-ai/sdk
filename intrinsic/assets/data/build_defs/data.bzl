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

"""Bazel rules for Data assets."""

load("@bazel_lib//lib:paths.bzl", "to_rlocation_path")
load("@bazel_skylib//lib:paths.bzl", "paths")
load("@com_google_protobuf//bazel/common:proto_info.bzl", "ProtoInfo")
load("//intrinsic/assets/build_defs:asset.bzl", "AssetInfo", "AssetLocalInfo")
load("//intrinsic/util/proto/build_defs:descriptor_set.bzl", "ProtoSourceCodeInfo", "gen_source_code_info_descriptor_set")

DataAssetInfo = provider(
    "Provided by intrinsic_data() rule.",
    fields = ["bundle_tar"],
)

# See //bazel/flags/README.md for the policy that governs
# incompatible change flags.
def _intrinsic_data_initializer(incompatible_disallow_exclude_data_from_bundle = None, **_kwargs):
    # Targets that do not set the attribute follow the flag of the same name.
    if incompatible_disallow_exclude_data_from_bundle == None:
        incompatible_disallow_exclude_data_from_bundle = select({
            Label("//bazel/flags:incompatible_disallow_exclude_data_from_bundle_enabled"): True,
            "//conditions:default": False,
        })
    return {
        "incompatible_disallow_exclude_data_from_bundle": incompatible_disallow_exclude_data_from_bundle,
    }

def _intrinsic_data_impl(ctx):
    if ctx.attr.exclude_data_from_bundle and ctx.attr.incompatible_disallow_exclude_data_from_bundle:
        fail(("exclude_data_from_bundle is deprecated and will be removed. Bundle data directly by omitting " +
              "exclude_data_from_bundle. To temporarily allow it, set " +
              "incompatible_disallow_exclude_data_from_bundle = False on this target or build with --%s=false.") %
             Label("//bazel/flags:incompatible_disallow_exclude_data_from_bundle"))

    inputs = []
    transitive_inputs = []

    inputs.append(ctx.file.manifest)
    inputs.extend(ctx.files.data)

    transitive_descriptor_sets = depset(transitive = [
        f[ProtoSourceCodeInfo].transitive_descriptor_sets
        for f in ctx.attr.deps
    ])
    transitive_inputs.append(transitive_descriptor_sets)

    args = ctx.actions.args().add(
        "--manifest_path",
        ctx.file.manifest,
    ).add(
        "--output_bundle_path",
        ctx.outputs.bundle_out,
    ).add_all(
        transitive_descriptor_sets,
        before_each = "--file_descriptor_set_path",
        uniquify = True,
    ).add_all(
        # Map manifest-relative paths to execroot paths so datagen can locate generated files.
        [
            paths.relativize(f.short_path, paths.dirname(ctx.file.manifest.short_path)) + "=" + f.path
            for f in ctx.files.data
        ],
        before_each = "--reference_to_path",
    ).add_all(
        [
            f.path + "=" + to_rlocation_path(ctx, f)
            for f in ctx.files.exclude_data_from_bundle
        ],
        before_each = "--replace_with_external_reference",
    )

    ctx.actions.run(
        arguments = [args],
        executable = ctx.executable._datagen,
        inputs = depset(inputs, transitive = transitive_inputs),
        mnemonic = "Databundle",
        outputs = [ctx.outputs.bundle_out],
        progress_message = "Data bundle %s" % ctx.outputs.bundle_out.short_path,
    )

    asset_info_output = ctx.actions.declare_file(ctx.label.name + ".asset_info.binpb")
    local_info_args = ctx.actions.args().add(
        "--manifest",
        ctx.file.manifest,
    ).add(
        "--asset_type",
        "ASSET_TYPE_DATA",
    ).add_all(
        transitive_descriptor_sets,
        before_each = "--file_descriptor_set",
        uniquify = True,
    ).add(
        "--output_asset_info",
        asset_info_output,
    )
    ctx.actions.run(
        arguments = [local_info_args],
        executable = ctx.executable._assetlocalinfogen,
        inputs = depset([ctx.file.manifest], transitive = transitive_inputs),
        mnemonic = "AssetLocalInfo",
        outputs = [asset_info_output],
        progress_message = "Writing asset info %{output} for %{label}",
    )

    return [
        DefaultInfo(
            executable = ctx.outputs.bundle_out,
            runfiles = ctx.runfiles(ctx.files.exclude_data_from_bundle),
        ),
        DataAssetInfo(
            bundle_tar = ctx.outputs.bundle_out,
        ),
        AssetInfo(
            asset_info = asset_info_output,
            transitive_descriptor_sets = transitive_descriptor_sets,
        ),
        AssetLocalInfo(
            bundle_path = ctx.outputs.bundle_out,
        ),
    ]

intrinsic_data = rule(
    attrs = {
        "data": attr.label_list(
            allow_empty = True,
            allow_files = True,
            doc = "Data files that are referenced via ReferencedData in the data payload.",
            mandatory = False,
        ),
        "deps": attr.label_list(
            aspects = [gen_source_code_info_descriptor_set],
            doc = "Proto dependencies needed to construct the data payload's " +
                  "FileDescriptorSet. Use either one or more proto_library " +
                  "targets from a consistent source, or a single " +
                  "self-consistent file descriptor set target (e.g., " +
                  "binary_file_descriptor_set).",
            mandatory = True,
            providers = [
                [ProtoInfo],
                [ProtoSourceCodeInfo],
            ],
        ),
        "exclude_data_from_bundle": attr.label_list(
            allow_empty = True,
            allow_files = True,
            doc = "Deprecated: Bundle data directly by omitting this attribute. " +
                  "Referenced data files to exclude from the output tar bundle. " +
                  "Requires incompatible_disallow_exclude_data_from_bundle to be False.",
            mandatory = False,
        ),
        "incompatible_disallow_exclude_data_from_bundle": attr.bool(
            doc = "If True, fails when the deprecated exclude_data_from_bundle attribute is used. " +
                  "Defaults to the value of the " +
                  "incompatible_disallow_exclude_data_from_bundle build flag in " +
                  "//bazel/flags. " +
                  "See the README.md there for the incompatible changes policy.",
            mandatory = False,
        ),
        "manifest": attr.label(
            allow_single_file = [
                ".textproto",
                ".txtpb",
            ],
            doc = "A manifest that provides the data payload and metadata.",
            mandatory = True,
        ),
        "_assetlocalinfogen": attr.label(
            cfg = "exec",
            default = Label("//intrinsic/assets/build_defs:assetlocalinfogen"),
            executable = True,
        ),
        "_datagen": attr.label(
            cfg = "exec",
            default = Label("//intrinsic/assets/data/build_defs:datagen_main"),
            executable = True,
        ),
    },
    doc = "Bundles a Data asset into a tar file.",
    initializer = _intrinsic_data_initializer,
    outputs = {
        "bundle_out": "%{name}.bundle.tar",
    },
    provides = [
        DataAssetInfo,
        AssetInfo,
        AssetLocalInfo,
    ],
    implementation = _intrinsic_data_impl,
)
