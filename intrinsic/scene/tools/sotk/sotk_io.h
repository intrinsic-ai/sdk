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

// Copyright 2026 Intrinsic Innovation LLC. All rights reserved.

#ifndef INTRINSIC_SCENE_TOOLS_SOTK_SOTK_IO_H_
#define INTRINSIC_SCENE_TOOLS_SOTK_SOTK_IO_H_

#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/strings/string_view.h"
#include "intrinsic/scene/proto/v1/scene_object.pb.h"

namespace intrinsic::scene_object {

inline constexpr absl::string_view kBundleSceneObjectFilename =
    "scene_object.pbtxt";

// Loads and validates a SceneObject from an unpacked bundle directory
// (`<input_path>/scene_object.pbtxt`) or a standalone textproto file at
// `input_path`.
absl::StatusOr<intrinsic_proto::scene_object::v1::SceneObject> LoadSceneObject(
    absl::string_view input_path);

// Writes `"Error: <message>\n"` to `stderr` and throws
// `CLI::RuntimeError(EXIT_FAILURE)` when `status` is not OK.
void ThrowIfError(const absl::Status& status);

}  // namespace intrinsic::scene_object

#endif  // INTRINSIC_SCENE_TOOLS_SOTK_SOTK_IO_H_
