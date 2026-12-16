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

#ifndef INTRINSIC_ASSETS_SERVICES_EXAMPLES_VERSIONED_VERSIONED_H_
#define INTRINSIC_ASSETS_SERVICES_EXAMPLES_VERSIONED_VERSIONED_H_

#include "absl/status/statusor.h"
#include "grpcpp/server_context.h"
#include "grpcpp/support/status.h"
#include "intrinsic/assets/services/examples/versioned/v1/versioned.grpc.pb.h"
#include "intrinsic/assets/services/examples/versioned/v1/versioned.pb.h"
#include "intrinsic/assets/services/examples/versioned/v2/versioned.grpc.pb.h"
#include "intrinsic/assets/services/examples/versioned/v2/versioned.pb.h"
#include "intrinsic/assets/services/examples/versioned/v3alpha/versioned.grpc.pb.h"
#include "intrinsic/assets/services/examples/versioned/v3alpha/versioned.pb.h"

namespace intrinsic::services {

class VersionedServiceImpl {
 public:
  absl::StatusOr<int64_t> Echo(int64_t x);
};

class VersionedServiceV1
    : public intrinsic_proto::services::v1::VersionedService::Service {
 public:
  explicit VersionedServiceV1(VersionedServiceImpl* versioned_service_impl)
      : versioned_service_impl_(versioned_service_impl) {}

  grpc::Status Echo(
      grpc::ServerContext* context,
      const intrinsic_proto::services::v1::EchoRequest* request,
      intrinsic_proto::services::v1::EchoResponse* result) override;

 private:
  VersionedServiceImpl* versioned_service_impl_;
};

class VersionedServiceV2
    : public intrinsic_proto::services::v2::VersionedService::Service {
 public:
  explicit VersionedServiceV2(VersionedServiceImpl* versioned_service_impl)
      : versioned_service_impl_(versioned_service_impl) {}

  grpc::Status Echo(
      grpc::ServerContext* context,
      const intrinsic_proto::services::v2::EchoRequest* request,
      intrinsic_proto::services::v2::EchoResponse* result) override;

 private:
  VersionedServiceImpl* versioned_service_impl_;
};

class VersionedServiceV3alpha
    : public intrinsic_proto::services::v3alpha::VersionedService::Service {
 public:
  explicit VersionedServiceV3alpha(VersionedServiceImpl* versioned_service_impl)
      : versioned_service_impl_(versioned_service_impl) {}

  grpc::Status Echo(
      grpc::ServerContext* context,
      const intrinsic_proto::services::v3alpha::EchoRequest* request,
      intrinsic_proto::services::v3alpha::EchoResponse* result) override;

 private:
  VersionedServiceImpl* versioned_service_impl_;
};
}  // namespace intrinsic::services

#endif  // INTRINSIC_ASSETS_SERVICES_EXAMPLES_VERSIONED_VERSIONED_H_
