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

#ifndef INTRINSIC_SCENE_CONVERSION_MESH_STATS_CONVERSION_H_
#define INTRINSIC_SCENE_CONVERSION_MESH_STATS_CONVERSION_H_

#include "absl/status/statusor.h"
#include "intrinsic/geometry/mesh/mesh_stats.h"
#include "intrinsic/scene/proto/v1/geometry_stats.pb.h"

namespace intrinsic::scene_object {

// Converts a `geo::MeshStats` struct to a `GeometryStats` proto.
absl::StatusOr<intrinsic_proto::scene_object::v1::GeometryStats> ToProto(
    const geo::MeshStats& mesh_stats);

// Converts a `GeometryStats` proto to a `geo::MeshStats` struct.
absl::StatusOr<geo::MeshStats> FromProto(
    const intrinsic_proto::scene_object::v1::GeometryStats& proto);

}  // namespace intrinsic::scene_object

#endif  // INTRINSIC_SCENE_CONVERSION_MESH_STATS_CONVERSION_H_
