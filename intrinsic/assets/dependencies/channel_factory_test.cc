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

#include "intrinsic/assets/dependencies/channel_factory.h"

#include <gmock/gmock.h>
#include <gtest/gtest.h>

#include <array>
#include <memory>
#include <string>
#include <utility>
#include <vector>

#include "absl/container/flat_hash_map.h"
#include "absl/status/status.h"
#include "absl/status/status_matchers.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_format.h"
#include "absl/strings/str_replace.h"
#include "absl/strings/string_view.h"
#include "absl/types/span.h"
#include "grpc/grpc_security_constants.h"
#include "grpcpp/channel.h"
#include "grpcpp/client_context.h"
#include "grpcpp/security/server_credentials.h"
#include "grpcpp/server.h"
#include "grpcpp/server_builder.h"
#include "grpcpp/server_context.h"
#include "grpcpp/support/channel_arguments.h"
#include "internal/testing.h"
#include "intrinsic/assets/dependencies/fake_channel_factory.h"
#include "intrinsic/assets/instances/connect/testing/test_service.grpc.pb.h"
#include "intrinsic/assets/proto/v1/resolved_dependency.pb.h"
#include "intrinsic/util/proto/parse_text_proto.h"

namespace intrinsic::assets::dependencies {
namespace {

using ::absl_testing::StatusIs;
using ::intrinsic::ParseTextProtoOrDie;
using ::intrinsic_proto::assets::testing::TestRequest;
using ::intrinsic_proto::assets::testing::TestResponse;
using ::intrinsic_proto::assets::testing::TestService;
using ::intrinsic_proto::assets::v1::ResolvedDependency;
using ::testing::HasSubstr;
using ::testing::UnorderedElementsAre;

class TestServiceImpl final : public TestService::Service {
 public:
  grpc::Status Test(grpc::ServerContext* context, const TestRequest* request,
                    TestResponse* response) override {
    for (const auto& [key, value] : context->client_metadata()) {
      (*response
            ->mutable_context_metadata())[std::string(key.data(), key.length())]
          .add_values(std::string(value.data(), value.length()));
    }
    return grpc::Status::OK;
  }
};

class ChannelFactoryTest : public ::testing::Test {
 protected:
  void SetUp() override {
    grpc::ServerBuilder builder;
    builder.RegisterService(&service_);
    int selected_port = 0;
    builder.AddListeningPort(
        "[::]:0", grpc::experimental::LocalServerCredentials(LOCAL_TCP),
        &selected_port);
    server_ = builder.BuildAndStart();
    ASSERT_NE(server_, nullptr);
    ASSERT_GT(selected_port, 0);
    server_address_ = absl::StrFormat("localhost:%d", selected_port);
  }

  void TearDown() override { server_->Shutdown(); }

  std::unique_ptr<grpc::Server> server_;
  TestServiceImpl service_;
  std::string server_address_;
};

TEST_F(ChannelFactoryTest, DefaultConnectSucceedsWithMetadata) {
  const ResolvedDependency dep = ParseTextProtoOrDie(absl::StrReplaceAll(
      R"pb(interfaces: {
             key: "grpc://intrinsic_proto.assets.testing.TestService"
             value: {
               grpc: {
                 connection: {
                   address: "%s"
                   metadata: { key: "test_key", value: "test_value" }
                 }
               }
             }
           })pb",
      {{"%s", server_address_}}));

  const DefaultChannelFactory factory;
  const ChannelFactory& base_factory = factory;
  ASSERT_OK_AND_ASSIGN(
      std::shared_ptr<grpc::Channel> channel,
      base_factory.Connect(
          dep, "grpc://intrinsic_proto.assets.testing.TestService"));

  auto stub = TestService::NewStub(channel);
  TestRequest request;
  TestResponse response;
  grpc::ClientContext context;
  ASSERT_TRUE(stub->Test(&context, request, &response).ok());

  ASSERT_EQ(response.context_metadata().count("test_key"), 1);
  EXPECT_THAT(response.context_metadata().at("test_key").values(),
              UnorderedElementsAre("test_value"));
}

TEST_F(ChannelFactoryTest, DefaultConnectUsesConstructorChannelArgs) {
  const ResolvedDependency dep = ParseTextProtoOrDie(absl::StrReplaceAll(
      R"pb(interfaces: {
             key: "grpc://intrinsic_proto.assets.testing.TestService"
             value: { grpc: { connection: { address: "%s" } } }
           })pb",
      {{"%s", server_address_}}));

  grpc::ChannelArguments args;
  args.SetUserAgentPrefix("channel-factory-test");

  DefaultChannelFactory factory(args);
  ASSERT_OK_AND_ASSIGN(
      std::shared_ptr<grpc::Channel> channel,
      factory.Connect(dep,
                      "grpc://intrinsic_proto.assets.testing.TestService"));

  auto stub = TestService::NewStub(channel);
  TestRequest request;
  TestResponse response;
  grpc::ClientContext context;
  ASSERT_TRUE(stub->Test(&context, request, &response).ok());

  ASSERT_EQ(response.context_metadata().count("user-agent"), 1);
  ASSERT_EQ(response.context_metadata().at("user-agent").values_size(), 1);
  EXPECT_THAT(response.context_metadata().at("user-agent").values(0),
              HasSubstr("channel-factory-test"));
}

