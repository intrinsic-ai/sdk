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

#include "intrinsic/assets/dependencies/utils.h"

#include <gmock/gmock.h>
#include <gtest/gtest.h>

#include <array>
#include <map>
#include <memory>
#include <string>
#include <vector>

#include "absl/log/check.h"
#include "absl/status/status.h"
#include "absl/status/status_matchers.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_format.h"
#include "absl/strings/str_replace.h"
#include "absl/strings/string_view.h"
#include "google/protobuf/any.pb.h"
#include "google/protobuf/descriptor.h"
#include "google/protobuf/empty.pb.h"
#include "grpc/grpc_security_constants.h"
#include "grpcpp/channel.h"
#include "grpcpp/security/server_credentials.h"
#include "grpcpp/server.h"
#include "grpcpp/server_builder.h"
#include "grpcpp/server_context.h"
#include "internal/testing.h"
#include "intrinsic/assets/data/fake_data_assets.h"
#include "intrinsic/assets/data/proto/v1/data_asset.pb.h"
#include "intrinsic/assets/dependencies/testing/test_configs.pb.h"
#include "intrinsic/assets/instances/connect/testing/test_service.grpc.pb.h"
#include "intrinsic/assets/proto/v1/grpc_connection.pb.h"
#include "intrinsic/assets/proto/v1/resolved_dependency.pb.h"
#include "intrinsic/util/proto/parse_text_proto.h"
#include "intrinsic/util/status/status_macros.h"
#include "protobuf-matchers/protocol-buffer-matchers.h"

