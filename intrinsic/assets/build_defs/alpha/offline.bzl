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

"""Rules and aspects for processing solutions offline. Alpha: names and location may change."""

load("//intrinsic/assets/build_defs:solution.bzl", "SolutionInfo")

SolutionBinaryProtoInfo = provider(
    "provided by the solution_binary_proto aspect",
    fields = {
        "proto": "binary proto file containing a Solution proto",
    },
)

def _solution_binary_proto_impl(target, ctx):
    info = target[SolutionInfo]
    output = ctx.actions.declare_file(target.label.name + ".solution.binpb")
    args = ctx.actions.args()
    args.add("--manifest", info.solution)
    args.add("--output", output)
    ctx.actions.run(
        arguments = [args],
        executable = ctx.executable._solutiongen,
        inputs = [info.solution] + info.asset_bundles + info.instance_configs,
        mnemonic = "SolutionBinaryProto",
        outputs = [output],
        progress_message = "Writing solution %{output} for %{label}",
    )
    return [
        SolutionBinaryProtoInfo(proto = output),
        OutputGroupInfo(solution_binpb = depset([output])),
    ]

solution_binary_proto = aspect(
    attrs = {
        "_solutiongen": attr.label(
            cfg = "exec",
            default = Label("//intrinsic/assets/build_defs:solutiongen"),
            executable = True,
        ),
    },
    doc = """Writes <name>.solution.binpb for an intrinsic_solution target.

    The file holds the solution as it would be deployed, as a binary Solution
    proto. Nothing is uploaded, so it is for comparing solutions and cannot be
    deployed.

      bazel build //my/pkg:sol \\
        --aspects=//intrinsic/assets/build_defs/alpha:offline.bzl%solution_binary_proto \\
        --output_groups=solution_binpb
    """,
    provides = [SolutionBinaryProtoInfo],
    required_providers = [SolutionInfo],
    implementation = _solution_binary_proto_impl,
)

def _solution_binary_proto_file_impl(ctx):
    return [DefaultInfo(files = depset([ctx.attr.solution[SolutionBinaryProtoInfo].proto]))]

solution_binary_proto_file = rule(
    attrs = {
        "solution": attr.label(
            aspects = [solution_binary_proto],
            mandatory = True,
            providers = [SolutionInfo],
        ),
    },
    doc = """Provides the <solution>.solution.binpb file of an intrinsic_solution target.

    Use it where a target is needed and the solution_binary_proto aspect is
    insufficient, such as in the data of another target.
    """,
    implementation = _solution_binary_proto_file_impl,
)
