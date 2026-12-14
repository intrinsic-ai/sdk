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

"""Tests for the Asset dependencies utility functions."""

import dataclasses
from typing import cast

from absl.testing import absltest
from absl.testing import parameterized
from google.protobuf import any_pb2
from google.protobuf import descriptor_pb2
from google.protobuf import empty_pb2
import grpc
from grpc.framework.foundation import logging_pool

from intrinsic.assets.data import fake_data_assets
from intrinsic.assets.data.proto.v1 import data_asset_pb2
from intrinsic.assets.dependencies import utils
from intrinsic.assets.instances.connect.testing import test_service_pb2
from intrinsic.assets.instances.connect.testing import test_service_pb2_grpc
from intrinsic.assets.proto import asset_type_pb2
from intrinsic.assets.proto import id_pb2
from intrinsic.assets.proto import metadata_pb2
from intrinsic.assets.proto.v1 import grpc_connection_pb2
from intrinsic.assets.proto.v1 import resolved_dependency_pb2


def _make_empty_data_asset(
    name: str = "data_asset",
) -> data_asset_pb2.DataAsset:
  payload = empty_pb2.Empty()
  payload_any = any_pb2.Any()
  payload_any.Pack(payload)

  return data_asset_pb2.DataAsset(
      data=payload_any,
      file_descriptor_set=descriptor_pb2.FileDescriptorSet(),
      metadata=metadata_pb2.Metadata(
          asset_type=asset_type_pb2.AssetType.ASSET_TYPE_DATA,
          id_version=id_pb2.IdVersion(
              id=id_pb2.Id(package="ai.intrinsic", name=name),
              version="0.0.1",
          ),
      ),
  )


@dataclasses.dataclass(frozen=True)
class ConnectTestCase:
  desc: str
  dep: resolved_dependency_pb2.ResolvedDependency
  iface: str
  want_metadata: dict[str, list[str]] | None = None
  want_error: type[BaseException] | None = None
  want_error_message_regex: str | None = None


@dataclasses.dataclass(frozen=True)
class GetGrpcConnectionTestCase:
  desc: str
  dep: resolved_dependency_pb2.ResolvedDependency
  iface: str
  want_connection: grpc_connection_pb2.GrpcConnection | None = None
  want_error: type[BaseException] | None = None
  want_error_message_regex: str | None = None


@dataclasses.dataclass(frozen=True)
class GetDataPayloadTestCase:
  desc: str
  dep: resolved_dependency_pb2.ResolvedDependency
  iface: str
  want_payload: any_pb2.Any | None = None
  want_error: type[BaseException] | None = None
  want_error_message_regex: str | None = None


_CONNECT_TEST_CASES = [
    ConnectTestCase(
        desc="success",
        dep=resolved_dependency_pb2.ResolvedDependency(
            interfaces={
                "grpc://intrinsic_proto.assets.testing.TestService": resolved_dependency_pb2.ResolvedDependency.Interface(
                    grpc=resolved_dependency_pb2.ResolvedDependency.Interface.Grpc(
                        connection=grpc_connection_pb2.GrpcConnection(
                            address="localhost:12345",
                            metadata=[
                                grpc_connection_pb2.GrpcConnection.Metadata(
                                    key="test_key",
                                    value="test_value1",
                                ),
                                grpc_connection_pb2.GrpcConnection.Metadata(
                                    key="test_key",
                                    value="test_value2",
                                ),
                            ],
                        )
                    )
                ),
            },
        ),
        iface="grpc://intrinsic_proto.assets.testing.TestService",
        want_metadata={
            "test_key": ["test_value1", "test_value2"],
        },
    ),
    ConnectTestCase(
        desc="no interfaces",
        dep=resolved_dependency_pb2.ResolvedDependency(),
        iface="grpc://intrinsic_proto.assets.testing.TestService",
        want_error=utils.MissingInterfaceError,
    ),
    ConnectTestCase(
        desc="wrong interface type",
        dep=resolved_dependency_pb2.ResolvedDependency(
            interfaces={
                "data://google.protobuf.Empty": resolved_dependency_pb2.ResolvedDependency.Interface(
                    data=resolved_dependency_pb2.ResolvedDependency.Interface.Data(
                        id=id_pb2.Id(package="ai.intrinsic", name="data_asset"),
                    ),
                ),
            },
        ),
        iface="grpc://intrinsic_proto.assets.testing.TestService",
        want_error=utils.MissingInterfaceError,
        want_error_message_regex="got interfaces: data://google.protobuf.Empty",
    ),
    ConnectTestCase(
        desc="not a gRPC connection",
        dep=resolved_dependency_pb2.ResolvedDependency(
            interfaces={
                "data://google.protobuf.Empty": resolved_dependency_pb2.ResolvedDependency.Interface(
                    data=resolved_dependency_pb2.ResolvedDependency.Interface.Data(
                        id=id_pb2.Id(package="ai.intrinsic", name="data_asset"),
                    ),
                ),
            },
        ),
        iface="data://google.protobuf.Empty",
        want_error=utils.NotGRPCError,
    ),
]