namespace intrinsic::assets::dependencies {
namespace {

using ::absl_testing::StatusIs;
using ::intrinsic::ParseTextProtoOrDie;
using ::intrinsic_proto::assets::testing::TestRequest;
using ::intrinsic_proto::assets::testing::TestResponse;
using ::intrinsic_proto::assets::testing::TestService;
using ::intrinsic_proto::assets::v1::GrpcConnection;
using ::intrinsic_proto::assets::v1::ResolvedDependency;
using ::intrinsic_proto::data::v1::DataAsset;
using ::protobuf_matchers::EqualsProto;
using ::testing::HasSubstr;

DataAsset MakeEmptyDataAsset(absl::string_view name = "data_asset") {
  google::protobuf::Empty payload;
  google::protobuf::Any payload_any;
  CHECK(payload_any.PackFrom(payload));

  DataAsset asset;
  asset.mutable_metadata()->mutable_id_version()->mutable_id()->set_name(name);
  asset.mutable_metadata()->mutable_id_version()->mutable_id()->set_package(
      "ai.intrinsic");
  *asset.mutable_data() = payload_any;
  return asset;
}

// A test gRPC service that returns the metadata from the incoming context.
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

// ... existing code ...
class UtilsTest : public ::testing::Test {
 protected:
  void SetUp() override {
    grpc::ServerBuilder builder;
    builder.RegisterService(&service_);
    int selected_port = 0;
    // Use "[::]:0" to bind to any available port.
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

struct ConnectTestParam {
  std::string test_name;
  std::string dep_textproto;
  std::string iface;
  std::map<std::string, std::vector<std::string>> expected_metadata;
  absl::StatusCode expected_code;
  std::string expected_error_message;
};

class ParameterizedConnectTest
    : public UtilsTest,
      public ::testing::WithParamInterface<ConnectTestParam> {};

TEST_P(ParameterizedConnectTest, Connect) {
  const ConnectTestParam& param = GetParam();
  const std::string& server_address = server_address_;
  const ResolvedDependency dep = ParseTextProtoOrDie(
      absl::StrReplaceAll(param.dep_textproto, {{"%s", server_address}}));

  absl::StatusOr<std::shared_ptr<grpc::Channel>> channel_or =
      Connect(dep, param.iface);

  if (param.expected_code != absl::StatusCode::kOk) {
    EXPECT_THAT(
        channel_or.status(),
        StatusIs(param.expected_code, HasSubstr(param.expected_error_message)));
  } else {
    ASSERT_OK(channel_or);
    auto stub = TestService::NewStub(*channel_or);
    TestRequest request;
    TestResponse response;

    grpc::ClientContext context;
    ASSERT_TRUE(stub->Test(&context, request, &response).ok());

    const auto& metadata = response.context_metadata();
    for (const auto& [key, expected_values] : param.expected_metadata) {
      ASSERT_EQ(metadata.count(key), 1);
      const auto& values = metadata.at(key).values();
      EXPECT_THAT(std::vector<std::string>(values.begin(), values.end()),
                  ::testing::UnorderedElementsAreArray(expected_values));
    }
  }
}

INSTANTIATE_TEST_SUITE_P(
    ConnectTests, ParameterizedConnectTest,
    ::testing::Values(
        ConnectTestParam{
            "Success",
            R"pb(interfaces: {
                   key: "grpc://intrinsic_proto.assets.testing.TestService"
                   value: {
                     grpc: {
                       connection: {
                         address: "%s"
                         metadata: { key: "test_key", value: "test_value1" }
                         metadata: { key: "test_key", value: "test_value2" }
                       }
                     }
                   }
                 })pb",
            "grpc://intrinsic_proto.assets.testing.TestService",
            {{"test_key", {"test_value1", "test_value2"}}},
            absl::StatusCode::kOk},
        ConnectTestParam{
            "NoInterfaces",
            "",
            "grpc://intrinsic_proto.assets.instances.connect.testing."
            "TestService",
            {},
            absl::StatusCode::kNotFound,
            "no interfaces provided"},
        ConnectTestParam{
            "WrongInterfaceType",
            R"pb(interfaces: {
                   key: "data://google.protobuf.Empty"
                   value: { data: { id: { package: "foo", name: "bar" } } }
                 })pb",
            "grpc://intrinsic_proto.assets.testing.TestService",
            {},
            absl::StatusCode::kNotFound,
            "got interfaces: data://google.protobuf.Empty"},
        ConnectTestParam{
            "NotGrpc",
            R"pb(interfaces: {
                   key: "data://google.protobuf.Empty"
                   value: { data: { id: { package: "foo", name: "bar" } } }
                 })pb",
            "data://google.protobuf.Empty",
            {},
            absl::StatusCode::kInvalidArgument}),
    [](const ::testing::TestParamInfo<ConnectTestParam>& info) {
      return info.param.test_name;
    });

TEST_F(UtilsTest, ConnectManySharesChannelsWithSameAddressAndHeaders) {
  const ResolvedDependency dep = ParseTextProtoOrDie(absl::StrReplaceAll(
      R"pb(interfaces: {
             key: "grpc://intrinsic_proto.assets.testing.TestService1"
             value: {
               grpc: {
                 connection: {
                   address: "%s"
                   metadata: { key: "key_a", value: "val1" }
                   metadata: { key: "key_b", value: "val2" }
                   metadata: { key: "key_a", value: "val3" }
                 }
               }
             }
           }
           # Same per-key values in a different key order shares the channel.
           interfaces: {
             key: "grpc://intrinsic_proto.assets.testing.TestService2"
             value: {
               grpc: {
                 connection: {
                   address: "%s"
                   metadata: { key: "key_b", value: "val2" }
                   metadata: { key: "key_a", value: "val1" }
                   metadata: { key: "key_a", value: "val3" }
                 }
               }
             }
           }
           # Reversing values for duplicate key_a should not share the channel.
           interfaces: {
             key: "grpc://intrinsic_proto.assets.testing.TestService3"
             value: {
               grpc: {
                 connection: {
                   address: "%s"
                   metadata: { key: "key_a", value: "val3" }
                   metadata: { key: "key_a", value: "val1" }
                   metadata: { key: "key_b", value: "val2" }
                 }
               }
             }
           }
           # A different header value should not share the channel.
           interfaces: {
             key: "grpc://intrinsic_proto.assets.testing.TestService4"
             value: {
               grpc: {
                 connection: {
                   address: "%s"
                   metadata: { key: "key_a", value: "different_value" }
                 }
               }
             }
           })pb",
      {{"%s", server_address_}}));

  ASSERT_OK_AND_ASSIGN(
      (std::array<std::shared_ptr<grpc::Channel>, 4> channels),
      ConnectMany(dep, {"grpc://intrinsic_proto.assets.testing.TestService1",
                        "grpc://intrinsic_proto.assets.testing.TestService2",
                        "grpc://intrinsic_proto.assets.testing.TestService3",
                        "grpc://intrinsic_proto.assets.testing.TestService4"}));

  EXPECT_NE(channels[0], nullptr);
  EXPECT_EQ(channels[0], channels[1]);
  EXPECT_NE(channels[0], channels[2]);
  EXPECT_NE(channels[0], channels[3]);
  EXPECT_NE(channels[2], channels[3]);
}

