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

#include "intrinsic/simulation/gazebo/gz_transport_env.h"

#include <gtest/gtest.h>

#include <cstdlib>
#include <optional>
#include <string>
#include <utility>
#include <vector>

#include "absl/flags/flag.h"
#include "intrinsic/platform/pubsub/zenoh_util/zenoh_config.h"

namespace intrinsic::simulation {
namespace {

constexpr char kExpectedLocalOverride[] =
    "scouting/multicast/interface=\"127.0.0.1\";"
    "listen/endpoints=[\"tcp/127.0.0.1:0\"];"
    "transport/shared_memory/enabled=false";

std::optional<std::string> GetEnvOpt(const char* name) {
  const char* val = std::getenv(name);
  if (val == nullptr) {
    return std::nullopt;
  }
  return std::string(val);
}

class GzTransportEnvTest : public ::testing::Test {
 protected:
  static constexpr const char* kManagedEnvVars[] = {
      "GZ_TRANSPORT_IMPLEMENTATION",
      "GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE",
      "ZENOH_CONFIG",
      "KUBERNETES_SERVICE_HOST",
      "TEST_TMPDIR",
      "PORTSERVER_ADDRESS",
  };

  void SetUp() override {
    orig_zenoh_router_ = absl::GetFlag(FLAGS_zenoh_router);
    absl::SetFlag(&FLAGS_zenoh_router, "");
    for (const char* name : kManagedEnvVars) {
      orig_env_.push_back({name, GetEnvOpt(name)});
      unsetenv(name);
    }
  }

  void TearDown() override {
    absl::SetFlag(&FLAGS_zenoh_router, orig_zenoh_router_);
    for (const auto& [name, value] : orig_env_) {
      if (value.has_value()) {
        setenv(name, value->c_str(), /*replace=*/1);
      } else {
        unsetenv(name);
      }
    }
  }

  std::string orig_zenoh_router_;
  std::vector<std::pair<const char*, std::optional<std::string>>> orig_env_;
};

TEST_F(GzTransportEnvTest, DefaultsToZeroMqWithoutZenohOverride) {
  setenv("KUBERNETES_SERVICE_HOST", "10.0.0.1", /*replace=*/1);

  InitGzTransportEnvironment();

  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_IMPLEMENTATION"), "zeromq");
  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE"), std::nullopt);
}

TEST_F(GzTransportEnvTest, EmptyImplementationDefaultsToZeroMq) {
  setenv("GZ_TRANSPORT_IMPLEMENTATION", "", /*replace=*/1);
  setenv("TEST_TMPDIR", "/tmp/test", /*replace=*/1);

  InitGzTransportEnvironment();

  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_IMPLEMENTATION"), "zeromq");
  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE"), std::nullopt);
}

TEST_F(GzTransportEnvTest, ZenohLocalDefaultsToLoopbackAndDisablesShm) {
  setenv("GZ_TRANSPORT_IMPLEMENTATION", "zenoh", /*replace=*/1);

  InitGzTransportEnvironment();

  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_IMPLEMENTATION"), "zenoh");
  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE"),
            kExpectedLocalOverride);
}

TEST_F(GzTransportEnvTest, ZenohTestRunnerSetsLoopbackAndDisablesShm) {
  setenv("GZ_TRANSPORT_IMPLEMENTATION", "zenoh", /*replace=*/1);
  setenv("TEST_TMPDIR", "/tmp/test", /*replace=*/1);

  InitGzTransportEnvironment();

  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_IMPLEMENTATION"), "zenoh");
  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE"),
            kExpectedLocalOverride);
}

TEST_F(GzTransportEnvTest, ZenohTestRunnerTakesPrecedenceOverKubernetes) {
  setenv("GZ_TRANSPORT_IMPLEMENTATION", "zenoh", /*replace=*/1);
  setenv("TEST_TMPDIR", "/tmp/test", /*replace=*/1);
  setenv("KUBERNETES_SERVICE_HOST", "10.0.0.1", /*replace=*/1);

  InitGzTransportEnvironment();

  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE"),
            kExpectedLocalOverride);
}

