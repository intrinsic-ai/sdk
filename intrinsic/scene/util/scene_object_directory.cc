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

#include "intrinsic/scene/util/scene_object_directory.h"

#include <filesystem>
#include <fstream>
#include <iterator>
#include <memory>
#include <optional>
#include <string>
#include <system_error>

#include "absl/base/nullability.h"
#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/strings/string_view.h"
#include "google/protobuf/descriptor.h"
#include "google/protobuf/descriptor.pb.h"
#include "google/protobuf/descriptor_database.h"
#include "google/protobuf/message.h"
#include "google/protobuf/struct.pb.h"
#include "google/protobuf/text_format.h"
#include "intrinsic/geometry/proto/v1/geometry.pb.h"
#include "intrinsic/geometry/proto/v1/transformed_geometry.pb.h"
#include "intrinsic/geometry/storage/file_system_storage.h"
#include "intrinsic/geometry/storage/geometry_deserializer.h"
#include "intrinsic/geometry/storage/geometry_library.h"
#include "intrinsic/scene/conversion/user_data.h"
#include "intrinsic/scene/proto/v1/entity.pb.h"
#include "intrinsic/scene/proto/v1/scene_object.pb.h"
#include "intrinsic/scene/util/reserialize_geometries.h"
#include "intrinsic/util/proto/descriptors.h"
#include "intrinsic/util/proto/dynamic_message_parser.h"
#include "intrinsic/util/proto/parse_text_proto.h"
#include "intrinsic/util/status/ret_check.h"
#include "intrinsic/util/status/status_builder.h"
#include "intrinsic/util/status/status_macros.h"
#include "intrinsic/world/proto/geometry_component.pb.h"

namespace intrinsic::scene_object {
namespace {

using GeometryProto = ::intrinsic_proto::geometry::v1::Geometry;
using ::intrinsic::DataLossErrorBuilder;
using ::intrinsic::DynamicMessageParser;
using ::intrinsic::InternalErrorBuilder;
using ::intrinsic::InvalidArgumentErrorBuilder;
using ::intrinsic::MergeFileDescriptorSet;
using ::intrinsic::MessageAndDeps;
using ::intrinsic::NotFoundErrorBuilder;
using ::intrinsic::ParseTextProto;
using ::intrinsic::PopulateDescriptorDatabase;
using ::intrinsic::geo::GeometryDeserializer;
using ::intrinsic::geo::GeometryLibrary;
using ::intrinsic::geo::GetFileSystemGeometryLibrary;
using ::intrinsic_proto::scene_object::v1::Entity;
using ::intrinsic_proto::scene_object::v1::SceneObject;

constexpr absl::string_view kSceneObjectPbtxtFilename = "scene_object.pbtxt";
constexpr absl::string_view kSceneObjectFdsFilename =
    "file_descriptor_set.binpb";
constexpr absl::string_view kSceneObjectGeometriesDir = "geometries";

// Resolves `google.protobuf.Any` message types from `db` when printing
// expanded textproto.
class PoolTypeFinderByName final : public google::protobuf::TextFormat::Finder {
 public:
  explicit PoolTypeFinderByName(google::protobuf::DescriptorDatabase* db)
      : pool_(db) {}

  const google::protobuf::Descriptor* FindAnyType(
      const google::protobuf::Message& /*message*/,
      const std::string& /*prefix*/, const std::string& name) const override {
    return pool_.FindMessageTypeByName(name);
  }

