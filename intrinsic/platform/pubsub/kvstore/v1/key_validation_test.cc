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

#include "intrinsic/platform/pubsub/kvstore/v1/key_validation.h"

#include <gmock/gmock.h>
#include <gtest/gtest.h>

#include <optional>
#include <string>

#include "absl/status/status.h"
#include "absl/status/status_matchers.h"
#include "absl/strings/string_view.h"

namespace intrinsic::kvstore::v1::internal {
namespace {

using ::absl_testing::IsOk;
using ::absl_testing::IsOkAndHolds;
using ::absl_testing::StatusIs;
using ::testing::Eq;
using ::testing::Optional;

TEST(KeyValidationTest, ValidatesConcreteKeysAndRejectsPrefixesOrWildcards) {
  for (absl::string_view good_key : {"robots/arm_1",
                                     "kv_store_extra/item",
                                     "a b",
                                     ".hidden",
                                     "...",
                                     "ai.intrinsic",
                                     "user@host/item",
                                     "caf\xC3\xA9/item",
                                     "euro/\xE2\x82\xAC",
                                     "a/\xC2\xA0",
                                     "a/\xEF\xBF\xBD",
                                     "utf8/\xC3\x80",
                                     "utf8/\xDF\xBF",
                                     "utf8/\xE0\xA0\x80",
                                     "utf8/\xE4\xB8\xAD",
                                     "utf8/\xED\x9F\xBF",
                                     "utf8/\xF0\x90\x80\x80",
                                     "utf8/\xF1\x80\x80\x80",
                                     "utf8/\xF1\x90\x80\x80",
                                     "utf8/\xF4\x8F\xBF\xBF"}) {
    EXPECT_THAT(ValidateKey(good_key, "kv_store"), IsOk())
        << "key=" << good_key;
  }
  EXPECT_THAT(ValidateKey("single", "capture_results"), IsOk());

  for (absl::string_view bad_key : {absl::string_view(""),
                                    absl::string_view("/"),
                                    absl::string_view("/a"),
                                    absl::string_view("a/"),
                                    absl::string_view("a//b"),
                                    absl::string_view("a/*"),
                                    absl::string_view("a/**"),
                                    absl::string_view("a/$*"),
                                    absl::string_view("a?b"),
                                    absl::string_view("a#b"),
                                    absl::string_view("a[0]"),
                                    absl::string_view("a]b"),
                                    absl::string_view("a\0b", 3),
                                    absl::string_view("a\nb"),
                                    absl::string_view("a\x7F"
                                                      "b"),
                                    absl::string_view("a\xC2\x80"
                                                      "b"),
                                    absl::string_view("a\xC2\x85"
                                                      "b"),
                                    absl::string_view("a\xC2\x9F"
                                                      "b"),
                                    absl::string_view("a\xC3"
                                                      "a"),
                                    absl::string_view("a\xC3\xC0"),
                                    absl::string_view("a\xE2\x82"
                                                      "a"),
                                    absl::string_view("a\xFF"),
                                    absl::string_view("\x80"),
                                    absl::string_view("\xC2"),
                                    absl::string_view("\xC2\x80"),
                                    absl::string_view("\xC2\x9F"),
                                    absl::string_view("\xC0\xAF"),
                                    absl::string_view("\xC1\xBF"),
                                    absl::string_view("\xE0\x80\xAF"),
                                    absl::string_view("\xE0\x9F\xBF"),
                                    absl::string_view("\xED\xA0\x80"),
                                    absl::string_view("\xF0\x80\x80\xAF"),
                                    absl::string_view("\xF0\x8F\xBF\xBF"),
                                    absl::string_view("\xF4\x90\x80\x80"),
                                    absl::string_view("\xF5\x80\x80\x80"),
                                    absl::string_view("."),
                                    absl::string_view(".."),
                                    absl::string_view("a/./b"),
                                    absl::string_view("a/../b"),
                                    absl::string_view("@admin"),
                                    absl::string_view("a/@b"),
                                    absl::string_view("kv_store"),
                                    absl::string_view("kv_store/a"),
                                    absl::string_view("kv_store_repl"),
                                    absl::string_view("kv_store_repl/a")}) {
    EXPECT_THAT(ValidateKey(bad_key, "kv_store"),
                StatusIs(absl::StatusCode::kInvalidArgument))
        << "key=" << bad_key;
  }

  EXPECT_THAT(ValidateKey("capture_results", "capture_results"),
              StatusIs(absl::StatusCode::kInvalidArgument));
  EXPECT_THAT(ValidateKey("capture_results/frame", "capture_results"),
              StatusIs(absl::StatusCode::kInvalidArgument));
}

TEST(KeyValidationTest, ValidatesCanonicalKeyExprs) {
  for (const char* good :
       {"a/b", "*", "**", "*/**", "robots/*", "robots/**", "cam_$*",
        "cam_$*_rgb", "cam_$*_a_$*_b", "user@host/*"}) {
    EXPECT_THAT(ValidateKeyExpr(good, "kv_store"), IsOk())
        << "keyexpr=" << good;
  }

  for (const char* bad : {"",
                          "/a",
                          "a/",
                          "a//b",
                          "$*",
                          "a/$*/b",
                          "a$*$*b",
                          "a$**b",
                          "a/**/**",
                          "a/**/*",
                          "a*b",
                          "a$b",
                          "a$",
                          "a?b",
                          "a#b",
                          "a[0]",
                          "a]b",
                          ".",
                          "a/../b",
                          "@admin",
                          "a/@b/*",
                          "a\xC2\x85"
                          "b/*",
                          "a\xFF/*",
                          "kv_store/**",
                          "kv_store_repl/*",
                          "custom_ns/sub/**"}) {
    EXPECT_THAT(ValidateKeyExpr(bad, "custom_ns/sub"),
                StatusIs(absl::StatusCode::kInvalidArgument))
        << "keyexpr=" << bad;
  }
}

TEST(KeyValidationTest, ValidatesWorkcellNamesAndCustomPrefixes) {
  for (const char* good : {"cell_alpha", "cell_1.0", "user@cell"}) {
    EXPECT_THAT(ValidateWorkcellName(good), IsOk()) << "workcell=" << good;
  }
  for (const char* bad :
       {"", "global", "a/b", "cell*", "cell$1", "cell?1", "cell\n1", "cell\x7F",
        "cell\xC2\x85", "cell\xFF", ".", "..", "@cell"}) {
    EXPECT_THAT(ValidateWorkcellName(bad),
                StatusIs(absl::StatusCode::kInvalidArgument))
        << "workcell=" << bad;
  }

  for (const char* good :
       {"capture_results", "capture_results/v2", "interipc_kv",
        "interipc_kv/sub", "interipc_ps_custom"}) {
    EXPECT_THAT(ValidateCustomPrefix(good), IsOk()) << "prefix=" << good;
  }
  for (const char* bad : {"",
                          "/a",
                          "a/",
                          "a//b",
                          "a/*",
                          "kv_store",
                          "kv_store/sub",
                          "kv_store_repl",
                          "kv_store_repl/cell_1",
                          "in",
                          "in/sub",
                          "interipc_ps",
                          "interipc_ps/sub",
                          ".",
                          "..",
                          "a/../b",
                          "@admin",
                          "a/@b",
                          "a\xC2\x85",
                          "a\xFF"}) {
    EXPECT_THAT(ValidateCustomPrefix(bad),
                StatusIs(absl::StatusCode::kInvalidArgument))
        << "prefix=" << bad;
  }
}

TEST(KeyValidationTest, ResolvesStoreNamesAndStripsPrefixes) {
  EXPECT_THAT(ResolveStoreNamePrefix(""), IsOkAndHolds("kv_store"));
  EXPECT_THAT(ResolveStoreNamePrefix("kv_store"), IsOkAndHolds("kv_store"));
  EXPECT_THAT(ResolveStoreNamePrefix("kv_store_repl/global"),
              IsOkAndHolds("kv_store_repl/global"));
  EXPECT_THAT(ResolveStoreNamePrefix("kv_store_repl/cell_1"),
              IsOkAndHolds("kv_store_repl/cell_1"));
  EXPECT_THAT(ResolveStoreNamePrefix("capture_results"),
              IsOkAndHolds("capture_results"));
  EXPECT_THAT(ResolveStoreNamePrefix("interipc_kv"),
              IsOkAndHolds("interipc_kv"));

  for (const char* bad :
       {"kv_store_repl", "kv_store/sub", "kv_store_repl/cell/extra",
        "kv_store_repl/cell/", "kv_store_repl/*", "kv_store_repl/..",
        "kv_store_repl/@cell", "/kv_store", "bad/*", "custom?name", "in",
        "in/sub", "interipc_ps", "interipc_ps/sub", "@", "@/x", "@zid/x", ".",
        ".."}) {
    EXPECT_THAT(ResolveStoreNamePrefix(bad),
                StatusIs(absl::StatusCode::kInvalidArgument))
        << "store_name=" << bad;
  }

  EXPECT_EQ(JoinStorePrefix("kv_store", "a/b"), "kv_store/a/b");
  EXPECT_THAT(StripStorePrefix("kv_store/a/b", "kv_store"),
              Optional(Eq("a/b")));
  EXPECT_THAT(StripStorePrefix("kv_store/a", "kv_store"), Optional(Eq("a")));
  EXPECT_EQ(StripStorePrefix("kv_store/", "kv_store"), std::nullopt);
  EXPECT_EQ(StripStorePrefix("/a", ""), std::nullopt);
  EXPECT_EQ(StripStorePrefix("kv_store_other/a", "kv_store"), std::nullopt);
  EXPECT_EQ(StripStorePrefix("other/a", "kv_store"), std::nullopt);
}

}  // namespace
}  // namespace intrinsic::kvstore::v1::internal