TEST_F(UtilsTest, ConnectManyReturnsErrorIfAnyInterfaceFails) {
  const ResolvedDependency dep = ParseTextProtoOrDie(absl::StrReplaceAll(
      R"pb(interfaces: {
             key: "grpc://intrinsic_proto.assets.testing.TestService1"
             value: { grpc: { connection: { address: "%s" } } }
           }
           interfaces: {
             key: "data://google.protobuf.Empty"
             value: {
               data: { id: { package: "ai.intrinsic", name: "data_asset" } }
             }
           })pb",
      {{"%s", server_address_}}));

  EXPECT_THAT(
      ConnectMany(dep, {"grpc://intrinsic_proto.assets.testing.TestService1",
                        "grpc://intrinsic_proto.assets.testing.Missing"}),
      StatusIs(absl::StatusCode::kNotFound));
  EXPECT_THAT(
      ConnectMany(dep, {"grpc://intrinsic_proto.assets.testing.TestService1",
                        "data://google.protobuf.Empty"}),
      StatusIs(absl::StatusCode::kInvalidArgument));
}

struct GetGrpcConnectionTestParam {
  std::string test_name;
  std::string dep_textproto;
  std::string iface;
  std::string expected_connection_textproto;
  absl::StatusCode expected_code;
  std::string expected_error_message;
};

class ParameterizedGetGrpcConnectionTest
    : public ::testing::TestWithParam<GetGrpcConnectionTestParam> {};

TEST_P(ParameterizedGetGrpcConnectionTest, GetGrpcConnection) {
  const GetGrpcConnectionTestParam& param = GetParam();
  const ResolvedDependency dep = ParseTextProtoOrDie(param.dep_textproto);

  absl::StatusOr<GrpcConnection> connection_or =
      internal::GetGrpcConnection(dep, param.iface);

  if (param.expected_code != absl::StatusCode::kOk) {
    EXPECT_THAT(
        connection_or.status(),
        StatusIs(param.expected_code, HasSubstr(param.expected_error_message)));
  } else {
    ASSERT_OK_AND_ASSIGN(GrpcConnection connection, connection_or);
    const GrpcConnection expected =
        ParseTextProtoOrDie(param.expected_connection_textproto);
    EXPECT_THAT(connection, EqualsProto(expected));
  }
}