TEST_F(GzTransportEnvTest, ZenohKubernetesUsesDefaultRouterClientMode) {
  setenv("GZ_TRANSPORT_IMPLEMENTATION", "zenoh", /*replace=*/1);
  setenv("KUBERNETES_SERVICE_HOST", "10.0.0.1", /*replace=*/1);

  InitGzTransportEnvironment();

  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_IMPLEMENTATION"), "zenoh");
  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE"),
            "mode=\"client\";connect/endpoints=[\"tcp/"
            "zenoh-router.app-intrinsic-base.svc.cluster.local:7447\"];"
            "connect/timeout_ms=10000;scouting/multicast/enabled=false;"
            "transport/shared_memory/enabled=false");
}

TEST_F(GzTransportEnvTest, ZenohKubernetesUsesZenohRouterFlag) {
  setenv("GZ_TRANSPORT_IMPLEMENTATION", "zenoh", /*replace=*/1);
  setenv("KUBERNETES_SERVICE_HOST", "10.0.0.1", /*replace=*/1);
  absl::SetFlag(&FLAGS_zenoh_router, "tcp/custom-router:7447");

  InitGzTransportEnvironment();

  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE"),
            "mode=\"client\";connect/endpoints=[\"tcp/custom-router:7447\"];"
            "connect/timeout_ms=10000;scouting/multicast/enabled=false;"
            "transport/shared_memory/enabled=false");
}

TEST_F(GzTransportEnvTest, PreferredZenohSelectsZenohWhenEnvUnset) {
  setenv("KUBERNETES_SERVICE_HOST", "10.0.0.1", /*replace=*/1);

  InitGzTransportEnvironment("zenoh");

  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_IMPLEMENTATION"), "zenoh");
  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE"),
            "mode=\"client\";connect/endpoints=[\"tcp/"
            "zenoh-router.app-intrinsic-base.svc.cluster.local:7447\"];"
            "connect/timeout_ms=10000;scouting/multicast/enabled=false;"
            "transport/shared_memory/enabled=false");
}

TEST_F(GzTransportEnvTest, PreferredZeroMqSkipsZenohConfigOverride) {
  setenv("KUBERNETES_SERVICE_HOST", "10.0.0.1", /*replace=*/1);

  InitGzTransportEnvironment("zeromq");

  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_IMPLEMENTATION"), "zeromq");
  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE"), std::nullopt);
}

TEST_F(GzTransportEnvTest, ExistingEnvTakesPrecedenceOverPreferredImpl) {
  setenv("KUBERNETES_SERVICE_HOST", "10.0.0.1", /*replace=*/1);
  setenv("GZ_TRANSPORT_IMPLEMENTATION", "zeromq", /*replace=*/1);

  InitGzTransportEnvironment("zenoh");

  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_IMPLEMENTATION"), "zeromq");
  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE"), std::nullopt);
}

TEST_F(GzTransportEnvTest, PreservesExistingZenohConfigOverride) {
  setenv("GZ_TRANSPORT_IMPLEMENTATION", "zenoh", /*replace=*/1);
  setenv("KUBERNETES_SERVICE_HOST", "10.0.0.1", /*replace=*/1);
  setenv("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE", "mode=\"peer\"", /*replace=*/1);

  InitGzTransportEnvironment();

  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_IMPLEMENTATION"), "zenoh");
  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE"), "mode=\"peer\"");
}

TEST_F(GzTransportEnvTest, EmptyConfigOverrideIsReplacedWithDefaults) {
  setenv("GZ_TRANSPORT_IMPLEMENTATION", "zenoh", /*replace=*/1);
  setenv("TEST_TMPDIR", "/tmp/test", /*replace=*/1);
  setenv("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE", "", /*replace=*/1);

  InitGzTransportEnvironment();

  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE"),
            kExpectedLocalOverride);
}

TEST_F(GzTransportEnvTest, ZenohConfigEnvVarPreservesUserConfig) {
  setenv("GZ_TRANSPORT_IMPLEMENTATION", "zenoh", /*replace=*/1);
  setenv("KUBERNETES_SERVICE_HOST", "10.0.0.1", /*replace=*/1);
  setenv("ZENOH_CONFIG", "/etc/zenoh/custom.json5", /*replace=*/1);

  InitGzTransportEnvironment();

  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_IMPLEMENTATION"), "zenoh");
  EXPECT_EQ(GetEnvOpt("GZ_TRANSPORT_ZENOH_CONFIG_OVERRIDE"), std::nullopt);
}

}  // namespace
}  // namespace intrinsic::simulation
