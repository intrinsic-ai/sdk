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

#include "intrinsic/platform/pubsub/kvstore/v1/validation.h"

#include "absl/status/status.h"
#include "absl/status/status_matchers.h"
#include "absl/strings/string_view.h"
#include "gmock/gmock.h"
#include "gtest/gtest.h"
#include "intrinsic/platform/pubsub/storage_location.pb.h"

namespace intrinsic::kvstore::v1 {
namespace {

using ::absl_testing::IsOk;
using ::absl_testing::IsOkAndHolds;
using ::absl_testing::StatusIs;
using ::intrinsic_proto::kvstore::StorageLocation;
using ::testing::HasSubstr;

StorageLocation MakeLocation(absl::string_view store, absl::string_view key) {
  StorageLocation location;
  location.set_store(store);
  location.set_key(key);
  return location;
}

// Exhaustive syntax/UTF-8/control-byte matrices live in key_validation_test.cc;
// these checks verify public wrapper delegation and store-prefix wiring.
TEST(ValidationTest, PublicWrappersDelegateCanonicalRules) {
  EXPECT_THAT(ValidateKey("capture_results/frame_1"), IsOk());
  EXPECT_THAT(ValidateKey("a/*"), StatusIs(absl::StatusCode::kInvalidArgument));
  EXPECT_THAT(ValidateKey("kv_store/item"),
              StatusIs(absl::StatusCode::kInvalidArgument));

  EXPECT_THAT(ValidateKeyExpr("prefix_$*/**"), IsOk());
  EXPECT_THAT(ValidateKeyExpr("a/$*/b"),
              StatusIs(absl::StatusCode::kInvalidArgument));
  EXPECT_THAT(ValidateKeyExpr("kv_store/*"),
              StatusIs(absl::StatusCode::kInvalidArgument));

  EXPECT_THAT(ValidateWorkcellName("cell_1.0"), IsOk());
  EXPECT_THAT(ValidateWorkcellName("global"),
              StatusIs(absl::StatusCode::kInvalidArgument));
  EXPECT_THAT(ValidateWorkcellName("a/b"),
              StatusIs(absl::StatusCode::kInvalidArgument));

  EXPECT_THAT(ValidateCustomPrefix("capture_results/v2"), IsOk());
  EXPECT_THAT(ValidateCustomPrefix("interipc_kv"), IsOk());
  EXPECT_THAT(ValidateCustomPrefix("kv_store"),
              StatusIs(absl::StatusCode::kInvalidArgument));
  EXPECT_THAT(ValidateCustomPrefix("in/sub"),
              StatusIs(absl::StatusCode::kInvalidArgument));

  EXPECT_THAT(ResolveStoreName(""), IsOkAndHolds("kv_store"));
  EXPECT_THAT(ResolveStoreName("kv_store"), IsOkAndHolds("kv_store"));
  EXPECT_THAT(ResolveStoreName("kv_store_repl/global"),
              IsOkAndHolds("kv_store_repl/global"));
  EXPECT_THAT(ResolveStoreName("kv_store_repl/cell_1"),
              IsOkAndHolds("kv_store_repl/cell_1"));
  EXPECT_THAT(ResolveStoreName("capture_results"),
              IsOkAndHolds("capture_results"));
  EXPECT_THAT(ResolveStoreName("kv_store_repl"),
              StatusIs(absl::StatusCode::kInvalidArgument));
  EXPECT_THAT(ResolveStoreName("kv_store/sub"),
              StatusIs(absl::StatusCode::kInvalidArgument));
}

TEST(ValidationTest, ValidatesStorageLocationsIncludingDoublePrefixing) {
  struct LocationCase {
    absl::string_view store;
    absl::string_view key;
  };
  for (const LocationCase& tc : {
           LocationCase{"", "camera/frame_1"},
           LocationCase{"kv_store", "camera/frame_1"},
           LocationCase{"kv_store_repl/global", "camera/frame_1"},
           LocationCase{"kv_store_repl/cell_1", "camera/frame_1"},
           LocationCase{"capture_results", "camera/frame_1"},
           LocationCase{"capture_results", "capture_results_v2/frame_1"},
           LocationCase{"capture_results/v2", "capture_results/frame"},
           LocationCase{"interipc_kv", "camera/frame_1"},
       }) {
    EXPECT_THAT(ValidateStorageLocation(MakeLocation(tc.store, tc.key)), IsOk())
        << "store=" << tc.store << " key=" << tc.key;
  }

  // Store validation errors take precedence over key validation errors.
  EXPECT_THAT(ValidateStorageLocation(MakeLocation("in", "")),
              StatusIs(absl::StatusCode::kInvalidArgument,
                       HasSubstr("Reserved pubsub topic prefix")));

  for (const LocationCase& tc : {
           // Invalid store names.
           LocationCase{"kv_store_repl", "frame_1"},
           LocationCase{"kv_store/sub", "frame_1"},
           LocationCase{"interipc_ps", "frame_1"},
           LocationCase{"@admin", "frame_1"},
           // Invalid keys and built-in or custom-store double-prefixing.
           LocationCase{"", ""},
           LocationCase{"", "kv_store/frame_1"},
           LocationCase{"kv_store", "kv_store/frame_1"},
           LocationCase{"capture_results", "kv_store_repl/cell_1/x"},
           LocationCase{"capture_results", "capture_results"},
           LocationCase{"capture_results", "capture_results/frame_1"},
           LocationCase{"capture_results/v2", "capture_results/v2/frame_1"},
           LocationCase{"capture_results", "frame/*"},
           LocationCase{"capture_results", "a/../b"},
           LocationCase{"capture_results", "@frame"},
       }) {
    EXPECT_THAT(ValidateStorageLocation(MakeLocation(tc.store, tc.key)),
                StatusIs(absl::StatusCode::kInvalidArgument))
        << "store=" << tc.store << " key=" << tc.key;
  }
}

}  // namespace
}  // namespace intrinsic::kvstore::v1
