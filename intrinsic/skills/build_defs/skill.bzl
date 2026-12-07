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

"""Build rules for creating Skill artifacts."""

load("@bazel_skylib//lib:paths.bzl", "paths")
load("@rules_cc//cc:cc_binary.bzl", "cc_binary")
load("@rules_cc//cc/common:cc_info.bzl", "CcInfo")
load("@rules_python//python:py_binary.bzl", "py_binary")
load("@rules_python//python:py_info.bzl", "PyInfo")
load("//bazel:cc_oci_image.bzl", "cc_oci_image")
load("//bazel:python_oci_image.bzl", "python_oci_image")
load("//intrinsic/assets/build_defs:asset.bzl", "AssetInfo", "AssetLocalInfo")
load(
    "//intrinsic/skills/build_defs:manifest.bzl",
    "SkillManifestInfo",
    _skill_manifest = "skill_manifest",
)

skill_manifest = _skill_manifest

# Directory in container where user code is put.
# Use ':' in directory name so that it can't match a Bazel packagage to workaround
# https://github.com/bazelbuild/rules_pkg/issues/905
_SKILL_USER_DIR = "/::skills::"

def _gen_cc_skill_service_main_impl(ctx):
    output_file = ctx.actions.declare_file(ctx.label.name + ".cc")
    file_descriptor_set_out = ctx.actions.declare_file(ctx.label.name + "_augmented_filedescriptor.pbbin")
    manifest_pbbin_out = ctx.actions.declare_file(ctx.label.name + "_augmented_manifest.pbbin")

    manifest_pbbin_file = ctx.attr.manifest[SkillManifestInfo].manifest_binary_file
    file_descriptor_set_file = ctx.attr.manifest[SkillManifestInfo].file_descriptor_set
    deps_headers = []
    for dep in ctx.attr.deps:
        deps_headers += dep[CcInfo].compilation_context.direct_public_headers
    header_paths = [header.short_path for header in deps_headers]

    args = ctx.actions.args().add(
        "--manifest",
        manifest_pbbin_file,
    ).add(
        "--file_descriptor_set",
        file_descriptor_set_file,
    ).add(
        "--out",
        output_file,
    ).add(
        "--manifest_out",
        manifest_pbbin_out,
    ).add(
        "--file_descriptor_set_out",
        file_descriptor_set_out,
    ).add_joined(
        "--cc_headers",
        header_paths,
        join_with = ",",
    ).add(
        "--lang",
        "cpp",
    )

    outputs = [output_file, manifest_pbbin_out, file_descriptor_set_out]
    ctx.actions.run(
        arguments = [args],
        executable = ctx.executable._skill_service_gen,
        inputs = [manifest_pbbin_file, file_descriptor_set_file],
        outputs = outputs,
    )

    return [
        DefaultInfo(files = depset(outputs)),
        SkillManifestInfo(
            file_descriptor_set = file_descriptor_set_out,
            manifest_binary_file = manifest_pbbin_out,
        ),
    ]

_gen_cc_skill_service_main = rule(
    attrs = {
        "deps": attr.label_list(
            doc = "The cpp deps for the skill. This is normally the cc_proto_library target for the skill's schema, and the skill cc_library where skill interface is implemented.",
            providers = [CcInfo],
        ),
        "manifest": attr.label(
            mandatory = True,
            providers = [SkillManifestInfo],
        ),
        "_skill_service_gen": attr.label(
            cfg = "exec",
            default = Label("//intrinsic/skills/generator:skill_service_generator"),
            doc = "The skill_service_generator executable to invoke for the code generation action.",
            executable = True,
        ),
    },
    doc = "Generates a file containing a main function for a skill's services.",
    implementation = _gen_cc_skill_service_main_impl,
)

