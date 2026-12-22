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

#include "intrinsic/assets/instances/connect/channel_factory.h"

#include <gmock/gmock.h>
#include <gtest/gtest.h>

#include <memory>
#include <string>
#include <utility>
#include <vector>

#include "absl/container/flat_hash_map.h"
#include "absl/status/status.h"
#include "absl/status/status_matchers.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_format.h"
#include "grpc/grpc_security_constants.h"
#include "grpcpp/channel.h"
#include "grpcpp/client_context.h"
#include "grpcpp/security/server_credentials.h"
#include "grpcpp/server.h"
#include "grpcpp/server_builder.h"
#include "grpcpp/server_context.h"
#include "grpcpp/support/channel_arguments.h"
#include "grpcpp/support/status.h"
#include "internal/testing.h"
#include "intrinsic/assets/instances/connect/fake_channel_factory.h"
#include "intrinsic/assets/instances/connect/testing/test_service.grpc.pb.h"
#include "intrinsic/assets/proto/v1/grpc_connection.pb.h"

namespace intrinsic::assets::instances::connect {
namespace {

using ::absl_testing::IsOkAndHolds;
using ::absl_testing::StatusIs;
using ::intrinsic_proto::assets::testing::TestRequest;
using ::intrinsic_proto::assets::testing::TestResponse;
using ::intrinsic_proto::assets::testing::TestService;
using ::intrinsic_proto::assets::v1::GrpcConnection;
using ::testing::UnorderedElementsAre;

class TestServiceImpl final : public TestService::Service {
 public:
  grpc::Status Test(grpc::ServerContext* context, const TestRequest*,
                    TestResponse* response) override {
    for (const auto& [key, value] : context->client_metadata()) {
      (*response
            ->mutable_context_metadata())[std::string(key.data(), key.length())]
          .add_values(std::string(value.data(), value.length()));
    }
    return grpc::Status::OK;
  }
};

TEST(ChannelFactoryTest, DefaultFactoryConnectsAndForwardsMetadata) {
  TestServiceImpl service;
  grpc::ServerBuilder builder;
  builder.RegisterService(&service);
  int port = 0;
  builder.AddListeningPort(
      "[::]:0", grpc::experimental::LocalServerCredentials(LOCAL_TCP), &port);
  std::unique_ptr<grpc::Server> server = builder.BuildAndStart();
  ASSERT_NE(server, nullptr);
  ASSERT_GT(port, 0);

  GrpcConnection connection;
  connection.set_address(absl::StrFormat("localhost:%d", port));
  auto* md1 = connection.add_metadata();
  md1->set_key("x-custom-route");
  md1->set_value("route-a");
  auto* md2 = connection.add_metadata();
  md2->set_key("x-extra-header");
  md2->set_value("extra-1");

  grpc::ChannelArguments args;
  args.SetMaxReceiveMessageSize(-1);
  DefaultChannelFactory factory(args);
  ASSERT_OK_AND_ASSIGN(std::shared_ptr<grpc::Channel> channel,
                       factory.Connect(connection));

  auto stub = TestService::NewStub(channel);
  TestResponse response;
  grpc::ClientContext context;
  ASSERT_TRUE(stub->Test(&context, TestRequest(), &response).ok());

  const auto& md = response.context_metadata();
  ASSERT_EQ(md.count("x-custom-route"), 1);
  EXPECT_THAT(md.at("x-custom-route").values(),
              UnorderedElementsAre("route-a"));
  ASSERT_EQ(md.count("x-extra-header"), 1);
  EXPECT_THAT(md.at("x-extra-header").values(),
              UnorderedElementsAre("extra-1"));
  EXPECT_EQ(md.count("x-resource-instance-name"), 0);

  server->Shutdown();
}

TEST(ChannelFactoryTest, FakeFactoryDefaultAndErrors) {
  TestServiceImpl service;
  grpc::ServerBuilder builder;
  builder.RegisterService(&service);
  std::unique_ptr<grpc::Server> server = builder.BuildAndStart();
  std::shared_ptr<grpc::Channel> inproc =
      server->InProcessChannel(grpc::ChannelArguments());

  GrpcConnection conn;
  conn.set_address("fake://one");

  FakeChannelFactory empty_factory;
  EXPECT_THAT(empty_factory.Connect(conn),
              StatusIs(absl::StatusCode::kNotFound));

  FakeChannelFactory single_factory(inproc);
  EXPECT_THAT(single_factory.Connect(conn), IsOkAndHolds(inproc));

  FakeChannelFactory error_factory(absl::UnavailableError("down"));
  EXPECT_THAT(error_factory.Connect(conn),
              StatusIs(absl::StatusCode::kUnavailable));

  server->Shutdown();
}

TEST(ChannelFactoryTest, FakeFactoryMapsByAddress) {
  TestServiceImpl service;
  grpc::ServerBuilder builder;
  builder.RegisterService(&service);
  std::unique_ptr<grpc::Server> server = builder.BuildAndStart();
  std::shared_ptr<grpc::Channel> ch1 =
      server->InProcessChannel(grpc::ChannelArguments());

  absl::flat_hash_map<std::string,
                      absl::StatusOr<std::shared_ptr<grpc::Channel>>>
      channels;
  channels.emplace("fake://one", ch1);
  channels.emplace("fake://err", absl::PermissionDeniedError("denied"));
  FakeChannelFactory factory(std::move(channels));

  GrpcConnection conn1;
  conn1.set_address("fake://one");
  EXPECT_THAT(factory.Connect(conn1), IsOkAndHolds(ch1));

  GrpcConnection conn_err;
  conn_err.set_address("fake://err");
  EXPECT_THAT(factory.Connect(conn_err),
              StatusIs(absl::StatusCode::kPermissionDenied));

  GrpcConnection conn_missing;
  conn_missing.set_address("fake://missing");
  EXPECT_THAT(factory.Connect(conn_missing),
              StatusIs(absl::StatusCode::kNotFound));

  server->Shutdown();
}

}  // namespace
}  // namespace intrinsic::assets::instances::connect