TEST_F(ChannelFactoryTest, DefaultConnectReturnsErrorForMissingInterface) {
  DefaultChannelFactory factory;
  EXPECT_THAT(
      factory.Connect(ResolvedDependency(),
                      "grpc://intrinsic_proto.assets.testing.TestService"),
      StatusIs(absl::StatusCode::kNotFound));
}

TEST_F(ChannelFactoryTest, DefaultConnectManySharesMatchingChannels) {
  const ResolvedDependency dep = ParseTextProtoOrDie(absl::StrReplaceAll(
      R"pb(interfaces: {
             key: "grpc://intrinsic_proto.assets.testing.TestService1"
             value: {
               grpc: {
                 connection: {
                   address: "%s"
                   metadata: { key: "key_a", value: "val1" }
                 }
               }
             }
           }
           interfaces: {
             key: "grpc://intrinsic_proto.assets.testing.TestService2"
             value: {
               grpc: {
                 connection: {
                   address: "%s"
                   metadata: { key: "key_a", value: "val1" }
                 }
               }
             }
           }
           interfaces: {
             key: "grpc://intrinsic_proto.assets.testing.TestService3"
             value: {
               grpc: {
                 connection: {
                   address: "%s"
                   metadata: { key: "key_a", value: "val2" }
                 }
               }
             }
           })pb",
      {{"%s", server_address_}}));

  DefaultChannelFactory factory;
  ASSERT_OK_AND_ASSIGN(
      (std::array<std::shared_ptr<grpc::Channel>, 3> channels),
      factory.ConnectMany(
          dep, {"grpc://intrinsic_proto.assets.testing.TestService1",
                "grpc://intrinsic_proto.assets.testing.TestService2",
                "grpc://intrinsic_proto.assets.testing.TestService3"}));

  EXPECT_NE(channels[0], nullptr);
  EXPECT_EQ(channels[0], channels[1]);
  EXPECT_NE(channels[0], channels[2]);
}

TEST_F(ChannelFactoryTest, DefaultConnectManyPropagatesError) {
  const ResolvedDependency dep = ParseTextProtoOrDie(absl::StrReplaceAll(
      R"pb(interfaces: {
             key: "grpc://intrinsic_proto.assets.testing.TestService1"
             value: { grpc: { connection: { address: "%s" } } }
           })pb",
      {{"%s", server_address_}}));

  DefaultChannelFactory factory;
  EXPECT_THAT(factory.ConnectMany(
                  dep, {"grpc://intrinsic_proto.assets.testing.TestService1",
                        "grpc://intrinsic_proto.assets.testing.Missing"}),
              StatusIs(absl::StatusCode::kNotFound));
}

TEST_F(ChannelFactoryTest, FakeSingleChannelReturnsConfiguredChannel) {
  std::shared_ptr<grpc::Channel> inproc_channel =
      server_->InProcessChannel(grpc::ChannelArguments());
  const FakeChannelFactory factory(inproc_channel);
  const ChannelFactory& base_factory = factory;

  ASSERT_OK_AND_ASSIGN(std::shared_ptr<grpc::Channel> channel,
                       base_factory.Connect(MakeFakeGrpcResolvedDependency(
                                                {"grpc://any.Interface"}),
                                            "grpc://any.Interface"));
  EXPECT_EQ(channel, inproc_channel);

  const ResolvedDependency many_dep = MakeFakeGrpcResolvedDependency(
      {"grpc://first.Interface", "grpc://second.Interface"});
  ASSERT_OK_AND_ASSIGN(
      (std::array<std::shared_ptr<grpc::Channel>, 2> channels),
      base_factory.ConnectMany(
          many_dep, {"grpc://first.Interface", "grpc://second.Interface"}));
  EXPECT_EQ(channels[0], inproc_channel);
  EXPECT_EQ(channels[1], inproc_channel);
}

TEST_F(ChannelFactoryTest, FakeSingleErrorReturnsError) {
  FakeChannelFactory factory(absl::UnavailableError("fake failure"));

  EXPECT_THAT(
      factory.Connect(MakeFakeGrpcResolvedDependency({"grpc://any.Interface"}),
                      "grpc://any.Interface"),
      StatusIs(absl::StatusCode::kUnavailable, HasSubstr("fake failure")));
}

