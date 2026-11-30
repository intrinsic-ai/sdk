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

#include "intrinsic/scene/tools/sotk/sotk_io.h"

#include <CLI/CLI.hpp>
#include <cstdio>
#include <cstdlib>
#include <filesystem>
#include <string>
#include <system_error>

#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_format.h"
#include "absl/strings/string_view.h"
#include "intrinsic/scene/proto/v1/scene_object.pb.h"
#include "intrinsic/scene/validate/scene_object_validation.h"
#include "intrinsic/util/proto/get_text_proto.h"
#include "intrinsic/util/status/status_macros.h"

namespace intrinsic::scene_object {

namespace fs = std::filesystem;

using ::intrinsic::GetTextProto;
using ::intrinsic_proto::scene_object::v1::SceneObject;

absl::StatusOr<SceneObject> LoadSceneObject(absl::string_view input_path) {
  std::error_code ec;
  const fs::path in_fs_path(input_path);
  SceneObject scene_object;
  INTR_RETURN_IF_ERROR(
      GetTextProto(fs::is_directory(in_fs_path, ec)
                       ? (in_fs_path / kBundleSceneObjectFilename).string()
                       : std::string(input_path),
                   scene_object));
  INTR_RETURN_IF_ERROR(ValidateSceneObject(scene_object));
  return scene_object;
}

void ThrowIfError(const absl::Status& status) {
  if (!status.ok()) {
    absl::FPrintF(stderr, "Error: %s\n", status.message());
    throw CLI::RuntimeError(EXIT_FAILURE);
  }
}

}  // namespace intrinsic::scene_object
