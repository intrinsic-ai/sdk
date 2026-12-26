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

import time
from unittest import mock

from absl.testing import absltest
from absl.testing import parameterized
import grpc

from intrinsic.assets.instances.client import asset_instances_client
from intrinsic.assets.proto import id_pb2
from intrinsic.assets.proto.v1 import asset_instances_pb2
from intrinsic.assets.proto.v1 import asset_instances_pb2_grpc


class _GrpcError(grpc.RpcError, grpc.Call):
  """Minimal gRPC error double supporting status code inspection."""

  def __init__(self, code: grpc.StatusCode):
    self._code = code

  def code(self) -> grpc.StatusCode:
    return self._code


class _FakeAssetInstancesStub:
  """In-memory stub double implementing AssetInstancesReaderStubProtocol."""

  def __init__(self, instances: list[asset_instances_pb2.AssetInstance]):
    self._instances = list(instances)

  def GetAssetInstance(
      self, request: asset_instances_pb2.GetAssetInstanceRequest
  ) -> asset_instances_pb2.AssetInstance:
    for instance in self._instances:
      if instance.name == request.name:
        return instance
    raise _GrpcError(grpc.StatusCode.NOT_FOUND)

  def ListAssetInstances(
      self, request: asset_instances_pb2.ListAssetInstancesRequest
  ) -> asset_instances_pb2.ListAssetInstancesResponse:
    return asset_instances_pb2.ListAssetInstancesResponse(
        asset_instances=self._instances
    )


