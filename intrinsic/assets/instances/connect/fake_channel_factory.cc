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

#include "intrinsic/assets/instances/connect/fake_channel_factory.h"

#include <memory>
#include <string>
#include <utility>

#include "absl/container/flat_hash_map.h"
#include "absl/log/check.h"
#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "absl/strings/str_cat.h"
#include "grpcpp/channel.h"
#include "intrinsic/assets/proto/v1/grpc_connection.pb.h"

namespace intrinsic::assets::instances::connect {

FakeChannelFactory::FakeChannelFactory(
    absl::StatusOr<std::shared_ptr<grpc::Channel>> channel_or_error)
    : default_channel_or_error_(std::move(channel_or_error)) {
  if (default_channel_or_error_->ok()) {
    CHECK(**default_channel_or_error_ != nullptr) << "Channel is not set!";
  }
}

FakeChannelFactory::FakeChannelFactory(
    absl::flat_hash_map<std::string,
                        absl::StatusOr<std::shared_ptr<grpc::Channel>>>
        channels_by_address)
    : channels_by_address_(std::move(channels_by_address)) {
  for (const auto& [address, channel_or_error] : channels_by_address_) {
    if (channel_or_error.ok()) {
      CHECK(*channel_or_error != nullptr)
          << "Channel is not set for address: " << address;
    }
  }
}

absl::StatusOr<std::shared_ptr<grpc::Channel>> FakeChannelFactory::Connect(
    const intrinsic_proto::assets::v1::GrpcConnection& connection) const {
  if (default_channel_or_error_.has_value()) {
    return *default_channel_or_error_;
  }
  const auto it = channels_by_address_.find(connection.address());
  if (it == channels_by_address_.end()) {
    return absl::NotFoundError(
        absl::StrCat("Address not configured in FakeChannelFactory: ",
                     connection.address()));
  }
  return it->second;
}

}  // namespace intrinsic::assets::instances::connect