TEST_F(ChannelFactoryTest, FakeMapReturnsMatchingChannelOrError) {
  std::shared_ptr<grpc::Channel> channel_a =
      server_->InProcessChannel(grpc::ChannelArguments());
  std::shared_ptr<grpc::Channel> channel_b =
      server_->InProcessChannel(grpc::ChannelArguments());

  absl::flat_hash_map<std::string,
                      absl::StatusOr<std::shared_ptr<grpc::Channel>>>
      channels;
  channels["grpc://iface.A"] = channel_a;
  channels["grpc://iface.B"] = channel_b;
  channels["grpc://iface.Err"] = absl::PermissionDeniedError("denied");

  FakeChannelFactory factory(std::move(channels));
  const ResolvedDependency dep = MakeFakeGrpcResolvedDependency(
      {"grpc://iface.A", "grpc://iface.B", "grpc://iface.Err",
       "grpc://iface.Missing"});

  ASSERT_OK_AND_ASSIGN(std::shared_ptr<grpc::Channel> got_a,
                       factory.Connect(dep, "grpc://iface.A"));
  EXPECT_EQ(got_a, channel_a);

  EXPECT_THAT(
      factory.Connect(dep, "grpc://iface.Err"),
      StatusIs(absl::StatusCode::kPermissionDenied, HasSubstr("denied")));

  EXPECT_THAT(factory.Connect(dep, "grpc://iface.Missing"),
              StatusIs(absl::StatusCode::kNotFound));

  ASSERT_OK_AND_ASSIGN(
      (std::array<std::shared_ptr<grpc::Channel>, 2> got_many),
      factory.ConnectMany(dep, {"grpc://iface.A", "grpc://iface.B"}));
  EXPECT_EQ(got_many[0], channel_a);
  EXPECT_EQ(got_many[1], channel_b);

  EXPECT_THAT(factory.ConnectMany(dep, {"grpc://iface.A", "grpc://iface.Err"}),
              StatusIs(absl::StatusCode::kPermissionDenied));
}

TEST_F(ChannelFactoryTest, FakeValidatesResolvedDependencyByDefault) {
  std::shared_ptr<grpc::Channel> inproc_channel =
      server_->InProcessChannel(grpc::ChannelArguments());
  const ResolvedDependency dep = ParseTextProtoOrDie(R"pb(
    interfaces: {
      key: "grpc://iface.Valid"
      value: { grpc: { connection: { address: "unroutable.invalid:1" } } }
    }
    interfaces: {
      key: "data://iface.Data"
      value: { data: { id: { package: "ai.intrinsic", name: "data_asset" } } }
    }
  )pb");

  FakeChannelFactory factory(inproc_channel);

  ASSERT_OK_AND_ASSIGN(std::shared_ptr<grpc::Channel> got,
                       factory.Connect(dep, "grpc://iface.Valid"));
  EXPECT_EQ(got, inproc_channel);

  EXPECT_THAT(factory.Connect(dep, "grpc://iface.Missing"),
              StatusIs(absl::StatusCode::kNotFound));
  EXPECT_THAT(factory.Connect(dep, "data://iface.Data"),
              StatusIs(absl::StatusCode::kInvalidArgument));
  EXPECT_THAT(
      factory.ConnectMany(dep, {"grpc://iface.Valid", "grpc://iface.Missing"}),
      StatusIs(absl::StatusCode::kNotFound));
}

TEST_F(ChannelFactoryTest, FakeMapValidatesDepAndDispatchesByInterface) {
  std::shared_ptr<grpc::Channel> channel_a =
      server_->InProcessChannel(grpc::ChannelArguments());
  std::shared_ptr<grpc::Channel> channel_b =
      server_->InProcessChannel(grpc::ChannelArguments());
  const ResolvedDependency dep = ParseTextProtoOrDie(R"pb(
    interfaces: {
      key: "grpc://iface.A"
      value: { grpc: { connection: { address: "unroutable.invalid:1" } } }
    }
    interfaces: {
      key: "grpc://iface.B"
      value: { grpc: { connection: { address: "unroutable.invalid:1" } } }
    }
  )pb");

  absl::flat_hash_map<std::string,
                      absl::StatusOr<std::shared_ptr<grpc::Channel>>>
      channels;
  channels["grpc://iface.A"] = channel_a;
  channels["grpc://iface.B"] = channel_b;

  FakeChannelFactory factory(std::move(channels));

  // Both interfaces share the same dummy address in `dep`, yet `ConnectMany()`
  // still dispatches each interface to its distinct mapped fake channel.
  ASSERT_OK_AND_ASSIGN(
      (std::array<std::shared_ptr<grpc::Channel>, 2> got_many),
      factory.ConnectMany(dep, {"grpc://iface.A", "grpc://iface.B"}));
  EXPECT_EQ(got_many[0], channel_a);
  EXPECT_EQ(got_many[1], channel_b);

  EXPECT_THAT(factory.Connect(ResolvedDependency(), "grpc://iface.A"),
              StatusIs(absl::StatusCode::kNotFound));
}

