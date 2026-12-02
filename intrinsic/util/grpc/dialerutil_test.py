# Copyright 2026 Intrinsic Innovation LLC
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     https://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

"""Tests for dialerutil."""

from unittest import mock

from absl.testing import absltest
import grpc

from intrinsic.util.grpc import auth
from intrinsic.util.grpc import dialerutil


class DialerutilTest(absltest.TestCase):

  @mock.patch.object(dialerutil, "_create_channel")
  def test_create_channel_from_org(self, mock_create_channel: mock.MagicMock):
    mock_create_channel.return_value = grpc.insecure_channel("localhost:1234")
    org_info = auth.OrgInfo(organization="test-org", project="test-project")
    channel = dialerutil.create_channel_from_org(org_info=org_info)
    mock_create_channel.assert_called_with(
        org_info=org_info,
        grpc_options=None,
    )
    self.assertIsInstance(channel, grpc.Channel)

  @mock.patch.object(dialerutil, "_create_channel")
  @mock.patch.object(dialerutil, "_get_cluster_from_solution")
  def test_create_channel_from_org_and_solution(
      self,
      mock_get_cluster_from_solution: mock.MagicMock,
      mock_create_channel: mock.MagicMock,
  ):
    mock_get_cluster_from_solution.return_value = "test-cluster"
    mock_create_channel.return_value = grpc.insecure_channel("localhost:1234")

    dialerutil.create_channel_from_solution(
        org_info=auth.OrgInfo(organization="test-org", project="test-project"),
        solution="test-solution",
    )

    mock_get_cluster_from_solution.assert_called_with(
        auth.OrgInfo(organization="test-org", project="test-project"),
        "test-solution",
        None,
    )
    mock_create_channel.assert_called_with(
        org_info=auth.OrgInfo(organization="test-org", project="test-project"),
        cluster="test-cluster",
        grpc_options=None,
    )

  @mock.patch.object(auth, "get_configuration", autospec=True)
  def test_dial_channel_opens_grpc_connection(self, mock_get_configuration):
    mock_get_configuration.return_value = auth.ProjectConfiguration(
        name="test-project",
        tokens={"default": auth.ProjectToken("test-token", None)},
    )
    channel = dialerutil.create_channel_from_cluster(
        org_info=auth.OrgInfo(organization="test-org", project="test-project"),
        cluster="test-cluster",
    )
    self.assertIsInstance(channel, grpc.Channel)

  @mock.patch.object(grpc, "secure_channel", autospec=True)
  @mock.patch.object(auth, "get_id_token_credentials", autospec=True)
  def test_dial_channel_passes_org_info_environment(
      self, mock_get_id_token_credentials, mock_secure_channel
  ):
    mock_get_id_token_credentials.return_value = auth.APIKeyTokenSource(
        api_key="dev-key", portal_domain="flowstate-dev.intrinsic.ai"
    )
    dialerutil.create_channel_from_cluster(
        org_info=auth.OrgInfo(
            organization="test-org", project="dev-project", environment="dev"
        ),
        cluster="test-cluster",
    )
    mock_get_id_token_credentials.assert_called_once_with(
        "dev-project", env="dev"
    )
    self.assertTrue(mock_secure_channel.called)

  @mock.patch.object(grpc, "secure_channel", autospec=True)
  @mock.patch.object(grpc, "metadata_call_credentials", autospec=True)
  @mock.patch.object(auth, "parse_info_from_string", autospec=True)
  def test_create_channel_from_token(
      self,
      mock_parse_info_from_string: mock.MagicMock,
      mock_metadata_call_credentials: mock.MagicMock,
      mock_secure_channel: mock.MagicMock,
  ):
    # pylint: disable=protected-access
    mock_parse_info_from_string.return_value = auth.OrgInfo(
        organization="test-org", project="test-project"
    )
    mock_metadata_call_credentials.return_value = mock.MagicMock()

    dialerutil.create_channel_from_token(
        auth_token="test-auth-token",
        org="test-org",
        cluster="test-cluster",
    )

    mock_parse_info_from_string.assert_called_with("test-org")
    self.assertTrue(
        any(
            isinstance(c.args[0], getattr(dialerutil, "_AuthProxy"))
            for c in mock_metadata_call_credentials.call_args_list
        ),
        "grpc.metadata_call_credentials was not called with _AuthProxy",
    )
    self.assertTrue(mock_secure_channel.called)

  @mock.patch.object(grpc, "secure_channel", autospec=True)
  @mock.patch.object(grpc, "metadata_call_credentials", autospec=True)
  @mock.patch.object(auth, "parse_info_from_string", autospec=True)
  def test_create_channel_from_token_with_no_cluster(
      self,
      mock_parse_info_from_string: mock.MagicMock,
      mock_metadata_call_credentials: mock.MagicMock,
      mock_secure_channel: mock.MagicMock,
  ):
    # pylint: disable=protected-access
    mock_parse_info_from_string.return_value = auth.OrgInfo(
        organization="test-org", project="test-project"
    )
    mock_metadata_call_credentials.return_value = mock.MagicMock()

    dialerutil.create_channel_from_token(
        auth_token="test-auth-token",
        org="test-org",
        cluster=None,
    )

    mock_parse_info_from_string.assert_called_with("test-org")
    self.assertTrue(
        any(
            isinstance(c.args[0], dialerutil._AuthProxy)
            for c in mock_metadata_call_credentials.call_args_list
        ),
        "grpc.metadata_call_credentials was not called with _AuthProxy",
    )
    self.assertFalse(
        any(
            isinstance(c.args[0], dialerutil._ServerName)
            for c in mock_metadata_call_credentials.call_args_list
        ),
        "grpc.metadata_call_credentials was called with _ServerName when"
        " cluster is None",
    )
    self.assertTrue(mock_secure_channel.called)

  def test_auth_proxy_dynamic_token(self):
    current_token = "token1"
    proxy = getattr(dialerutil, "_AuthProxy")(lambda: current_token)

    # First call with token1
    callback1 = mock.MagicMock()
    proxy(None, callback1)
    callback1.assert_called_once_with((("cookie", "auth-proxy=token1"),), None)

    # Mutate token without recreating proxy
    current_token = "token2"
    callback2 = mock.MagicMock()
    proxy(None, callback2)
    callback2.assert_called_once_with((("cookie", "auth-proxy=token2"),), None)

    # Mutate to None
    current_token = None
    callback3 = mock.MagicMock()
    proxy(None, callback3)
    callback3.assert_called_once_with((), None)


if __name__ == "__main__":
  absltest.main()
