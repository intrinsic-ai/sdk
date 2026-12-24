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

#include "intrinsic/platform/pubsub/zenoh_util/zenoh_handle.h"

#include <gtest/gtest.h>

#include <memory>
#include <string>
#include <vector>

#include "intrinsic/middleware/imw.h"

namespace intrinsic {
namespace {

struct CapturedMessage {
  bool called = false;
  std::string key;
  std::string payload;
  imw_message_metadata_t metadata{};

  imw_message_callback_functor_t MakeFunctor() {
    return [this](const char* message_key, const void* data, size_t len,
                  const imw_message_metadata_t* meta) {
      called = true;
      key = (message_key != nullptr) ? message_key : "";
      payload.assign(static_cast<const char*>(data), len);
      if (meta != nullptr) {
        metadata = *meta;
      }
    };
  }
};

}  // namespace

TEST(ZenohHandleTest, AddTopicPrefix) {
  EXPECT_EQ(*ZenohHandle::add_topic_prefix("foo"), "in/foo");
  EXPECT_EQ(*ZenohHandle::add_topic_prefix("/foo"), "in/foo");
  EXPECT_EQ(ZenohHandle::add_topic_prefix("").ok(), false);
  EXPECT_FALSE(ZenohHandle::add_topic_prefix("/").ok());
  EXPECT_EQ(*ZenohHandle::add_topic_prefix("interipc_something/tf"),
            "in/interipc_something/tf");
  EXPECT_EQ(*ZenohHandle::add_topic_prefix("/interipc_something/tf"),
            "in/interipc_something/tf");
  EXPECT_EQ(*ZenohHandle::add_topic_prefix("interipc_ps"), "in/interipc_ps");
  EXPECT_EQ(*ZenohHandle::add_topic_prefix("/interipc_ps"), "in/interipc_ps");
  EXPECT_EQ(*ZenohHandle::add_topic_prefix("interipc_ps_evil/tf"),
            "in/interipc_ps_evil/tf");
  EXPECT_EQ(*ZenohHandle::add_topic_prefix("/interipc_ps_evil/tf"),
            "in/interipc_ps_evil/tf");
  EXPECT_EQ(*ZenohHandle::add_topic_prefix("/interipc_ps/tf"),
            "interipc_ps/tf");
  EXPECT_EQ(*ZenohHandle::add_topic_prefix("interipc_ps/tf"), "interipc_ps/tf");
}

TEST(ZenohHandleTest, RemoveTopicPrefix) {
  EXPECT_EQ(*ZenohHandle::remove_topic_prefix("in/foo"), "/foo");
  EXPECT_EQ(*ZenohHandle::remove_topic_prefix("in/"), "/");
  EXPECT_EQ(ZenohHandle::remove_topic_prefix("interipc_ps/tf").value_or(""),
            "interipc_ps/tf");
  EXPECT_EQ(ZenohHandle::remove_topic_prefix("interipc_ps/").value_or(""),
            "interipc_ps/");
  EXPECT_FALSE(ZenohHandle::remove_topic_prefix("").ok());
  EXPECT_FALSE(ZenohHandle::remove_topic_prefix("in").ok());
  EXPECT_FALSE(ZenohHandle::remove_topic_prefix("foo/bar").ok());
  EXPECT_FALSE(ZenohHandle::remove_topic_prefix("interipc_ps").ok());
  EXPECT_FALSE(ZenohHandle::remove_topic_prefix("interipc_ps_evil/tf").ok());
  EXPECT_FALSE(ZenohHandle::remove_topic_prefix(std::string("\0\0\0", 3)).ok());
}

TEST(ZenohHandleTest, AddKeyPrefix) {
  EXPECT_EQ(*ZenohHandle::add_key_prefix("my_key", "in/prefix"),
            "in/prefix/my_key");
  EXPECT_EQ(*ZenohHandle::add_key_prefix("nested/key", "root"),
            "root/nested/key");
  EXPECT_FALSE(ZenohHandle::add_key_prefix("", "in/prefix").ok());
  EXPECT_FALSE(ZenohHandle::add_key_prefix("/leading_slash", "in/prefix").ok());
}

TEST(ZenohHandleTest, EncodingFunctionPointersAreNonNull) {
  const ZenohHandle& zenoh = Zenoh();
  EXPECT_NE(zenoh.imw_create_message_subscription, nullptr);
  EXPECT_NE(zenoh.imw_destroy_message_subscription, nullptr);
  EXPECT_NE(zenoh.imw_queryable_reply_with_encoding, nullptr);
  EXPECT_NE(zenoh.imw_query_messages, nullptr);
  EXPECT_NE(zenoh.imw_set_with_encoding, nullptr);
  EXPECT_NE(zenoh.imw_set_with_encoding_and_deleter, nullptr);
}

TEST(ZenohHandleTest, ShmProviderFunctionPointersAreBound) {
  const ZenohHandle& zenoh = Zenoh();
  EXPECT_EQ(zenoh.imw_is_shm_enabled, &::intrinsic::imw_is_shm_enabled);
  EXPECT_EQ(zenoh.imw_create_shm_provider,
            &::intrinsic::imw_create_shm_provider);
  EXPECT_EQ(zenoh.imw_destroy_shm_provider,
            &::intrinsic::imw_destroy_shm_provider);
  EXPECT_EQ(zenoh.imw_allocate_shm_buffer,
            &::intrinsic::imw_allocate_shm_buffer);
}

TEST(ZenohHandleTest, PublishBufferFunctionPointerIsBound) {
  const ZenohHandle& zenoh = Zenoh();
  EXPECT_EQ(zenoh.imw_publish_buffer, &::intrinsic::imw_publish_buffer);
}

TEST(ZenohHandleTest, ZenohStaticMessageCallbackDispatchesAllFields) {
  CapturedMessage captured;
  imw_message_callback_functor_t functor = captured.MakeFunctor();

  const char payload[] = "binary_message_data";
  imw_message_metadata_t meta{
      .kind = IMW_MESSAGE_KIND_PUT,
      .encoding = IMW_ENCODING_APPLICATION_OCTET_STREAM,
  };
  zenoh_static_message_callback("in/message_topic", payload,
                                sizeof(payload) - 1, &meta, &functor);

  ASSERT_TRUE(captured.called);
  EXPECT_EQ(captured.key, "in/message_topic");
  EXPECT_EQ(captured.payload, "binary_message_data");
  EXPECT_EQ(captured.metadata.kind, IMW_MESSAGE_KIND_PUT);
  EXPECT_EQ(captured.metadata.encoding, IMW_ENCODING_APPLICATION_OCTET_STREAM);
}

TEST(ZenohHandleTest, ZenohQueryMessageStaticCallbackDispatchesAllFields) {
  CapturedMessage captured;
  imw_message_callback_functor_t functor = captured.MakeFunctor();

  QueryContext ctx;
  ctx.message_callback = &functor;

  const char payload[] = "query_response_data";
  imw_message_metadata_t meta{
      .kind = IMW_MESSAGE_KIND_PUT,
      .encoding = IMW_ENCODING_APPLICATION_PROTOBUF,
  };
  zenoh_query_message_static_callback("in/query_reply", payload,
                                      sizeof(payload) - 1, &meta, &ctx);

  ASSERT_TRUE(captured.called);
  EXPECT_EQ(captured.key, "in/query_reply");
  EXPECT_EQ(captured.payload, "query_response_data");
  EXPECT_EQ(captured.metadata.kind, IMW_MESSAGE_KIND_PUT);
  EXPECT_EQ(captured.metadata.encoding, IMW_ENCODING_APPLICATION_PROTOBUF);

  // Null context is safe.
  zenoh_query_message_static_callback("in/null", nullptr, 0, nullptr, nullptr);
}

TEST(ZenohHandleTest, ZenohQueryStaticOnDoneDispatchesKeyexprAndSkipsNull) {
  std::vector<std::string> done_keys;
  imw_on_done_functor_t on_done = [&](const char* keyexpr) {
    done_keys.emplace_back(keyexpr != nullptr ? keyexpr : "");
  };

  QueryContext context;
  context.on_done = &on_done;
  zenoh_query_static_on_done("in/query_done", &context);

  ASSERT_EQ(done_keys.size(), 1);
  EXPECT_EQ(done_keys[0], "in/query_done");

  // Null context is safe.
  zenoh_query_static_on_done("in/query_done", nullptr);
}

TEST(ZenohHandleTest, ZenohQueryCallbacksDispatchAndSkipNullFunctors) {
  bool callback_called = false;
  std::string received_key;
  std::string received_payload;
  imw_callback_functor_t callback = [&](const char* key, const void* data,
                                        size_t len) {
    callback_called = true;
    received_key = (key != nullptr) ? key : "";
    received_payload.assign(static_cast<const char*>(data), len);
  };

  QueryContext ctx;
  ctx.callback = &callback;
  const char payload[] = "legacy_query_reply";
  zenoh_query_static_callback("in/legacy_query", payload, sizeof(payload) - 1,
                              &ctx);
  ASSERT_TRUE(callback_called);
  EXPECT_EQ(received_key, "in/legacy_query");
  EXPECT_EQ(received_payload, "legacy_query_reply");

  // Empty QueryContext (null callback / message_callback / on_done),
  // targetless imw_on_done_functor_t, and nullptr are all safe no-ops.
  QueryContext empty_ctx;
  zenoh_query_static_callback("in/empty", payload, sizeof(payload) - 1,
                              &empty_ctx);
  zenoh_query_static_callback("in/null", nullptr, 0, nullptr);
  zenoh_query_message_static_callback("in/empty", nullptr, 0, nullptr,
                                      &empty_ctx);
  zenoh_query_static_on_done("in/empty", &empty_ctx);

  imw_on_done_functor_t empty_on_done;
  QueryContext targetless_ctx;
  targetless_ctx.on_done = &empty_on_done;
  zenoh_query_static_on_done("in/targetless", &targetless_ctx);
}

}  // namespace intrinsic
