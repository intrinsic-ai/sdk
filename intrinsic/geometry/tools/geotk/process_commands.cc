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
#include <cstdio>
#include <cstdlib>
#include <memory>
#include <string>
#include <utility>
#include <vector>

#include "absl/cleanup/cleanup.h"
#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_format.h"
#include "absl/strings/string_view.h"
#include "absl/types/span.h"
#include "intrinsic/geometry/api/exact_geometry.h"
#include "intrinsic/geometry/api/geometry.h"
#include "intrinsic/geometry/api/simplify_mesh_strict_memoize.h"
#include "intrinsic/geometry/convex/compute_coacd.h"
#include "intrinsic/geometry/mesh/mesh.h"
#include "intrinsic/geometry/proto/v1/geometry_storage_refs.pb.h"
#include "intrinsic/geometry/storage/geometry_store.h"
#include "intrinsic/util/object_store/object_ref.h"
#include "intrinsic/util/status/status_macros.h"

namespace intrinsic::geo {
namespace {

using ::intrinsic_proto::geometry::v1::GeometryStorageRefs;

// Writes `"Error: <message>\n"` to `stderr` and throws
// `CLI::RuntimeError(EXIT_FAILURE)` when `status` is not OK.
void ThrowIfError(const absl::Status& status) {
  if (!status.ok()) {
    absl::FPrintF(stderr, "Error: %s\n", status.message());
    throw CLI::RuntimeError(EXIT_FAILURE);
  }
}

struct CommonIoOptions {
  std::string input_path;
  std::string output_path;
  std::string exact_ref;
};

struct SimplifyOptions {
  CommonIoOptions io;
  double max_hausdorff_distance = 0.0;
};

struct CoacdCommandOptions {
  CommonIoOptions io;
  CoacdOptions coacd_options;
};

// Binds required `-i,--input`, `-o,--output`, and `--exact_ref` flags onto
// `cmd`.
void BindCommonIoFlags(CLI::App& cmd, CommonIoOptions& io) {
  cmd.add_option("-i,--input", io.input_path,
                 "Input geometry storage directory or .gzf")
      ->required();
  cmd.add_option("-o,--output", io.output_path,
                 "Output geometry storage directory or .gzf")
      ->required();
  cmd.add_option("--exact_ref", io.exact_ref,
                 "Input exact geometry storage reference")
      ->required();
}

// Writes `out_ref` and, when `output` is a mesh, its size to `stdout`. The
// simplifier returns some inputs unchanged, for example a point cloud when
// `max_hausdorff_distance` is 0, so `output` isn't always a mesh.
absl::Status PrintOutput(absl::string_view out_ref, const Geometry& output) {
  absl::PrintF("exact_ref: %s\n", out_ref);
  if (!output.GetExactGeometry().HasMesh()) {
    return absl::OkStatus();
  }
  INTR_ASSIGN_OR_RETURN(const ObjectRef<Mesh> mesh,
                        output.GetExactGeometry().GetMesh());
  absl::PrintF("mesh: %zu vertices, %zu faces\n", mesh.Value().vertex_count(),
               mesh.Value().face_count());
  return absl::OkStatus();
}

// Opens `input_path` read-only, loads `exact_ref`, and closes the store before
// returning so in-place `.gzf` updates do not hold a stale handle across
// writes.
absl::StatusOr<Geometry> LoadInputGeometry(absl::string_view input_path,
                                           absl::string_view exact_ref) {
  INTR_ASSIGN_OR_RETURN(
      const GeometryStore in_store,
      GeometryStore::Open(input_path, GeometryStore::OpenMode::kReadOnly));
  return in_store.Load(
      MakeGeometryStorageRefs({.exact_geometry_ref = exact_ref}));
}

// Saves `outputs` to a store at `output_path`, flushes it, and returns each
// output's saved exact ref, in order. `exact_ref` (the input's ref) is only
// used in error messages. If saving or flushing fails, the staged writes are
// discarded so a failed run doesn't commit a partial `.gzf` archive.
absl::StatusOr<std::vector<std::string>> SaveOutputs(
    absl::string_view output_path, absl::Span<const Geometry> outputs,
    absl::string_view exact_ref) {
  INTR_ASSIGN_OR_RETURN(GeometryStore out_store,
                        GeometryStore::Open(output_path));
  absl::Cleanup discard_on_error = [&out_store] { out_store.Discard(); };
  std::vector<std::string> saved_refs;
  saved_refs.reserve(outputs.size());
  for (size_t i = 0; i < outputs.size(); ++i) {
    INTR_ASSIGN_OR_RETURN(
        const GeometryStorageRefs refs, out_store.Save(outputs[i]),
        _ << " (saving output " << i << " of " << outputs.size()
          << " for exact_ref '" << exact_ref << "')");
    saved_refs.push_back(refs.exact_geometry_ref());
  }
  INTR_RETURN_IF_ERROR(out_store.Flush());
  std::move(discard_on_error).Cancel();
  return saved_refs;
}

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
