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

#ifndef INTRINSIC_SCENE_MJSPEC_TESTING_MJSPEC_TEST_UTILS_H_
#define INTRINSIC_SCENE_MJSPEC_TESTING_MJSPEC_TEST_UTILS_H_

#include <memory>

#include "intrinsic/scene/mjspec/mjspec_utils.h"
#include "mujoco/mjmodel.h"
#include "mujoco/mjspec.h"
#include "mujoco/mjtype.h"
#include "mujoco/mujoco.h"

namespace intrinsic::mjspec {

struct SpecDeleter {
  void operator()(mjSpec* s) const {
    if (s != nullptr) mj_deleteSpec(s);
  }
};
using UniqueSpec = std::unique_ptr<mjSpec, SpecDeleter>;

struct ModelDeleter {
  void operator()(mjModel* m) const {
    if (m != nullptr) mj_deleteModel(m);
  }
};
using UniqueModel = std::unique_ptr<mjModel, ModelDeleter>;

inline UniqueSpec MakeSpec(int degree = 0) {
  UniqueSpec spec(mj_makeSpec());
  spec->compiler.degree = degree;
  spec->compiler.autolimits = 1;
  spec->compiler.inertiafromgeom = mjINERTIAFROMGEOM_AUTO;
  spec->compiler.inertiagrouprange[0] = kCollisionGeomGroup;
  spec->compiler.inertiagrouprange[1] = kCollisionGeomGroup;
  return spec;
}

}  // namespace intrinsic::mjspec

#endif  // INTRINSIC_SCENE_MJSPEC_TESTING_MJSPEC_TEST_UTILS_H_