INSTANTIATE_TEST_SUITE_P(
    GetGrpcConnectionTests, ParameterizedGetGrpcConnectionTest,
    ::testing::Values(
        GetGrpcConnectionTestParam{
            "Success",
            R"pb(interfaces: {
                   key: "grpc://intrinsic_proto.assets.testing.TestService"
                   value: {
                     grpc: {
                       connection: {
                         address: "localhost:12345"
                         metadata: { key: "test_key", value: "test_value1" }
                         metadata: { key: "test_key", value: "test_value2" }
                       }
                     }
                   }
                 })pb",
            "grpc://intrinsic_proto.assets.testing.TestService",
            R"pb(address: "localhost:12345"
                 metadata: { key: "test_key", value: "test_value1" }
                 metadata: { key: "test_key", value: "test_value2" })pb",
            absl::StatusCode::kOk},
        GetGrpcConnectionTestParam{
            "NoInterfaces", "",
            "grpc://intrinsic_proto.assets.testing.TestService", "",
            absl::StatusCode::kNotFound, "no interfaces provided"},
        GetGrpcConnectionTestParam{
            "MissingInterface",
            R"pb(interfaces: {
                   key: "data://google.protobuf.Empty"
                   value: {
                     data: {
                       id: { package: "ai.intrinsic", name: "data_asset" }
                     }
                   }
                 })pb",
            "grpc://intrinsic_proto.assets.testing.TestService", "",
            absl::StatusCode::kNotFound,
            "got interfaces: data://google.protobuf.Empty"},
        GetGrpcConnectionTestParam{
            "NotGrpc",
            R"pb(interfaces: {
                   key: "data://google.protobuf.Empty"
                   value: {
                     data: {
                       id: { package: "ai.intrinsic", name: "data_asset" }
                     }
                   }
                 })pb",
            "data://google.protobuf.Empty", "",
            absl::StatusCode::kInvalidArgument, "is not gRPC"},
        GetGrpcConnectionTestParam{
            "MissingConnection",
            R"pb(interfaces: {
                   key: "grpc://intrinsic_proto.assets.testing.TestService"
                   value: { grpc: {} }
                 })pb",
            "grpc://intrinsic_proto.assets.testing.TestService", "",
            absl::StatusCode::kInvalidArgument, "no connection information"}),
    [](const ::testing::TestParamInfo<GetGrpcConnectionTestParam>& info) {
      return info.param.test_name;
    });

struct GetDataPayloadTestParam {
  std::string test_name;
  std::string dep_textproto;
  std::string iface;
  google::protobuf::Any expected_payload;
  absl::StatusCode expected_code;
  std::string expected_error_message;
};

class ParameterizedGetDataPayloadTest
    : public UtilsTest,
      public ::testing::WithParamInterface<GetDataPayloadTestParam> {};

TEST_P(ParameterizedGetDataPayloadTest, GetDataPayload) {
  const GetDataPayloadTestParam& param = GetParam();
  const ResolvedDependency dep = ParseTextProtoOrDie(param.dep_textproto);

  ASSERT_OK_AND_ASSIGN(auto service, FakeDataAssetsService::Create(
                                         {MakeEmptyDataAsset("data_asset")}));
  auto stub = service->NewInternalStub();

  absl::StatusOr<google::protobuf::Any> payload_or =
      GetDataPayload(dep, param.iface, stub.get());

  if (param.expected_code != absl::StatusCode::kOk) {
    EXPECT_THAT(
        payload_or.status(),
        StatusIs(param.expected_code, HasSubstr(param.expected_error_message)));
  } else {
    ASSERT_OK_AND_ASSIGN(auto payload, payload_or);
    EXPECT_THAT(payload, EqualsProto(param.expected_payload));
  }
}