def _cc_skill_service(name, deps, manifest, **kwargs):
    """Generate a C++ binary that serves a single skill over gRPC.

    Args:
      name: The name of the target.
      deps: The C++ dependencies of the skill service specific to this skill.
            This is normally the cc_proto_library target for the skill's protobuf
            schema and the cc_library target that declares the skill's create method,
            which is specified in the skill's manifest.
      manifest: The manifest target for the skill. Must provide a SkillManifestInfo.
      **kwargs: Extra arguments passed to the cc_binary target for the skill service.
    """
    gen_main_name = "_%s_main" % name
    _gen_cc_skill_service_main(
        name = gen_main_name,
        testonly = kwargs.get("testonly"),
        manifest = manifest,
        tags = ["avoid_dep", "manual"],
        visibility = ["//visibility:private"],
        deps = deps,
    )

    cc_binary(
        name = name,
        srcs = [gen_main_name],
        deps = deps + [
            Label("//intrinsic/connect/cc/grpc:channel"),
            Label("//intrinsic/skills/internal:runtime_data"),
            Label("//intrinsic/skills/internal:single_skill_factory"),
            Label("//intrinsic/skills/internal:skill_init"),
            Label("//intrinsic/skills/internal:skill_service_config_utils"),
            Label("//intrinsic/icon/release/portable:init_intrinsic"),
            Label("//intrinsic/util/status:status_specs"),
            Label("@abseil-cpp//absl/flags:flag"),
            Label("@abseil-cpp//absl/log:check"),
            Label("@abseil-cpp//absl/time"),
            # This is needed when using grpc_cli.
            Label("@com_github_grpc_grpc//:grpc++_reflection"),
        ],
        **kwargs
    )

def _gen_py_skill_service_main_impl(ctx):
    output_file = ctx.actions.declare_file(ctx.label.name + ".py")
    file_descriptor_set_out = ctx.actions.declare_file(ctx.label.name + "_augmented_filedescriptor.pbbin")
    manifest_pbbin_out = ctx.actions.declare_file(ctx.label.name + "_augmented_manifest.pbbin")

    manifest_pbbin_file = ctx.attr.manifest[SkillManifestInfo].manifest_binary_file
    file_descriptor_set_file = ctx.attr.manifest[SkillManifestInfo].file_descriptor_set

    args = ctx.actions.args().add(
        "--manifest",
        manifest_pbbin_file,
    ).add(
        "--file_descriptor_set",
        file_descriptor_set_file,
    ).add(
        "--out",
        output_file,
    ).add(
        "--manifest_out",
        manifest_pbbin_out,
    ).add(
        "--file_descriptor_set_out",
        file_descriptor_set_out,
    ).add(
        "--lang",
        "python",
    )

    outputs = [output_file, manifest_pbbin_out, file_descriptor_set_out]
    ctx.actions.run(
        arguments = [args],
        executable = ctx.executable._skill_service_gen,
        inputs = [manifest_pbbin_file, file_descriptor_set_file],
        outputs = outputs,
    )

    return [
        DefaultInfo(files = depset(outputs)),
        SkillManifestInfo(
            file_descriptor_set = file_descriptor_set_out,
            manifest_binary_file = manifest_pbbin_out,
        ),
    ]

_gen_py_skill_service_main = rule(
    attrs = {
        "deps": attr.label_list(
            doc = "The python deps for the skill. This is normally the py_proto_library target for the skill's schema, and the skill py_library where skill interface is implemented.",
            providers = [PyInfo],
        ),
        "manifest": attr.label(
            mandatory = True,
            providers = [SkillManifestInfo],
        ),
        "_skill_service_gen": attr.label(
            cfg = "exec",
            default = Label("//intrinsic/skills/generator:skill_service_generator"),
            doc = "The skill_service_generator executable to invoke for the code generation action.",
            executable = True,
        ),
    },
    doc = "Generates a file containing a main function for a skill's services.",
    implementation = _gen_py_skill_service_main_impl,
)

