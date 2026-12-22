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

#ifndef INTRINSIC_ASSETS_INSTANCES_CONNECT_FAKE_CHANNEL_FACTORY_H_
#define INTRINSIC_ASSETS_INSTANCES_CONNECT_FAKE_CHANNEL_FACTORY_H_

#include <memory>
#include <optional>
#include <string>

#include "absl/container/flat_hash_map.h"
#include "absl/status/statusor.h"
#include "grpcpp/channel.h"
#include "intrinsic/assets/instances/connect/channel_factory.h"
#include "intrinsic/assets/proto/v1/grpc_connection.pb.h"

namespace intrinsic::assets::instances::connect {

// Test double for `ChannelFactory` that returns preconfigured channels or
// errors without making network connections.
class FakeChannelFactory : public ChannelFactory {
 public:
  // Creates a factory with no configured channels; every `Connect()` call
  // returns `NotFoundError`.
  FakeChannelFactory() = default;

  // Returns `channel_or_error` for every `Connect()` call.
  explicit FakeChannelFactory(
      absl::StatusOr<std::shared_ptr<grpc::Channel>> channel_or_error);

  // Maps `GrpcConnection::address()` values to channels (or errors). Returns
  // `NotFoundError` for addresses that are not in the map.
  explicit FakeChannelFactory(
      absl::flat_hash_map<std::string,
                          absl::StatusOr<std::shared_ptr<grpc::Channel>>>
          channels_by_address);

  absl::StatusOr<std::shared_ptr<grpc::Channel>> Connect(
      const intrinsic_proto::assets::v1::GrpcConnection& connection)
      const override;

 private:
  std::optional<absl::StatusOr<std::shared_ptr<grpc::Channel>>>
      default_channel_or_error_;
  absl::flat_hash_map<std::string,
                      absl::StatusOr<std::shared_ptr<grpc::Channel>>>
      channels_by_address_;
};

}  // namespace intrinsic::assets::instances::connect

#endif  // INTRINSIC_ASSETS_INSTANCES_CONNECT_FAKE_CHANNEL_FACTORY_H_