_GET_GRPC_CONNECTION_TEST_CASES = [
    GetGrpcConnectionTestCase(
        desc="success",
        dep=resolved_dependency_pb2.ResolvedDependency(
            interfaces={
                "grpc://intrinsic_proto.assets.testing.TestService": resolved_dependency_pb2.ResolvedDependency.Interface(
                    grpc=resolved_dependency_pb2.ResolvedDependency.Interface.Grpc(
                        connection=grpc_connection_pb2.GrpcConnection(
                            address="localhost:12345",
                            metadata=[
                                grpc_connection_pb2.GrpcConnection.Metadata(
                                    key="test_key",
                                    value="test_value1",
                                ),
                                grpc_connection_pb2.GrpcConnection.Metadata(
                                    key="test_key",
                                    value="test_value2",
                                ),
                            ],
                        )
                    )
                ),
            },
        ),
        iface="grpc://intrinsic_proto.assets.testing.TestService",
        want_connection=grpc_connection_pb2.GrpcConnection(
            address="localhost:12345",
            metadata=[
                grpc_connection_pb2.GrpcConnection.Metadata(
                    key="test_key",
                    value="test_value1",
                ),
                grpc_connection_pb2.GrpcConnection.Metadata(
                    key="test_key",
                    value="test_value2",
                ),
            ],
        ),
    ),
    GetGrpcConnectionTestCase(
        desc="no interfaces",
        dep=resolved_dependency_pb2.ResolvedDependency(),
        iface="grpc://intrinsic_proto.assets.testing.TestService",
        want_error=utils.MissingInterfaceError,
        want_error_message_regex="no interfaces provided",
    ),
    GetGrpcConnectionTestCase(
        desc="missing interface",
        dep=resolved_dependency_pb2.ResolvedDependency(
            interfaces={
                "data://google.protobuf.Empty": resolved_dependency_pb2.ResolvedDependency.Interface(
                    data=resolved_dependency_pb2.ResolvedDependency.Interface.Data(
                        id=id_pb2.Id(package="ai.intrinsic", name="data_asset"),
                    ),
                ),
            },
        ),
        iface="grpc://intrinsic_proto.assets.testing.TestService",
        want_error=utils.MissingInterfaceError,
        want_error_message_regex="got interfaces: data://google.protobuf.Empty",
    ),
    GetGrpcConnectionTestCase(
        desc="not a gRPC interface",
        dep=resolved_dependency_pb2.ResolvedDependency(
            interfaces={
                "data://google.protobuf.Empty": resolved_dependency_pb2.ResolvedDependency.Interface(
                    data=resolved_dependency_pb2.ResolvedDependency.Interface.Data(
                        id=id_pb2.Id(package="ai.intrinsic", name="data_asset"),
                    ),
                ),
            },
        ),
        iface="data://google.protobuf.Empty",
        want_error=utils.NotGRPCError,
        want_error_message_regex="is not gRPC",
    ),
    GetGrpcConnectionTestCase(
        desc="missing connection",
        dep=resolved_dependency_pb2.ResolvedDependency(
            interfaces={
                "grpc://intrinsic_proto.assets.testing.TestService": resolved_dependency_pb2.ResolvedDependency.Interface(
                    grpc=resolved_dependency_pb2.ResolvedDependency.Interface.Grpc()
                ),
            },
        ),
        iface="grpc://intrinsic_proto.assets.testing.TestService",
        want_error=utils.NotGRPCError,
        want_error_message_regex="no connection information",
    ),
]