def _py_skill_service(name, deps, manifest, **kwargs):
    """Generate a Python binary that serves a single skill over gRPC.

    Args:
      name: The name of the target.
      deps: The Python dependencies of the skill service specific to this skill.
            This is normally the py_proto_library target for the skill's protobuf
            schema and the py_library target that declares the skill's create method.
      manifest: The manifest target for the skill. Must provide a SkillManifestInfo.
      **kwargs: Extra arguments passed to the py_binary target for the skill service.
    """
    gen_main_name = "_%s_main" % name
    _gen_py_skill_service_main(
        name = gen_main_name,
        testonly = kwargs.get("testonly"),
        manifest = manifest,
        tags = ["avoid_dep", "manual"],
        visibility = ["//visibility:private"],
        deps = deps,
    )

    py_binary(
        name = name,
        srcs = [gen_main_name],
        main = gen_main_name + ".py",
        deps = deps + [
            Label("//intrinsic/skills/internal:runtime_data_py"),
            Label("//intrinsic/skills/internal:single_skill_factory_py"),
            Label("//intrinsic/skills/internal:skill_init_py"),
            Label("//intrinsic/skills/internal:skill_service_config_utils_py"),
            Label("//intrinsic/skills/generator:app"),
            Label("//intrinsic/util/status:status_specs_py"),
            Label("@com_google_absl_py//absl/flags"),
            Label("//intrinsic/skills/proto:skill_service_config_py_pb2"),
        ],
        **kwargs
    )

def _skill_service_config_manifest_impl(ctx):
    manifest_pbbin_file = ctx.attr.manifest[SkillManifestInfo].manifest_binary_file
    proto_desc_fileset_file = ctx.attr.manifest[SkillManifestInfo].file_descriptor_set
    outputfile = ctx.actions.declare_file(ctx.label.name + ".pbbin")

    arguments = ctx.actions.args().add(
        "--manifest_pbbin_filename",
        manifest_pbbin_file,
    ).add(
        "--proto_descriptor_filename",
        proto_desc_fileset_file,
    ).add(
        "--output_config_filename",
        outputfile,
    )
    ctx.actions.run(
        arguments = [arguments],
        executable = ctx.executable._skill_service_config_gen,
        inputs = [manifest_pbbin_file, proto_desc_fileset_file],
        outputs = [outputfile],
    )

    return DefaultInfo(
        files = depset([outputfile]),
        runfiles = ctx.runfiles(files = [outputfile]),
    )

_skill_service_config_manifest = rule(
    attrs = {
        "manifest": attr.label(
            mandatory = True,
            providers = [SkillManifestInfo],
        ),
        "_skill_service_config_gen": attr.label(
            cfg = "exec",
            default = Label("//intrinsic/skills/build_defs:skillserviceconfiggen_main"),
            executable = True,
        ),
    },
    implementation = _skill_service_config_manifest_impl,
)

SkillInfo = provider(
    "provided by intrinsic_skill() rule",
    fields = ["bundle_tar"],
)

def _intrinsic_skill_rule_impl(ctx):
    image_files = ctx.attr.image.files.to_list()
    if len(image_files) != 1:
        fail("image does not contain exactly 1 tar file")
    manifest = ctx.attr.manifest[SkillManifestInfo].manifest_binary_file
    fds = ctx.attr.manifest[SkillManifestInfo].file_descriptor_set

    inputs = depset([manifest, fds], transitive = [ctx.attr.image.files])
    bundle_output = ctx.outputs.bundle_out

    args = ctx.actions.args().add(
        "--manifest",
        manifest,
    ).add(
        "--image_tar",
        image_files[0],
    ).add(
        "--file_descriptor_set",
        fds,
    ).add(
        "--output_bundle",
        bundle_output,
    )

    ctx.actions.run(
        arguments = [args],
        executable = ctx.executable._skillgen,
        inputs = inputs,
        mnemonic = "Skillbundle",
        outputs = [bundle_output],
        progress_message = "Skill bundle %s" % bundle_output.short_path,
    )

    asset_info_output = ctx.actions.declare_file(ctx.label.name + ".asset_info.binpb")
    local_info_args = ctx.actions.args().add(
        "--manifest",
        manifest,
    ).add(
        "--asset_type",
        "ASSET_TYPE_SKILL",
    ).add(
        "--file_descriptor_set",
        fds,
    ).add(
        "--output_asset_info",
        asset_info_output,
    )
    ctx.actions.run(
        arguments = [local_info_args],
        executable = ctx.executable._assetlocalinfogen,
        inputs = depset([manifest, fds]),
        mnemonic = "AssetLocalInfo",
        outputs = [asset_info_output],
        progress_message = "Writing asset info %{output} for %{label}",
    )

    return [
        DefaultInfo(
            executable = bundle_output,
        ),
        SkillInfo(
            bundle_tar = bundle_output,
        ),
        AssetInfo(
            asset_info = asset_info_output,
        ),
        AssetLocalInfo(
            bundle_path = bundle_output,
        ),
    ]