TEST_F(ChannelFactoryTest, FakeCanDisableResolvedDependencyValidation) {
  std::shared_ptr<grpc::Channel> inproc_channel =
      server_->InProcessChannel(grpc::ChannelArguments());
  FakeChannelFactory factory(inproc_channel,
                             {.validate_resolved_dependency = false});

  ASSERT_OK_AND_ASSIGN(
      std::shared_ptr<grpc::Channel> got,
      factory.Connect(ResolvedDependency(), "grpc://any.Interface"));
  EXPECT_EQ(got, inproc_channel);

  absl::flat_hash_map<std::string,
                      absl::StatusOr<std::shared_ptr<grpc::Channel>>>
      channels;
  channels["grpc://iface.A"] = inproc_channel;
  FakeChannelFactory map_factory(std::move(channels),
                                 {.validate_resolved_dependency = false});
  ASSERT_OK_AND_ASSIGN(
      std::shared_ptr<grpc::Channel> map_got,
      map_factory.Connect(ResolvedDependency(), "grpc://iface.A"));
  EXPECT_EQ(map_got, inproc_channel);
}

TEST_F(ChannelFactoryTest,
       MinimalSubclassOnlyImplementingConnectManyImplWorks) {
  class MinimalFactory : public ChannelFactory {
   public:
    explicit MinimalFactory(std::shared_ptr<grpc::Channel> channel)
        : channel_(std::move(channel)) {}

   protected:
    absl::StatusOr<std::vector<std::shared_ptr<grpc::Channel>>> ConnectManyImpl(
        const ResolvedDependency&,
        absl::Span<const absl::string_view> ifaces) const override {
      std::vector<std::shared_ptr<grpc::Channel>> channels;
      channels.reserve(ifaces.size());
      for (absl::string_view iface : ifaces) {
        if (iface == "grpc://iface.Err") {
          return absl::UnavailableError("boom");
        }
        channels.push_back(channel_);
      }
      return channels;
    }

   private:
    std::shared_ptr<grpc::Channel> channel_;
  };

  std::shared_ptr<grpc::Channel> inproc_channel =
      server_->InProcessChannel(grpc::ChannelArguments());
  MinimalFactory factory(inproc_channel);

  ASSERT_OK_AND_ASSIGN(std::shared_ptr<grpc::Channel> single,
                       factory.Connect(ResolvedDependency(), "grpc://iface.A"));
  EXPECT_EQ(single, inproc_channel);

  EXPECT_THAT(factory.Connect(ResolvedDependency(), "grpc://iface.Err"),
              StatusIs(absl::StatusCode::kUnavailable, HasSubstr("boom")));

  ASSERT_OK_AND_ASSIGN(
      (std::array<std::shared_ptr<grpc::Channel>, 2> channels),
      factory.ConnectMany(ResolvedDependency(),
                          {"grpc://iface.A", "grpc://iface.B"}));
  EXPECT_EQ(channels[0], inproc_channel);
  EXPECT_EQ(channels[1], inproc_channel);

  EXPECT_THAT(factory.ConnectMany(ResolvedDependency(),
                                  {"grpc://iface.A", "grpc://iface.Err"}),
              StatusIs(absl::StatusCode::kUnavailable, HasSubstr("boom")));
}

TEST_F(ChannelFactoryTest, ConnectManyRejectsWrongChannelCountFromSubclass) {
  class WrongCountFactory : public ChannelFactory {
   protected:
    absl::StatusOr<std::vector<std::shared_ptr<grpc::Channel>>> ConnectManyImpl(
        const ResolvedDependency&,
        absl::Span<const absl::string_view>) const override {
      return std::vector<std::shared_ptr<grpc::Channel>>();
    }
  };

  WrongCountFactory factory;
  EXPECT_THAT(factory.Connect(ResolvedDependency(), "grpc://iface.A"),
              StatusIs(absl::StatusCode::kInternal,
                       HasSubstr("returned 0 channels, want 1")));
  EXPECT_THAT(factory.ConnectMany(ResolvedDependency(),
                                  {"grpc://iface.A", "grpc://iface.B"}),
              StatusIs(absl::StatusCode::kInternal,
                       HasSubstr("returned 0 channels, want 2")));
}

}  // namespace
}  // namespace intrinsic::assets::dependencies