_GET_DATA_PAYLOAD_TEST_CASES = [
    GetDataPayloadTestCase(
        desc="success",
        dep=resolved_dependency_pb2.ResolvedDependency(
            interfaces={
                "data://google.protobuf.Empty": resolved_dependency_pb2.ResolvedDependency.Interface(
                    data=resolved_dependency_pb2.ResolvedDependency.Interface.Data(
                        id=id_pb2.Id(package="ai.intrinsic", name="data_asset"),
                    ),
                ),
            },
        ),
        iface="data://google.protobuf.Empty",
        want_payload=_make_empty_data_asset().data,
    ),
    GetDataPayloadTestCase(
        desc="no interfaces",
        dep=resolved_dependency_pb2.ResolvedDependency(),
        iface="data://google.protobuf.Empty",
        want_error=utils.MissingInterfaceError,
        want_error_message_regex="no interfaces provided",
    ),
    GetDataPayloadTestCase(
        desc="wrong interface type",
        dep=resolved_dependency_pb2.ResolvedDependency(
            interfaces={
                "grpc://intrinsic_proto.assets.testing.TestService": resolved_dependency_pb2.ResolvedDependency.Interface(
                    grpc=resolved_dependency_pb2.ResolvedDependency.Interface.Grpc(
                        connection=grpc_connection_pb2.GrpcConnection(
                            address="localhost:12345",
                        )
                    )
                ),
            },
        ),
        iface="data://google.protobuf.Empty",
        want_error=utils.MissingInterfaceError,
        want_error_message_regex=(
            "got interfaces: grpc://intrinsic_proto.assets.testing.TestService"
        ),
    ),
    GetDataPayloadTestCase(
        desc="not data",
        dep=resolved_dependency_pb2.ResolvedDependency(
            interfaces={
                "grpc://intrinsic_proto.assets.testing.TestService": resolved_dependency_pb2.ResolvedDependency.Interface(
                    grpc=resolved_dependency_pb2.ResolvedDependency.Interface.Grpc(
                        connection=grpc_connection_pb2.GrpcConnection(
                            address="localhost:12345",
                        )
                    )
                ),
            },
        ),
        iface="grpc://intrinsic_proto.assets.testing.TestService",
        want_error=utils.NotDataError,
    ),
]


class TestService(test_service_pb2_grpc.TestServiceServicer):

  def Test(
      self,
      request: test_service_pb2.TestRequest,
      context: grpc.ServicerContext,
  ) -> test_service_pb2.TestResponse:
    response = test_service_pb2.TestResponse(
        context_metadata={},
    )
    for k, vs in context.invocation_metadata():
      response.context_metadata[k].values.append(vs)
    return response