class AssetInstancesClientTest(parameterized.TestCase):

  def setUp(self):
    super().setUp()
    self._stub = mock.create_autospec(
        asset_instances_client.AssetInstancesReaderStubProtocol, instance=True
    )
    self._client = asset_instances_client.AssetInstancesClient(self._stub)

  def test_connect_creates_reader_stub(self):
    channel = mock.MagicMock(spec=grpc.Channel)
    with mock.patch.object(
        asset_instances_pb2_grpc,
        'AssetInstancesReaderStub',
        return_value=self._stub,
    ) as mock_stub_cls:
      client = asset_instances_client.AssetInstancesClient.connect(channel)

    mock_stub_cls.assert_called_once_with(channel)
    self.assertIs(client._stub, self._stub)

  def test_connect_returns_subclass_instance(self):
    class _SubclassClient(asset_instances_client.AssetInstancesClient):
      pass

    channel = mock.MagicMock(spec=grpc.Channel)
    with mock.patch.object(
        asset_instances_pb2_grpc,
        'AssetInstancesReaderStub',
        return_value=self._stub,
    ):
      client = _SubclassClient.connect(channel)

    self.assertIsInstance(client, _SubclassClient)

  def test_works_with_fake_stub(self):
    instance = asset_instances_pb2.AssetInstance(
        name='my_camera', asset='ai.intrinsic.camera'
    )
    client = asset_instances_client.AssetInstancesClient(
        _FakeAssetInstancesStub([instance])
    )

    self.assertEqual(client.get_asset_instance('my_camera'), instance)
    self.assertEqual(client.list_all_asset_instances(), [instance])

  def test_client_autospec_preserves_public_signatures(self):
    mock_client = mock.create_autospec(
        asset_instances_client.AssetInstancesClient, instance=True
    )
    mock_client.get_asset_instance(
        'my_camera', view=asset_instances_pb2.ASSET_INSTANCE_VIEW_BASIC
    )
    mock_client.list_all_asset_instances(
        strict_filters=[], view=asset_instances_pb2.ASSET_INSTANCE_VIEW_DETAIL
    )

    with self.assertRaises(TypeError):
      mock_client.get_asset_instance(
          'my_camera', asset_instances_pb2.ASSET_INSTANCE_VIEW_BASIC
      )
    with self.assertRaises(TypeError):
      mock_client.list_all_asset_instances([])

  @parameterized.named_parameters(
      ('default_view', None, asset_instances_pb2.ASSET_INSTANCE_VIEW_DETAIL),
      (
          'basic_view',
          asset_instances_pb2.ASSET_INSTANCE_VIEW_BASIC,
          asset_instances_pb2.ASSET_INSTANCE_VIEW_BASIC,
      ),
  )
  def test_get_asset_instance(self, view, expected_view):
    instance = asset_instances_pb2.AssetInstance(
        name='my_camera', asset='ai.intrinsic.camera'
    )
    self._stub.GetAssetInstance.return_value = instance

    kwargs = {} if view is None else {'view': view}
    result = self._client.get_asset_instance('my_camera', **kwargs)

    self.assertEqual(result, instance)
    self._stub.GetAssetInstance.assert_called_once_with(
        asset_instances_pb2.GetAssetInstanceRequest(
            name='my_camera', view=expected_view
        )
    )

  @mock.patch.object(time, 'sleep')
  def test_get_asset_instance_retries_on_unavailable(self, _):
    instance = asset_instances_pb2.AssetInstance(
        name='my_camera', asset='ai.intrinsic.camera'
    )
    self._stub.GetAssetInstance.side_effect = [
        _GrpcError(grpc.StatusCode.UNAVAILABLE),
        instance,
    ]

    result = self._client.get_asset_instance('my_camera')

    self.assertEqual(result, instance)
    self.assertEqual(self._stub.GetAssetInstance.call_count, 2)

  def test_get_asset_instance_propagates_non_retryable_error(self):
    self._stub.GetAssetInstance.side_effect = _GrpcError(
        grpc.StatusCode.PERMISSION_DENIED
    )

    with self.assertRaises(grpc.RpcError) as cm:
      self._client.get_asset_instance('my_camera')

    self.assertEqual(cm.exception.code(), grpc.StatusCode.PERMISSION_DENIED)
    self.assertEqual(self._stub.GetAssetInstance.call_count, 1)

  @parameterized.named_parameters(
      (
          'defaults',
          {},
          asset_instances_pb2.ASSET_INSTANCE_VIEW_BASIC,
          [],
      ),
      (
          'with_filters_and_view',
          {
              'strict_filters': [
                  asset_instances_pb2.ListAssetInstancesRequest.Filter(
                      asset='ai.intrinsic.camera'
                  ),
                  asset_instances_pb2.ListAssetInstancesRequest.Filter(
                      id=id_pb2.Id(package='ai.intrinsic', name='robot')
                  ),
              ],
              'view': asset_instances_pb2.ASSET_INSTANCE_VIEW_DETAIL,
          },
          asset_instances_pb2.ASSET_INSTANCE_VIEW_DETAIL,
          [
              asset_instances_pb2.ListAssetInstancesRequest.Filter(
                  asset='ai.intrinsic.camera'
              ),
              asset_instances_pb2.ListAssetInstancesRequest.Filter(
                  id=id_pb2.Id(package='ai.intrinsic', name='robot')
              ),
          ],
      ),
  )
  def test_list_all_asset_instances(
      self, kwargs, expected_view, expected_filters
  ):
    camera_instance = asset_instances_pb2.AssetInstance(
        name='my_camera', asset='ai.intrinsic.camera'
    )
    robot_instance = asset_instances_pb2.AssetInstance(
        name='my_robot', asset='ai.intrinsic.robot'
    )
    self._stub.ListAssetInstances.side_effect = [
        asset_instances_pb2.ListAssetInstancesResponse(
            asset_instances=[camera_instance],
            next_page_token='the_next_page',
        ),
        asset_instances_pb2.ListAssetInstancesResponse(
            asset_instances=[robot_instance],
        ),
    ]

    result = self._client.list_all_asset_instances(**kwargs)

    self.assertEqual(result, [camera_instance, robot_instance])
    self._stub.ListAssetInstances.assert_has_calls([
        mock.call(
            asset_instances_pb2.ListAssetInstancesRequest(
                page_size=asset_instances_client._ASSET_INSTANCES_MAX_PAGE_SIZE,
                page_token='',
                view=expected_view,
                strict_filters=expected_filters,
            )
        ),
        mock.call(
            asset_instances_pb2.ListAssetInstancesRequest(
                page_size=asset_instances_client._ASSET_INSTANCES_MAX_PAGE_SIZE,
                page_token='the_next_page',
                view=expected_view,
                strict_filters=expected_filters,
            )
        ),
    ])

  @mock.patch.object(time, 'sleep')
  def test_list_all_asset_instances_retries_on_unavailable(self, _):
    instance = asset_instances_pb2.AssetInstance(
        name='my_camera', asset='ai.intrinsic.camera'
    )
    self._stub.ListAssetInstances.side_effect = [
        _GrpcError(grpc.StatusCode.UNAVAILABLE),
        asset_instances_pb2.ListAssetInstancesResponse(
            asset_instances=[instance]
        ),
    ]

    result = self._client.list_all_asset_instances()

    self.assertEqual(result, [instance])
    self.assertEqual(self._stub.ListAssetInstances.call_count, 2)

  def test_list_all_asset_instances_propagates_non_retryable_error(self):
    self._stub.ListAssetInstances.side_effect = _GrpcError(
        grpc.StatusCode.PERMISSION_DENIED
    )

    with self.assertRaises(grpc.RpcError) as cm:
      self._client.list_all_asset_instances()

    self.assertEqual(cm.exception.code(), grpc.StatusCode.PERMISSION_DENIED)
    self.assertEqual(self._stub.ListAssetInstances.call_count, 1)


if __name__ == '__main__':
  absltest.main()
