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

#include "intrinsic/util/eigen.h"

#include <sstream>
#include <utility>

#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/strings/substitute.h"
#include "intrinsic/eigenmath/so3.h"
#include "intrinsic/eigenmath/types.h"
#include "intrinsic/math/pose3.h"
#include "intrinsic/util/status/status_macros.h"

namespace intrinsic {

absl::StatusOr<std::pair<Pose3d, eigenmath::Vector3d>> matrixToPoseAndScale(
    const eigenmath::Matrix4d& affine_transform) {
  // A valid rotation is first extracted from `affine_transform`. This
  // prevents a possible crash if the Pose3 object is directly constructed from
  // a bad `affine_transform`.
  INTR_ASSIGN_OR_RETURN(eigenmath::SO3d rotation,
                        eigenmath::SO3d::FromMatrix(
                            affine_transform.template topLeftCorner<3, 3>()));

  const Pose3d pose(std::move(rotation),
                    affine_transform.topRightCorner<3, 1>());
  const eigenmath::Matrix4d maybe_scale_matrix =
      pose.inverse().matrix() * affine_transform;

  const bool only_scale = maybe_scale_matrix.isDiagonal();
  if (!only_scale) {
    std::ostringstream os;
    os << affine_transform;
    return absl::InvalidArgumentError(absl::Substitute(
        "Matrix\n$0\ncan't be decomposed into equivalent pose3d + scale",
        os.str()));
  }
  eigenmath::Vector3d scale({maybe_scale_matrix(0, 0), maybe_scale_matrix(1, 1),
                             maybe_scale_matrix(2, 2)});
  return std::make_pair(pose, scale);
}

}  // namespace intrinsic