INSTANTIATE_TEST_SUITE_P(
    GetDataPayloadTests, ParameterizedGetDataPayloadTest,
    ::testing::Values(
        GetDataPayloadTestParam{
            "Success",
            R"pb(interfaces: {
                   key: "data://google.protobuf.Empty"
                   value: {
                     data: {
                       id: { package: "ai.intrinsic", name: "data_asset" }
                     }
                   }
                 })pb",
            "data://google.protobuf.Empty",
            MakeEmptyDataAsset("data_asset").data(), absl::StatusCode::kOk},
        GetDataPayloadTestParam{"NoInterfaces",
                                "",
                                "data://google.protobuf.Empty",
                                {},
                                absl::StatusCode::kNotFound},
        GetDataPayloadTestParam{
            "WrongInterfaceType",
            R"pb(interfaces: {
                   key: "grpc://intrinsic_proto.assets.dependencies.testing.TestService"
                   value: {
                     grpc: { connection: { address: "localhost:12345" } }
                   }
                 })pb",
            "data://google.protobuf.Empty",
            {},
            absl::StatusCode::kNotFound,
            "got interfaces: "
            "grpc://intrinsic_proto.assets.dependencies.testing.TestService"},
        GetDataPayloadTestParam{
            "NotData",
            R"pb(interfaces: {
                   key: "grpc://intrinsic_proto.assets.dependencies.testing.TestService"
                   value: {
                     grpc: { connection: { address: "localhost:12345" } }
                   }
                 })pb",
            "grpc://intrinsic_proto.assets.dependencies.testing.TestService",
            {},
            absl::StatusCode::kInvalidArgument,
            "is not data"}),
    [](const ::testing::TestParamInfo<GetDataPayloadTestParam>& info) {
      return info.param.test_name;
    });

struct HasDependenciesTestParam {
  std::string test_name;
  const google::protobuf::Descriptor* descriptor;
  ResolvedDepsIntrospectionOptions options;
  bool expected;
};

class ParameterizedHasDependenciesTest
    : public UtilsTest,
      public ::testing::WithParamInterface<HasDependenciesTestParam> {};

TEST_P(ParameterizedHasDependenciesTest, HasDependencies) {
  const HasDependenciesTestParam& param = GetParam();
  EXPECT_EQ(HasResolvedDependency(*param.descriptor, param.options),
            param.expected);
}