_intrinsic_skill_rule = rule(
    attrs = {
        "image": attr.label(
            allow_single_file = [".tar"],
            doc = "The image tarball of the skill.",
            mandatory = True,
        ),
        "manifest": attr.label(
            mandatory = True,
            providers = [SkillManifestInfo],
        ),
        "_assetlocalinfogen": attr.label(
            cfg = "exec",
            default = Label("//intrinsic/assets/build_defs:assetlocalinfogen"),
            executable = True,
        ),
        "_skillgen": attr.label(
            cfg = "exec",
            default = Label("//intrinsic/skills/build_defs:skillgen_main"),
            executable = True,
        ),
    },
    outputs = {
        "bundle_out": "%{name}.bundle.tar",
    },
    provides = [
        SkillInfo,
        AssetInfo,
        AssetLocalInfo,
    ],
    implementation = _intrinsic_skill_rule_impl,
)

def _merge_image_kwargs(name, image_rule_name, image_kwargs, extra_kwargs):
    """Merges caller kwargs into image_kwargs, failing if reserved keys are overridden."""
    merged = dict(image_kwargs)
    for k, v in extra_kwargs.items():
        # `layers` is set internally by cc_oci_image/python_oci_image, and `tars` would
        # silently unpack under _SKILL_USER_DIR due to directory/data_path in image_kwargs.
        if k in merged or k in ("layers", "tars"):
            fail(("%s: '%s' cannot be overridden for %s. To add files or layers to the " +
                  "skill image, build a container_image and pass it as base_image.") % (name, k, image_rule_name))
        merged[k] = v
    return merged

def cc_skill(
        name,
        deps,
        manifest,
        base_image = None,
        malloc = None,
        **kwargs):
    """Creates cpp skill targets.

    Generates the following targets:
    * a skill bundle target named 'name' and a skill container image target named '<name>_image'.

    Args:
      name: The name of the skill to build
      deps: The C++ dependencies of the skill service specific to this skill.
            This is normally the cc_proto_library target for the skill's protobuf
            schema and the cc_library target that declares the skill's create method,
            which is specified in the skill's manifest.
      manifest: A target that provides a SkillManifestInfo provider for the skill. This is normally
                a skill_manifest() target.
      base_image: The base container_image target to use for the skill service image. Use this to add
                  extra files or layers to the skill image.
      malloc: Override the default dependency on malloc. Optional. Refer to the cc_binary docs for
              more information.
      **kwargs: additional arguments passed to the cc_oci_image rule, such as visibility, tags, env or
                target_compatible_with. tags, testonly, compatible_with and target_compatible_with
                also apply to the generated image structure test. Only visibility and testonly
                apply to the skill bundle target. Image contents such as files, tars, layers or
                symlinks are not supported; use base_image instead.
    """
    binary_name = "_%s_binary" % name
    _cc_skill_service(
        name = binary_name,
        testonly = kwargs.get("testonly"),
        malloc = malloc,
        manifest = manifest,
        tags = ["avoid_dep", "manual"],
        visibility = ["//visibility:private"],
        deps = deps,
    )

    # This is the label of the target that generates the augmented manifest.
    augmented_manifest_provider_target = ":_%s_main" % binary_name

    skill_service_config_name = "_%s_skill_service_config" % name
    _skill_service_config_manifest(
        name = skill_service_config_name,
        testonly = kwargs.get("testonly"),
        manifest = augmented_manifest_provider_target,
        tags = ["avoid_dep", "manual"],
        visibility = ["//visibility:private"],
    )

    image_name = "%s_image" % name
    cc_oci_image_kwargs = {
        "base": base_image,
        "binary": binary_name,
        "data_path": "/",
        "directory": _SKILL_USER_DIR,
        "files": [
            skill_service_config_name,
        ],
        "symlinks": {
            "/skills/skill_service": paths.join(_SKILL_USER_DIR, native.package_name(), binary_name),
            "/skills/skill_service_config.proto.bin": paths.join(_SKILL_USER_DIR, native.package_name(), skill_service_config_name + ".pbbin"),
        },
        "workdir": "/",
    }
    cc_oci_image(
        name = image_name,
        **_merge_image_kwargs(name, "cc_oci_image", cc_oci_image_kwargs, kwargs)
    )

    _intrinsic_skill_rule(
        name = name,
        testonly = kwargs.get("testonly"),
        image = image_name + ".tar",
        manifest = augmented_manifest_provider_target,
        visibility = kwargs.get("visibility"),
    )

