<!--
Copyright 2026 Intrinsic Innovation LLC

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    https://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
-->
# `intrinsic/scene/mjspec`

Conversion helpers from Intrinsic scene/world protos and geometries into MuJoCo
[`mjSpec`](https://mujoco.readthedocs.io/en/stable/programming/modeledit.html),
serving as the MuJoCo counterpart to `intrinsic/scene/sdf`.

## MuJoCo `mjSpec` References

- [MuJoCo Model Editing (`mjSpec`) Guide](https://mujoco.readthedocs.io/en/stable/programming/modeledit.html)
- [MuJoCo C API Reference — Types (`mjSpec`, `mjsBody`, `mjsGeom`, `mjsJoint`, ...)](https://mujoco.readthedocs.io/en/stable/APIreference/APItypes.html)
- [MuJoCo C API Reference — Functions (`mj_makeSpec`, `mj_compile`, `mjs_*`, ...)](https://mujoco.readthedocs.io/en/stable/APIreference/APIfunctions.html)
- [MuJoCo `mjspec.h` Header (GitHub)](https://github.com/google-deepmind/mujoco/blob/main/include/mujoco/mjspec.h)
- [MuJoCo XML Reference (MJCF element semantics)](https://mujoco.readthedocs.io/en/stable/XMLreference.html)
