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

"""Lightweight Python wrapper around the asset instances reader service."""

from __future__ import annotations

from collections.abc import Sequence
from typing import Protocol

import grpc

from intrinsic.assets.proto.v1 import asset_instances_pb2
from intrinsic.assets.proto.v1 import asset_instances_pb2_grpc
from intrinsic.util.grpc import error_handling

_ASSET_INSTANCES_MAX_PAGE_SIZE = 200


class AssetInstancesReaderStubProtocol(Protocol):
  """Minimal stub interface required by AssetInstancesClient.

  Matches `asset_instances_pb2_grpc.AssetInstancesReaderStub` (and
  `AssetInstancesStub`), while allowing `mock.create_autospec(...,
  instance=True)` and in-memory fake stubs without a gRPC channel.
  """

  def GetAssetInstance(
      self, request: asset_instances_pb2.GetAssetInstanceRequest
  ) -> asset_instances_pb2.AssetInstance:
    ...

  def ListAssetInstances(
      self, request: asset_instances_pb2.ListAssetInstancesRequest
  ) -> asset_instances_pb2.ListAssetInstancesResponse:
    ...


class AssetInstancesClient:
  """Client library for the AssetInstancesReader gRPC service."""

  _stub: AssetInstancesReaderStubProtocol

  def __init__(self, stub: AssetInstancesReaderStubProtocol):
    """Constructs a new AssetInstancesClient object.

    Args:
      stub: The gRPC stub or compatible fake implementing
        `AssetInstancesReaderStubProtocol`.
    """
    self._stub = stub

  @classmethod
  def connect(cls, grpc_channel: grpc.Channel) -> AssetInstancesClient:
    """Connects to a running AssetInstancesReader service.

    Args:
      grpc_channel: Channel to the AssetInstancesReader gRPC service.

    Returns:
      A newly created instance of `cls`.
    """
    stub = asset_instances_pb2_grpc.AssetInstancesReaderStub(grpc_channel)
    return cls(stub)

  def get_asset_instance(
      self,
      name: str,
      *,
      view: asset_instances_pb2.AssetInstanceView = (
          asset_instances_pb2.ASSET_INSTANCE_VIEW_DETAIL
      ),
  ) -> asset_instances_pb2.AssetInstance:
    """Returns the asset instance with the given name.

    Args:
      name: Name of the asset instance to return.
      view: View specifying which fields to populate in the returned instance.

    Returns:
      The requested asset instance.
    """
    return self._call_get_asset_instance(
        asset_instances_pb2.GetAssetInstanceRequest(name=name, view=view)
    )

  def list_all_asset_instances(
      self,
      *,
      strict_filters: (
          Sequence[asset_instances_pb2.ListAssetInstancesRequest.Filter] | None
      ) = None,
      view: asset_instances_pb2.AssetInstanceView = (
          asset_instances_pb2.ASSET_INSTANCE_VIEW_BASIC
      ),
  ) -> list[asset_instances_pb2.AssetInstance]:
    """Retrieves all matching asset instances.

    Use with caution: This method retrieves all pages of relevant asset
    instances from the backend and blocks until all results have been retrieved.

    Args:
      strict_filters: Optional filters to apply. An instance is returned if it
        matches any filter (OR); all specified fields within a single filter
        must match (AND).
      view: View specifying which fields to populate in the returned instances.

    Returns:
      List of asset instances sorted by name.
    """
    page_token = ''
    result: list[asset_instances_pb2.AssetInstance] = []
    while True:
      request = asset_instances_pb2.ListAssetInstancesRequest(
          page_size=_ASSET_INSTANCES_MAX_PAGE_SIZE,
          page_token=page_token,
          view=view,
          strict_filters=strict_filters or (),
      )
      response = self._call_list_asset_instances(request)
      result.extend(response.asset_instances)

      if response.next_page_token:
        page_token = response.next_page_token
      else:
        return result

  @error_handling.retry_on_grpc_unavailable
  def _call_get_asset_instance(
      self, request: asset_instances_pb2.GetAssetInstanceRequest
  ) -> asset_instances_pb2.AssetInstance:
    return self._stub.GetAssetInstance(request)

  @error_handling.retry_on_grpc_unavailable
  def _call_list_asset_instances(
      self, request: asset_instances_pb2.ListAssetInstancesRequest
  ) -> asset_instances_pb2.ListAssetInstancesResponse:
    return self._stub.ListAssetInstances(request)
