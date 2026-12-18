// Copyright 2026 Intrinsic Innovation LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

#include "intrinsic/geometry/tools/geotk/process_commands.h"

#include <CLI/CLI.hpp>
#include <cstddef>
#include <memory>
#include <string>
#include <vector>

#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_format.h"
#include "absl/types/span.h"
#include "intrinsic/geometry/api/geometry.h"
#include "intrinsic/geometry/api/simplify_mesh_strict_memoize.h"
#include "intrinsic/geometry/convex/compute_coacd.h"
#include "intrinsic/geometry/tools/geotk/process_io.h"
#include "intrinsic/util/status/status_macros.h"

namespace intrinsic::geo {
namespace {

struct SimplifyOptions {
  CommonIoOptions io;
  double max_hausdorff_distance = 0.0;
};

struct CoacdCommandOptions {
  CommonIoOptions io;
  CoacdOptions coacd_options;
};

// Loads `opts.io.exact_ref`, decomposes it into approximate convex hulls with
// `ComputeCoacd`, saves every hull to `opts.io.output_path`, and writes the
// hull count and saved refs to `stdout`.
//
// Invalid options and an input that yields no hulls (for example an empty or
// degenerate mesh) fail before the output store is opened, so they leave no
// output behind. The input is opened read-only, and the output may be the same
// path as the input.
absl::Status RunCoacd(const CoacdCommandOptions& opts) {
  INTR_RETURN_IF_ERROR(ValidateCoacdOptions(opts.coacd_options));
  INTR_ASSIGN_OR_RETURN(
      const Geometry input,
      LoadInputGeometry(opts.io.input_path, opts.io.exact_ref));
  INTR_ASSIGN_OR_RETURN(const std::vector<Geometry> hulls,
                        ComputeCoacd(input, opts.coacd_options));
  if (hulls.empty()) {
    return absl::InvalidArgumentError(absl::StrFormat(
        "CoACD generated no hulls for '%s'; is the mesh empty or degenerate?",
        opts.io.exact_ref));
  }

  INTR_ASSIGN_OR_RETURN(
      const std::vector<std::string> saved_refs,
      SaveOutputs(opts.io.output_path, hulls, opts.io.exact_ref));

  absl::PrintF("hull_count: %zu\n", hulls.size());
  for (size_t i = 0; i < hulls.size(); ++i) {
    INTR_RETURN_IF_ERROR(PrintOutput(saved_refs[i], hulls[i]));
  }
  return absl::OkStatus();
}

// Loads `opts.io.exact_ref` from `opts.io.input_path`, simplifies its mesh with
// SimplifyMeshStrictMemoize, as the geometry processing pipeline does, saves
// the result to `opts.io.output_path`, and writes the saved ref to `stdout`.
//
// The input is opened read-only, so a missing input fails without creating a
// store. The output may be the same path as the input.
absl::Status RunSimplify(const SimplifyOptions& opts) {
  INTR_ASSIGN_OR_RETURN(
      const Geometry input,
      LoadInputGeometry(opts.io.input_path, opts.io.exact_ref));
  INTR_ASSIGN_OR_RETURN(
      const Geometry output,
      SimplifyMeshStrictMemoize(input, opts.max_hausdorff_distance));

  INTR_ASSIGN_OR_RETURN(
      const std::vector<std::string> saved_refs,
      SaveOutputs(opts.io.output_path, absl::MakeConstSpan(&output, 1),
                  opts.io.exact_ref));

  return PrintOutput(saved_refs.front(), output);
}

void SetupCoacdCommand(CLI::App& process_cmd) {
  const auto opts = std::make_shared<CoacdCommandOptions>();
  CLI::App* const cmd = process_cmd.add_subcommand(
      "coacd", "Decompose a mesh into approximate convex hulls using CoACD");
  BindCommonIoFlags(*cmd, opts->io);
  cmd->add_option("--threshold", opts->coacd_options.threshold,
                  "CoACD concavity threshold in [0.0, 1.0]")
      ->capture_default_str();
  cmd->add_option(
         "--max_convex_hull", opts->coacd_options.max_convex_hull,
         "Maximum convex hulls to generate (>= 1, or -1 for unlimited)")
      ->capture_default_str();
  cmd->callback([opts]() { ThrowIfError(RunCoacd(*opts)); });
}

void SetupSimplifyCommand(CLI::App& process_cmd) {
  const auto opts = std::make_shared<SimplifyOptions>();
  CLI::App* const cmd = process_cmd.add_subcommand(
      "simplify",
      "Simplify a mesh, keeping every point of the original within "
      "--max_hausdorff_distance of the result");
  BindCommonIoFlags(*cmd, opts->io);
  cmd->add_option("--max_hausdorff_distance", opts->max_hausdorff_distance,
                  "Maximum distance (meters) from the original mesh to the "
                  "simplified one (>= 0)")
      ->required();
  cmd->callback([opts]() { ThrowIfError(RunSimplify(*opts)); });
}

}  // namespace

void SetupProcessCommands(CLI::App& app) {
  CLI::App* const process_cmd = app.add_subcommand(
      "process", "Run geometry processing operations on a stored geometry");
  process_cmd->require_subcommand(1);

  SetupCoacdCommand(*process_cmd);
  SetupSimplifyCommand(*process_cmd);
}

}  // namespace intrinsic::geo