class UtilsTest(parameterized.TestCase):

  @parameterized.parameters(*_CONNECT_TEST_CASES)
  def test_connect(self, tc: ConnectTestCase):
    if tc.want_error is not None:
      with self.assertRaisesRegex(tc.want_error, tc.want_error_message_regex):
        utils.connect(tc.dep, tc.iface)
    else:
      server = grpc.server(
          logging_pool.pool(max_workers=1),
          options=[("grpc.max_receive_message_length", -1)],
      )
      test_service_pb2_grpc.add_TestServiceServicer_to_server(
          TestService(), server
      )
      server.add_insecure_port(
          tc.dep.interfaces[tc.iface].grpc.connection.address
      )
      server.start()

      channel = utils.connect(tc.dep, tc.iface)
      stub = test_service_pb2_grpc.TestServiceStub(channel)
      response = stub.Test(test_service_pb2.TestRequest())
      channel.close()
      server.stop(None)
      for k, vs in cast(dict[str, list[str]], tc.want_metadata).items():
        self.assertIn(k, response.context_metadata)
        self.assertCountEqual(vs, response.context_metadata[k].values)

  def test_connect_many_shares_channels_with_same_address_and_headers(self):
    from unittest import mock

    dep = resolved_dependency_pb2.ResolvedDependency(
        interfaces={
            "grpc://intrinsic_proto.assets.testing.TestService1": resolved_dependency_pb2.ResolvedDependency.Interface(
                grpc=resolved_dependency_pb2.ResolvedDependency.Interface.Grpc(
                    connection=grpc_connection_pb2.GrpcConnection(
                        address="localhost:12345",
                        metadata=[
                            grpc_connection_pb2.GrpcConnection.Metadata(
                                key="key_a", value="val1"
                            ),
                            grpc_connection_pb2.GrpcConnection.Metadata(
                                key="key_b", value="val2"
                            ),
                            grpc_connection_pb2.GrpcConnection.Metadata(
                                key="key_a", value="val3"
                            ),
                        ],
                    )
                )
            ),
            # Same per-key values in a different key order shares the channel.
            "grpc://intrinsic_proto.assets.testing.TestService2": resolved_dependency_pb2.ResolvedDependency.Interface(
                grpc=resolved_dependency_pb2.ResolvedDependency.Interface.Grpc(
                    connection=grpc_connection_pb2.GrpcConnection(
                        address="localhost:12345",
                        metadata=[
                            grpc_connection_pb2.GrpcConnection.Metadata(
                                key="key_b", value="val2"
                            ),
                            grpc_connection_pb2.GrpcConnection.Metadata(
                                key="key_a", value="val1"
                            ),
                            grpc_connection_pb2.GrpcConnection.Metadata(
                                key="key_a", value="val3"
                            ),
                        ],
                    )
                )
            ),
            # Reversing values for duplicate key_a should not share the channel.
            "grpc://intrinsic_proto.assets.testing.TestService3": resolved_dependency_pb2.ResolvedDependency.Interface(
                grpc=resolved_dependency_pb2.ResolvedDependency.Interface.Grpc(
                    connection=grpc_connection_pb2.GrpcConnection(
                        address="localhost:12345",
                        metadata=[
                            grpc_connection_pb2.GrpcConnection.Metadata(
                                key="key_a", value="val3"
                            ),
                            grpc_connection_pb2.GrpcConnection.Metadata(
                                key="key_a", value="val1"
                            ),
                            grpc_connection_pb2.GrpcConnection.Metadata(
                                key="key_b", value="val2"
                            ),
                        ],
                    )
                )
            ),
            # A different header value should not share the channel.
            "grpc://intrinsic_proto.assets.testing.TestService4": resolved_dependency_pb2.ResolvedDependency.Interface(
                grpc=resolved_dependency_pb2.ResolvedDependency.Interface.Grpc(
                    connection=grpc_connection_pb2.GrpcConnection(
                        address="localhost:12345",
                        metadata=[
                            grpc_connection_pb2.GrpcConnection.Metadata(
                                key="key_a", value="different_value"
                            )
                        ],
                    )
                )
            ),
        }
    )

    with mock.patch(
        "intrinsic.assets.instances.connect.connect.connect",
        side_effect=lambda conn, opts: mock.Mock(),
    ) as mock_connect:
      channels = utils.connect_many(
          dep,
          [
              "grpc://intrinsic_proto.assets.testing.TestService1",
              "grpc://intrinsic_proto.assets.testing.TestService2",
              "grpc://intrinsic_proto.assets.testing.TestService3",
              "grpc://intrinsic_proto.assets.testing.TestService4",
          ],
      )

      self.assertLen(channels, 4)
      self.assertEqual(mock_connect.call_count, 3)
      self.assertIs(channels[0], channels[1])
      self.assertIsNot(channels[0], channels[2])
      self.assertIsNot(channels[0], channels[3])
      self.assertIsNot(channels[2], channels[3])

  def test_connect_many_raises_error_if_any_interface_fails(self):
    from unittest import mock

    dep = resolved_dependency_pb2.ResolvedDependency(
        interfaces={
            "grpc://intrinsic_proto.assets.testing.TestService1": resolved_dependency_pb2.ResolvedDependency.Interface(
                grpc=resolved_dependency_pb2.ResolvedDependency.Interface.Grpc(
                    connection=grpc_connection_pb2.GrpcConnection(
                        address="localhost:12345",
                    )
                )
            ),
            "data://google.protobuf.Empty": resolved_dependency_pb2.ResolvedDependency.Interface(
                data=resolved_dependency_pb2.ResolvedDependency.Interface.Data(
                    id=id_pb2.Id(package="ai.intrinsic", name="data_asset"),
                )
            ),
        }
    )

    with mock.patch(
        "intrinsic.assets.instances.connect.connect.connect"
    ) as mock_connect:
      with self.assertRaises(utils.MissingInterfaceError):
        utils.connect_many(
            dep,
            [
                "grpc://intrinsic_proto.assets.testing.TestService1",
                "grpc://intrinsic_proto.assets.testing.Missing",
            ],
        )
      mock_connect.assert_not_called()

      with self.assertRaises(utils.NotGRPCError):
        utils.connect_many(
            dep,
            [
                "grpc://intrinsic_proto.assets.testing.TestService1",
                "data://google.protobuf.Empty",
            ],
        )
      mock_connect.assert_not_called()

  @parameterized.parameters(*_GET_GRPC_CONNECTION_TEST_CASES)
  def test_get_grpc_connection(self, tc: GetGrpcConnectionTestCase):
    if tc.want_error is not None:
      with self.assertRaisesRegex(tc.want_error, tc.want_error_message_regex):
        utils._get_grpc_connection(dep=tc.dep, iface=tc.iface)
    else:
      got_connection = utils._get_grpc_connection(dep=tc.dep, iface=tc.iface)
      self.assertEqual(got_connection, tc.want_connection, msg=tc.desc)

  @parameterized.parameters(*_GET_DATA_PAYLOAD_TEST_CASES)
  def test_get_data_payload(self, tc: GetDataPayloadTestCase):
    stub, cleanup = fake_data_assets.FakeDataAssetsService.start_server(
        [_make_empty_data_asset()]
    )

    try:
      if tc.want_error is not None:
        with self.assertRaisesRegex(tc.want_error, tc.want_error_message_regex):
          utils.get_data_payload(
              dep=tc.dep, iface=tc.iface, data_assets_client=stub
          )
      else:
        got_payload = utils.get_data_payload(
            dep=tc.dep, iface=tc.iface, data_assets_client=stub
        )
        self.assertEqual(got_payload, tc.want_payload, msg=tc.desc)
    finally:
      cleanup()


if __name__ == "__main__":
  absltest.main()
