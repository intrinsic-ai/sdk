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

"""Tests of the proto_building module which also work externally.

These tests are simple smoke tests which use mocks and don't have dependencies
on internal fake implementations.
"""

from unittest import mock
import uuid

from absl.testing import absltest
from google.protobuf import descriptor_pb2
from google.protobuf import text_format

from intrinsic.assets.proto import id_pb2
from intrinsic.executive.proto import proto_builder_pb2
from intrinsic.solutions import proto_building
from intrinsic.solutions.testing import compare
from intrinsic.util.status import extended_status_pb2


class ProtoBuildingExternalTest(absltest.TestCase):

  def setUp(self):
    super().setUp()
    self.stub = mock.MagicMock()
    self.proto_builder = proto_building.ProtoBuilder(self.stub)

  def test_get_well_known_types(self):
    self.stub.GetWellKnownTypes.return_value = (
        proto_builder_pb2.GetWellKnownTypesResponse(type_names=['foo', 'bar'])
    )

    types = self.proto_builder.get_well_known_types()

    self.assertEqual(types, ['foo', 'bar'])
    self.stub.GetWellKnownTypes.assert_called_once_with(
        proto_builder_pb2.GetWellKnownTypesRequest()
    )

  def test_compile(self):
    expected_fds = descriptor_pb2.FileDescriptorSet(
        file=[
            descriptor_pb2.FileDescriptorProto(
                name='foo.proto', syntax='proto3'
            )
        ]
    )
    self.stub.Compile.return_value = proto_builder_pb2.ProtoCompileResponse(
        file_descriptor_set=expected_fds
    )

    fds = self.proto_builder.compile('foo.proto', 'syntax = "proto3";')

    self.assertEqual(fds, expected_fds)
    self.stub.Compile.assert_called_once_with(
        proto_builder_pb2.ProtoCompileRequest(
            proto_filename='foo.proto', proto_schema='syntax = "proto3";'
        )
    )

  def test_compose(self):
    expected_fds = descriptor_pb2.FileDescriptorSet(
        file=[
            descriptor_pb2.FileDescriptorProto(
                name='foo.proto',
                syntax='proto3',
                message_type=[descriptor_pb2.DescriptorProto(name='Foo')],
            )
        ]
    )
    self.stub.Compose.return_value = proto_builder_pb2.ProtoComposeResponse(
        file_descriptor_set=expected_fds
    )
    input_descriptors = [descriptor_pb2.DescriptorProto(name='Foo')]

    fds = self.proto_builder.compose(
        'foo.proto', 'my_package', input_descriptors
    )

    self.assertEqual(fds, expected_fds)
    self.stub.Compose.assert_called_once_with(
        proto_builder_pb2.ProtoComposeRequest(
            proto_filename='foo.proto',
            proto_package='my_package',
            input_descriptor=input_descriptors,
        )
    )

  def test_create_message(self):
    self.stub.GetWellKnownTypes.return_value = (
        proto_builder_pb2.GetWellKnownTypesResponse()
    )
    expected_fds = descriptor_pb2.FileDescriptorSet(
        file=[
            descriptor_pb2.FileDescriptorProto(
                name='my_pkg_MyMessage.proto',
                package='my_pkg',
                syntax='proto3',
                message_type=[descriptor_pb2.DescriptorProto(name='MyMessage')],
            )
        ]
    )
    self.stub.Compose.return_value = proto_builder_pb2.ProtoComposeResponse(
        file_descriptor_set=expected_fds
    )

    msg = self.proto_builder.create_message('my_pkg', 'MyMessage', {})

    self.assertIsNotNone(msg)
    self.assertEqual(msg.DESCRIPTOR.full_name, 'my_pkg.MyMessage')

    expected_input_descriptor = descriptor_pb2.DescriptorProto(name='MyMessage')
    self.stub.Compose.assert_called_once_with(
        proto_builder_pb2.ProtoComposeRequest(
            proto_filename='my_pkg_MyMessage.proto',
            proto_package='my_pkg',
            input_descriptor=[expected_input_descriptor],
        )
    )

  def test_create_signature(self):
    self.stub.ListBuilderTypes.return_value = (
        proto_builder_pb2.ListBuilderTypesResponse()
    )
    expected_fds = text_format.Parse(
        """
        file {
          name: "gen/sbl/signature.proto"
          package: "gen.sbl"
          message_type {
            name: "Params"
            field {
              name: "x"
              number: 1
              type: TYPE_INT64
            }
          }
          message_type {
            name: "ReturnValue"
            field {
              name: "y"
              number: 1
              type: TYPE_STRING
            }
          }
          syntax: "proto3"
        }""",
        descriptor_pb2.FileDescriptorSet(),
    )
    self.stub.Compile.side_effect = [
        # Response to the capability check: Newer proto builder services return
        # files whose source code locations all have the span [0, 0, 0].
        proto_builder_pb2.ProtoCompileResponse(
            file_descriptor_set=text_format.Parse(
                """
                file {
                  name: "google/protobuf/empty.proto"
                  source_code_info {
                    location {
                      path: [ 4, 0 ]
                      span: [ 0, 0, 0 ]
                      leading_comments: " A generic empty message.\\n"
                    }
                  }
                }
                """,
                descriptor_pb2.FileDescriptorSet(),
            )
        ),
        # Response to the main compile request.
        proto_builder_pb2.ProtoCompileResponse(
            file_descriptor_set=expected_fds
        ),
    ]

    with mock.patch(
        'uuid.uuid4',
        return_value=uuid.UUID('11111111-aaaa-2222-bbbb-333333333333'),
    ):
      sig = self.proto_builder.create_signature(
          parameters=proto_building.MessageSpec(
              fields=[
                  proto_building.FieldSpec(name='x', type='int64', number=1)
              ]
          ),
          return_value=proto_building.MessageSpec(
              fields=[
                  proto_building.FieldSpec(name='y', type='string', number=42)
              ]
          ),
      )

    self.assertEqual(
        sig.parameter_message_full_name,
        f'gen.sbl_11111111aaaa2222bbbb333333333333.{proto_building._DEFAULT_PARAM_MSG_NAME}',
    )
    self.assertEqual(
        sig.return_value_message_full_name,
        f'gen.sbl_11111111aaaa2222bbbb333333333333.{proto_building._DEFAULT_RETURN_MSG_NAME}',
    )
    compare.assertProto2Equal(self, sig.file_descriptor_set, expected_fds)

    expected_schema = (
        'syntax = "proto3";\n'
        'package gen.sbl_11111111aaaa2222bbbb333333333333;\n'
        '\n'
        '\n'
        f'message {proto_building._DEFAULT_PARAM_MSG_NAME} {{\n'
        '  int64 x = 1;\n'
        '}\n'
        '\n'
        f'message {proto_building._DEFAULT_RETURN_MSG_NAME} {{\n'
        '  string y = 42;\n'
        '}\n'
    )
    self.stub.Compile.assert_called_with(
        proto_builder_pb2.ProtoCompileRequest(
            proto_filename=(
                'gen/sbl_11111111aaaa2222bbbb333333333333/node.proto'
            ),
            proto_schema=expected_schema,
        )
    )
    self.stub.ListBuilderTypes.assert_called_once()

  def test_create_signature_falls_back_to_well_known_types(self):
    self.stub.GetWellKnownTypes.return_value = (
        proto_builder_pb2.GetWellKnownTypesResponse(
            types_with_versions=[
                proto_builder_pb2.TypeWithVersions(
                    versions=[
                        proto_builder_pb2.TypeVersion(
                            message_full_name='google.protobuf.Duration',
                            file='google/protobuf/duration.proto',
                        )
                    ]
                )
            ]
        )
    )
    self.stub.Compile.side_effect = [
        # Response to the capability check: Older proto builder services return
        # files with the original source code locations (span != [0, 0, 0]).
        proto_builder_pb2.ProtoCompileResponse(
            file_descriptor_set=text_format.Parse(
                """
                file {
                  name: "google/protobuf/empty.proto"
                  source_code_info {
                    location {
                      path: [ 4, 0 ]
                      span: [ 50, 0, 16 ]
                      leading_comments: " A generic empty message.\\n"
                    }
                  }
                }
                """,
                descriptor_pb2.FileDescriptorSet(),
            )
        ),
        # Response to the main compile request.
        proto_builder_pb2.ProtoCompileResponse(),
    ]

    self.proto_builder.create_signature(
        parameters=proto_building.MessageSpec(
            fields=[
                proto_building.FieldSpec(
                    type='google.protobuf.Duration', name='duration', number=1
                )
            ]
        )
    )

    (compile_request,) = self.stub.Compile.call_args.args
    self.assertIn(
        'import "google/protobuf/duration.proto";',
        compile_request.proto_schema,
    )
    self.stub.ListBuilderTypes.assert_not_called()

  def test_list_types(self):
    my_skill_source = proto_builder_pb2.BuilderType.Source(
        asset_id=id_pb2.Id(package='ai.intrinsic', name='my_skill')
    )
    unsupported_reason = extended_status_pb2.ExtendedStatus(
        title='Conflicting definitions'
    )
    self.stub.ListBuilderTypes.return_value = (
        proto_builder_pb2.ListBuilderTypesResponse(
            types=[
                proto_builder_pb2.BuilderType(
                    full_name='pkg.MyMessage',
                    sources=[my_skill_source],
                    tags=[
                        proto_builder_pb2.BuilderType.SKILL_PARAM,
                        proto_builder_pb2.BuilderType.SKILL_RETURN,
                    ],
                    supported=proto_builder_pb2.BuilderType.Supported(
                        file='pkg/my_types.proto'
                    ),
                ),
                proto_builder_pb2.BuilderType(
                    full_name='pkg.MyUnsupportedMessage',
                    sources=[my_skill_source],
                    unsupported=proto_builder_pb2.BuilderType.Unsupported(
                        reason=unsupported_reason
                    ),
                ),
            ]
        )
    )

    types = self.proto_builder.list_types()

    self.assertEqual(
        types,
        [
            proto_building.BuilderType(
                full_name='pkg.MyMessage',
                supported=True,
                file='pkg/my_types.proto',
                sources=['ai.intrinsic.my_skill'],
                tags=[
                    proto_building.BuilderType.Tag.SKILL_PARAM,
                    proto_building.BuilderType.Tag.SKILL_RETURN,
                ],
            ),
            proto_building.BuilderType(
                full_name='pkg.MyUnsupportedMessage',
                supported=False,
                file='',
                sources=['ai.intrinsic.my_skill'],
                tags=[],
                unsupported_reason=unsupported_reason,
            ),
        ],
    )
    self.stub.ListBuilderTypes.assert_called_once_with(
        proto_builder_pb2.ListBuilderTypesRequest(
            view=proto_builder_pb2.BUILDER_TYPE_VIEW_DETAIL
        )
    )


if __name__ == '__main__':
  absltest.main()
