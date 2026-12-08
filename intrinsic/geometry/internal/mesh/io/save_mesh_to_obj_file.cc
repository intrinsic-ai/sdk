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

#include "intrinsic/geometry/internal/mesh/io/save_mesh_to_obj_file.h"

#include <fstream>
#include <ostream>
#include <string>

#include "Eigen/Core"
#include "absl/status/status.h"
#include "absl/strings/string_view.h"
#include "intrinsic/geometry/internal/mesh/mesh.h"
#include "intrinsic/util/full_precision.h"
#include "intrinsic/util/status/status_macros.h"

namespace intrinsic::geo {

absl::Status SaveMeshToObjFile(absl::string_view filename, const Mesh& mesh) {
  std::ofstream ostream(static_cast<const std::string>(filename));

  for (const Mesh::Vertex& vertex : mesh.vertices()) {
    ostream << "v " << FullPrecision(vertex[0]) << " "
            << FullPrecision(vertex[1]) << " " << FullPrecision(vertex[2])
            << '\n';
  }
  // Offset +1 because .obj format starts counting at 1.
  for (const Mesh::Face& face : mesh.faces()) {
    ostream << "f " << face[0] + 1 << " " << face[1] + 1 << " " << face[2] + 1
            << '\n';
  }
  ostream.close();
  return absl::OkStatus();
}

}  // namespace intrinsic::geo