INSTANTIATE_TEST_SUITE_P(
    HasDependenciesTests, ParameterizedHasDependenciesTest,
    ::testing::Values(
        HasDependenciesTestParam{
            "SimpleGrpcDependencyConfig",
            ::intrinsic_proto::assets::dependencies::testing::
                SimpleGrpcDependencyConfig::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
            },
            true,
        },
        HasDependenciesTestParam{
            "SimpleGrpcDependencyConfigWithDependencyAnnotationCheck",
            ::intrinsic_proto::assets::dependencies::testing::
                SimpleGrpcDependencyConfig::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = true,
                .check_skill_annotations = false,
            },
            true,
        },
        HasDependenciesTestParam{
            "SimpleGrpcDependencyConfigWithBothChecks",
            ::intrinsic_proto::assets::dependencies::testing::
                SimpleGrpcDependencyConfig::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = true,
                .check_skill_annotations = true,
            },
            false,
        },
        HasDependenciesTestParam{
            "SimpleGrpcDependencyConfigWithSkillAnnotationsCheck",
            ::intrinsic_proto::assets::dependencies::testing::
                SimpleGrpcDependencyConfig::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = true,
            },
            false,
        },
        HasDependenciesTestParam{
            "SimpleDataDependencyConfig",
            ::intrinsic_proto::assets::dependencies::testing::
                SimpleDataDependencyConfig::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
            },
            true,
        },
        HasDependenciesTestParam{
            "SimpleObjectDependencyConfig",
            ::intrinsic_proto::assets::dependencies::testing::
                SimpleObjectDependencyConfig::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
            },
            true,
        },
        HasDependenciesTestParam{
            "ConfigWithRepeatedDependency",
            ::intrinsic_proto::assets::dependencies::testing::
                WithRepeatedDependency::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
            },
            true,
        },
        HasDependenciesTestParam{
            "ConfigWithNestedFields",
            ::intrinsic_proto::assets::dependencies::testing::WithNestedFields::
                descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
            },
            true,
        },
        HasDependenciesTestParam{
            "ConfigWithMultipleDependencies",
            ::intrinsic_proto::assets::dependencies::testing::
                WithMultipleDependencies::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
            },
            true,
        },
        HasDependenciesTestParam{
            "ConfigWithUnannotatedDependency",
            ::intrinsic_proto::assets::dependencies::testing::
                WithUnannotatedDependency::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
            },
            true,
        },
        HasDependenciesTestParam{
            "ConfigWithIncorrectDependencyType",
            ::intrinsic_proto::assets::dependencies::testing::
                WithIncorrectMessageType::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
            },
            false,
        },
        HasDependenciesTestParam{
            "ConfigWithMultipleInterfaces",
            ::intrinsic_proto::assets::dependencies::testing::
                WithMultipleInterfaces::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
            },
            true,
        },
        HasDependenciesTestParam{
            "ConfigWithMapDependency",
            ::intrinsic_proto::assets::dependencies::testing::
                WithMapDependency::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
            },
            true,
        },
        HasDependenciesTestParam{
            "ConfigWithMapDependencyWithDependencyAnnotationCheck",
            ::intrinsic_proto::assets::dependencies::testing::
                WithMapDependency::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = true,
                .check_skill_annotations = false,
            },
            true,
        },
        HasDependenciesTestParam{
            "ConfigWithMapDependencyWithBothChecks",
            ::intrinsic_proto::assets::dependencies::testing::
                WithMapDependency::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = true,
                .check_skill_annotations = true,
            },
            false,
        },
        HasDependenciesTestParam{
            "ConfigWithMapDependencyWithSkillAnnotationsCheck",
            ::intrinsic_proto::assets::dependencies::testing::
                WithMapDependency::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = true,
            },
            false,
        },
        HasDependenciesTestParam{
            "ConfigWithOptionalDependency",
            ::intrinsic_proto::assets::dependencies::testing::
                WithOptionalDependency::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
            },
            true,
        },
        HasDependenciesTestParam{
            "ConfigWithRequiredDependency",
            ::intrinsic_proto::assets::dependencies::testing::
                WithRequiredDependency::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
            },
            true,
        },
        HasDependenciesTestParam{
            "ConfigWithAnyProto",
            ::intrinsic_proto::assets::dependencies::testing::WithAnyProto::
                descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
            },
            false,
        },
        HasDependenciesTestParam{
            "ConfigWithAnyProtoTreatAnyAsTrue",
            ::intrinsic_proto::assets::dependencies::testing::WithAnyProto::
                descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
                .treat_any_as_true = true,
            },
            true,
        },
        HasDependenciesTestParam{
            "ConfigWithListOfAnyProtoTreatAnyAsTrue",
            ::intrinsic_proto::assets::dependencies::testing::
                WithListOfAnyProto::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
                .treat_any_as_true = true,
            },
            true,
        },
        HasDependenciesTestParam{
            "ConfigWithMapOfAnyProtoTreatAnyAsTrue",
            ::intrinsic_proto::assets::dependencies::testing::
                WithMapOfAnyProto::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
                .treat_any_as_true = true,
            },
            true,
        },
        HasDependenciesTestParam{
            "SkillWithAnnotationsDependencyCheck",
            ::intrinsic_proto::assets::dependencies::testing::
                WithAlwaysProvideConnectionInfo::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = false,
                .check_skill_annotations = false,
            },
            true,
        },
        HasDependenciesTestParam{
            "SkillWithAnnotationsOnlyDependencyAnnotationCheck",
            ::intrinsic_proto::assets::dependencies::testing::
                WithAlwaysProvideConnectionInfo::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = true,
                .check_skill_annotations = false,
            },
            true,
        },
        HasDependenciesTestParam{
            "SkillWithAnnotationsSkillAnnotationCheck",
            ::intrinsic_proto::assets::dependencies::testing::
                WithAlwaysProvideConnectionInfo::descriptor(),
            ResolvedDepsIntrospectionOptions{
                .check_dependency_annotation = true,
                .check_skill_annotations = true,
            },
            true,
        }),
    [](const ::testing::TestParamInfo<HasDependenciesTestParam>& info) {
      return info.param.test_name;
    });

}  // namespace
}  // namespace intrinsic::assets::dependencies