def py_skill(
        name,
        manifest,
        deps,
        base_image = None,
        **kwargs):
    """Creates python skill targets.

    Generates the following targets:
    * a skill bundle target named 'name' and a skill container image target named '<name>_image'.

    Args:
      name: The name of the skill to build
      manifest: A target that provides a SkillManifestInfo provider for the skill. This is normally
                a skill_manifest() target.
      deps: The Python library dependencies of the skill. This is normally at least the python
            proto library for the skill and the skill implementation.
      base_image: The base container_image target to use for the skill service image. Use this to add
                  extra files or layers to the skill image.
      **kwargs: additional arguments passed to the python_oci_image rule, such as visibility, tags,
                env or target_compatible_with. tags, testonly, compatible_with and
                target_compatible_with also apply to the generated image structure test. Only
                visibility and testonly apply to the skill bundle target. Image contents such as
                files, tars, layers or symlinks are not supported; use base_image instead.
    """
    binary_name = "_%s_binary" % name
    _py_skill_service(
        name = binary_name,
        testonly = kwargs.get("testonly"),
        manifest = manifest,
        python_version = "PY3",
        tags = ["avoid_dep", "manual"],
        visibility = ["//visibility:private"],
        deps = deps,
    )

    # This is the label of the target that generates the augmented manifest.
    augmented_manifest_provider_target = ":_%s_main" % binary_name

    skill_service_config_name = "_%s_skill_service_config" % name
    _skill_service_config_manifest(
        name = skill_service_config_name,
        testonly = kwargs.get("testonly"),
        manifest = augmented_manifest_provider_target,
        tags = ["avoid_dep", "manual"],
        visibility = ["//visibility:private"],
    )

    image_name = "%s_image" % name
    python_oci_image_kwargs = {
        "base": base_image,
        "binary": binary_name,
        "data_path": "/",
        "directory": _SKILL_USER_DIR,
        "files": [
            skill_service_config_name,
        ],
        "symlinks": {
            "/skills/skill_service": paths.join(_SKILL_USER_DIR, native.package_name(), binary_name),
            "/skills/skill_service.runfiles": paths.join(_SKILL_USER_DIR, native.repo_name(), native.package_name(), binary_name + ".runfiles"),
            "/skills/skill_service_config.proto.bin": paths.join(_SKILL_USER_DIR, native.package_name(), skill_service_config_name + ".pbbin"),
        },
        "workdir": "/",
    }
    python_oci_image(
        name = image_name,
        **_merge_image_kwargs(name, "python_oci_image", python_oci_image_kwargs, kwargs)
    )

    _intrinsic_skill_rule(
        name = name,
        testonly = kwargs.get("testonly"),
        image = image_name + ".tar",
        manifest = augmented_manifest_provider_target,
        visibility = kwargs.get("visibility"),
    )