 private:
  google::protobuf::DescriptorPool pool_;
};

// Builds a combined FileDescriptorSet containing `SceneObject`,
// `google.protobuf.Struct`, and optional caller-supplied `fds`.
google::protobuf::FileDescriptorSet BuildCombinedUserDataFds(
    const google::protobuf::FileDescriptorSet* absl_nullable fds) {
  google::protobuf::FileDescriptorSet combined =
      fds != nullptr ? *fds : google::protobuf::FileDescriptorSet();
  MergeFileDescriptorSet<SceneObject>(combined);
  MergeFileDescriptorSet<google::protobuf::Struct>(combined);
  return combined;
}

// Reads all bytes from regular file `file_path`.
absl::StatusOr<std::string> ReadFileToString(
    const std::filesystem::path& file_path) {
  std::error_code error_code;
  if (!std::filesystem::exists(file_path, error_code) && !error_code) {
    return NotFoundErrorBuilder()
           << "SceneObject directory file not found: " << file_path.string();
  }
  if (error_code || !std::filesystem::is_regular_file(file_path, error_code) ||
      error_code) {
    return InternalErrorBuilder()
           << "Could not read SceneObject directory file: "
           << file_path.string();
  }
  std::ifstream in_stream(file_path, std::ios::binary);
  std::string content((std::istreambuf_iterator<char>(in_stream)),
                      std::istreambuf_iterator<char>());
  INTR_RET_CHECK(in_stream.is_open() && !in_stream.bad())
      << "Failed while reading SceneObject directory file: "
      << file_path.string();
  return content;
}

// Writes `content` to `file_path`, creating parent directories as needed.
absl::Status WriteStringToFile(const std::filesystem::path& file_path,
                               absl::string_view content) {
  if (!file_path.parent_path().empty()) {
    std::error_code error_code;
    std::filesystem::create_directories(file_path.parent_path(), error_code);
    INTR_RET_CHECK(!error_code)
        << "Failed to create parent directory for: " << file_path.string()
        << ": " << error_code.message();
  }
  std::ofstream out_stream(file_path, std::ios::binary | std::ios::trunc);
  INTR_RET_CHECK(out_stream.is_open())
      << "Failed to open SceneObject directory file: " << file_path.string();
  if (!content.empty()) {
    out_stream.write(content.data(),
                     static_cast<std::streamsize>(content.size()));
  }
  INTR_RET_CHECK(static_cast<bool>(out_stream.flush()))
      << "Failed to write SceneObject directory file: " << file_path.string();
  return absl::OkStatus();
}

// Recursively clears cached `generated_renderable` blobs on inline geometry and
// inline `provenance.geometry_data`, and drops non-inline provenance from
// `geometry`.
void StripGeometryBlobsAndRefProvenance(GeometryProto& geometry) {
  if (geometry.has_inline_geometry_data()) {
    geometry.mutable_inline_geometry_data()->clear_generated_renderable();
  }
  if (geometry.provenance().geometry_data().has_inline_geometry_data()) {
    StripGeometryBlobsAndRefProvenance(
        *geometry.mutable_provenance()->mutable_geometry_data());
  } else {
    geometry.clear_provenance();
  }
}

// Strips cached generated renderables and non-inline provenance from all named
// link geometries in `scene_object`.
void StripCachedRenderablesAndNonInlineProvenance(SceneObject& scene_object) {
  for (Entity& entity : *scene_object.mutable_entities()) {
    if (!entity.has_link() || !entity.link().has_geometry_component()) {
      continue;
    }
    for (auto& [set_name, geo_set] : *entity.mutable_link()
                                          ->mutable_geometry_component()
                                          ->mutable_named_geometries()) {
      for (auto& [geo_name, transformed_geo] :
           *geo_set.mutable_named_geometries()) {
        if (transformed_geo.has_geometry()) {
          StripGeometryBlobsAndRefProvenance(
              *transformed_geo.mutable_geometry());
        }
      }
    }
  }
}

// Formats `scene_object` as deterministic textproto (`scene_object.pbtxt`),
// expanding `google.protobuf.Any` entries in `user_data` using `combined_fds`.
absl::StatusOr<std::string> FormatSceneObjectPbtxt(
    const SceneObject& scene_object,
    const google::protobuf::FileDescriptorSet& combined_fds) {
  google::protobuf::SimpleDescriptorDatabase db;
  INTR_RETURN_IF_ERROR(PopulateDescriptorDatabase(&db, combined_fds));
  const PoolTypeFinderByName finder(&db);
  google::protobuf::TextFormat::Printer printer;
  printer.SetExpandAny(true);
  printer.SetFinder(&finder);
  std::string pbtxt;
  INTR_RET_CHECK(printer.PrintToString(scene_object, &pbtxt))
      << "Failed to print SceneObject to textproto.";
  return pbtxt;
}

// Parses `pbtxt` into a `SceneObject`, using `fds` (merged with `SceneObject`
// and `google.protobuf.Struct`) to resolve expanded `google.protobuf.Any`
// entries when `fds` is non-null, and verifies that all `user_data` entries
// can be parsed with the combined descriptors.
absl::StatusOr<SceneObject> ParseSceneObjectPbtxt(
    absl::string_view pbtxt,
    const google::protobuf::FileDescriptorSet* absl_nullable fds) {
  const google::protobuf::FileDescriptorSet combined_fds =
      BuildCombinedUserDataFds(fds);
  SceneObject scene_object;
  if (fds != nullptr) {
    INTR_ASSIGN_OR_RETURN(
        const MessageAndDeps dynamic_msg,
        DynamicMessageParser::ParseSingleTextProto(
            combined_fds, "intrinsic_proto.scene_object.v1.SceneObject",
            pbtxt));
    INTR_RET_CHECK(
        scene_object.ParseFromString(dynamic_msg.message->SerializeAsString()))
        << "Failed to convert dynamically parsed SceneObject.";
  } else {
    INTR_ASSIGN_OR_RETURN(scene_object, ParseTextProto<SceneObject>(pbtxt));
  }
  INTR_RETURN_IF_ERROR(
      UserDataCanBeParsed(scene_object.user_data(), combined_fds));
  return scene_object;
}

}  // namespace

absl::StatusOr<SceneObjectDirectory> ReadSceneObjectDirectory(
    absl::string_view input_dir) {
  const std::filesystem::path dir_path(input_dir);
  std::error_code error_code;
  if (!std::filesystem::is_directory(dir_path, error_code) || error_code) {
    if (!input_dir.empty() && !std::filesystem::exists(dir_path, error_code) &&
        !error_code) {
      return NotFoundErrorBuilder()
             << "SceneObject directory does not exist: " << input_dir;
    }
    return InvalidArgumentErrorBuilder()
           << "SceneObject input path is not a directory: " << input_dir;
  }
  INTR_ASSIGN_OR_RETURN(const std::string pbtxt,
                        ReadFileToString(dir_path / kSceneObjectPbtxtFilename));
  const std::string geometries_dir =
      (dir_path / kSceneObjectGeometriesDir).string();
  SceneObjectDirectory directory{
      .geometry_library = GetFileSystemGeometryLibrary(geometries_dir),
  };
  if (std::filesystem::exists(dir_path / kSceneObjectFdsFilename, error_code)) {
    INTR_ASSIGN_OR_RETURN(const std::string fds_bytes,
                          ReadFileToString(dir_path / kSceneObjectFdsFilename));
    if (!directory.file_descriptor_set.emplace().ParseFromString(fds_bytes)) {
      return DataLossErrorBuilder()
             << "Failed to parse " << kSceneObjectFdsFilename
             << " from: " << dir_path.string();
    }
  } else {
    INTR_RET_CHECK(!error_code) << "Failed to stat descriptor set.";
  }
  INTR_ASSIGN_OR_RETURN(
      directory.scene_object,
      ParseSceneObjectPbtxt(pbtxt, directory.file_descriptor_set.has_value()
                                       ? &*directory.file_descriptor_set
                                       : nullptr));
  return directory;
}

absl::Status WriteSceneObjectDirectory(
    const SceneObject& scene_object,
    const GeometryDeserializer* absl_nullable source_geometries,
    absl::string_view output_dir,
    const google::protobuf::FileDescriptorSet* absl_nullable fds) {
  if (output_dir.empty()) {
    return InvalidArgumentErrorBuilder()
           << "SceneObject output path must not be empty.";
  }
  const google::protobuf::FileDescriptorSet combined_fds =
      BuildCombinedUserDataFds(fds);
  INTR_RETURN_IF_ERROR(
      UserDataCanBeParsed(scene_object.user_data(), combined_fds));
  const std::filesystem::path dir_path(output_dir);
  SceneObject directory_object = scene_object;
  if (source_geometries != nullptr) {
    const std::unique_ptr<GeometryLibrary> directory_lib =
        GetFileSystemGeometryLibrary(
            (dir_path / kSceneObjectGeometriesDir).string());
    INTR_RETURN_IF_ERROR(ReserializeSceneObjectGeometries(
        directory_object, *source_geometries, directory_lib->Serializer()));
    StripCachedRenderablesAndNonInlineProvenance(directory_object);
  }

  INTR_ASSIGN_OR_RETURN(const std::string pbtxt,
                        FormatSceneObjectPbtxt(directory_object, combined_fds));
  INTR_RETURN_IF_ERROR(
      WriteStringToFile(dir_path / kSceneObjectPbtxtFilename, pbtxt));
  if (fds != nullptr) {
    if (!directory_object.user_data().empty()) {
      INTR_RETURN_IF_ERROR(WriteStringToFile(dir_path / kSceneObjectFdsFilename,
                                             fds->SerializeAsString()));
    } else {
      std::error_code remove_ec;
      std::filesystem::remove(dir_path / kSceneObjectFdsFilename, remove_ec);
      INTR_RET_CHECK(!remove_ec) << "Failed to remove stale descriptor set.";
    }
  }
  return absl::OkStatus();
}

}  // namespace intrinsic::scene_object
