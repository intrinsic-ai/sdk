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

#include "intrinsic/assets/services/examples/versioned/versioned.h"

#include <cstdint>

#include "absl/log/log.h"
#include "absl/status/statusor.h"
#include "grpcpp/server_context.h"
#include "grpcpp/support/status.h"
#include "intrinsic/assets/services/examples/versioned/v1/versioned.pb.h"
#include "intrinsic/assets/services/examples/versioned/v2/versioned.pb.h"
#include "intrinsic/assets/services/examples/versioned/v3alpha/versioned.pb.h"
#include "intrinsic/util/status/status_macros_grpc.h"

namespace intrinsic::services {

absl::StatusOr<int64_t> VersionedServiceImpl::Echo(int64_t x) {
  LOG(INFO) << "Echoing " << x;
  return x;
}

grpc::Status VersionedServiceV1::Echo(
    grpc::ServerContext* context,
    const intrinsic_proto::services::v1::EchoRequest* request,
    intrinsic_proto::services::v1::EchoResponse* result) {
  INTR_ASSIGN_OR_RETURN_GRPC(uint32_t x,
                             versioned_service_impl_->Echo(request->x()));
  result->set_x(x);
  return grpc::Status::OK;
}

grpc::Status VersionedServiceV2::Echo(
    grpc::ServerContext* context,
    const intrinsic_proto::services::v2::EchoRequest* request,
    intrinsic_proto::services::v2::EchoResponse* result) {
  INTR_ASSIGN_OR_RETURN_GRPC(int32_t x,
                             versioned_service_impl_->Echo(request->x()));
  result->set_x(x);
  return grpc::Status::OK;
}

grpc::Status VersionedServiceV3alpha::Echo(
    grpc::ServerContext* context,
    const intrinsic_proto::services::v3alpha::EchoRequest* request,
    intrinsic_proto::services::v3alpha::EchoResponse* result) {
  INTR_ASSIGN_OR_RETURN_GRPC(int64_t x,
                             versioned_service_impl_->Echo(request->x()));
  result->set_x(x);
  return grpc::Status::OK;
}

}  // namespace intrinsic::services
