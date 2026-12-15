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
#include <cstdio>
#include <cstdlib>
#include <memory>
#include <string>

#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_format.h"
#include "absl/strings/string_view.h"
#include "intrinsic/geometry/api/exact_geometry.h"
#include "intrinsic/geometry/api/geometry.h"
#include "intrinsic/geometry/api/simplify_mesh_strict_memoize.h"
#include "intrinsic/geometry/internal/mesh/mesh.h"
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

struct SimplifyOptions {
  std::string input_path;
  std::string output_path;
  std::string exact_ref;
  double max_hausdorff_distance = 0.0;
};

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

// Loads `opts.exact_ref` from `opts.input_path`, simplifies its mesh with
// SimplifyMeshStrictMemoize, as the geometry processing pipeline does, saves
// the result to `opts.output_path`, and writes the saved ref to `stdout`.
//
// The input is opened read-only, so a missing input fails without creating a
// store. The output may be the same path as the input.
absl::Status RunSimplify(const SimplifyOptions& opts) {
  INTR_ASSIGN_OR_RETURN(const Geometry input,
                        LoadInputGeometry(opts.input_path, opts.exact_ref));
  INTR_ASSIGN_OR_RETURN(
      const Geometry output,
      SimplifyMeshStrictMemoize(input, opts.max_hausdorff_distance));

  INTR_ASSIGN_OR_RETURN(GeometryStore out_store,
                        GeometryStore::Open(opts.output_path));
  INTR_ASSIGN_OR_RETURN(const GeometryStorageRefs saved_refs,
                        out_store.Save(output));
  INTR_RETURN_IF_ERROR(out_store.Flush());

  return PrintOutput(saved_refs.exact_geometry_ref(), output);
}

void SetupSimplifyCommand(CLI::App& process_cmd) {
  const auto opts = std::make_shared<SimplifyOptions>();
  CLI::App* const cmd = process_cmd.add_subcommand(
      "simplify",
      "Simplify a mesh, keeping every point of the original within "
      "--max_hausdorff_distance of the result");
  cmd->add_option("-i,--input", opts->input_path,
                  "Input geometry storage directory or .gzf")
      ->required();
  cmd->add_option("-o,--output", opts->output_path,
                  "Output geometry storage directory or .gzf")
      ->required();
  cmd->add_option("--exact_ref", opts->exact_ref,
                  "Input exact geometry storage reference")
      ->required();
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

  SetupSimplifyCommand(*process_cmd);
}

}  // namespace intrinsic::geo
