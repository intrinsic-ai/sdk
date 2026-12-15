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

#include <gtest/gtest.h>

#include <cstdlib>

#include "gz/transport/Helpers.hh"
#include "gz/transport/Node.hh"
#include "internal/testing.h"
#include "intrinsic/simulation/gazebo/client/gazebo_client.h"
#include "intrinsic/simulation/gazebo/client/gazebo_client_test_env.h"
#include "intrinsic/simulation/gazebo/proto/v1/gazebo_service.pb.h"

namespace intrinsic {
namespace simulation {
namespace {

// Runs in its own test binary so gz-transport's process-wide NodeShared
// singleton starts uninitialized and negotiates Zenoh from GetIPResponse.
TEST(GazeboClientZenoh, NegotiatesZenohFromServerResponse) {
  unsetenv("GZ_TRANSPORT_IMPLEMENTATION");
  unsetenv("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE");

  GazeboClientTestEnv env("127.0.0.1",
                          intrinsic_proto::simulation::v1::GetIPResponse::
                              TRANSPORT_IMPLEMENTATION_ZENOH);

  ASSERT_OK_AND_ASSIGN(auto gazebo_client, env.CreateClient());
  EXPECT_EQ(gz::transport::getTransportImplementation(), "zenoh");
  EXPECT_TRUE(gazebo_client->Node().GlobalRelays().empty());
  EXPECT_FALSE(gazebo_client->Node().Options().Partition().empty());
}

}  // namespace
}  // namespace simulation
}  // namespace intrinsic
