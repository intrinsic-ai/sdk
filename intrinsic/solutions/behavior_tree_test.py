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

"""Tests for behavior_tree.py."""

import copy
import textwrap
from typing import cast
from typing import Union
from unittest import mock

from absl.testing import absltest
from absl.testing import parameterized
from cel.expr import syntax_pb2
from google.protobuf import any_pb2
from google.protobuf import descriptor
from google.protobuf import descriptor_pb2
from google.protobuf import empty_pb2
from google.protobuf import text_format

from intrinsic.assets import id_utils
from intrinsic.assets.processes.proto import process_asset_pb2
from intrinsic.assets.proto import asset_tag_pb2
from intrinsic.assets.proto import asset_type_pb2
from intrinsic.assets.proto import documentation_pb2
from intrinsic.assets.proto import id_pb2
from intrinsic.assets.proto import metadata_pb2
from intrinsic.assets.proto import vendor_pb2
from intrinsic.executive.proto import any_with_assignments_pb2
from intrinsic.executive.proto import behavior_tree_pb2
from intrinsic.executive.proto import proto_builder_pb2
from intrinsic.executive.proto import world_query_pb2
from intrinsic.skills.proto import skills_pb2
from intrinsic.solutions import behavior_tree as bt
from intrinsic.solutions import blackboard_value
from intrinsic.solutions import cel
from intrinsic.solutions import errors as solutions_errors
from intrinsic.solutions import proto_building
from intrinsic.solutions.internal import actions
from intrinsic.solutions.internal import behavior_call
from intrinsic.solutions.internal import code_execution
from intrinsic.solutions.internal import skill_providing
from intrinsic.solutions.testing import compare
from intrinsic.solutions.testing import skill_test_utils
from intrinsic.solutions.testing import test_message_pb2
from intrinsic.solutions.testing import test_skill_params_pb2
from intrinsic.util.proto import descriptors
from intrinsic.util.status import extended_status_pb2
from intrinsic.world.proto import object_world_refs_pb2
from intrinsic.world.proto import object_world_service_pb2
from intrinsic.world.python import object_world_resources


def _create_test_decorator(
    cel_expression: str = 'foo',
) -> bt.Decorators:
  return bt.Decorators(condition=bt.Blackboard(cel_expression=cel_expression))


def _default_task() -> bt.Task:
  return bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-0'))


def _create_test_referenced_asset(
    id_version: id_pb2.IdVersion,
    asset_type=asset_type_pb2.AssetType.ASSET_TYPE_SKILL,
) -> process_asset_pb2.ProcessAsset.ProcessedAsset:
  a = process_asset_pb2.ProcessAsset.ProcessedAsset()
  a.catalog.asset_type = asset_type
  a.catalog.id_version.CopyFrom(id_version)
  return a


class BehaviorTreeBreakpointTypeTest(absltest.TestCase):
  """Tests functions of BehaviorTree.BreakpointType."""

  def test_from_proto(self):
    """Tests if proto values are correctly converted."""
    none_value = bt.BreakpointType.from_proto(None)
    self.assertIsNone(none_value)

    unspecified_value = bt.BreakpointType.from_proto(
        behavior_tree_pb2.BehaviorTree.Breakpoint.TYPE_UNSPECIFIED
    )
    self.assertIsNone(unspecified_value)

    before = bt.BreakpointType.from_proto(
        behavior_tree_pb2.BehaviorTree.Breakpoint.BEFORE
    )
    self.assertEqual(before, bt.BreakpointType.BEFORE)

    after = bt.BreakpointType.from_proto(
        behavior_tree_pb2.BehaviorTree.Breakpoint.AFTER
    )
    self.assertEqual(after, bt.BreakpointType.AFTER)


class BehaviorTreeMadeParametrizableTest(parameterized.TestCase):
  """Test functions of BehaviorTrees initialized as PBTs."""

  @parameterized.named_parameters(
      ('legacy_process', False),
      ('process_asset', True),
  )
  def test_initialize_pbt_from_schema(self, make_process_asset):
    proto_builder_stub: proto_builder_pb2.ProtoBuilderStub = mock.MagicMock()
    proto_builder = proto_building.ProtoBuilder(proto_builder_stub)

    # No need to fill these completely. This test only verifies the file
    # descriptor sets correctly arrive in the behavior tree proto.
    param_desc_set = descriptor_pb2.FileDescriptorSet(
        file=[descriptor_pb2.FileDescriptorProto(name='alpha_params.proto')]
    )
    return_value_desc_set = descriptor_pb2.FileDescriptorSet(
        file=[descriptor_pb2.FileDescriptorProto(name='alpha_return.proto')]
    )
    proto_builder_stub.Compile.side_effect = [
        proto_builder_pb2.ProtoCompileResponse(
            file_descriptor_set=param_desc_set
        ),
        proto_builder_pb2.ProtoCompileResponse(
            file_descriptor_set=return_value_desc_set
        ),
    ]

    parameter_proto_schema = """
          syntax = "proto3";

          message Parameters {
            string value = 1;
          }
        """
    return_value_proto_schema = """
          syntax = "proto3";

          package my_skill;

          message ReturnValue {
            repeated int32 bar = 1;
          }
        """

    if make_process_asset:
      bt1 = bt.BehaviorTree('Alpha', root=bt.Sequence())
      bt1.set_asset_metadata(id='ai.intrinsic.alpha', vendor='intrinsic')
      bt1.initialize_pbt(
          parameter_proto_schema=parameter_proto_schema,
          return_value_proto_schema=return_value_proto_schema,
          proto_builder=proto_builder,
          parameter_message_full_name='Parameters',
          return_value_message_full_name='my_skill.ReturnValue',
      )
    else:
      # Make a legacy process.
      bt1 = bt.BehaviorTree('My Tree', root=bt.Sequence())
      bt1.initialize_pbt(
          skill_id='ai.intrinsic.alpha',
          display_name='Alpha',
          parameter_proto_schema=parameter_proto_schema,
          return_value_proto_schema=return_value_proto_schema,
          proto_builder=proto_builder,
          parameter_message_full_name='Parameters',
          return_value_message_full_name='my_skill.ReturnValue',
      )

    self.assertEqual(
        proto_builder_stub.Compile.call_args_list,
        [
            mock.call(
                proto_builder_pb2.ProtoCompileRequest(
                    proto_filename='ai_intrinsic_alpha_params.proto',
                    proto_schema=parameter_proto_schema,
                )
            ),
            mock.call(
                proto_builder_pb2.ProtoCompileRequest(
                    proto_filename='ai_intrinsic_alpha_return.proto',
                    proto_schema=return_value_proto_schema,
                )
            ),
        ],
    )

    compare.assertProto2Equal(
        self,
        bt1.proto.description,
        skills_pb2.Skill(
            id='ai.intrinsic.alpha',
            display_name='Alpha',
            behavior_tree_description=skills_pb2.BehaviorTreeDescription(),
            parameter_description=skills_pb2.ParameterDescription(
                parameter_message_full_name='Parameters',
                parameter_descriptor_fileset=param_desc_set,
            ),
            return_value_description=skills_pb2.ReturnValueDescription(
                return_value_message_full_name='my_skill.ReturnValue',
                descriptor_fileset=return_value_desc_set,
            ),
        ),
        ignored_fields=['skill_name', 'package_name'],
    )

  @parameterized.named_parameters(
      ('legacy_process', False),
      ('process_asset', True),
  )
  def test_initialize_pbt_single_schema(self, make_process_asset):
    proto_builder_stub: proto_builder_pb2.ProtoBuilderStub = mock.MagicMock()
    proto_builder = proto_building.ProtoBuilder(proto_builder_stub)

    desc_set = descriptor_pb2.FileDescriptorSet(
        file=[descriptor_pb2.FileDescriptorProto(name='alpha_params.proto')]
    )
    proto_builder_stub.Compile.return_value = (
        proto_builder_pb2.ProtoCompileResponse(file_descriptor_set=desc_set)
    )

    proto_schema = """
          syntax = "proto3";
          message Parameters { string value = 1; }
          message ReturnValue { repeated int32 bar = 1; }
        """

    if make_process_asset:
      bt1 = bt.BehaviorTree('Alpha', root=bt.Sequence())
      bt1.set_asset_metadata(id='ai.intrinsic.alpha', vendor='intrinsic')
      bt1.initialize_pbt(
          parameter_proto_schema=proto_schema,
          proto_builder=proto_builder,
          parameter_message_full_name='Parameters',
          return_value_message_full_name='ReturnValue',
      )
    else:
      bt1 = bt.BehaviorTree('My Tree', root=bt.Sequence())
      bt1.initialize_pbt(
          skill_id='ai.intrinsic.alpha',
          display_name='Alpha',
          parameter_proto_schema=proto_schema,
          proto_builder=proto_builder,
          parameter_message_full_name='Parameters',
          return_value_message_full_name='ReturnValue',
      )

    # Verify only ONE call to compile
    self.assertEqual(proto_builder_stub.Compile.call_count, 1)

    # Verify both descriptions use the same descriptor set
    parameter_description = bt1.proto.description.parameter_description
    return_value_description = bt1.proto.description.return_value_description
    compare.assertProto2Equal(
        self,
        parameter_description.parameter_descriptor_fileset,
        desc_set,
    )
    compare.assertProto2Equal(
        self,
        return_value_description.descriptor_fileset,
        desc_set,
    )
    self.assertEqual(
        parameter_description.parameter_message_full_name,
        'Parameters',
    )
    self.assertEqual(
        return_value_description.return_value_message_full_name,
        'ReturnValue',
    )

  @parameterized.named_parameters(
      ('legacy_process', False),
      ('process_asset', True),
  )
  def test_initialize_pbt_with_known_types(self, make_process_asset):
    if make_process_asset:
      bt1 = bt.BehaviorTree('Alpha', root=bt.Sequence())
      bt1.set_asset_metadata(id='ai.intrinsic.alpha', vendor='intrinsic')
      bt1.initialize_pbt_with_protos(
          parameter_proto=test_message_pb2.TestMessage,
      )
    else:
      # Make a legacy process.
      bt1 = bt.BehaviorTree('test', root=bt.Sequence())
      bt1.initialize_pbt_with_protos(
          skill_id='ai.intrinsic.alpha',
          display_name='Alpha',
          parameter_proto=test_message_pb2.TestMessage,
      )

    # Spot check a few attributes of the generated proto.
    compare.assertProto2Equal(
        self,
        bt1.proto.description,
        skills_pb2.Skill(
            id='ai.intrinsic.alpha',
            display_name='Alpha',
            behavior_tree_description=skills_pb2.BehaviorTreeDescription(),
            parameter_description=skills_pb2.ParameterDescription(
                parameter_message_full_name=(
                    'intrinsic_proto.test_data.TestMessage'
                ),
            ),
        ),
        ignored_fields=[
            'skill_name',
            'package_name',
            'parameter_description.parameter_descriptor_fileset',
        ],
    )
    parameter_description = bt1.proto.description.parameter_description
    self.assertLen(parameter_description.parameter_descriptor_fileset.file, 3)

  def test_initialize_pbt_with_custom_proto_dependencies(self):
    bt1 = bt.BehaviorTree('test')

    bt1.initialize_pbt_with_protos(
        skill_id='alpha',
        display_name='Alpha',
        parameter_proto=test_skill_params_pb2.CombinedSkillParams,
    )
    bt1.set_root(bt.Sequence())  # Empty root.
    bt1_proto = bt1.proto

    # Spot check a few attributes of the generated proto.
    self.assertEqual(bt1_proto.description.display_name, 'Alpha')
    parameter_description = bt1_proto.description.parameter_description
    self.assertEqual(
        parameter_description.parameter_message_full_name,
        'intrinsic_proto.test_data.CombinedSkillParams',
    )

    # Verify the transitive file descriptor set has been recovered in full
    expected_fd_set = descriptors.gen_file_descriptor_set(
        cast(
            descriptor.Descriptor,
            test_skill_params_pb2.CombinedSkillParams.DESCRIPTOR,
        )
    )

    descriptors_by_name = {
        file.name: file
        for file in parameter_description.parameter_descriptor_fileset.file
    }
    expected_descriptors_by_name = {
        file.name: file for file in expected_fd_set.file
    }
    self.assertEqual(
        expected_descriptors_by_name.keys(), descriptors_by_name.keys()
    )

    for fd_name, fd in descriptors_by_name.items():
      expected_fd = expected_descriptors_by_name[fd_name]
      compare.assertProto2Equal(
          self,
          fd,
          expected_fd,
          ignored_fields=[
              'source_code_info',
              'message_type.field.json_name',
              'message_type.nested_type.field.json_name',
              'message_type.nested_type.nested_type.field.json_name',
              'extension.json_name',
          ],
      )

  def test_set_signature(self):
    fds = text_format.Parse(
        """
        file {
            name: "gen/sbl/node.proto"
            package: "gen.sbl"
            message_type { name: "Params" }
            message_type { name: "ReturnValue" }
        }
        """,
        descriptor_pb2.FileDescriptorSet(),
    )
    sig = proto_building.Signature(
        parameter_message_full_name='gen.sbl.Params',
        return_value_message_full_name='gen.sbl.ReturnValue',
        file_descriptor_set=fds,
    )
    tree = bt.BehaviorTree('My Process')
    tree.set_asset_metadata(id='ai.intrinsic.my_process', vendor='Intrinsic')

    tree.set_signature(sig)

    description = tree.proto.description
    compare.assertProto2Equal(
        self,
        description.parameter_description.parameter_descriptor_fileset,
        fds,
    )
    self.assertEqual(
        description.parameter_description.parameter_message_full_name,
        'gen.sbl.Params',
    )
    compare.assertProto2Equal(
        self,
        description.return_value_description.descriptor_fileset,
        fds,
    )
    self.assertEqual(
        description.return_value_description.return_value_message_full_name,
        'gen.sbl.ReturnValue',
    )

    tree.set_signature(None)

    description = tree.proto.description
    self.assertFalse(description.HasField('parameter_description'))
    self.assertFalse(description.HasField('return_value_description'))

  def test_set_signature_params_only(self):
    fds = text_format.Parse(
        """
          file {
              name: "gen/sbl/node.proto"
              package: "gen.sbl"
              message_type { name: "Params" }
          }
          """,
        descriptor_pb2.FileDescriptorSet(),
    )
    sig = proto_building.Signature(
        parameter_message_full_name='gen.sbl.Params',
        return_value_message_full_name='',
        file_descriptor_set=fds,
    )
    tree = bt.BehaviorTree('My Process')
    tree.set_asset_metadata(id='ai.intrinsic.my_process', vendor='Intrinsic')

    tree.set_signature(sig)

    description = tree.proto.description
    compare.assertProto2Equal(
        self,
        description.parameter_description.parameter_descriptor_fileset,
        fds,
    )
    self.assertEqual(
        description.parameter_description.parameter_message_full_name,
        'gen.sbl.Params',
    )
    self.assertFalse(description.HasField('return_value_description'))

  def test_set_signature_return_value_only(self):
    fds = text_format.Parse(
        """
            file {
                name: "gen/sbl/node.proto"
                package: "gen.sbl"
                message_type { name: "ReturnValue" }
            }
            """,
        descriptor_pb2.FileDescriptorSet(),
    )
    sig = proto_building.Signature(
        parameter_message_full_name='',
        return_value_message_full_name='gen.sbl.ReturnValue',
        file_descriptor_set=fds,
    )
    tree = bt.BehaviorTree('My Process')
    tree.set_asset_metadata(id='ai.intrinsic.my_process', vendor='Intrinsic')

    tree.set_signature(sig)

    description = tree.proto.description
    self.assertFalse(description.HasField('parameter_description'))
    compare.assertProto2Equal(
        self,
        description.return_value_description.descriptor_fileset,
        fds,
    )
    self.assertEqual(
        description.return_value_description.return_value_message_full_name,
        'gen.sbl.ReturnValue',
    )

  def test_set_signature_without_asset_metadata_raises(self):
    sig = proto_building.Signature()
    tree = bt.BehaviorTree('My Process')
    # Not calling tree.set_asset_metadata() before calling tree.set_signature()
    # should lead to an error.
    with self.assertRaisesRegex(TypeError, 'set_asset_metadata()'):
      tree.set_signature(sig)

  def test_get_signature(self):
    fds = text_format.Parse(
        """
            file {
                name: "gen/sbl/node.proto"
                package: "gen.sbl"
                message_type { name: "Params" }
                message_type { name: "ReturnValue" }
            }
            """,
        descriptor_pb2.FileDescriptorSet(),
    )
    tree_asset = text_format.Parse(
        """
        metadata {
            id_version {
                id {
                    package: "ai.intrinsic"
                    name: "my_tree"
                }
            }
            display_name: "My tree"
            asset_type: ASSET_TYPE_PROCESS
        }
        behavior_tree {
            name: "My tree"
            root { sequence {} }
            description {
                id: "ai.intrinsic.my_tree"
                id_version: "ai.intrinsic.my_tree.0.0.1"
                parameter_description {
                    parameter_message_full_name: "gen.sbl.Params"
                    # parameter_descriptor_fileset: filled in below
                }
                return_value_description {
                    return_value_message_full_name: "gen.sbl.ReturnValue"
                    # descriptor_fileset: filled in below
                }
            }
        }
        """,
        process_asset_pb2.ProcessAsset(),
    )
    description = tree_asset.behavior_tree.description
    description.parameter_description.parameter_descriptor_fileset.CopyFrom(fds)
    description.return_value_description.descriptor_fileset.CopyFrom(fds)
    tree = bt.BehaviorTree.create_from_proto(tree_asset)

    sig = tree.get_signature()

    self.assertEqual(sig.parameter_message_full_name, 'gen.sbl.Params')
    self.assertEqual(sig.return_value_message_full_name, 'gen.sbl.ReturnValue')
    compare.assertProto2Equal(self, sig.file_descriptor_set, fds)

  def test_get_signature_empty_signature(self):
    tree_asset = text_format.Parse(
        """
        metadata {
            id_version {
                id {
                    package: "ai.intrinsic"
                    name: "my_tree"
                }
            }
            display_name: "My tree"
            asset_type: ASSET_TYPE_PROCESS
        }
        behavior_tree {
            name: "My tree"
            root { sequence {} }
            description {
                id: "ai.intrinsic.my_tree"
                id_version: "ai.intrinsic.my_tree.0.0.1"
                # parameter_description: unset
                # return_value_description: unset
            }
        }
        """,
        process_asset_pb2.ProcessAsset(),
    )
    tree = bt.BehaviorTree.create_from_proto(tree_asset)

    sig = tree.get_signature()

    self.assertEqual(sig.parameter_message_full_name, '')
    self.assertEqual(sig.return_value_message_full_name, '')
    compare.assertProto2Equal(self, sig.file_descriptor_set, '')

  def test_get_signature_without_description_raises(self):
    tree = bt.BehaviorTree('My Process')
    with self.assertRaisesRegex(TypeError, 'has no.*signature'):
      tree.get_signature()

  def test_return_value_expression(self):
    tree = bt.BehaviorTree('test')
    self.assertIsNone(tree.return_value_expression)

    # Test setting with str
    tree.return_value_expression = 'my_str_expr'
    self.assertIsInstance(tree.return_value_expression, cel.CelExpression)
    self.assertEqual(str(tree.return_value_expression), 'my_str_expr')

    # Test setting with CelExpression
    tree.return_value_expression = cel.CelExpression('my_cel_expr')
    self.assertIsInstance(tree.return_value_expression, cel.CelExpression)
    self.assertEqual(str(tree.return_value_expression), 'my_cel_expr')

    # Test setting with BlackboardValue
    bb_val = blackboard_value.BlackboardValue.create_toplevel_value(
        empty_pb2.Empty, 'my_bb_val'
    )
    tree.return_value_expression = bb_val
    self.assertIsInstance(tree.return_value_expression, cel.CelExpression)
    self.assertEqual(str(tree.return_value_expression), 'my_bb_val')

    # Test setting with None
    tree.return_value_expression = None
    self.assertIsNone(tree.return_value_expression)

    # Test invalid type
    with self.assertRaises(TypeError):
      tree.return_value_expression = 123

  def test_to_proto_and_from_proto(self):
    """Tests if behavior tree conversion to/from proto representation works."""
    bt1 = bt.BehaviorTree('test')

    bt1.initialize_pbt_with_protos(
        skill_id='alpha',
        display_name='Alpha',
        parameter_proto=test_message_pb2.TestMessage,
    )
    # pylint: disable-next=protected-access
    bt1._return_value_expression = '42'
    bt1.set_root(bt.Sequence())  # Empty root.

    test_message_fds = descriptor_pb2.FileDescriptorSet()
    test_message_fds.CopyFrom(
        bt1.proto.description.parameter_description.parameter_descriptor_fileset
    )

    my_proto = behavior_tree_pb2.BehaviorTree()
    my_proto.name = 'test'
    my_proto.root.CopyFrom(bt.Sequence().proto)

    parameter_description = my_proto.description.parameter_description
    parameter_description.parameter_descriptor_fileset.CopyFrom(
        test_message_fds
    )
    my_proto.description.parameter_description.parameter_message_full_name = (
        'intrinsic_proto.test_data.TestMessage'
    )
    my_proto.description.id = 'alpha'
    my_proto.description.display_name = 'Alpha'
    my_proto.description.behavior_tree_description.SetInParent()
    my_proto.return_value_expression = '42'

    compare.assertProto2Equal(
        self,
        bt1.proto,
        my_proto,
        ignored_fields=['tree_id', 'root.id', 'root.sequence.children.id'],
    )
    compare.assertProto2Equal(
        self,
        bt.BehaviorTree.create_from_proto(my_proto).proto,
        my_proto,
        ignored_fields=['tree_id', 'root.id', 'root.sequence.children.id'],
    )


def _make_generated_signature(
    param_msg: str = '',
    return_msg: str = '',
) -> proto_building.Signature:
  """Creates a Signature that mimicks a signature created with ProtoBuilder.

  The parameter and return value message of the signature are defined in a proto
  file and package with a randomized name. We don't use ProtoBuilder here
  because that requires a proto builder service (the fake does not work
  externally and a mock requires complicated setup).
  """
  fds = descriptor_pb2.FileDescriptorSet()
  param_full_name = ''
  return_full_name = ''
  if param_msg or return_msg:
    # pylint: disable-next=protected-access
    filename, pkg = proto_building._generate_proto_filename_and_package()
    if param_msg:
      param_full_name = f'{pkg}.{param_msg}'
    if return_msg:
      return_full_name = f'{pkg}.{return_msg}'

    file_proto = descriptor_pb2.FileDescriptorProto(
        name=filename,
        package=pkg,
    )
    if param_msg:
      file_proto.message_type.add(name=param_msg)
    if return_msg and return_msg != param_msg:
      file_proto.message_type.add(name=return_msg)
    fds.file.append(file_proto)

  return proto_building.Signature(
      parameter_message_full_name=param_full_name,
      return_value_message_full_name=return_full_name,
      file_descriptor_set=fds,
  )


def _make_python_script_with_generated_signature(
    param_msg: str = '',
    return_msg: str = '',
) -> bt.PythonScript:
  """Creates a PythonScript.

  The signature of the returned PythonScript mimicks a signature created with
  the ProtoBuilder, i.e., the parameter and return value message are defined in
  a proto file and package with a randomized name.
  """
  sig = _make_generated_signature(param_msg=param_msg, return_msg=return_msg)
  return code_execution.PythonScript(
      sig.with_args(),
      function_body='pass',
  )


class BehaviorTreeTest(parameterized.TestCase):
  """Tests the method functions of BehaviorTree."""

  def test_init(self):
    """Tests if BehaviorTree is correctly constructed."""
    bt1 = bt.BehaviorTree('my_bt')
    bt1.set_root(
        bt.Sequence([
            bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-0')),
            bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-1')),
            bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-2')),
        ])
    )

    bt_pb1 = behavior_tree_pb2.BehaviorTree()
    bt_pb1.name = 'my_bt'
    bt_pb1.root.sequence.children.add().task.call_behavior.skill_id = (
        'ai.intrinsic.skill-0'
    )
    bt_pb1.root.sequence.children.add().task.call_behavior.skill_id = (
        'ai.intrinsic.skill-1'
    )
    bt_pb1.root.sequence.children.add().task.call_behavior.skill_id = (
        'ai.intrinsic.skill-2'
    )

    compare.assertProto2Equal(
        self, bt1.proto, bt_pb1, ignored_fields=['tree_id']
    )

    bt2 = bt.BehaviorTree(bt=bt1)
    compare.assertProto2Equal(self, bt1.proto, bt2.proto)

    bt3 = bt.BehaviorTree(bt=bt1.proto)
    compare.assertProto2Equal(self, bt1.proto, bt3.proto)

  def test_init_with_action(self):
    """Tests if BehaviorTree is correctly constructed given an action."""
    bt1 = bt.BehaviorTree(
        'my_bt', behavior_call.Action(skill_id='ai.intrinsic.skill-0')
    )

    bt_pb1 = behavior_tree_pb2.BehaviorTree()
    bt_pb1.name = 'my_bt'
    bt_pb1.root.task.call_behavior.skill_id = 'ai.intrinsic.skill-0'
    compare.assertProto2Equal(
        self, bt1.proto, bt_pb1, ignored_fields=['tree_id']
    )

    bt1.set_root(behavior_call.Action(skill_id='ai.intrinsic.skill-1'))
    bt_pb1.root.task.call_behavior.skill_id = 'ai.intrinsic.skill-1'

    compare.assertProto2Equal(
        self, bt1.proto, bt_pb1, ignored_fields=['tree_id']
    )

  def test_init_with_code_execution(self):
    script = code_execution.PythonScript(
        proto_building.Signature().with_args(), function_body='print("1")'
    )
    other_script = code_execution.PythonScript(
        proto_building.Signature().with_args(), function_body='print("2")'
    )

    # Test constructor with code execution
    bt1 = bt.BehaviorTree(name='my_bt', root=script)
    expected_tree_proto = behavior_tree_pb2.BehaviorTree(name='my_bt')
    expected_tree_proto.root.task.execute_code.CopyFrom(script.proto)
    compare.assertProto2Equal(self, bt1.proto, expected_tree_proto)

    # Test set_root() with code execution
    bt1.set_root(other_script)
    expected_tree_proto.root.task.execute_code.CopyFrom(other_script.proto)
    compare.assertProto2Equal(self, bt1.proto, expected_tree_proto)

  def test_init_both_root_and_proto_arguments_given(self):
    """Tests if BehaviorTree is correctly constructed."""
    some_proto = behavior_tree_pb2.BehaviorTree()
    some_proto.name = 'my_bt'
    some_proto.root.sequence.children.add().task.call_behavior.skill_id = (
        'ai.intrinsic.skill-0'
    )
    some_proto.root.sequence.children.add().task.call_behavior.skill_id = (
        'ai.intrinsic.skill-1'
    )
    some_proto.root.sequence.children.add().task.call_behavior.skill_id = (
        'ai.intrinsic.skill-2'
    )
    for child in some_proto.root.sequence.children:
      child.decorators.CopyFrom(
          behavior_tree_pb2.BehaviorTree.Node.Decorators()
      )
    some_proto.root.decorators.CopyFrom(
        behavior_tree_pb2.BehaviorTree.Node.Decorators()
    )

    bt_instance = bt.BehaviorTree(
        root=bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-0')),
        bt=some_proto,
    )

    bt_proto = behavior_tree_pb2.BehaviorTree()
    bt_proto.name = 'my_bt'
    bt_proto.root.task.call_behavior.skill_id = 'ai.intrinsic.skill-0'
    compare.assertProto2Equal(
        self, bt_instance.proto, bt_proto, ignored_fields=['tree_id']
    )

  def test_set_asset_metadata_fails_if_tree_has_no_name(self):
    my_bt = bt.BehaviorTree(name=None, root=_default_task())
    with self.assertRaises(ValueError):
      my_bt.set_asset_metadata(id='ai.intrinsic.my_process', vendor='intrinsic')

  def test_set_asset_metadata_with_id_from_string(self):
    my_bt = bt.BehaviorTree('My tree', root=_default_task())
    my_bt.set_asset_metadata(id='ai.intrinsic.my_process', vendor='irrelevant')

    compare.assertProto2Equal(
        self,
        my_bt.asset_metadata_proto.id_version,
        id_pb2.IdVersion(
            id=id_pb2.Id(package='ai.intrinsic', name='my_process')
        ),
    )
    self.assertEqual(my_bt.proto.description.id, 'ai.intrinsic.my_process')
    self.assertEqual(my_bt.proto.description.package_name, 'ai.intrinsic')
    self.assertEqual(my_bt.proto.description.skill_name, 'my_process')

  def test_set_asset_metadata_with_id_from_proto(self):
    my_bt = bt.BehaviorTree('My tree', root=_default_task())
    my_bt.set_asset_metadata(
        id=id_pb2.Id(package='ai.intrinsic', name='my_process'),
        vendor='irrelevant',
    )

    compare.assertProto2Equal(
        self,
        my_bt.asset_metadata_proto.id_version,
        id_pb2.IdVersion(
            id=id_pb2.Id(package='ai.intrinsic', name='my_process')
        ),
    )
    self.assertEqual(my_bt.proto.description.id, 'ai.intrinsic.my_process')
    self.assertEqual(my_bt.proto.description.package_name, 'ai.intrinsic')
    self.assertEqual(my_bt.proto.description.skill_name, 'my_process')

  def test_set_asset_metadata_with_invalid_id(self):
    my_bt = bt.BehaviorTree('My tree', root=_default_task())
    with self.assertRaises(TypeError):
      my_bt.set_asset_metadata(id=42, vendor='intrinsic')

    with self.assertRaises(ValueError):
      my_bt.set_asset_metadata(id='', vendor='intrinsic')

    with self.assertRaises(ValueError):
      my_bt.set_asset_metadata(id=id_pb2.Id(), vendor='intrinsic')

  def test_set_asset_metadata_with_vendor_from_string(self):
    my_bt = bt.BehaviorTree('My tree', root=_default_task())
    my_bt.set_asset_metadata(id='ai.intrinsic.irrelevant', vendor='intrinsic')

    self.assertEqual(
        my_bt.asset_metadata_proto.vendor.display_name, 'intrinsic'
    )

  def test_set_asset_metadata_clears_skill_id_version(self):
    proto = process_asset_pb2.ProcessAsset(
        metadata=metadata_pb2.Metadata(
            id_version=id_pb2.IdVersion(
                id=id_pb2.Id(package='ai.intrinsic', name='my_process'),
            ),
            display_name='My tree',
        ),
        behavior_tree=behavior_tree_pb2.BehaviorTree(
            name='My tree',
            description=skills_pb2.Skill(
                id='some.old.name',
                id_version='some.old.name.0.0.1',
                display_name='My tree',
            ),
        ),
    )
    child = proto.behavior_tree.root.sequence.children.add()
    child.task.call_behavior.skill_id = 'ai.intrinsic.skill-0'
    my_bt = bt.BehaviorTree.create_from_proto(proto)

    my_bt.set_asset_metadata(
        id=id_pb2.Id(package='ai.intrinsic', name='my_process'),
        vendor='irrelevant',
    )

    self.assertEqual(my_bt.proto.description.id_version, '')

  def test_set_asset_metadata_with_vendor_from_proto(self):
    my_bt = bt.BehaviorTree('My tree', root=_default_task())
    my_bt.set_asset_metadata(
        id='ai.intrinsic.irrelevant',
        vendor=vendor_pb2.Vendor(display_name='intrinsic'),
    )

    self.assertEqual(
        my_bt.asset_metadata_proto.vendor.display_name, 'intrinsic'
    )

  def test_set_asset_metadata_with_invalid_vendor(self):
    my_bt = bt.BehaviorTree('My tree', root=_default_task())
    with self.assertRaises(TypeError):
      my_bt.set_asset_metadata(id='ai.intrinsic.irrelevant', vendor=42)

    with self.assertRaises(ValueError):
      my_bt.set_asset_metadata(id='ai.intrinsic.irrelevant', vendor='')

  def test_set_asset_metadata_with_documentation_from_string(self):
    my_bt = bt.BehaviorTree('My tree', root=_default_task())
    my_bt.set_asset_metadata(
        id='ai.intrinsic.irrelevant', vendor='irrelevant', doc='The doc!'
    )

    self.assertEqual(
        my_bt.asset_metadata_proto.documentation.description, 'The doc!'
    )
    self.assertEqual(my_bt.proto.description.description, 'The doc!')

  def test_set_asset_metadata_with_documentation_from_proto(self):
    my_bt = bt.BehaviorTree('My tree', root=_default_task())
    my_bt.set_asset_metadata(
        id='ai.intrinsic.irrelevant',
        vendor='irrelevant',
        doc=documentation_pb2.Documentation(description='The doc!'),
    )

    self.assertEqual(
        my_bt.asset_metadata_proto.documentation.description, 'The doc!'
    )
    self.assertEqual(my_bt.proto.description.description, 'The doc!')

  def test_set_asset_metadata_with_none_documentation(self):
    my_bt = bt.BehaviorTree('My tree', root=_default_task())
    my_bt.set_asset_metadata(
        id='ai.intrinsic.irrelevant',
        vendor='irrelevant',
        doc=None,
    )

    self.assertFalse(my_bt.asset_metadata_proto.HasField('documentation'))
    self.assertEqual(my_bt.proto.description.description, '')

  def test_set_asset_metadata_with_invalid_documentation(self):
    my_bt = bt.BehaviorTree('My tree', root=_default_task())
    with self.assertRaises(TypeError):
      my_bt.set_asset_metadata(
          id='ai.intrinsic.irrelevant', vendor='irrelevant', doc=42
      )

  def test_set_asset_metadata_sets_asset_type(self):
    my_bt = bt.BehaviorTree('My tree', root=_default_task())
    my_bt.set_asset_metadata(id='ai.intrinsic.irrelevant', vendor='irrelevant')

    self.assertEqual(
        my_bt.asset_metadata_proto.asset_type,
        asset_type_pb2.AssetType.ASSET_TYPE_PROCESS,
    )

  def test_set_asset_metadata_with_no_subprocess_tag(self):
    my_bt = bt.BehaviorTree('My tree', root=_default_task())
    my_bt.set_asset_metadata(
        id='ai.intrinsic.irrelevant', vendor='irrelevant', subprocess=False
    )

    self.assertEqual(
        my_bt.asset_metadata_proto.asset_tag,
        asset_tag_pb2.AssetTag.ASSET_TAG_UNSPECIFIED,
    )

  def test_set_asset_metadata_with_subprocess_tag(self):
    my_bt = bt.BehaviorTree('My tree', root=_default_task())
    my_bt.set_asset_metadata(
        id='ai.intrinsic.irrelevant', vendor='irrelevant', subprocess=True
    )

    self.assertEqual(
        my_bt.asset_metadata_proto.asset_tag,
        asset_tag_pb2.AssetTag.ASSET_TAG_SUBPROCESS,
    )

  def test_name_property(self):
    my_bt = bt.BehaviorTree('My tree', root=_default_task())
    self.assertEqual(my_bt.name, 'My tree')

  def test_name_property_setter(self):
    proto = process_asset_pb2.ProcessAsset(
        metadata=metadata_pb2.Metadata(
            id_version=id_pb2.IdVersion(
                id=id_pb2.Id(package='ai.intrinsic', name='my_process'),
            ),
            display_name='My tree',
        ),
        behavior_tree=behavior_tree_pb2.BehaviorTree(
            name='My tree', description=skills_pb2.Skill(display_name='My tree')
        ),
    )
    child = proto.behavior_tree.root.sequence.children.add()
    child.task.call_behavior.skill_id = 'ai.intrinsic.skill-0'
    my_bt = bt.BehaviorTree.create_from_proto(proto)

    my_bt.name = 'My new tree'

    self.assertEqual(my_bt.name, 'My new tree')
    self.assertEqual(my_bt.proto.name, 'My new tree')
    self.assertEqual(my_bt.proto.description.display_name, 'My new tree')
    self.assertEqual(my_bt.asset_metadata_proto.display_name, 'My new tree')

  def test_metadata_proto_setter(self):
    my_proto = text_format.Parse(
        """
        metadata {
          id_version {
            id {
              package: "ai.intrinsic"
              name: "my_tree"
            }
            version: "0.0.1"
          }
          display_name: "My tree"
          vendor { display_name: "intrinsic" }
          documentation { description: "The doc!" }
        }
        behavior_tree {
          name: "My tree"
          root {
            task { call_behavior { skill_id: "ai.intrinsic.skill-0" } }
          }
        }
        """,
        process_asset_pb2.ProcessAsset(),
    )
    my_tree = bt.BehaviorTree.create_from_proto(my_proto)
    other_metadata = text_format.Parse(
        """
        id_version {
          id {
            package: "other.package"
            name: "my_other_tree"
          }
          version: "0.0.2"
        }
        display_name: "My other tree"
        vendor { display_name: "other_vendor" }
        documentation { description: "The other doc!" }
        """,
        metadata_pb2.Metadata(),
    )

    my_tree.asset_metadata_proto = other_metadata

    compare.assertProto2Equal(
        self, my_tree.asset_metadata_proto, other_metadata
    )
    self.assertEqual(my_tree.name, 'My other tree')
    compare.assertProto2Equal(
        self,
        my_tree.proto.description,
        text_format.Parse(
            """
            id: "other.package.my_other_tree"
            skill_name: "my_other_tree"
            package_name: "other.package"
            id_version: "other.package.my_other_tree.0.0.2"
            display_name: "My other tree"
            description: "The other doc!"
            behavior_tree_description {}
            """,
            skills_pb2.Skill(),
        ),
    )

  def test_str_conversion(self):
    """Tests if behavior tree conversion to a string works."""
    my_bt = bt.BehaviorTree('my_bt')
    self.assertEqual(str(my_bt), 'BehaviorTree(name="my_bt", root=None)')
    action = behavior_call.Action(skill_id='say').require(device='SomeSpeaker')
    my_bt.set_root(bt.Task(action))
    self.assertEqual(
        str(my_bt),
        'BehaviorTree(name="my_bt",'
        ' root=Task(action=behavior_call.Action(skill_id="say")))',
    )
    my_bt = bt.BehaviorTree(root=bt.Task(action))
    self.assertEqual(
        str(my_bt),
        'BehaviorTree(root=Task(action=behavior_call.Action(skill_id="say")))',
    )

  def test_node_user_data(self):
    """Tests if behavior tree node user data works."""
    node = bt.Sequence()
    node.set_user_data_proto(
        'testkey', test_message_pb2.TestMessage(int32_value=123)
    )
    packed_test_msg = any_pb2.Any()
    packed_test_msg.Pack(test_message_pb2.TestMessage(int32_value=123))
    compare.assertProto2Equal(
        self, node.user_data_protos['testkey'], packed_test_msg
    )
    self.assertEqual(
        str(node.proto),
        """sequence {
}
user_data {
  data_any {
    key: "testkey"
    value {
%s    }
  }
}
""" % textwrap.indent(str(packed_test_msg), '      '),
    )

  def test_node_user_data_read(self):
    """Tests if behavior tree node read with user data works."""
    node = bt.Sequence()
    node.set_user_data_proto(
        'testkey', test_message_pb2.TestMessage(int32_value=123)
    )
    node_proto = node.proto

    read_node = bt.Node.create_from_proto(node_proto)
    self.assertIn('testkey', read_node.user_data_protos)

    packed_test_msg = any_pb2.Any()
    packed_test_msg.Pack(test_message_pb2.TestMessage(int32_value=123))
    compare.assertProto2Equal(
        self, read_node.user_data_protos['testkey'], packed_test_msg
    )

  def test_node_user_data_bytes(self):
    """Tests if behavior tree node user data bytes works."""
    node = bt.Sequence()
    node.set_user_data_bytes('testkey', b'testvalue')
    self.assertEqual(node.user_data_bytes['testkey'], b'testvalue')
    self.assertEqual(
        str(node.proto),
        textwrap.dedent("""\
            sequence {
            }
            user_data {
              data_bytes {
                key: "testkey"
                value: "testvalue"
              }
            }
            """),
    )

  def test_node_user_data_delete(self):
    """Tests if behavior tree node user data deletion works."""
    node = bt.Sequence()
    node.set_user_data_proto(
        'protokey', test_message_pb2.TestMessage(int32_value=123)
    )
    node.set_user_data_bytes('byteskey', b'testvalue')

    self.assertIn('protokey', node.user_data_protos)
    self.assertIn('byteskey', node.user_data_bytes)

    node.delete_user_data_proto('protokey')
    node.delete_user_data_bytes('byteskey')

    self.assertNotIn('protokey', node.user_data_protos)
    self.assertNotIn('byteskey', node.user_data_bytes)

  def test_to_proto_with_default_behavior_tree_name(self):
    """Tests if conversion to a proto succeeds when name is set to default."""
    my_bt = bt.BehaviorTree(
        root=bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-0'))
    )
    my_proto = behavior_tree_pb2.BehaviorTree()
    my_proto.root.task.call_behavior.skill_id = 'ai.intrinsic.skill-0'
    compare.assertProto2Equal(
        self, my_bt.proto, my_proto, ignored_fields=['tree_id', 'root.id']
    )

  def test_generates_tree_id(self):
    """Tests if behavior tree generate_and_set_unique_id generates a tree_id."""
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-0'))
        )
    )
    expected_id = my_bt.generate_and_set_unique_id()

    self.assertIsNotNone(my_bt.tree_id)
    self.assertNotEqual(my_bt.tree_id, '')
    self.assertEqual(my_bt.tree_id, expected_id)

  def test_to_proto_and_from_proto(self):
    """Tests if behavior tree conversion to/from proto representation works."""
    my_bt = bt.BehaviorTree('my_bt')

    my_bt.set_root(
        bt.Sequence().set_children(
            bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-0'))
        )
    )

    my_proto = behavior_tree_pb2.BehaviorTree()
    my_proto.name = 'my_bt'
    my_proto.root.sequence.children.add().task.call_behavior.skill_id = (
        'ai.intrinsic.skill-0'
    )

    compare.assertProto2Equal(self, my_bt.proto, my_proto)
    compare.assertProto2Equal(
        self, bt.BehaviorTree.create_from_proto(my_proto).proto, my_proto
    )
    self.assertIsNone(
        bt.BehaviorTree.create_from_proto(my_proto).asset_metadata_proto
    )

  def test_to_proto_and_from_proto_retains_ids(self):
    """Tests if behavior tree conversion to/from proto respects ids."""
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.tree_id = 'custom_tree_id'
    my_bt.set_root(
        bt.Sequence(node_id=42).set_children(
            bt.Task(
                behavior_call.Action(skill_id='ai.intrinsic.skill-0'),
                node_id=43,
            )
        )
    )

    my_proto = behavior_tree_pb2.BehaviorTree(
        name='my_bt', tree_id='custom_tree_id'
    )
    my_proto.root.sequence.children.add().task.call_behavior.skill_id = (
        'ai.intrinsic.skill-0'
    )
    my_proto.root.id = 42
    my_proto.root.sequence.children[0].id = 43

    compare.assertProto2Equal(self, my_bt.proto, my_proto)
    compare.assertProto2Equal(
        self, bt.BehaviorTree.create_from_proto(my_proto).proto, my_proto
    )

  def test_create_from_proto_with_process_asset(self):
    my_proto = text_format.Parse(
        """
        metadata {
          id_version {
            id {
              package: "ai.intrinsic"
              name: "my_bt"
            }
          }
        }
        behavior_tree {
          name: "My tree"
          root {
            sequence {
              children {
                task {
                  call_behavior {
                    skill_id: "ai.intrinsic.skill-0"
                  }
                }
              }
            }
          }
        }
        """,
        process_asset_pb2.ProcessAsset(),
    )

    my_bt = bt.BehaviorTree.create_from_proto(my_proto)

    compare.assertProto2Equal(
        self, my_bt.asset_metadata_proto, my_proto.metadata
    )
    compare.assertProto2Equal(self, my_bt.proto, my_proto.behavior_tree)

  def test_referenced_assets_getter_setter_with_metadata(self):
    my_bt = bt.BehaviorTree('my_bt', root=_default_task())
    my_bt.set_asset_metadata(id='ai.intrinsic.my_bt', vendor='intrinsic')

    self.assertEmpty(my_bt.referenced_assets)

    example_asset = _create_test_referenced_asset(
        id_utils.id_version_proto_from(
            package='ai.intrinsic',
            name='example_asset',
            version='4.0.0',
        ),
    )

    referenced = {'ai.intrinsic.copied_skill': example_asset}
    my_bt.referenced_assets = referenced

    self.assertEqual(my_bt.referenced_assets, referenced)

  def test_referenced_assets_getter_setter_without_metadata(self):
    my_bt = bt.BehaviorTree('my_bt')
    self.assertEmpty(my_bt.referenced_assets)

    example_asset = _create_test_referenced_asset(
        id_utils.id_version_proto_from(
            package='ai.intrinsic',
            name='example_asset',
            version='4.0.0',
        ),
    )

    # Setter should throw
    with self.assertRaises(TypeError):
      my_bt.referenced_assets = {'ai.intrinsic.copied_skill': example_asset}

  def test_referenced_assets_getter_returns_copy(self):
    my_bt = bt.BehaviorTree('my_bt', root=_default_task())
    my_bt.set_asset_metadata(id='ai.intrinsic.my_bt', vendor='intrinsic')

    self.assertEmpty(my_bt.referenced_assets)

    # Assigns directly into the dict returned by the getter. This should NOT
    # change the stored referenced Assets.
    my_bt.referenced_assets['another'] = _create_test_referenced_asset(
        id_utils.id_version_proto_from(
            package='ai.intrinsic',
            name='example_asset',
            version='4.0.0',
        ),
    )

    self.assertEmpty(my_bt.referenced_assets)

  def test_behavior_tree_copy_preserves_assets_with_metadata(self):
    my_bt = bt.BehaviorTree('my_bt', root=_default_task())
    my_bt.set_asset_metadata(id='ai.intrinsic.my_bt', vendor='intrinsic')
    metadata = my_bt.asset_metadata_proto

    example_asset = _create_test_referenced_asset(
        id_utils.id_version_proto_from(
            package='ai.intrinsic',
            name='example_asset',
            version='4.0.0',
        ),
    )

    referenced = {'ai.intrinsic.copied_skill': example_asset}
    my_bt.referenced_assets = referenced

    bt_copy = bt.BehaviorTree(bt=my_bt)

    self.assertEqual(bt_copy.referenced_assets, referenced)
    compare.assertProto2Equal(self, bt_copy.asset_metadata_proto, metadata)

  def test_create_from_proto_with_process_asset_and_assets(self):
    my_proto = text_format.Parse(
        """
        metadata {
          id_version {
            id {
              package: "ai.intrinsic"
              name: "my_bt"
            }
          }
        }
        behavior_tree {
          name: "My tree"
        }
        assets {
          key: "ai.intrinsic.skill-0"
          value {
            catalog {
              asset_type: ASSET_TYPE_SKILL
              id_version {
                id {
                  package: "ai.intrinsic"
                  name: "skill-0"
                }
                version: "1.2.3"
              }
            }
          }
        }
        """,
        process_asset_pb2.ProcessAsset(),
    )

    my_bt = bt.BehaviorTree.create_from_proto(my_proto)

    self.assertIn('ai.intrinsic.skill-0', my_bt.referenced_assets)
    processed = my_bt.referenced_assets['ai.intrinsic.skill-0']
    self.assertEqual(processed.catalog.id_version.version, '1.2.3')
    self.assertEqual(
        processed.catalog.asset_type, asset_type_pb2.AssetType.ASSET_TYPE_SKILL
    )

  def test_behavior_tree_user_data(self):
    """Tests if behavior tree user data works."""
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_user_data_proto(
        'protokey', test_message_pb2.TestMessage(int32_value=123)
    )
    my_bt.set_user_data_bytes('byteskey', b'testvalue')

    packed_test_msg = any_pb2.Any()
    packed_test_msg.Pack(test_message_pb2.TestMessage(int32_value=123))

    compare.assertProto2Equal(
        self, my_bt.user_data_protos['protokey'], packed_test_msg
    )
    self.assertEqual(my_bt.user_data_bytes['byteskey'], b'testvalue')

    expected_proto = behavior_tree_pb2.BehaviorTree(name='my_bt')
    expected_proto.user_data.data_any['protokey'].CopyFrom(packed_test_msg)
    expected_proto.user_data.data_bytes['byteskey'] = b'testvalue'

    compare.assertProto2Equal(
        self, my_bt.proto, expected_proto, ignored_fields=['tree_id']
    )

  def test_behavior_tree_user_data_delete(self):
    """Tests if behavior tree user data deletion works."""
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_user_data_proto(
        'protokey', test_message_pb2.TestMessage(int32_value=123)
    )
    my_bt.set_user_data_bytes('byteskey', b'testvalue')

    my_bt.delete_user_data_proto('protokey')
    my_bt.delete_user_data_bytes('byteskey')

    self.assertNotIn('protokey', my_bt.user_data_protos)
    self.assertNotIn('byteskey', my_bt.user_data_bytes)

  def test_behavior_tree_to_from_proto_with_user_data(self):
    """Tests if behavior tree conversion to/from proto with user data works."""
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_user_data_proto(
        'protokey', test_message_pb2.TestMessage(int32_value=123)
    )
    my_bt.set_user_data_bytes('byteskey', b'testvalue')

    proto = my_bt.proto
    read_bt = bt.BehaviorTree.create_from_proto(proto)

    self.assertIn('protokey', read_bt.user_data_protos)
    self.assertIn('byteskey', read_bt.user_data_bytes)

    packed_test_msg = any_pb2.Any()
    packed_test_msg.Pack(test_message_pb2.TestMessage(int32_value=123))
    compare.assertProto2Equal(
        self, read_bt.user_data_protos['protokey'], packed_test_msg
    )
    self.assertEqual(read_bt.user_data_bytes['byteskey'], b'testvalue')

  def test_validate_accepts_nested_same_node_ids_across_subtrees(self):
    my_bt = bt.BehaviorTree('my_bt', tree_id='tree_id')
    my_bt.set_root(
        bt.Sequence(node_id=1).set_children(
            bt.SubTree(
                behavior_tree=bt.BehaviorTree(
                    root=bt.Task(
                        behavior_call.Action(skill_id='ai.intrinsic.skill-0'),
                        node_id=1,
                    ),
                    tree_id='sub_tree_id',
                ),
                node_id=2,
            ),
            bt.SubTree(
                behavior_tree=bt.BehaviorTree(
                    root=bt.Task(
                        behavior_call.Action(skill_id='ai.intrinsic.skill-0'),
                        node_id=1,
                    ),
                    tree_id='other_sub_tree_id',
                ),
                node_id=3,
            ),
        )
    )

    my_bt.validate_id_uniqueness()

  def test_validate_accepts_nested_same_node_ids_across_subtree_conditions(
      self,
  ):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Fail(name='root', node_id=1).set_decorators(
            bt.Decorators(
                condition=bt.SubTreeCondition(
                    tree=bt.BehaviorTree(
                        name='subtree_condition_tree',
                        root=bt.Fail(name='subtree_condition_root', node_id=1),
                    )
                )
            )
        )
    )

    my_bt.validate_id_uniqueness()

  def test_validate_accepts_unset_node_and_tree_ids(self):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.SubTree(
                behavior_tree=bt.BehaviorTree(
                    root=bt.Task(
                        behavior_call.Action(skill_id='ai.intrinsic.skill-0')
                    )
                )
            ),
            bt.SubTree(
                behavior_tree=bt.BehaviorTree(
                    root=bt.Task(
                        behavior_call.Action(skill_id='ai.intrinsic.skill-0')
                    )
                )
            ),
        )
    )

    my_bt.validate_id_uniqueness()

  def test_validate_accepts_generated_node_and_tree_ids(self):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.SubTree(
                behavior_tree=bt.BehaviorTree(
                    root=bt.Task(
                        behavior_call.Action(skill_id='ai.intrinsic.skill-0')
                    )
                )
            ),
            bt.SubTree(
                behavior_tree=bt.BehaviorTree(
                    root=bt.Task(
                        behavior_call.Action(skill_id='ai.intrinsic.skill-0')
                    )
                )
            ),
        )
    )
    my_bt.generate_and_set_unique_id()
    my_bt.root.generate_and_set_unique_id()
    my_bt.root.children[0].behavior_tree.generate_and_set_unique_id()
    my_bt.root.children[0].generate_and_set_unique_id()
    my_bt.root.children[0].behavior_tree.root.generate_and_set_unique_id()
    my_bt.root.children[1].behavior_tree.generate_and_set_unique_id()
    my_bt.root.children[1].generate_and_set_unique_id()
    my_bt.root.children[1].behavior_tree.root.generate_and_set_unique_id()

    my_bt.validate_id_uniqueness()

  def test_validate_detects_tree_ids(self):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.SubTree(
                behavior_tree=bt.BehaviorTree(
                    name='other_tree',
                    root=bt.Task(
                        behavior_call.Action(skill_id='ai.intrinsic.skill-0')
                    ),
                )
            )
        )
    )
    my_bt.tree_id = 'tree_id'
    my_bt.root.children[0].behavior_tree.tree_id = 'tree_id'

    with self.assertRaisesRegex(
        solutions_errors.InvalidArgumentError,
        """^.*violates uniqueness.*
.*contains 2 trees with id "tree_id".*my_bt.*other_tree.*$""",
    ):
      my_bt.validate_id_uniqueness()

  def test_validate_detects_node_ids(self):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence(name='root_node', node_id=1).set_children(
            bt.Task(
                name='child_node',
                action=behavior_call.Action(skill_id='ai.intrinsic.skill-0'),
                node_id=1,
            )
        )
    )

    with self.assertRaisesRegex(
        solutions_errors.InvalidArgumentError,
        """^.*violates uniqueness.*
.*contains 2 nodes with id 1.*root_node.*child_node.*$""",
    ):
      my_bt.validate_id_uniqueness()

  def test_validate_detects_within_subtrees(self):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.SubTree(
            behavior_tree=bt.BehaviorTree(
                root=bt.Sequence(name='subtree_sequence').set_children(
                    bt.Fail(name='subtree_child0', node_id=1),
                    bt.Fail(name='subtree_child1', node_id=1),
                )
            ),
            node_id=1,  # setting this is not a violation
        )
    )

    with self.assertRaisesRegex(
        solutions_errors.InvalidArgumentError,
        """^.*violates uniqueness.*
.*contains 2 nodes with id 1.*subtree_child0.*subtree_child1.*$""",
    ):
      my_bt.validate_id_uniqueness()

  def test_validate_detects_within_subtree_conditions(
      self,
  ):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Fail(
            name='root', node_id=1  # setting this is not a violation
        ).set_decorators(
            bt.Decorators(
                condition=bt.SubTreeCondition(
                    tree=bt.BehaviorTree(
                        name='subtree_condition_tree',
                        root=bt.Sequence(name='subtree_sequence').set_children(
                            bt.Fail(name='subtree_child0', node_id=1),
                            bt.Fail(name='subtree_child1', node_id=1),
                        ),
                    )
                )
            )
        )
    )

    with self.assertRaisesRegex(
        solutions_errors.InvalidArgumentError,
        """^.*violates uniqueness.*
.*contains 2 nodes with id 1.*subtree_child0.*subtree_child1.*$""",
    ):
      my_bt.validate_id_uniqueness()

  def test_validate_detects_accidental_violation(self):
    my_bt = bt.BehaviorTree('my_bt')
    move_home = bt.Fail(name='move_home')
    pick_up = bt.Fail(name='pick_up')
    place = bt.Fail(name='place')
    my_bt.set_root(
        bt.Sequence(name='subtree_sequence').set_children(
            move_home, pick_up, move_home, place
        )
    )
    # This changes both move_home nodes as they are the same object
    move_home.generate_and_set_unique_id()

    with self.assertRaisesRegex(
        solutions_errors.InvalidArgumentError,
        """^.*violates uniqueness.*
.*contains 2 nodes with id .*move_home.*move_home.*$""",
    ):
      my_bt.validate_id_uniqueness()

  def test_validates_multiple_node_and_tree_ids(self):
    my_bt = bt.BehaviorTree('my_bt', tree_id='tree_id')
    my_bt.set_root(
        bt.Sequence(node_id=1).set_children(
            bt.SubTree(
                node_id=10,
                behavior_tree=bt.BehaviorTree(
                    name='violates_4_and_2_times',
                    tree_id='tree_id_3x',
                    root=bt.Sequence(
                        node_id=1,
                        children=[
                            bt.Fail(name='4x_0', node_id=44),
                            bt.Fail(name='4x_1', node_id=44),
                            bt.Fail(name='2x_0', node_id=22),
                            bt.Fail(name='ok', node_id=13),
                            bt.Fail(name='4x_2', node_id=44),
                            bt.Fail(name='2x_1', node_id=22),
                            bt.Fail(name='4x_3', node_id=44),
                            bt.SubTree(
                                node_id=17,
                                behavior_tree=bt.BehaviorTree(
                                    tree_id='tree_id_3x',
                                    name='sub_sub_tree0',
                                    root=bt.Fail(),
                                ),
                            ),
                        ],
                    ),
                ),
            ),
            bt.SubTree(
                node_id=11,
                behavior_tree=bt.BehaviorTree(
                    name='violates_2_times',
                    tree_id='tree_id_2x',
                    root=bt.Sequence(
                        node_id=1,
                        children=[
                            bt.Fail(name='2x_0', node_id=44),
                            bt.Fail(name='ok', node_id=11),
                            bt.Fail(name='2x_1', node_id=44),
                            bt.Fail(name='ok', node_id=13),
                            bt.SubTree(
                                node_id=14,
                                behavior_tree=bt.BehaviorTree(
                                    name='sub_sub_tree1',
                                    root=bt.Fail(),
                                    tree_id='tree_id_3x',
                                ),
                            ),
                        ],
                    ),
                ),
            ),
            bt.SubTree(
                node_id=12,
                behavior_tree=bt.BehaviorTree(
                    name='consistent',
                    tree_id='tree_id_unique',
                    root=bt.Sequence(
                        node_id=1,
                        children=[
                            bt.Fail(name='consistent_0', node_id=22),
                            bt.Fail(name='consistent_1', node_id=23),
                            bt.Fail(name='consistent_2', node_id=44),
                            bt.SubTree(
                                node_id=45,
                                behavior_tree=bt.BehaviorTree(
                                    name='sub_sub_tree2',
                                    root=bt.Fail(),
                                    tree_id='tree_id_2x',
                                ),
                            ),
                        ],
                    ),
                ),
            ),
        )
    )

    with self.assertRaisesRegex(
        solutions_errors.InvalidArgumentError,
        """^.*violates uniqueness.*
.*violates_4_and_2_times.*contains 4 nodes with id 44.*4x_0.*4x_1.*4x_2.*4x_3.*
.*violates_4_and_2_times.*contains 2 nodes with id 22.*2x_0.*2x_1.*
.*violates_2_times.*contains 2 nodes with id 44.*2x_0.*2x_1.*
.*contains 3 trees with id "tree_id_3x".*violates_4_and_2_times.*sub_sub_tree0\
.*sub_sub_tree1.*
.*contains 2 trees with id "tree_id_2x".*violates_2_times.*sub_sub_tree2.*$""",
    ):
      my_bt.validate_id_uniqueness()

  def test_proto_property_validates_id_uniqueness(self):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence(node_id=1, children=[bt.Sequence(node_id=1, children=[])])
    )
    # This tree has duplicate node IDs (1).
    with self.assertRaises(solutions_errors.InvalidArgumentError):
      _ = my_bt.proto

  def test_proto_property_validates_id_uniqueness_once(self):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.SubTree(
            behavior_tree=bt.BehaviorTree(
                name='subtree',
                root=bt.Sequence(children=[]),
            )
        ).set_decorators(
            bt.Decorators(
                condition=bt.SubTreeCondition(
                    tree=bt.BehaviorTree(
                        name='condition_tree',
                        root=bt.Sequence(children=[]),
                    )
                )
            )
        )
    )

    with mock.patch.object(
        bt.BehaviorTree, 'validate_id_uniqueness', autospec=True
    ) as mock_validate:
      _ = my_bt.proto

      # It should be called exactly once, on the top level tree. Subtrees should
      # not re-trigger validation.
      mock_validate.assert_called_once_with(my_bt)

  def test_proto_property_allows_multiple_unique_signatures(self):
    script1 = _make_python_script_with_generated_signature('Params', 'Return')
    script2 = _make_python_script_with_generated_signature('Params', 'Return')
    script3 = _make_python_script_with_generated_signature('OtherParams', '')
    script4 = _make_python_script_with_generated_signature('OtherParams', '')
    script5 = _make_python_script_with_generated_signature('', 'OtherReturn')
    script6 = _make_python_script_with_generated_signature('', 'OtherReturn')
    my_bt = bt.BehaviorTree(
        name='My BT',
        root=bt.Sequence(
            children=[
                bt.Task(action=script1),
                bt.Task(action=script2),
                bt.Task(action=script3),
                bt.Task(action=script4),
                bt.Task(action=script5),
                bt.Task(action=script6),
            ]
        ),
    )
    my_bt.set_asset_metadata(id='ai.intrinsic.my_bt', vendor='Intrinsic')
    my_bt.set_signature(_make_generated_signature('Params', 'Return'))

    # Should not raise
    _ = my_bt.proto

  @parameterized.named_parameters(
      dict(
          testcase_name='params_only',
          script=_make_python_script_with_generated_signature(
              param_msg='Params'
          ),
      ),
      dict(
          testcase_name='return_only',
          script=_make_python_script_with_generated_signature(
              return_msg='Return'
          ),
      ),
      dict(
          testcase_name='params_and_return',
          script=_make_python_script_with_generated_signature(
              param_msg='Params',
              return_msg='Return',
          ),
      ),
  )
  def test_proto_property_detects_reused_python_script(self, script):
    my_bt = bt.BehaviorTree(
        root=bt.Sequence(
            children=[
                bt.Task(name='Script1', action=script),
                bt.Task(name='Script2', action=script),
            ]
        ),
    )
    with self.assertRaisesRegex(
        ValueError, 'Reused signatures found.*Script1.*Script2'
    ):
      _ = my_bt.proto

  def test_proto_property_detects_reused_signature_tree_and_script(self):
    sig = _make_generated_signature('Params', 'Return')
    script = code_execution.PythonScript(
        sig.with_args(),
        function_body='pass',
    )
    my_bt = bt.BehaviorTree(
        name='My BT', root=bt.Task(name='Script1', action=script)
    )
    my_bt.set_asset_metadata(id='ai.intrinsic.my_bt', vendor='Intrinsic')
    my_bt.set_signature(sig)

    with self.assertRaisesRegex(
        ValueError, 'Reused signatures found.*main behavior tree.*Script1'
    ):
      _ = my_bt.proto

  def test_proto_property_detects_deepcopied_python_script(self):
    script1 = _make_python_script_with_generated_signature('Params')
    script2 = copy.deepcopy(script1)
    my_bt = bt.BehaviorTree(
        root=bt.Sequence(
            children=[
                bt.Task(action=script1),
                bt.Task(action=script2),
            ]
        ),
    )
    with self.assertRaisesRegex(ValueError, 'Reused signatures found'):
      _ = my_bt.proto

  def test_proto_property_allows_same_parameter_and_return_name_on_single_node(
      self,
  ):
    script = _make_python_script_with_generated_signature(
        param_msg='Message',
        return_msg='Message',
    )
    my_bt = bt.BehaviorTree(root=bt.Task(action=script))

    # Should not raise
    _ = my_bt.proto

  def test_proto_property_allows_reusing_non_unique_signatures(
      self,
  ):
    # User-defined signatures (not generated with the ProtoBuilder) can be
    # reused in a single tree. We assume the user knows what they are doing.
    fds = descriptor_pb2.FileDescriptorSet()
    file_proto = descriptor_pb2.FileDescriptorProto(
        name='node.proto',
        package='pkg',
    )
    file_proto.message_type.add(name='Params')
    file_proto.message_type.add(name='Return')
    fds.file.append(file_proto)
    sig = proto_building.Signature(
        parameter_message_full_name='pkg.Params',
        return_value_message_full_name='pkg.Return',
        file_descriptor_set=fds,
    )
    script = code_execution.PythonScript(
        sig.with_args(),
        function_body='pass',
    )
    my_bt = bt.BehaviorTree(
        name='My BT',
        root=bt.Sequence(
            children=[
                bt.Task(action=script),
                bt.Task(action=script),
            ]
        ),
    )
    my_bt.set_asset_metadata(id='ai.intrinsic.my_bt', vendor='Intrinsic')
    my_bt.set_signature(sig)

    # Should not raise
    _ = my_bt.proto

  def test_finds_node(self):
    my_bt = bt.BehaviorTree('my_bt', tree_id='tree')
    my_bt.set_root(
        bt.Sequence(name='root_node', node_id=1).set_children(
            bt.Task(
                name='child_node',
                action=behavior_call.Action(skill_id='ai.intrinsic.skill-0'),
                node_id=2,
            )
        )
    )

    self.assertEqual(
        my_bt.find_tree_and_node_id('root_node'),
        bt.NodeIdentifier(tree_id='tree', node_id=1),
    )
    self.assertEqual(
        my_bt.find_tree_and_node_id('child_node'),
        bt.NodeIdentifier(tree_id='tree', node_id=2),
    )
    self.assertEqual(
        my_bt.find_tree_and_node_ids('root_node'),
        [bt.NodeIdentifier(tree_id='tree', node_id=1)],
    )
    self.assertEqual(
        my_bt.find_tree_and_node_ids('child_node'),
        [bt.NodeIdentifier(tree_id='tree', node_id=2)],
    )

  def test_find_nodes_by_name(self):
    my_bt = bt.BehaviorTree('my_bt', tree_id='tree')
    my_bt.set_root(
        bt.Sequence(name='root_node', node_id=1).set_children(
            bt.Task(
                name='child_node',
                action=behavior_call.Action(skill_id='ai.intrinsic.skill-0'),
                node_id=2,
            ),
            bt.Task(
                name='same name',
                action=behavior_call.Action(skill_id='ai.intrinsic.skill-0'),
                node_id=3,
            ),
            bt.Task(
                name='same name',
                action=behavior_call.Action(skill_id='ai.intrinsic.skill-0'),
                node_id=4,
            ),
        )
    )

    nodes = my_bt.find_nodes_by_name('child_node')
    self.assertLen(nodes, 1)
    self.assertEqual(nodes[0].node_id, 2)
    self.assertEqual(nodes[0].name, 'child_node')

    nodes = my_bt.find_nodes_by_name('same name')
    self.assertLen(nodes, 2)
    self.assertEqual(nodes[0].node_id, 3)
    self.assertEqual(nodes[0].name, 'same name')
    self.assertEqual(nodes[1].node_id, 4)
    self.assertEqual(nodes[1].name, 'same name')

  def test_find_node_by_id(self):
    my_bt = bt.BehaviorTree('my_bt', tree_id='tree')
    my_bt.set_root(
        bt.Sequence(name='root_node', node_id=1).set_children(
            bt.Task(
                name='child_node',
                action=behavior_call.Action(skill_id='ai.intrinsic.skill-0'),
                node_id=2,
            ),
            bt.Task(
                name='second_child',
                action=behavior_call.Action(skill_id='ai.intrinsic.skill-0'),
                node_id=3,
            ),
        )
    )

    node = my_bt.find_node_by_id(1)
    self.assertIsNotNone(node)
    self.assertEqual(node.node_id, 1)
    self.assertEqual(node.name, 'root_node')

    node = my_bt.find_node_by_id(2)
    self.assertIsNotNone(node)
    self.assertEqual(node.node_id, 2)
    self.assertEqual(node.name, 'child_node')

    node = my_bt.find_node_by_id(3)
    self.assertIsNotNone(node)
    self.assertEqual(node.node_id, 3)
    self.assertEqual(node.name, 'second_child')

    node = my_bt.find_node_by_id(400)
    self.assertIsNone(node)

  def test_find_node_validates(self):
    my_bt = bt.BehaviorTree('my_bt', tree_id='tree')
    my_bt.set_root(
        bt.Sequence(name='root_node', node_id=1).set_children(
            bt.Fail(name='child_node'),
            bt.Fail(name='duplicate', node_id=3),
            bt.Fail(name='duplicate', node_id=4),
        )
    )

    with self.assertRaises(solutions_errors.NotFoundError):
      my_bt.find_tree_and_node_id('unknown')
    self.assertEqual(my_bt.find_tree_and_node_ids('unknown'), [])

    with self.assertRaises(solutions_errors.InvalidArgumentError):
      my_bt.find_tree_and_node_id('duplicate')
    self.assertEqual(
        my_bt.find_tree_and_node_ids('duplicate'),
        [
            bt.NodeIdentifier(tree_id='tree', node_id=3),
            bt.NodeIdentifier(tree_id='tree', node_id=4),
        ],
    )

    with self.assertRaises(solutions_errors.InvalidArgumentError):
      my_bt.find_tree_and_node_id('child_node')
    with self.assertRaises(solutions_errors.InvalidArgumentError):
      my_bt.find_tree_and_node_ids('child_node')

  def test_get_node_identifier_from_reference(self):
    child3 = bt.Fail(name='some_child', node_id=3)
    sub_tree_child = bt.Fail(name='sub_tree_child', node_id=10)
    my_bt = bt.BehaviorTree('my_bt', tree_id='tree')
    my_bt.set_root(
        bt.Sequence(name='root_node', node_id=1).set_children(
            bt.SubTree(
                behavior_tree=bt.BehaviorTree(
                    root=sub_tree_child, tree_id='sub-tree'
                )
            ),
            child3,
        )
    )

    some_child_id = bt.NodeIdentifier(tree_id='tree', node_id=3)
    sub_tree_child_id = bt.NodeIdentifier(tree_id='sub-tree', node_id=10)
    # get_node_identifier must accept: NodeIdentifier directly, a node name, a
    # node id, or a node object
    self.assertEqual(
        my_bt.get_node_identifier(some_child_id),
        some_child_id,
    )

    self.assertEqual(
        my_bt.get_node_identifier(bt.NodeName('some_child')), some_child_id
    )
    self.assertEqual(
        my_bt.get_node_identifier(bt.NodeName('sub_tree_child')),
        sub_tree_child_id,
    )

    self.assertEqual(my_bt.get_node_identifier(bt.NodeId(3)), some_child_id)
    self.assertEqual(
        my_bt.get_node_identifier(bt.NodeId(10)), sub_tree_child_id
    )

    self.assertEqual(my_bt.get_node_identifier(child3), some_child_id)
    self.assertEqual(
        my_bt.get_node_identifier(sub_tree_child), sub_tree_child_id
    )

  @parameterized.named_parameters(
      dict(
          testcase_name='no_autogenerate_missing_ids',
          autogenerate_missing_ids=False,
      ),
      dict(
          testcase_name='autogenerate_missing_ids',
          autogenerate_missing_ids=True,
      ),
  )
  def test_get_node_identifier_from_reference_fails_not_finding_node(
      self, autogenerate_missing_ids
  ):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.SubTree(behavior_tree=bt.BehaviorTree(root=bt.Fail())),
            bt.Fail(name='some_child'),
        )
    )

    with self.assertRaises(ValueError):
      my_bt.get_node_identifier(
          bt.NodeName('unknown'),
          autogenerate_missing_ids=autogenerate_missing_ids,
      )
    with self.assertRaises(ValueError):
      my_bt.get_node_identifier(
          bt.NodeId(99), autogenerate_missing_ids=autogenerate_missing_ids
      )

    # The node must be the actual node in the tree not a similar node
    with self.assertRaises(ValueError):
      my_bt.get_node_identifier(
          bt.Fail(name='some_child'),
          autogenerate_missing_ids=autogenerate_missing_ids,
      )

  @parameterized.named_parameters(
      dict(
          testcase_name='no_autogenerate_missing_ids',
          autogenerate_missing_ids=False,
      ),
      dict(
          testcase_name='autogenerate_missing_ids',
          autogenerate_missing_ids=True,
      ),
  )
  def test_get_node_identifier_from_reference_fails_non_unique_node(
      self, autogenerate_missing_ids
  ):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.Fail(name='some_child', node_id=10),
            bt.Fail(name='some_child'),
            bt.SubTree(behavior_tree=bt.BehaviorTree(root=bt.Fail(node_id=10))),
        )
    )

    with self.assertRaises(ValueError):
      my_bt.get_node_identifier(
          bt.NodeName('some_child'),
          autogenerate_missing_ids=autogenerate_missing_ids,
      )
    with self.assertRaises(ValueError):
      my_bt.get_node_identifier(
          bt.NodeId(10), autogenerate_missing_ids=autogenerate_missing_ids
      )

  def test_get_node_identifier_from_reference_ensures_ids_from_node(self):
    # Node input by user
    some_child = bt.Fail()
    # Note: tree and nodes do not have ids set
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.Fail(name='other'),
            some_child,
        )
    )
    node_identifier = my_bt.get_node_identifier(
        some_child, autogenerate_missing_ids=True
    )
    expected_node_identifier = bt.NodeIdentifier(
        tree_id=my_bt.tree_id, node_id=some_child.node_id
    )
    self.assertEqual(node_identifier, expected_node_identifier)

  def test_get_node_identifier_from_reference_ensures_ids_from_subtree_node(
      self,
  ):
    # Node input by user
    sub_tree_child = bt.Fail()
    # Note: tree and nodes do not have ids set
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.SubTree(behavior_tree=bt.BehaviorTree(root=sub_tree_child)),
            bt.Fail(),
        )
    )

    sub_tree = my_bt.root.children[0].behavior_tree
    node_identifier = my_bt.get_node_identifier(
        sub_tree_child, autogenerate_missing_ids=True
    )
    expected_node_identifier = bt.NodeIdentifier(
        tree_id=sub_tree.tree_id, node_id=sub_tree_child.node_id
    )
    self.assertEqual(node_identifier, expected_node_identifier)

  def test_get_node_identifier_from_reference_ensures_ids_from_node_name(self):
    # Note: tree and nodes do not have ids set
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.Fail(name='some_child'),
            bt.Fail(name='other'),
        )
    )

    node_identifier = my_bt.get_node_identifier(
        bt.NodeName('some_child'), autogenerate_missing_ids=True
    )
    some_child = my_bt.root.children[0]
    expected_node_identifier = bt.NodeIdentifier(
        tree_id=my_bt.tree_id, node_id=some_child.node_id
    )
    self.assertEqual(node_identifier, expected_node_identifier)

  def test_get_node_identifier_from_ref_ensures_ids_from_subtree_node_name(
      self,
  ):
    # Note: tree and nodes do not have ids set
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.SubTree(
                behavior_tree=bt.BehaviorTree(
                    root=bt.Fail(name='sub_tree_child')
                )
            ),
            bt.Fail(name='some_child'),
        )
    )

    node_identifier = my_bt.get_node_identifier(
        bt.NodeName('sub_tree_child'), autogenerate_missing_ids=True
    )
    sub_tree = my_bt.root.children[0].behavior_tree
    sub_tree_child = sub_tree.root
    expected_node_identifier = bt.NodeIdentifier(
        tree_id=sub_tree.tree_id, node_id=sub_tree_child.node_id
    )
    self.assertEqual(node_identifier, expected_node_identifier)

  def test_get_node_identifier_from_reference_ensures_ids_from_node_id(self):
    # Note: tree and nodes do not have ids set
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.Fail(node_id=42),
            bt.Fail(name='other'),
        )
    )

    node_identifier = my_bt.get_node_identifier(
        bt.NodeId(42), autogenerate_missing_ids=True
    )
    some_child = my_bt.root.children[0]
    expected_node_identifier = bt.NodeIdentifier(
        tree_id=my_bt.tree_id, node_id=some_child.node_id
    )
    self.assertEqual(node_identifier, expected_node_identifier)

  def test_get_node_identifier_from_reference_ensures_ids_from_subtree_node_id(
      self,
  ):
    # Note: tree and nodes do not have ids set
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.SubTree(behavior_tree=bt.BehaviorTree(root=bt.Fail(node_id=42))),
            bt.Fail(),
        )
    )

    node_identifier = my_bt.get_node_identifier(
        bt.NodeId(42), autogenerate_missing_ids=True
    )
    sub_tree = my_bt.root.children[0].behavior_tree
    sub_tree_child = sub_tree.root
    expected_node_identifier = bt.NodeIdentifier(
        tree_id=sub_tree.tree_id, node_id=sub_tree_child.node_id
    )
    self.assertEqual(node_identifier, expected_node_identifier)

  def test_dot_graph_empty_instance(self):
    """Tests if an empty behavior tree converts to a dot representation ok."""
    my_bt = bt.BehaviorTree()
    self.assertIsNotNone(my_bt.dot_graph())

  def test_dot_graph(self):
    """Tests if behavior tree conversion to a dot representation works."""
    my_bt = bt.BehaviorTree('my_bt')

    my_bt.set_root(
        bt.Sequence().set_children(
            bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-0'))
        )
    )

    dot_string = """digraph my_bt {
  graph [label=my_bt labeljust=l labelloc=t]
    subgraphcluster_ {
      graph[label="" labeljust=l labelloc=t]
      {
        sequence [label=sequence shape=cds]
        {
          task_0 [label="Skill ai.intrinsic.skill-0" shape=box]
        }
          sequence -> task_0 [label=""]
      }
    }
}"""

    self.assertEqual(
        ''.join(str(my_bt.dot_graph()).split()), ''.join(dot_string.split())
    )

  @parameterized.named_parameters(
      dict(
          testcase_name='BEFORE',
          breakpoint_type=bt.BreakpointType.BEFORE,
          expected_proto_enum=behavior_tree_pb2.BehaviorTree.Breakpoint.BEFORE,
      ),
      dict(
          testcase_name='AFTER',
          breakpoint_type=bt.BreakpointType.AFTER,
          expected_proto_enum=behavior_tree_pb2.BehaviorTree.Breakpoint.AFTER,
      ),
  )
  def test_breakpoints(self, breakpoint_type, expected_proto_enum):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.Task(
                behavior_call.Action(skill_id='ai.intrinsic.skill-1')
            ).set_breakpoint(breakpoint_type),
        )
    )

    root = cast(bt.NodeWithChildren, my_bt.root)
    self.assertEqual(root.children[0].breakpoint, breakpoint_type)

    expected_proto = behavior_tree_pb2.BehaviorTree(name='my_bt')

    child = expected_proto.root.sequence.children.add()
    child.task.call_behavior.skill_id = 'ai.intrinsic.skill-1'
    child.decorators.CopyFrom(
        behavior_tree_pb2.BehaviorTree.Node.Decorators(
            breakpoint=expected_proto_enum
        )
    )

    compare.assertProto2Equal(
        self, my_bt.proto, expected_proto, ignored_fields=['tree_id']
    )

  def test_no_default_breakpoint(self):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-1'))
    )

    self.assertIsNone(my_bt.root.breakpoint)

  @parameterized.named_parameters(
      dict(
          testcase_name='BEFORE',
          breakpoint_type=bt.BreakpointType.BEFORE,
      ),
      dict(
          testcase_name='AFTER',
          breakpoint_type=bt.BreakpointType.AFTER,
      ),
  )
  def test_breakpoints_with_preexisting_decorator(self, breakpoint_type):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.Task(
                behavior_call.Action(skill_id='ai.intrinsic.skill-1')
            ).set_decorators(bt.Decorators(condition=bt.Blackboard('true'))),
        )
    )

    root = cast(bt.NodeWithChildren, my_bt.root)

    self.assertIsNone(root.children[0].breakpoint)

    root.children[0].set_breakpoint(breakpoint_type)
    self.assertEqual(root.children[0].breakpoint, breakpoint_type)

  def test_disable_enable_node(self):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.Task(
                behavior_call.Action(skill_id='ai.intrinsic.skill-1')
            ).disable_execution(),
        )
    )

    node_execution_settings = (
        behavior_tree_pb2.BehaviorTree.Node.ExecutionSettings(
            mode=behavior_tree_pb2.BehaviorTree.Node.ExecutionSettings.DISABLED
        )
    )
    node_execution_mode = bt.NodeExecutionMode.from_proto(
        node_execution_settings.mode
    )

    root = cast(bt.NodeWithChildren, my_bt.root)
    self.assertEqual(root.children[0].execution_mode, node_execution_mode)

    expected_proto = behavior_tree_pb2.BehaviorTree(name='my_bt')

    child = expected_proto.root.sequence.children.add()
    child.task.call_behavior.skill_id = 'ai.intrinsic.skill-1'
    child.decorators.CopyFrom(
        behavior_tree_pb2.BehaviorTree.Node.Decorators(
            execution_settings=node_execution_settings
        )
    )

    compare.assertProto2Equal(
        self, my_bt.proto, expected_proto, ignored_fields=['tree_id']
    )

    my_bt.root.children[0].enable_execution()

    child.decorators.CopyFrom(behavior_tree_pb2.BehaviorTree.Node.Decorators())
    compare.assertProto2Equal(
        self, my_bt.proto, expected_proto, ignored_fields=['tree_id']
    )

  def test_no_node_execution_mode(self):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-1'))
    )

    # By default, execution_settings are not set
    expected_proto = behavior_tree_pb2.BehaviorTree.Node()
    expected_proto.task.call_behavior.skill_id = 'ai.intrinsic.skill-1'
    compare.assertProto2Equal(
        self, my_bt.root.proto, expected_proto, ignored_fields=['id']
    )
    self.assertEqual(
        my_bt.root.execution_mode,
        bt.NodeExecutionMode.from_proto(
            behavior_tree_pb2.BehaviorTree.Node.ExecutionSettings.NORMAL
        ),
    )

  def test_disable_node_with_result_state(self):
    my_bt = bt.BehaviorTree('my_bt')
    my_bt.set_root(
        bt.Sequence().set_children(
            bt.Task(
                behavior_call.Action(skill_id='ai.intrinsic.skill-1')
            ).disable_execution(result_state=bt.DisabledResultState.FAILED),
        )
    )

    node_execution = behavior_tree_pb2.BehaviorTree.Node.ExecutionSettings(
        mode=behavior_tree_pb2.BehaviorTree.Node.ExecutionSettings.DISABLED,
        disabled_result_state=(
            behavior_tree_pb2.BehaviorTree.Node.ExecutionSettings.FAILED
        ),
    )
    node_execution_mode = bt.NodeExecutionMode.from_proto(node_execution.mode)

    root = cast(bt.NodeWithChildren, my_bt.root)
    self.assertEqual(root.children[0].execution_mode, node_execution_mode)

    expected_proto = behavior_tree_pb2.BehaviorTree(name='my_bt')

    child = expected_proto.root.sequence.children.add()
    child.task.call_behavior.skill_id = 'ai.intrinsic.skill-1'
    child.decorators.CopyFrom(
        behavior_tree_pb2.BehaviorTree.Node.Decorators(
            execution_settings=node_execution
        )
    )

    compare.assertProto2Equal(
        self, my_bt.proto, expected_proto, ignored_fields=['tree_id']
    )


class BehaviorTreeVisitorTest(absltest.TestCase):
  """Tests the visitor function for BehaviorTrees."""

  def setUp(self):
    super().setUp()
    self.visited_names = []
    self.visited_trees = []

  def visit_callback(
      self,
      containing_tree: bt.BehaviorTree,
      tree_object: Union[bt.BehaviorTree, bt.Node, bt.Condition],
  ) -> None:
    self.visited_trees.append(containing_tree.name)
    if isinstance(tree_object, bt.BehaviorTree | bt.Node):
      self.visited_names.append(tree_object.name)
    elif isinstance(tree_object, bt.Blackboard):
      self.visited_names.append(tree_object.cel_expression)
    elif isinstance(tree_object, bt.Condition):
      self.visited_names.append(tree_object.__class__.__name__)
    else:
      raise TypeError(f'Did not expect a {tree_object.__class__.__name__}')

  def test_visits_simple_tree(self):
    """Tests if a node in a simple tree is visited."""
    my_bt = bt.BehaviorTree(name='my_bt')
    my_bt.set_root(
        bt.Sequence(name='seq').set_children(
            bt.Task(
                name='task',
                action=behavior_call.Action(skill_id='ai.intrinsic.skill-1'),
            )
        )
    )

    my_bt.visit(self.visit_callback)
    self.assertEqual(self.visited_names, ['my_bt', 'seq', 'task'])

  def test_visits_all_tree(self):
    """Test if a tree with all node types is visited recursively."""
    my_bt = bt.BehaviorTree(name='all_tree')
    my_bt.set_root(
        bt.Sequence(name='main_sequence').set_children(
            bt.Task(
                name='task',
                action=behavior_call.Action(skill_id='ai.intrinsic.skill-1'),
            ),
            bt.SubTree(
                name='subtree_node',
                behavior_tree=bt.BehaviorTree(
                    name='subtree_tree', root=bt.Fail(name='subtree_root')
                ),
            ),
            bt.Fail(name='fail'),
            bt.Sequence(
                name='sequence',
                children=[
                    bt.Fail(name='sequence_child0'),
                    bt.Fail(name='sequence_child1'),
                ],
            ),
            bt.Parallel(
                name='parallel',
                children=[
                    bt.Fail(name='parallel_child0'),
                    bt.Fail(name='parallel_child1'),
                ],
            ),
            bt.Selector(
                name='selector',
                children=[
                    bt.Fail(name='selector_child0'),
                    bt.Fail(name='selector_child1'),
                ],
            ),
            bt.Selector(
                name='selector_branches',
                branches=[
                    bt.Selector.Branch(
                        condition=None,
                        node=bt.Fail(name='selector_branches_child0'),
                    ),
                    bt.Selector.Branch(
                        condition=bt.Blackboard(
                            cel_expression='selector_condition'
                        ),
                        node=bt.Fail(name='selector_branches_child1'),
                    ),
                ],
            ),
            bt.Retry(
                name='retry',
                child=bt.Fail(name='retry_child'),
                recovery=bt.Fail(name='retry_recovery'),
            ),
            bt.Fallback(
                name='fallback',
                tries=[
                    bt.Fail(name='fallback_child0'),
                    bt.Fail(name='fallback_child1'),
                ],
            ),
            bt.Loop(
                name='loop',
                while_condition=bt.Blackboard(cel_expression='loop_condition'),
                do_child=bt.Fail(name='do_child'),
            ),
            bt.Branch(
                name='branch',
                if_condition=bt.Blackboard(cel_expression='branch_condition'),
                then_child=bt.Fail(name='branch_then'),
                else_child=bt.Fail(name='branch_else'),
            ),
            bt.Data(name='data'),
            bt.Debug(name='debug'),
        )
    )

    my_bt.visit(self.visit_callback)
    self.assertEqual(
        self.visited_names,
        [
            'all_tree',
            'main_sequence',
            'task',
            'subtree_node',
            'subtree_tree',
            'subtree_root',
            'fail',
            'sequence',
            'sequence_child0',
            'sequence_child1',
            'parallel',
            'parallel_child0',
            'parallel_child1',
            'selector',
            'selector_child0',
            'selector_child1',
            'selector_branches',
            'selector_branches_child0',
            'selector_condition',
            'selector_branches_child1',
            'retry',
            'retry_child',
            'retry_recovery',
            'fallback',
            'fallback_child0',
            'fallback_child1',
            'loop',
            'loop_condition',
            'do_child',
            'branch',
            'branch_condition',
            'branch_then',
            'branch_else',
            'data',
            'debug',
        ],
    )

  def test_visits_containing_tree(self):
    """Test if the containing_tree is correctly set."""
    my_bt = bt.BehaviorTree(name='all_tree')
    my_bt.set_root(
        bt.Sequence(name='main_sequence').set_children(
            bt.SubTree(
                name='subtree_node',
                behavior_tree=bt.BehaviorTree(
                    name='subtree_tree', root=bt.Fail(name='subtree_root')
                ),
            ),
            bt.Loop(
                name='loop',
                while_condition=bt.SubTreeCondition(
                    tree=bt.BehaviorTree(
                        name='loop_condition_subtree',
                        root=bt.Fail(name='loop_condition_subtree_root'),
                    )
                ),
                do_child=bt.Fail(name='do_child'),
            ),
        )
    )

    my_bt.visit(self.visit_callback)
    self.assertEqual(
        self.visited_names,
        [
            'all_tree',
            'main_sequence',
            'subtree_node',
            'subtree_tree',
            'subtree_root',
            'loop',
            'SubTreeCondition',
            'loop_condition_subtree',
            'loop_condition_subtree_root',
            'do_child',
        ],
    )
    self.assertEqual(
        self.visited_trees,
        [
            'all_tree',
            'all_tree',
            'all_tree',
            'subtree_tree',
            'subtree_tree',
            'all_tree',
            'all_tree',
            'loop_condition_subtree',
            'loop_condition_subtree',
            'all_tree',
        ],
    )

  def test_visits_all_decorators(self):
    """Test if all node types visit their decorators."""
    my_bt = bt.BehaviorTree(name='all_tree')
    my_bt.set_root(
        bt.Sequence(name='main_sequence').set_children(
            bt.Task(
                name='task',
                action=behavior_call.Action(skill_id='ai.intrinsic.skill-1'),
            ),
            bt.SubTree(name='subtree'),
            bt.Fail(name='fail'),
            bt.Sequence(name='sequence'),
            bt.Parallel(name='parallel'),
            bt.Selector(name='selector'),
            bt.Retry(name='retry'),
            bt.Fallback(name='fallback'),
            bt.Loop(name='loop'),
            bt.Branch(name='branch'),
            bt.Data(name='data'),
        )
    )
    for num, child in enumerate(my_bt.root.children):
      child.set_decorators(
          bt.Decorators(
              condition=bt.Blackboard(cel_expression=f'decorator{num}')
          )
      )

    my_bt.visit(self.visit_callback)
    self.assertEqual(
        self.visited_names,
        [
            'all_tree',
            'main_sequence',
            'decorator0',
            'task',
            'decorator1',
            'subtree',
            'decorator2',
            'fail',
            'decorator3',
            'sequence',
            'decorator4',
            'parallel',
            'decorator5',
            'selector',
            'decorator6',
            'retry',
            'decorator7',
            'fallback',
            'decorator8',
            'loop',
            'decorator9',
            'branch',
            'decorator10',
            'data',
        ],
    )

  def test_visits_condition_tree(self):
    """Test if a tree visits conditions recursively."""
    my_cond = bt.AllOf(
        conditions=[
            bt.AnyOf(
                conditions=[
                    bt.Blackboard(cel_expression='allof_anyof0'),
                    bt.Blackboard(cel_expression='allof_anyof1'),
                ]
            ),
            bt.Blackboard(cel_expression='allof_blackboard'),
            bt.Not(condition=bt.Blackboard(cel_expression='allof_not')),
            bt.SubTreeCondition(
                tree=bt.BehaviorTree(
                    name='allof_subtree',
                    root=bt.Fail(name='allof_subtree_root'),
                )
            ),
        ]
    )

    def rename_cond(cond: bt.Condition, prefix: str) -> None:
      cond.conditions[0].conditions[0].cel_expression = (
          cond.conditions[0]
          .conditions[0]
          .cel_expression.replace('allof', f'{prefix}_allof')
      )
      cond.conditions[0].conditions[1].cel_expression = (
          cond.conditions[0]
          .conditions[1]
          .cel_expression.replace('allof', f'{prefix}_allof')
      )
      cond.conditions[1].cel_expression = cond.conditions[
          1
      ].cel_expression.replace('allof', f'{prefix}_allof')
      cond.conditions[2].condition.cel_expression = cond.conditions[
          2
      ].condition.cel_expression.replace('allof', f'{prefix}_allof')
      cond.conditions[3].tree.name = cond.conditions[3].tree.name.replace(
          'allof', f'{prefix}_allof'
      )
      cond.conditions[3].tree.root.name = cond.conditions[
          3
      ].tree.root.name.replace('allof', f'{prefix}_allof')

    my_while = copy.deepcopy(my_cond)
    rename_cond(my_while, 'while')
    my_branch = copy.deepcopy(my_cond)
    rename_cond(my_branch, 'branch')
    my_decorator_cond = copy.deepcopy(my_cond)
    rename_cond(my_decorator_cond, 'decorator')
    my_nested_decorator_cond = copy.deepcopy(my_cond)
    rename_cond(my_nested_decorator_cond, 'nested_decorator')
    # The root node of the subtree condition of my_decorator has another
    # decorator condition
    my_decorator_cond.conditions[3].tree.root.set_decorators(
        bt.Decorators(condition=my_nested_decorator_cond)
    )

    my_bt = bt.BehaviorTree(name='all_tree')
    my_bt.set_root(
        bt.Sequence(name='main_sequence').set_children(
            bt.Fail(name='fail_with_decorator'),
            bt.Loop(
                name='loop',
                while_condition=my_while,
                do_child=bt.Fail(name='do_child'),
            ),
            bt.Branch(
                name='branch',
                if_condition=my_branch,
                then_child=bt.Fail(name='branch_then'),
                else_child=bt.Fail(name='branch_else'),
            ),
        )
    )
    my_bt.root.children[0].set_decorators(
        bt.Decorators(condition=my_decorator_cond)
    )

    my_bt.visit(self.visit_callback)
    self.assertEqual(
        self.visited_names,
        [
            'all_tree',
            'main_sequence',
            'AllOf',
            'AnyOf',
            'decorator_allof_anyof0',
            'decorator_allof_anyof1',
            'decorator_allof_blackboard',
            'Not',
            'decorator_allof_not',
            'SubTreeCondition',
            'decorator_allof_subtree',
            'AllOf',
            'AnyOf',
            'nested_decorator_allof_anyof0',
            'nested_decorator_allof_anyof1',
            'nested_decorator_allof_blackboard',
            'Not',
            'nested_decorator_allof_not',
            'SubTreeCondition',
            'nested_decorator_allof_subtree',
            'nested_decorator_allof_subtree_root',
            'decorator_allof_subtree_root',
            'fail_with_decorator',
            'loop',
            'AllOf',
            'AnyOf',
            'while_allof_anyof0',
            'while_allof_anyof1',
            'while_allof_blackboard',
            'Not',
            'while_allof_not',
            'SubTreeCondition',
            'while_allof_subtree',
            'while_allof_subtree_root',
            'do_child',
            'branch',
            'AllOf',
            'AnyOf',
            'branch_allof_anyof0',
            'branch_allof_anyof1',
            'branch_allof_blackboard',
            'Not',
            'branch_allof_not',
            'SubTreeCondition',
            'branch_allof_subtree',
            'branch_allof_subtree_root',
            'branch_then',
            'branch_else',
        ],
    )


class BehaviorTreeNodeOnFailureTest(absltest.TestCase):
  """Tests BehaviorTree.Node extended status decorator support."""

  def test_emit_extended_status(self):
    """Tests if BehaviorTree.Decorator.on_failure is correctly constructed."""
    node = bt.Sequence()
    node.on_failure.emit_extended_status(
        'ai.intrinsic.testing',
        4567,
        user_message='ext message',
        debug_message='int message',
        title='My title',
        to_blackboard_key='blackboard_foo',
    )

    node_proto = text_format.Parse(
        """
        decorators {
          on_failure {
            emit_extended_status {
              to_blackboard_key: "blackboard_foo"
              extended_status {
                status_code {
                  component: "ai.intrinsic.testing"
                  code: 4567
                }
                title: "My title"
                user_report {
                  message: "ext message"
                }
                debug_report {
                  message: "int message"
                }
              }
            }
          }
        }
        sequence {}
        """,
        behavior_tree_pb2.BehaviorTree.Node(),
    )

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_reads_failure_settings(self):
    """Tests if BehaviorTree.Decorator.on_failure is read correctly."""
    node_proto = text_format.Parse(
        """
        decorators {
          on_failure {
            emit_extended_status {
              to_blackboard_key: "blackboard_foo"
              extended_status {
                status_code {
                  component: "ai.intrinsic.testing"
                  code: 4567
                }
                title: "My title"
                user_report {
                  message: "ext message"
                }
                debug_report {
                  message: "int message"
                }
              }
            }
          }
        }
        sequence {}
        """,
        behavior_tree_pb2.BehaviorTree.Node(),
    )
    node = bt.Node.create_from_proto(node_proto)

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_emit_extended_status_to(self):
    """Tests if BehaviorTree.Decorator.on_failure is correctly constructed."""
    node = bt.Sequence().on_failure.emit_extended_status_to('blackboard_foo')

    node_proto = text_format.Parse(
        """
        decorators {
          on_failure {
            emit_extended_status {
              to_blackboard_key: "blackboard_foo"
            }
          }
        }
        sequence {}
        """,
        behavior_tree_pb2.BehaviorTree.Node(),
    )

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_build_selective_recovery_tree(self):
    """Tests if expected fallback tree is correctly constructed."""
    node = bt.Retry(
        retry_counter_key='retry_counter',
        child=bt.Task(
            # In real code this would be skills.ai.intrinsic.do_it()
            behavior_call.Action(skill_id='ai.intrinsic.do_it')
        ).on_failure.emit_extended_status_to('task_error'),
        recovery=bt.Fallback(
            tries=[
                bt.Sequence(name='recovery1').set_decorators(
                    bt.Decorators(
                        condition=bt.ExtendedStatusMatch(
                            'task_error',
                            bt.ExtendedStatusMatch.MatchStatusCode(
                                'ai.intrinsic.do_it', 2101
                            ),
                        ),
                    ),
                ),
                bt.Parallel(name='recovery2').set_decorators(
                    bt.Decorators(
                        condition=bt.ExtendedStatusMatch(
                            'task_error',
                            bt.ExtendedStatusMatch.MatchStatusCode(
                                'ai.intrinsic.do_it', 2202
                            ),
                        )
                    ),
                ),
                # Last resort, may often not be useful but should rather be
                # reported up
                bt.Sequence(name='fallback_recovery'),
            ]
        ),
    )

    node_proto = text_format.Parse(
        """
        retry {
          child {
            decorators {
              on_failure {
                emit_extended_status {
                  to_blackboard_key: "task_error"
                }
              }
            }
            task {
              call_behavior {
                skill_id: "ai.intrinsic.do_it"
              }
            }
          }
          retry_counter_blackboard_key: "retry_counter"
          recovery {
            fallback {
              tries {
                node {
                  name: "recovery1"
                  decorators {
                    condition {
                      status_match {
                        blackboard_key: "task_error"
                        status_code {
                          component: "ai.intrinsic.do_it"
                          code: 2101
                        }
                      }
                    }
                  }
                  sequence {}
                }
              }
              tries {
                node {
                  name: "recovery2"
                  decorators {
                    condition {
                      status_match {
                        blackboard_key: "task_error"
                        status_code {
                          component: "ai.intrinsic.do_it"
                          code: 2202
                        }
                      }
                    }
                  }
                  parallel {}
                }
              }
              tries {
                node {
                  name: "fallback_recovery"
                  sequence {}
                }
              }
            }
          }
        }
        """,
        behavior_tree_pb2.BehaviorTree.Node(),
    )

    compare.assertProto2Equal(self, node.proto, node_proto)


class BehaviorTreeTaskTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.Task."""

  def test_init(self):
    """Tests if BehaviorTree.Task is correctly constructed."""
    node = bt.Task(
        behavior_call.Action(skill_id='ai.intrinsic.skill-0'), name='skill 0'
    )
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='skill 0')
    node_proto.task.call_behavior.skill_id = 'ai.intrinsic.skill-0'
    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_with_code_execution(self):
    script = code_execution.PythonScript(
        proto_building.Signature().with_args(), function_body='pass'
    )
    node = bt.Task(script, name='py script')
    expected_node_proto = behavior_tree_pb2.BehaviorTree.Node(name='py script')
    expected_node_proto.task.execute_code.CopyFrom(script.proto)
    compare.assertProto2Equal(self, node.proto, expected_node_proto)

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    node = bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-0'))
    self.assertEqual(
        str(node),
        'Task(action=behavior_call.Action(skill_id="ai.intrinsic.skill-0"))',
    )

  def test_node_type(self):
    self.assertEqual(bt.Task.node_type, 'task')
    node = bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-0'))
    self.assertEqual(node.node_type, 'task')

  def test_result_with_action(self):
    bb_value = blackboard_value.BlackboardValue.create_toplevel_value(
        empty_pb2.Empty, 'bar'
    )
    action = mock.MagicMock(spec=actions.ActionBase)
    action.result = bb_value
    node = bt.Task(action)

    self.assertIs(node.result, bb_value)

  def test_result_with_code_execution(self):
    script = code_execution.PythonScript(
        proto_building.Signature(
            return_value_message_full_name=(
                'intrinsic_proto.test_data.TestSkillParams'
            ),
            file_descriptor_set=descriptors.gen_file_descriptor_set(
                test_skill_params_pb2.TestSkillParams.DESCRIPTOR
            ),
        ).with_args(),
        function_body='pass',
        return_value_key='the_result',
    )
    node = bt.Task(script)

    bb_value = node.result

    self.assertEqual(bb_value.value_access_path(), 'the_result')
    self.assertEqual(
        bb_value.my_double.value_access_path(), 'the_result.my_double'
    )

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    node = bt.Task(
        behavior_call.Action(skill_id='ai.intrinsic.skill-0'), name='foo'
    )

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.task.call_behavior.skill_id = 'ai.intrinsic.skill-0'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

    node.set_decorators(_create_test_decorator())
    node_proto.decorators.condition.blackboard.cel_expression = 'foo'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

  def test_from_proto_with_state(self):
    """Tests if conversion from a proto representation maintains the state."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(
        name='foo', state=behavior_tree_pb2.BehaviorTree.State.SUCCEEDED
    )
    node_proto.task.call_behavior.skill_id = 'ai.intrinsic.skill-0'

    node = bt.Node.create_from_proto(node_proto)
    self.assertEqual(node.state, bt.NodeState.SUCCEEDED)

  def test_to_proto_and_from_proto_call_behavior(self):
    """Tests if conversion to and from a proto representation works.

    This tests the specific case of using the call_behavior oneof option.
    """
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.task.call_behavior.skill_id = 'ai.intrinsic.skill-0'

    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

  def test_to_proto_and_from_proto_code_execution(self):
    """Tests if conversion to and from a proto representation works.

    This tests the specific case of using the execute_code oneof option.
    """
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.task.execute_code.python_code.function_body = '  test_code()'

    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

  def test_attributes(self):
    """Tests the name and node_id attributes."""
    my_node = bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-0'))
    self.assertIsNone(my_node.node_id)
    my_node.name = 'foo'
    my_node.node_id = 42
    self.assertEqual(my_node.name, 'foo')
    self.assertEqual(my_node.node_id, 42)

  def test_attribute_state(self):
    """Tests the state attribute."""
    my_node = bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-0'))
    self.assertIsNone(my_node.state)
    with self.assertRaises(AttributeError):
      my_node.state = bt.NodeState.SUCCEEDED

  def test_generates_node_id(self):
    """Tests if generate_and_set_unique_id generates a node_id."""
    my_node = bt.Task(behavior_call.Action(skill_id='ai.intrinsic.skill-0'))
    expected_id = my_node.generate_and_set_unique_id()

    self.assertIsNotNone(my_node.node_id)
    self.assertNotEqual(my_node.node_id, '')
    self.assertEqual(my_node.node_id, expected_id)

  def test_to_proto_and_from_proto_retains_node_id(self):
    """Tests if node conversion to/from proto respects node_id."""
    my_node = bt.Task(
        behavior_call.Action(skill_id='ai.intrinsic.skill-0'), node_id=42
    )

    my_proto = behavior_tree_pb2.BehaviorTree.Node(id=42)
    my_proto.task.call_behavior.skill_id = 'ai.intrinsic.skill-0'

    compare.assertProto2Equal(self, my_node.proto, my_proto)
    compare.assertProto2Equal(
        self, bt.Node.create_from_proto(my_proto).proto, my_proto
    )

  def test_dot_graph(self):
    """Tests if node conversion to a dot representation works."""
    node = bt.Task(
        behavior_call.Action(skill_id='ai.intrinsic.skill-0'), name='foo'
    )

    dot_string = """digraph {
  task [label="foo (ai.intrinsic.skill-0)" shape=box]
}"""

    node_dot, node_root_name = node.dot_graph()
    self.assertEqual(node_root_name, 'task')
    self.assertEqual(
        ''.join(str(node_dot).split()), ''.join(dot_string.split())
    )


class BehaviorTreeSubTreeTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.SubTree."""

  def test_init(self):
    """Tests if BehaviorTree.SubTree is correctly constructed."""
    node = bt.SubTree()
    node.set_behavior_tree(
        bt.BehaviorTree(
            'some_sub_tree',
            bt.Task(behavior_call.Action(skill_id='some_skill')),
        )
    )
    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.sub_tree.tree.name = 'some_sub_tree'
    node_proto.sub_tree.tree.root.task.call_behavior.skill_id = 'some_skill'
    compare.assertProto2Equal(
        self, node.proto, node_proto, ignored_fields=['sub_tree.tree.tree_id']
    )

  def test_node_type(self):
    self.assertEqual(bt.SubTree.node_type, 'sub_tree')
    node = bt.SubTree(
        behavior_tree=bt.BehaviorTree(
            'some_sub_tree',
            bt.Task(behavior_call.Action(skill_id='some_skill')),
        )
    )
    self.assertEqual(node.node_type, 'sub_tree')

  def test_init_name(self):
    """Tests if name is correctly set during construction."""
    subtree_from_behavior_tree = bt.SubTree(
        bt.BehaviorTree(
            'some_sub_tree',
            bt.Task(behavior_call.Action(skill_id='some_skill')),
        ),
        'some name',
    )
    subtree_from_node = bt.SubTree(
        bt.Task(behavior_call.Action(skill_id='some_skill')),
        'some name',
    )

    self.assertEqual(subtree_from_behavior_tree.name, 'some name')
    self.assertEqual(subtree_from_node.name, 'some name')

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    node = bt.SubTree()
    self.assertEqual(str(node), 'SubTree()')
    node.set_behavior_tree(
        bt.BehaviorTree(
            name='some_sub_tree',
            root=behavior_call.Action(skill_id='some_skill'),
        )
    )
    self.assertEqual(
        str(node),
        'SubTree(behavior_tree=BehaviorTree(name="some_sub_tree",'
        ' root=Task(action=behavior_call.Action(skill_id="some_skill"))))',
    )

  def test_to_proto_with_empty_root_fails(self):
    """Tests if converting a SubTree node without a root to a proto fails."""
    node = bt.SubTree()
    with self.assertRaises(ValueError):
      # We disable the warning because this is statement is necessary as it will
      # raise the expected ValueError
      node.proto  # pylint: disable=pointless-statement

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    node = bt.SubTree()
    node.set_behavior_tree(
        bt.BehaviorTree(
            name='some_sub_tree',
            root=behavior_call.Action(skill_id='some_skill'),
        )
    )

    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.sub_tree.tree.name = 'some_sub_tree'
    node_proto.sub_tree.tree.root.task.call_behavior.skill_id = 'some_skill'

    compare.assertProto2Equal(
        self, node.proto, node_proto, ignored_fields=['sub_tree.tree.tree_id']
    )
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
        ignored_fields=['sub_tree.tree.tree_id'],
    )

    node.set_decorators(_create_test_decorator())
    node_proto.decorators.condition.blackboard.cel_expression = 'foo'

    compare.assertProto2Equal(
        self, node.proto, node_proto, ignored_fields=['sub_tree.tree.tree_id']
    )
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
        ignored_fields=['sub_tree.tree.tree_id'],
    )

  def test_from_proto_with_state(self):
    """Tests if conversion from a proto representation maintains the state."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(
        state=behavior_tree_pb2.BehaviorTree.State.SUCCEEDED,
    )
    node_proto.sub_tree.tree.name = 'some_sub_tree'
    node_proto.sub_tree.tree.root.task.call_behavior.skill_id = 'some_skill'

    self.assertEqual(
        bt.Node.create_from_proto(node_proto).state, bt.NodeState.SUCCEEDED
    )

  def test_attributes(self):
    """Tests the name and node_id attributes."""
    my_node = bt.SubTree(
        behavior_tree=bt.BehaviorTree(
            name='some_sub_tree',
            root=behavior_call.Action(skill_id='some_skill'),
        )
    )
    self.assertIsNone(my_node.node_id)
    my_node.name = 'foo'
    my_node.node_id = 42
    self.assertEqual(my_node.name, 'foo')
    self.assertEqual(my_node.node_id, 42)

  def test_attribute_state(self):
    """Tests the state attribute."""
    my_node = bt.SubTree(
        behavior_tree=bt.BehaviorTree(
            name='some_sub_tree',
            root=behavior_call.Action(skill_id='some_skill'),
        )
    )
    self.assertIsNone(my_node.state)
    with self.assertRaises(AttributeError):
      my_node.state = bt.NodeState.SUCCEEDED

  def test_generates_node_id(self):
    """Tests if generate_and_set_unique_id generates a node_id."""
    my_node = bt.SubTree(
        behavior_tree=bt.BehaviorTree(
            name='some_sub_tree',
            root=behavior_call.Action(skill_id='some_skill'),
        )
    )
    expected_id = my_node.generate_and_set_unique_id()

    self.assertIsNotNone(my_node.node_id)
    self.assertNotEqual(my_node.node_id, '')
    self.assertEqual(my_node.node_id, expected_id)

  def test_to_proto_and_from_proto_retains_node_id(self):
    """Tests if node conversion to/from proto respects node_id."""
    my_node = bt.SubTree(
        node_id=42,
        behavior_tree=bt.BehaviorTree(
            name='some_sub_tree',
            root=behavior_call.Action(skill_id='some_skill'),
        ),
    )

    my_proto = behavior_tree_pb2.BehaviorTree.Node(
        id=42,
        sub_tree=behavior_tree_pb2.BehaviorTree.SubtreeNode(
            tree=behavior_tree_pb2.BehaviorTree(
                name='some_sub_tree',
                root=behavior_tree_pb2.BehaviorTree.Node(
                    task=behavior_tree_pb2.BehaviorTree.TaskNode()
                ),
            )
        ),
    )
    my_proto.sub_tree.tree.root.task.call_behavior.skill_id = 'some_skill'

    compare.assertProto2Equal(self, my_node.proto, my_proto)
    compare.assertProto2Equal(
        self, bt.Node.create_from_proto(my_proto).proto, my_proto
    )

  def test_dot_graph_empty_instance(self):
    """Tests if the conversion of empty node to a dot representation works."""
    node = bt.SubTree()

    dot_string = """digraph{sub_tree [label=sub_tree shape=point]}"""

    node_dot, node_root_name = node.dot_graph()
    self.assertEqual(node_root_name, 'sub_tree')
    self.assertEqual(
        ''.join(str(node_dot).split()), ''.join(dot_string.split())
    )

  def test_dot_graph(self):
    """Tests if non-empty node conversion to a dot representation works."""
    node = bt.SubTree()
    node.set_behavior_tree(
        bt.BehaviorTree(
            name='some_sub_tree',
            root=behavior_call.Action(skill_id='some_skill'),
        )
    )

    dot_string = """digraph cluster_some_sub_tree {
  graph [label=some_sub_tree labeljust=l labelloc=t]
  {
    task_0 [label="Skill some_skill" shape=box]
  }
}"""

    node_dot, node_root_name = node.dot_graph()
    self.assertEqual(node_root_name, 'task_0')
    self.assertEqual(
        ''.join(str(node_dot).split()), ''.join(dot_string.split())
    )


class BehaviorTreeFailTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.Fail."""

  def test_init(self):
    """Tests if BehaviorTree.Fail is correctly constructed."""
    node = bt.Fail('some_failure', name='expected failure')
    node_proto = behavior_tree_pb2.BehaviorTree.Node(
        name='expected failure', fail=behavior_tree_pb2.BehaviorTree.FailNode()
    )
    on_failure = node_proto.decorators.on_failure
    on_failure.emit_extended_status.extended_status.title = 'some_failure'
    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_node_type(self):
    self.assertEqual(bt.Fail.node_type, 'fail')
    node = bt.Fail('Fail')
    self.assertEqual(node.node_type, 'fail')

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    node = bt.Fail()
    self.assertEqual(str(node), 'Fail()')
    node = bt.Fail('some_failure_message')
    self.assertEqual(str(node), 'Fail(failure_message="some_failure_message")')
    node = bt.Fail(name='my_fail', failure_message='some_failure_message')
    self.assertEqual(
        str(node),
        'Fail(name="my_fail", failure_message="some_failure_message")',
    )

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    node = bt.Fail('some_failure_message', name='expected failure')

    node_proto = behavior_tree_pb2.BehaviorTree.Node(
        name='expected failure',
        fail=behavior_tree_pb2.BehaviorTree.FailNode(),
        decorators=behavior_tree_pb2.BehaviorTree.Node.Decorators(
            on_failure=(
                behavior_tree_pb2.BehaviorTree.Node.Decorators.FailureSettings(
                    emit_extended_status=(
                        behavior_tree_pb2.BehaviorTree.Node.Decorators.FailureSettings.ExtendedStatusSettings(  # pylint: disable=line-too-long
                            extended_status=extended_status_pb2.ExtendedStatus(
                                title='some_failure_message'
                            )
                        )
                    )
                )
            )
        ),
    )

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

    node.set_decorators(_create_test_decorator())
    node_proto.decorators.condition.blackboard.cel_expression = 'foo'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

  def test_rejects_failure_message_and_extended_status_title(self):
    """Tests if conversion to string works."""
    node = bt.Fail(failure_message='Foo').on_failure.emit_extended_status(
        'ai.intrinsic.testing', 123456, title='Bar'
    )

    with self.assertRaisesRegex(
        ValueError,
        r'Fail node has failure_message \("Foo"\) and decorator to emit'
        r' extended status with title \("Bar"\) set\..*',
    ):
      _ = node.proto

  def test_from_proto_with_state(self):
    """Tests if conversion from a proto representation maintains the state."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(
        name='expected failure',
        state=behavior_tree_pb2.BehaviorTree.State.SUCCEEDED,
        fail=behavior_tree_pb2.BehaviorTree.FailNode(),
    )

    self.assertEqual(
        bt.Node.create_from_proto(node_proto).state, bt.NodeState.SUCCEEDED
    )

  def test_attributes(self):
    """Tests the name and node_id attributes."""
    my_node = bt.Fail()
    self.assertIsNone(my_node.node_id)
    my_node.name = 'foo'
    my_node.node_id = 42
    self.assertEqual(my_node.name, 'foo')
    self.assertEqual(my_node.node_id, 42)

  def test_attribute_state(self):
    """Tests the state attribute."""
    my_node = bt.Fail()
    self.assertIsNone(my_node.state)
    with self.assertRaises(AttributeError):
      my_node.state = bt.NodeState.SUCCEEDED

  def test_generates_node_id(self):
    """Tests if generate_and_set_unique_id generates a node_id."""
    my_node = bt.Fail()
    expected_id = my_node.generate_and_set_unique_id()

    self.assertIsNotNone(my_node.node_id)
    self.assertNotEqual(my_node.node_id, '')
    self.assertEqual(my_node.node_id, expected_id)

  def test_to_proto_and_from_proto_retains_node_id(self):
    """Tests if node conversion to/from proto respects node_id."""
    my_node = bt.Fail('failed')
    my_node.node_id = 42

    my_proto = behavior_tree_pb2.BehaviorTree.Node(
        id=42, fail=behavior_tree_pb2.BehaviorTree.FailNode()
    )
    on_failure = my_proto.decorators.on_failure
    on_failure.emit_extended_status.extended_status.title = 'failed'

    compare.assertProto2Equal(self, my_node.proto, my_proto)
    compare.assertProto2Equal(
        self, bt.Node.create_from_proto(my_proto).proto, my_proto
    )

  def test_dot_graph(self):
    """Tests if node conversion to a dot representation works."""
    node = bt.Fail('some_failure_message')

    dot_string = """digraph {
  fail [label=fail shape=box]
}"""

    node_dot, node_root_name = node.dot_graph()
    self.assertEqual(node_root_name, 'fail')
    self.assertEqual(
        ''.join(str(node_dot).split()), ''.join(dot_string.split())
    )


class BehaviorTreeDebugTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.Debug."""

  def test_init(self):
    """Tests if BehaviorTree.Debug is correctly constructed."""
    node = bt.Debug(fail_on_resume=True, name='pause')
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='pause')
    node_proto.debug.suspend.fail_on_resume = True
    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_node_type(self):
    self.assertEqual(bt.Debug.node_type, 'debug')
    node = bt.Debug(fail_on_resume=True, name='pause')
    self.assertEqual(node.node_type, 'debug')

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    node = bt.Debug()
    self.assertEqual(str(node), 'Debug()')
    node = bt.Debug(True)
    self.assertEqual(str(node), 'Debug(fail_on_resume=True)')
    node = bt.Debug(name='my_debug', fail_on_resume=True)
    self.assertEqual(
        str(node),
        'Debug(name="my_debug", fail_on_resume=True)',
    )

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    node = bt.Debug(True, name='pause')

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='pause')
    node_proto.debug.suspend.fail_on_resume = True

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

    node.set_decorators(_create_test_decorator())
    node_proto.decorators.condition.blackboard.cel_expression = 'foo'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

  def test_from_proto_with_state(self):
    """Tests if conversion from a proto representation maintains the state."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(
        name='pause',
        state=behavior_tree_pb2.BehaviorTree.State.SUCCEEDED,
    )
    node_proto.debug.suspend.fail_on_resume = True

    self.assertEqual(
        bt.Node.create_from_proto(node_proto).state, bt.NodeState.SUCCEEDED
    )

  def test_attributes(self):
    """Tests the name and node_id attributes."""
    my_node = bt.Debug()
    self.assertIsNone(my_node.node_id)
    my_node.name = 'foo'
    my_node.node_id = 42
    self.assertEqual(my_node.name, 'foo')
    self.assertEqual(my_node.node_id, 42)

  def test_attribute_state(self):
    """Tests the state attribute."""
    my_node = bt.Debug()
    self.assertIsNone(my_node.state)
    with self.assertRaises(AttributeError):
      my_node.state = bt.NodeState.SUCCEEDED

  def test_generates_node_id(self):
    """Tests if generate_and_set_unique_id generates a node_id."""
    my_node = bt.Debug()
    expected_id = my_node.generate_and_set_unique_id()

    self.assertIsNotNone(my_node.node_id)
    self.assertNotEqual(my_node.node_id, '')
    self.assertEqual(my_node.node_id, expected_id)

  def test_to_proto_and_from_proto_retains_node_id(self):
    """Tests if node conversion to/from proto respects node_id."""
    my_node = bt.Debug(node_id=42)

    my_proto = behavior_tree_pb2.BehaviorTree.Node(id=42)
    my_proto.debug.suspend.fail_on_resume = False

    compare.assertProto2Equal(self, my_node.proto, my_proto)
    compare.assertProto2Equal(
        self, bt.Node.create_from_proto(my_proto).proto, my_proto
    )

  def test_dot_graph(self):
    """Tests if node conversion to a dot representation works."""
    node = bt.Debug()

    dot_string = """digraph {
  debug [label=debug shape=box]
}"""

    node_dot, node_root_name = node.dot_graph()
    self.assertEqual(node_root_name, 'debug')
    self.assertEqual(
        ''.join(str(node_dot).split()), ''.join(dot_string.split())
    )


class BehaviorTreeSequenceTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.Sequence."""

  def test_init(self):
    """Tests if BehaviorTree.Sequence is correctly constructed."""
    node = bt.Sequence(name='foo')
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')

    node_proto.sequence.CopyFrom(behavior_tree_pb2.BehaviorTree.SequenceNode())
    compare.assertProto2Equal(self, node.proto, node_proto)

    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )
    node_proto.sequence.children.add().task.call_behavior.skill_id = 'skill_0'
    node_proto.sequence.children.add().task.call_behavior.skill_id = 'skill_1'

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_node_type(self):
    self.assertEqual(bt.Sequence.node_type, 'sequence')
    node = bt.Sequence()
    self.assertEqual(node.node_type, 'sequence')

  def test_init_with_action(self):
    """Tests if BehaviorTree.Sequence is correctly constructed from actions."""
    node = bt.Sequence([behavior_call.Action(skill_id='skill_0')])

    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.sequence.CopyFrom(behavior_tree_pb2.BehaviorTree.SequenceNode())
    node_proto.sequence.children.add().task.call_behavior.skill_id = 'skill_0'

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_with_code_execution(self):
    script = code_execution.PythonScript(
        proto_building.Signature().with_args(), function_body='pass'
    )
    node = bt.Sequence([script])

    expected_node_proto = behavior_tree_pb2.BehaviorTree.Node()
    expected_node_proto.sequence.children.add().task.execute_code.CopyFrom(
        script.proto
    )

    compare.assertProto2Equal(self, node.proto, expected_node_proto)

    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_1')),
        bt.Task(behavior_call.Action(skill_id='skill_2')),
    )

    expected_node_proto.sequence.CopyFrom(
        behavior_tree_pb2.BehaviorTree.SequenceNode()
    )
    expected_node_proto.sequence.children.add().task.call_behavior.skill_id = (
        'skill_1'
    )
    expected_node_proto.sequence.children.add().task.call_behavior.skill_id = (
        'skill_2'
    )

    compare.assertProto2Equal(self, node.proto, expected_node_proto)

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    node = bt.Sequence()
    self.assertEqual(str(node), 'Sequence(children=[])')
    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )
    self.assertEqual(
        str(node),
        'Sequence(children=[Task(action='
        'behavior_call.Action(skill_id="skill_0")),'
        ' Task(action=behavior_call.Action(skill_id="skill_1"))])',
    )

  def test_to_proto_empty_node(self):
    """Tests if conversion of an empty sequence node to a proto works."""
    node = bt.Sequence()
    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.sequence.CopyFrom(behavior_tree_pb2.BehaviorTree.SequenceNode())

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    node = bt.Sequence(name='foo')
    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.sequence.children.add().task.call_behavior.skill_id = 'skill_0'
    node_proto.sequence.children.add().task.call_behavior.skill_id = 'skill_1'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

    node.set_decorators(_create_test_decorator())
    node_proto.decorators.condition.blackboard.cel_expression = 'foo'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

  def test_from_proto_with_state(self):
    """Tests if conversion from a proto representation maintains the state."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(
        name='foo',
        state=behavior_tree_pb2.BehaviorTree.State.SUCCEEDED,
    )
    node_proto.sequence.children.add().task.call_behavior.skill_id = 'skill_0'
    node_proto.sequence.children.add().task.call_behavior.skill_id = 'skill_1'

    self.assertEqual(
        bt.Node.create_from_proto(node_proto).state, bt.NodeState.SUCCEEDED
    )

  def test_attributes(self):
    """Tests the name and node_id attributes."""
    my_node = bt.Sequence(name='foo')
    my_node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )
    self.assertIsNone(my_node.node_id)
    my_node.name = 'foo'
    my_node.node_id = 42
    self.assertEqual(my_node.name, 'foo')
    self.assertEqual(my_node.node_id, 42)

  def test_attribute_state(self):
    """Tests the state attribute."""
    my_node = bt.Sequence()
    self.assertIsNone(my_node.state)
    with self.assertRaises(AttributeError):
      my_node.state = bt.NodeState.SUCCEEDED

  def test_generates_node_id(self):
    """Tests if generate_and_set_unique_id generates a node_id."""
    my_node = bt.Sequence(name='foo')
    my_node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )
    expected_id = my_node.generate_and_set_unique_id()

    self.assertIsNotNone(my_node.node_id)
    self.assertNotEqual(my_node.node_id, '')
    self.assertEqual(my_node.node_id, expected_id)

  def test_to_proto_and_from_proto_retains_node_id(self):
    """Tests if node conversion to/from proto respects node_id."""
    my_node = bt.Sequence(name='foo')
    my_node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )
    my_node.node_id = 42

    my_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo', id=42)
    my_proto.sequence.children.add().task.call_behavior.skill_id = 'skill_0'
    my_proto.sequence.children.add().task.call_behavior.skill_id = 'skill_1'

    compare.assertProto2Equal(self, my_node.proto, my_proto)
    compare.assertProto2Equal(
        self, bt.Node.create_from_proto(my_proto).proto, my_proto
    )

  def test_create_from_proto_prevents_accidental_call_from_subclass(self):
    """create_from_proto should only be called on the base Node."""
    node = bt.Sequence(name='foo')
    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )
    with self.assertRaises(TypeError):
      bt.Sequence.create_from_proto(node.proto)
    bt.Node.create_from_proto(node.proto)

  def test_dot_graph_empty_node(self):
    """Tests if empty node conversion to a dot representation works."""
    node = bt.Sequence()

    dot_string = """digraphcluster_ {
      graph[label="" labeljust=l labelloc=t] {
        sequence [label=sequence shape=cds]
      }
    }"""

    node_dot, node_root_name = node.dot_graph()
    self.assertEqual(node_root_name, 'sequence')
    self.assertEqual(
        ''.join(str(node_dot).split()), ''.join(dot_string.split())
    )

  def test_dot_graph(self):
    """Tests if node conversion to a dot representation works."""
    node = bt.Sequence()
    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )

    dot_string = """digraph cluster_ {
      graph[label="" labeljust=l labelloc=t] {
        sequence [label=sequence shape=cds]
        {
          task_0 [label="Skill skill_0" shape=box]
        }
        sequence -> task_0 [label=""]
        {
          task_1 [label="Skill skill_1" shape=box]
        }
        sequence -> task_1 [label=""]
      }
    }"""

    self.assertEqual(
        ''.join(str(node.dot_graph()[0]).split()), ''.join(dot_string.split())
    )

  def test_has_child(self):
    node = bt.Sequence(
        children=[
            bt.Task(behavior_call.Action(skill_id='skill_0')),
            bt.Task(behavior_call.Action(skill_id='skill_1')),
            bt.Task(behavior_call.Action(skill_id='skill_2')),
        ]
    )

    for child in node.children:
      child.generate_and_set_unique_id()

    for child in node.children:
      self.assertTrue(node.has_child(child.node_id))

    self.assertFalse(node.has_child(123))

  def test_remove_child(self):
    """Tests if conversion to string works."""
    node = bt.Sequence(
        children=[
            bt.Task(behavior_call.Action(skill_id='skill_0')),
            bt.Task(behavior_call.Action(skill_id='skill_1')),
            bt.Task(behavior_call.Action(skill_id='skill_2')),
        ]
    )

    for child in node.children:
      child.generate_and_set_unique_id()

    node.remove_child(node.children[1].node_id)

    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.sequence.children.add().task.call_behavior.skill_id = 'skill_0'
    node_proto.sequence.children.add().task.call_behavior.skill_id = 'skill_2'

    compare.assertProto2Equal(
        self,
        node.proto,
        node_proto,
        ignored_fields=['id', 'sequence.children.id'],
    )


class BehaviorTreeParallelTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.Parallel."""

  def test_init(self):
    """Tests if BehaviorTree.Parallel is correctly constructed."""
    node = bt.Parallel(name='bar')
    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='bar')
    node_proto.parallel.children.add().task.call_behavior.skill_id = 'skill_0'
    node_proto.parallel.children.add().task.call_behavior.skill_id = 'skill_1'
    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_node_type(self):
    self.assertEqual(bt.Parallel.node_type, 'parallel')
    node = bt.Parallel()
    self.assertEqual(node.node_type, 'parallel')

  def test_init_with_actions(self):
    """Tests if BehaviorTree.Parallel is correctly constructed from actions."""
    node = bt.Parallel(children=[behavior_call.Action(skill_id='skill_0')])

    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.parallel.children.add().task.call_behavior.skill_id = 'skill_0'
    compare.assertProto2Equal(self, node.proto, node_proto)

    node.set_children(
        behavior_call.Action(skill_id='skill_1'),
        behavior_call.Action(skill_id='skill_2'),
    )

    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.parallel.children.add().task.call_behavior.skill_id = 'skill_1'
    node_proto.parallel.children.add().task.call_behavior.skill_id = 'skill_2'

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_with_code_execution(self):
    script = code_execution.PythonScript(
        proto_building.Signature().with_args(), function_body='pass'
    )
    node = bt.Parallel(children=[script])

    expected_node_proto = behavior_tree_pb2.BehaviorTree.Node()
    expected_node_proto.parallel.children.add().task.execute_code.CopyFrom(
        script.proto
    )

    compare.assertProto2Equal(self, node.proto, expected_node_proto)

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    node = bt.Parallel()
    self.assertEqual(str(node), 'Parallel(children=[])')
    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )
    self.assertEqual(
        str(node),
        'Parallel(children=[Task(action='
        'behavior_call.Action(skill_id="skill_0")),'
        ' Task(action=behavior_call.Action(skill_id="skill_1"))])',
    )

  def test_to_proto_empty_node(self):
    """Tests if conversion of an empty parallel node to a proto works."""
    node = bt.Parallel()
    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.parallel.CopyFrom(behavior_tree_pb2.BehaviorTree.ParallelNode())
    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    node = bt.Parallel(name='foo')
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')

    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )
    node_proto.parallel.children.add().task.call_behavior.skill_id = 'skill_0'
    node_proto.parallel.children.add().task.call_behavior.skill_id = 'skill_1'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

    node.set_decorators(_create_test_decorator())
    node_proto.decorators.condition.blackboard.cel_expression = 'foo'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

  def test_from_proto_with_state(self):
    """Tests if conversion from a proto representation maintains the state."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(
        name='foo',
        state=behavior_tree_pb2.BehaviorTree.State.SUCCEEDED,
    )
    node_proto.parallel.children.add().task.call_behavior.skill_id = 'skill_0'
    node_proto.parallel.children.add().task.call_behavior.skill_id = 'skill_1'

    self.assertEqual(
        bt.Node.create_from_proto(node_proto).state, bt.NodeState.SUCCEEDED
    )

  def test_attributes(self):
    """Tests the name and node_id attributes."""
    my_node = bt.Parallel(name='foo')
    self.assertIsNone(my_node.node_id)
    my_node.name = 'foo'
    my_node.node_id = 42
    self.assertEqual(my_node.name, 'foo')
    self.assertEqual(my_node.node_id, 42)

  def test_attribute_state(self):
    """Tests the state attribute."""
    my_node = bt.Parallel()
    self.assertIsNone(my_node.state)
    with self.assertRaises(AttributeError):
      my_node.state = bt.NodeState.SUCCEEDED

  def test_generates_node_id(self):
    """Tests if generate_and_set_unique_id generates a node_id."""
    my_node = bt.Parallel(name='foo')
    expected_id = my_node.generate_and_set_unique_id()

    self.assertIsNotNone(my_node.node_id)
    self.assertNotEqual(my_node.node_id, '')
    self.assertEqual(my_node.node_id, expected_id)

  def test_to_proto_and_from_proto_retains_node_id(self):
    """Tests if node conversion to/from proto respects node_id."""
    my_node = bt.Parallel(name='foo')
    my_node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )
    my_node.node_id = 42

    my_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo', id=42)
    my_proto.parallel.children.add().task.call_behavior.skill_id = 'skill_0'
    my_proto.parallel.children.add().task.call_behavior.skill_id = 'skill_1'

    compare.assertProto2Equal(self, my_node.proto, my_proto)
    compare.assertProto2Equal(
        self, bt.Node.create_from_proto(my_proto).proto, my_proto
    )

  def test_dot_graph_empty_node(self):
    """Tests if empty node conversion to a dot representation works."""
    node = bt.Parallel()

    dot_string = """digraphcluster_ {
      graph[label="" labeljust=l labelloc=t] {
        parallel [label=parallel shape=trapezium]
      }
    }"""

    node_dot, node_root_name = node.dot_graph()
    self.assertEqual(node_root_name, 'parallel')
    self.assertEqual(
        ''.join(str(node_dot).split()), ''.join(dot_string.split())
    )

  def test_dot_graph(self):
    """Tests if node conversion to a dot representation works."""
    node = bt.Parallel()
    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )

    dot_string = """digraphcluster_ {
      graph[label="" labeljust=l labelloc=t]  {
        parallel [label=parallel shape=trapezium]
        {
          task_0 [label="Skill skill_0" shape=box]
        }
        parallel -> task_0 [label=""]
        {
          task_1 [label="Skill skill_1" shape=box]
        }
        parallel -> task_1 [label=""]
      }
    }"""

    self.assertEqual(
        ''.join(str(node.dot_graph()[0]).split()), ''.join(dot_string.split())
    )


class BehaviorTreeSelectorTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.Selector."""

  def test_init(self):
    """Tests if BehaviorTree.Selector is correctly constructed."""
    node = bt.Selector(name='bar')
    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='bar')
    node_proto.selector.children.add().task.call_behavior.skill_id = 'skill_0'
    node_proto.selector.children.add().task.call_behavior.skill_id = 'skill_1'
    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_node_type(self):
    self.assertEqual(bt.Selector.node_type, 'selector')
    node = bt.Selector()
    self.assertEqual(node.node_type, 'selector')

  def test_init_with_actions(self):
    """Tests if BehaviorTree.Selector is correctly constructed from actions."""
    node = bt.Selector([behavior_call.Action(skill_id='skill_0')])
    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.selector.children.add().task.call_behavior.skill_id = 'skill_0'

    compare.assertProto2Equal(self, node.proto, node_proto)

    node.set_children(
        behavior_call.Action(skill_id='skill_1'),
        behavior_call.Action(skill_id='skill_2'),
    )

    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.selector.children.add().task.call_behavior.skill_id = 'skill_1'
    node_proto.selector.children.add().task.call_behavior.skill_id = 'skill_2'
    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_with_conditions(self):
    """Tests if BehaviorTree.Selector is correctly constructed from Branch."""
    node = bt.Selector(
        name='bar',
        branches=[
            bt.Selector.Branch(
                condition=None,
                node=bt.Task(behavior_call.Action(skill_id='skill_0')),
            ),
            bt.Selector.Branch(
                condition=bt.Blackboard(cel_expression='cond'),
                node=bt.Task(behavior_call.Action(skill_id='skill_1')),
            ),
        ],
    )
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='bar')
    node_proto.selector.branches.add().node.task.call_behavior.skill_id = (
        'skill_0'
    )
    node2 = node_proto.selector.branches.add()
    node2.condition.blackboard.cel_expression = 'cond'
    node2.node.task.call_behavior.skill_id = 'skill_1'

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_with_conditions_setter(self):
    """Tests if BehaviorTree.Selector is correctly constructed from Branch."""
    node = bt.Selector(name='bar')
    node.set_branches(
        bt.Selector.Branch(
            condition=None,
            node=bt.Task(behavior_call.Action(skill_id='skill_0')),
        )
    )
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='bar')
    node_proto.selector.branches.add().node.task.call_behavior.skill_id = (
        'skill_0'
    )

    compare.assertProto2Equal(self, node.proto, node_proto)

    node.set_branches(
        bt.Selector.Branch(
            condition=None,
            node=bt.Task(behavior_call.Action(skill_id='skill_1')),
        ),
        bt.Selector.Branch(
            condition=bt.Blackboard(cel_expression='cond'),
            node=bt.Task(behavior_call.Action(skill_id='skill_2')),
        ),
    )

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='bar')
    node_proto.selector.branches.add().node.task.call_behavior.skill_id = (
        'skill_1'
    )
    node2 = node_proto.selector.branches.add()
    node2.condition.blackboard.cel_expression = 'cond'
    node2.node.task.call_behavior.skill_id = 'skill_2'
    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_with_code_execution(self):
    script = code_execution.PythonScript(
        proto_building.Signature().with_args(), function_body='pass'
    )
    node = bt.Selector([script])

    expected_node_proto = behavior_tree_pb2.BehaviorTree.Node()
    expected_node_proto.selector.children.add().task.execute_code.CopyFrom(
        script.proto
    )

    compare.assertProto2Equal(self, node.proto, expected_node_proto)

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    node = bt.Selector()
    self.assertEqual(str(node), 'Selector(branches=[])')
    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )
    self.assertEqual(
        str(node),
        'Selector(children=[Task(action='
        'behavior_call.Action(skill_id="skill_0")),'
        ' Task(action=behavior_call.Action(skill_id="skill_1"))])',
    )

  def test_to_proto_empty_node(self):
    """Tests if empty node conversion to a proto representation works."""
    node = bt.Selector()
    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.selector.CopyFrom(behavior_tree_pb2.BehaviorTree.SelectorNode())
    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    node = bt.Selector(name='bar')
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='bar')

    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )
    node_proto.selector.children.add().task.call_behavior.skill_id = 'skill_0'
    node_proto.selector.children.add().task.call_behavior.skill_id = 'skill_1'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

    node.set_decorators(_create_test_decorator())
    node_proto.decorators.condition.blackboard.cel_expression = 'foo'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

  def test_to_proto_and_from_proto_branches(self):
    """Tests if conversion to and from a proto representation works."""
    node = bt.Selector(name='bar')
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='bar')

    node.set_branches(
        bt.Selector.Branch(
            condition=None,
            node=bt.Task(behavior_call.Action(skill_id='skill_0')),
        ),
        bt.Selector.Branch(
            condition=bt.Blackboard(cel_expression='cond'),
            node=bt.Task(behavior_call.Action(skill_id='skill_1')),
        ),
    )
    node_proto.selector.branches.add().node.task.call_behavior.skill_id = (
        'skill_0'
    )
    node2 = node_proto.selector.branches.add()
    node2.condition.blackboard.cel_expression = 'cond'
    node2.node.task.call_behavior.skill_id = 'skill_1'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

  def test_from_proto_with_state(self):
    """Tests if conversion from a proto representation maintains the state."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(
        name='foo',
        state=behavior_tree_pb2.BehaviorTree.State.SUCCEEDED,
    )
    node_proto.selector.children.add().task.call_behavior.skill_id = 'skill_0'
    node_proto.selector.children.add().task.call_behavior.skill_id = 'skill_1'

    self.assertEqual(
        bt.Node.create_from_proto(node_proto).state, bt.NodeState.SUCCEEDED
    )

  def test_attributes(self):
    """Tests the name and node_id attributes."""
    my_node = bt.Selector(name='bar')
    self.assertIsNone(my_node.node_id)
    my_node.name = 'foo'
    my_node.node_id = 42
    self.assertEqual(my_node.name, 'foo')
    self.assertEqual(my_node.node_id, 42)

  def test_attribute_state(self):
    """Tests the state attribute."""
    my_node = bt.Selector()
    self.assertIsNone(my_node.state)
    with self.assertRaises(AttributeError):
      my_node.state = bt.NodeState.SUCCEEDED

  def test_generates_node_id(self):
    """Tests if generate_and_set_unique_id generates a node_id."""
    my_node = bt.Selector(name='bar')
    expected_id = my_node.generate_and_set_unique_id()

    self.assertIsNotNone(my_node.node_id)
    self.assertNotEqual(my_node.node_id, '')
    self.assertEqual(my_node.node_id, expected_id)

  def test_to_proto_and_from_proto_retains_node_id(self):
    """Tests if node conversion to/from proto respects node_id."""
    my_node = bt.Selector(name='bar')
    my_node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )
    my_node.node_id = 42

    my_proto = behavior_tree_pb2.BehaviorTree.Node(name='bar', id=42)
    my_proto.selector.children.add().task.call_behavior.skill_id = 'skill_0'
    my_proto.selector.children.add().task.call_behavior.skill_id = 'skill_1'

    compare.assertProto2Equal(self, my_node.proto, my_proto)
    compare.assertProto2Equal(
        self, bt.Node.create_from_proto(my_proto).proto, my_proto
    )

  def test_dot_graph_empty_node(self):
    """Tests if empty node conversion to a dot representation works."""
    node = bt.Selector()

    dot_string = """digraphcluster_ {
      graph[label="" labeljust=l labelloc=t] {
        selector [label=selector shape=octagon]
      }
    }"""

    node_dot, node_root_name = node.dot_graph()
    self.assertEqual(node_root_name, 'selector')
    self.assertEqual(
        ''.join(str(node_dot).split()), ''.join(dot_string.split())
    )

  def test_dot_graph(self):
    """Tests if node conversion to a dot representation works."""
    node = bt.Selector()
    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )

    dot_string = """digraph cluster_ {
      graph[label="" labeljust=l labelloc=t]  {
        selector [label=selector shape=octagon]
        {
          task_0 [label="Skill skill_0" shape=box]
        }
        selector -> task_0 [label=""]
        {
          task_1 [label="Skill skill_1" shape=box]
        }
        selector -> task_1 [label=""]
      }
    }"""

    self.assertEqual(
        ''.join(str(node.dot_graph()[0]).split()), ''.join(dot_string.split())
    )


class BehaviorTreeRetryTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.Retry."""

  def test_init(self):
    """Tests if BehaviorTree.Retry is correctly constructed."""
    node = bt.Retry(2, name='foo')
    node.set_child(bt.Task(behavior_call.Action(skill_id='skill_0')))

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.retry.max_tries = 2
    node_proto.retry.child.task.call_behavior.skill_id = 'skill_0'
    node_proto.retry.retry_counter_blackboard_key = str(node.retry_counter)

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_node_type(self):
    self.assertEqual(bt.Retry.node_type, 'retry')
    node = bt.Retry()
    self.assertEqual(node.node_type, 'retry')

  def test_init_from_action(self):
    """Tests if BehaviorTree.Retry is correctly constructed from actions."""
    node = bt.Retry(2, behavior_call.Action(skill_id='skill_0'))

    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.retry.max_tries = 2
    node_proto.retry.child.task.call_behavior.skill_id = 'skill_0'
    node_proto.retry.retry_counter_blackboard_key = str(node.retry_counter)

    compare.assertProto2Equal(self, node.proto, node_proto)
    node.set_child(behavior_call.Action(skill_id='skill_1'))

    node_proto.retry.child.task.call_behavior.skill_id = 'skill_1'

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_with_code_execution(self):
    script = code_execution.PythonScript(
        proto_building.Signature().with_args(), function_body='print("script")'
    )
    recovery_script = code_execution.PythonScript(
        proto_building.Signature().with_args(),
        function_body='print("recovery")',
    )
    # Test constructor with code execution
    node = bt.Retry(2, script, recovery_script)

    expected_node_proto = behavior_tree_pb2.BehaviorTree.Node()
    expected_node_proto.retry.max_tries = 2
    expected_node_proto.retry.child.task.execute_code.CopyFrom(script.proto)
    expected_node_proto.retry.recovery.task.execute_code.CopyFrom(
        recovery_script.proto
    )
    expected_node_proto.retry.retry_counter_blackboard_key = str(
        node.retry_counter
    )

    compare.assertProto2Equal(self, node.proto, expected_node_proto)

    # Test set_child with code execution
    other_script = code_execution.PythonScript(
        proto_building.Signature().with_args(),
        function_body='print("other_script")',
    )

    node.set_child(other_script)
    expected_node_proto.retry.child.task.execute_code.CopyFrom(
        other_script.proto
    )

    compare.assertProto2Equal(self, node.proto, expected_node_proto)

    # Test set_recovery with code execution
    other_recovery_script = code_execution.PythonScript(
        proto_building.Signature().with_args(),
        function_body='print("other_recovery")',
    )

    node.set_recovery(other_recovery_script)
    expected_node_proto.retry.recovery.task.execute_code.CopyFrom(
        other_recovery_script.proto
    )

    compare.assertProto2Equal(self, node.proto, expected_node_proto)

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    node = bt.Retry()
    self.assertEqual(str(node), 'Retry(max_tries=0, child=None, recovery=None)')
    node.max_tries = 2
    node.set_child(bt.Task(behavior_call.Action(skill_id='skill_0')))
    self.assertEqual(
        str(node),
        'Retry(max_tries=2,'
        ' child=Task(action=behavior_call.Action(skill_id="skill_0")),'
        ' recovery=None)',
    )
    node.set_recovery(bt.Task(behavior_call.Action(skill_id='skill_1')))
    self.assertEqual(
        str(node),
        'Retry(max_tries=2,'
        ' child=Task(action=behavior_call.Action(skill_id="skill_0")),'
        ' recovery=Task(action=behavior_call.Action(skill_id="skill_1")))',
    )

  def test_to_proto_empty_child(self):
    """Tests if converting a node without the child to a proto fails."""
    node = bt.Retry()
    with self.assertRaises(ValueError):
      # We disable the warning because this is statement is necessary as it will
      # raise the expected ValueError
      node.proto  # pylint: disable=pointless-statement

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    node = bt.Retry(2, name='foo')
    node.set_child(bt.Task(behavior_call.Action(skill_id='skill_0')))
    node.set_recovery(bt.Task(behavior_call.Action(skill_id='skill_1')))

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.retry.max_tries = 2
    node_proto.retry.child.task.call_behavior.skill_id = 'skill_0'
    node_proto.retry.recovery.task.call_behavior.skill_id = 'skill_1'
    node_proto.retry.retry_counter_blackboard_key = str(node.retry_counter)

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

    node.set_decorators(_create_test_decorator())
    node_proto.decorators.condition.blackboard.cel_expression = 'foo'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

  def test_from_proto_with_state(self):
    """Tests if conversion from a proto representation maintains the state."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(
        name='foo',
        state=behavior_tree_pb2.BehaviorTree.State.SUCCEEDED,
    )
    node_proto.retry.max_tries = 2
    node_proto.retry.child.task.call_behavior.skill_id = 'skill_0'
    node_proto.retry.recovery.task.call_behavior.skill_id = 'skill_1'

    self.assertEqual(
        bt.Node.create_from_proto(node_proto).state, bt.NodeState.SUCCEEDED
    )

  def test_attributes(self):
    """Tests the name and node_id attributes."""
    my_node = bt.Retry(2, name='foo')
    self.assertIsNone(my_node.node_id)
    my_node.name = 'foo'
    my_node.node_id = 42
    self.assertEqual(my_node.name, 'foo')
    self.assertEqual(my_node.node_id, 42)

  def test_attribute_state(self):
    """Tests the state attribute."""
    my_node = bt.Retry(2)
    self.assertIsNone(my_node.state)
    with self.assertRaises(AttributeError):
      my_node.state = bt.NodeState.SUCCEEDED

  def test_generates_node_id(self):
    """Tests if generate_and_set_unique_id generates a node_id."""
    my_node = bt.Retry(2, name='foo')
    expected_id = my_node.generate_and_set_unique_id()

    self.assertIsNotNone(my_node.node_id)
    self.assertNotEqual(my_node.node_id, '')
    self.assertEqual(my_node.node_id, expected_id)

  def test_to_proto_and_from_proto_retains_node_id(self):
    """Tests if node conversion to/from proto respects node_id."""
    my_node = bt.Retry(2, name='foo')
    my_node.set_child(bt.Task(behavior_call.Action(skill_id='skill_0')))
    my_node.node_id = 42

    my_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo', id=42)
    my_proto.retry.max_tries = 2
    my_proto.retry.child.task.call_behavior.skill_id = 'skill_0'
    my_proto.retry.retry_counter_blackboard_key = str(my_node.retry_counter)

    compare.assertProto2Equal(self, my_node.proto, my_proto)
    compare.assertProto2Equal(
        self, bt.Node.create_from_proto(my_proto).proto, my_proto
    )

  def test_dot_graph_empty(self):
    """Tests if empty node conversion to a dot representation works."""
    node = bt.Retry()

    dot_string = """digraphcluster_ {
      graph [label="" labeljust=l labelloc=t] {
        retry [label="retry0" shape=hexagon]
      }
    }"""

    node_dot, node_root_name = node.dot_graph()
    self.assertEqual(node_root_name, 'retry')
    self.assertEqual(
        ''.join(str(node_dot).split()), ''.join(dot_string.split())
    )

  def test_dot_graph(self):
    """Tests if node conversion to a dot representation works."""
    node = bt.Retry(2)
    node.set_child(bt.Task(behavior_call.Action(skill_id='skill_0')))
    node.set_recovery(bt.Task(behavior_call.Action(skill_id='skill_1')))

    dot_string = """digraph cluster_ {
      graph [label="" labeljust=l labelloc=t] {
        retry [label="retry 2" shape=hexagon]
        {
          task_child [label="Skill skill_0" shape=box]
        }
        retry -> task_child [label=""]
        {
          task_recovery [label="Skill skill_1" shape=box]
        }
        retry -> task_recovery [label=Recovery]
      }
    }"""

    self.assertEqual(
        ' '.join(str(node.dot_graph()[0]).split()),
        ' '.join(dot_string.split()),
    )

  def test_has_child(self):
    node = bt.Retry(
        child=bt.Task(behavior_call.Action(skill_id='skill_0')),
    )

    node.child.generate_and_set_unique_id()

    self.assertTrue(node.has_child(node.child.node_id))
    self.assertFalse(node.has_child(123))

  def test_remove_child(self):
    """Tests child can be removed."""
    node = bt.Retry(
        child=bt.Task(behavior_call.Action(skill_id='skill_0')),
    )

    node.child.generate_and_set_unique_id()

    self.assertIsNotNone(node.child)
    node.remove_child(node.child.node_id)
    self.assertIsNone(node.child)

  def test_retry_counter_string_coercion(self):
    """Tests if retry_counter works with string concatenations and CEL
    expressions.
    """
    node = bt.Retry()

    self.assertEqual(
        f'prefix_{node.retry_counter}',
        f'prefix_{node.retry_counter.value_access_path()}',
    )
    self.assertEqual(
        'prefix_' + node.retry_counter,
        f'prefix_{node.retry_counter.value_access_path()}',
    )
    self.assertEqual(
        node.retry_counter + '_suffix',
        f'{node.retry_counter.value_access_path()}_suffix',
    )

    expr = cel.CelExpression(node.retry_counter)
    self.assertEqual(str(expr), node.retry_counter.value_access_path())


class BehaviorTreeFallbackTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.Fallback."""

  def test_init_with_tries(self):
    """Tests if BehaviorTree.Fallback is correctly constructed."""
    node = bt.Fallback(
        name='foo',
        tries=[
            bt.Task(behavior_call.Action(skill_id='skill_0')),
            bt.Task(behavior_call.Action(skill_id='skill_1')),
        ],
    )

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.fallback.CopyFrom(behavior_tree_pb2.BehaviorTree.FallbackNode())
    node_proto.fallback.tries.add().node.task.call_behavior.skill_id = 'skill_0'
    node_proto.fallback.tries.add().node.task.call_behavior.skill_id = 'skill_1'
    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_with_children(self):
    """Tests if BehaviorTree.Fallback is correctly constructed."""
    node = bt.Fallback(
        name='foo',
        children=[
            bt.Task(behavior_call.Action(skill_id='skill_0')),
            bt.Task(behavior_call.Action(skill_id='skill_1')),
        ],
    )

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.fallback.CopyFrom(behavior_tree_pb2.BehaviorTree.FallbackNode())
    node_proto.fallback.tries.add().node.task.call_behavior.skill_id = 'skill_0'
    node_proto.fallback.tries.add().node.task.call_behavior.skill_id = 'skill_1'
    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_with_children_and_tries_fails(self):
    """Tests if BehaviorTree.Fallback is correctly constructed."""
    with self.assertRaises(ValueError):
      _ = bt.Fallback(
          name='foo',
          children=[
              bt.Task(behavior_call.Action(skill_id='skill_0')),
              bt.Task(behavior_call.Action(skill_id='skill_1')),
          ],
          tries=[
              bt.Task(behavior_call.Action(skill_id='skill_0')),
              bt.Task(behavior_call.Action(skill_id='skill_1')),
          ],
      )

  def test_node_type(self):
    self.assertEqual(bt.Fallback.node_type, 'fallback')
    node = bt.Fallback()
    self.assertEqual(node.node_type, 'fallback')

  def test_init_with_action(self):
    """Tests if BehaviorTree.Fallback is correctly constructed from actions."""
    node = bt.Fallback([behavior_call.Action(skill_id='skill_0')])

    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.fallback.CopyFrom(behavior_tree_pb2.BehaviorTree.FallbackNode())
    node_proto.fallback.tries.add().node.task.call_behavior.skill_id = 'skill_0'

    compare.assertProto2Equal(self, node.proto, node_proto)

    node.set_children(
        behavior_call.Action(skill_id='skill_1'),
        behavior_call.Action(skill_id='skill_2'),
    )
    node_proto.fallback.CopyFrom(behavior_tree_pb2.BehaviorTree.FallbackNode())
    node_proto.fallback.tries.add().node.task.call_behavior.skill_id = 'skill_1'
    node_proto.fallback.tries.add().node.task.call_behavior.skill_id = 'skill_2'

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_with_code_execution(self):
    script = code_execution.PythonScript(
        proto_building.Signature().with_args(), function_body='pass'
    )
    node = bt.Fallback([script])

    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.fallback.tries.add().node.task.execute_code.CopyFrom(
        script.proto
    )

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    node = bt.Fallback()
    self.assertEqual(str(node), 'Fallback(tries=[])')
    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )
    self.assertEqual(
        str(node),
        'Fallback(tries=[Fallback.Try(condition=None,'
        ' node=Task(action=behavior_call.Action(skill_id="skill_0"))),'
        ' Fallback.Try(condition=None,'
        ' node=Task(action=behavior_call.Action(skill_id="skill_1")))])',
    )

  def test_to_proto_empty_node(self):
    """Tests if conversion of an empty fallback node to a proto works."""
    node = bt.Fallback()
    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.fallback.CopyFrom(behavior_tree_pb2.BehaviorTree.FallbackNode())
    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    node = bt.Fallback(name='foo')
    node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.fallback.tries.add().node.task.call_behavior.skill_id = 'skill_0'
    node_proto.fallback.tries.add().node.task.call_behavior.skill_id = 'skill_1'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

    node.set_decorators(_create_test_decorator())
    node_proto.decorators.condition.blackboard.cel_expression = 'foo'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

  def test_from_proto_with_state(self):
    """Tests if conversion from a proto representation maintains the state."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(
        name='foo',
        state=behavior_tree_pb2.BehaviorTree.State.SUCCEEDED,
    )
    node_proto.fallback.children.add().task.call_behavior.skill_id = 'skill_0'
    node_proto.fallback.children.add().task.call_behavior.skill_id = 'skill_1'

    self.assertEqual(
        bt.Node.create_from_proto(node_proto).state, bt.NodeState.SUCCEEDED
    )

  def test_attributes(self):
    """Tests the name and node_id attributes."""
    my_node = bt.Fallback(name='foo')
    self.assertIsNone(my_node.node_id)
    my_node.name = 'foo'
    my_node.node_id = 42
    self.assertEqual(my_node.name, 'foo')
    self.assertEqual(my_node.node_id, 42)

  def test_attribute_state(self):
    """Tests the state attribute."""
    my_node = bt.Fallback()
    self.assertIsNone(my_node.state)
    with self.assertRaises(AttributeError):
      my_node.state = bt.NodeState.SUCCEEDED

  def test_generates_node_id(self):
    """Tests if generate_and_set_unique_id generates a node_id."""
    my_node = bt.Fallback(name='foo')
    expected_id = my_node.generate_and_set_unique_id()

    self.assertIsNotNone(my_node.node_id)
    self.assertNotEqual(my_node.node_id, '')
    self.assertEqual(my_node.node_id, expected_id)

  def test_to_proto_and_from_proto_retains_node_id(self):
    """Tests if node conversion to/from proto respects node_id."""
    my_node = bt.Fallback(name='foo')
    my_node.set_children(
        bt.Task(behavior_call.Action(skill_id='skill_0')),
        bt.Task(behavior_call.Action(skill_id='skill_1')),
    )
    my_node.node_id = 42

    my_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo', id=42)
    my_proto.fallback.tries.add().node.task.call_behavior.skill_id = 'skill_0'
    my_proto.fallback.tries.add().node.task.call_behavior.skill_id = 'skill_1'

    compare.assertProto2Equal(self, my_node.proto, my_proto)
    compare.assertProto2Equal(
        self, bt.Node.create_from_proto(my_proto).proto, my_proto
    )

  def test_from_proto_and_to_proto_converts_children_to_tries(self):
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.fallback.children.add().task.call_behavior.skill_id = 'skill_0'
    node_proto.fallback.children.add().task.call_behavior.skill_id = 'skill_1'

    fallback_node = bt.Node.create_from_proto(node_proto)

    expected_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    expected_proto.fallback.tries.add().node.task.call_behavior.skill_id = (
        'skill_0'
    )
    expected_proto.fallback.tries.add().node.task.call_behavior.skill_id = (
        'skill_1'
    )

    compare.assertProto2Equal(self, fallback_node.proto, expected_proto)

  def test_dot_graph_empty_node(self):
    """Tests if empty node conversion to a dot representation works."""
    node = bt.Fallback()

    dot_string = """digraphcluster_ {
      graph[label="" labeljust=l labelloc=t] {
        fallback [label=fallback shape=octagon]
      }
    }"""

    node_dot, node_root_name = node.dot_graph()
    self.assertEqual(node_root_name, 'fallback')
    self.assertEqual(
        ''.join(str(node_dot).split()), ''.join(dot_string.split())
    )

  def test_dot_graph(self):
    """Tests if node conversion to a dot representation works."""
    node = bt.Fallback(
        tries=[
            bt.Task(behavior_call.Action(skill_id='skill_0')),
            bt.Task(behavior_call.Action(skill_id='skill_1')),
        ]
    )

    dot_string = """digraphcluster_ {
      graph[label="" labeljust=l labelloc=t] {
        fallback [label=fallback shape=octagon]
        {
          task_0 [label="Skill skill_0" shape=box]
        }
        fallback -> task_0 [label=""]
        {
          task_1 [label="Skill skill_1" shape=box]
        }
        fallback -> task_1 [label=""]
      }
    }"""

    self.assertEqual(
        ''.join(str(node.dot_graph()[0]).split()), ''.join(dot_string.split())
    )


class BehaviorTreeLoopTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.Loop."""

  def test_init(self):
    """Tests if BehaviorTree.Loop is correctly constructed."""
    node = bt.Loop(max_times=2, name='foo')
    node.set_do_child(bt.Task(behavior_call.Action(skill_id='skill_0')))

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.loop.max_times = 2
    node_proto.loop.do.task.call_behavior.skill_id = 'skill_0'
    node_proto.loop.loop_counter_blackboard_key = str(node.loop_counter)

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_node_type(self):
    self.assertEqual(bt.Loop.node_type, 'loop')
    node = bt.Loop()
    self.assertEqual(node.node_type, 'loop')

  def test_init_from_action(self):
    """Tests if BehaviorTree.Loop is correctly constructed from actions."""
    node = bt.Loop(
        max_times=2, do_child=behavior_call.Action(skill_id='skill_0')
    )

    node_proto = behavior_tree_pb2.BehaviorTree.Node()
    node_proto.loop.max_times = 2
    node_proto.loop.do.task.call_behavior.skill_id = 'skill_0'
    node_proto.loop.loop_counter_blackboard_key = str(node.loop_counter)

    compare.assertProto2Equal(self, node.proto, node_proto)
    node.set_do_child(behavior_call.Action(skill_id='skill_1'))

    node_proto.loop.do.task.call_behavior.skill_id = 'skill_1'

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_with_code_execution(self):
    script = code_execution.PythonScript(
        proto_building.Signature().with_args(), function_body='print("script")'
    )
    # Test constructor with code execution
    node = bt.Loop(max_times=2, do_child=script)

    expected_node_proto = behavior_tree_pb2.BehaviorTree.Node()
    expected_node_proto.loop.max_times = 2
    expected_node_proto.loop.do.task.execute_code.CopyFrom(script.proto)
    expected_node_proto.loop.loop_counter_blackboard_key = str(
        node.loop_counter
    )

    compare.assertProto2Equal(self, node.proto, expected_node_proto)

    # Test constructor with code execution
    other_script = code_execution.PythonScript(
        proto_building.Signature().with_args(),
        function_body='print("other_script")',
    )
    node.set_do_child(other_script)
    expected_node_proto.loop.do.task.execute_code.CopyFrom(other_script.proto)

    compare.assertProto2Equal(self, node.proto, expected_node_proto)

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    node = bt.Loop()
    self.assertEqual(str(node), 'Loop(do_child=None)')
    node.max_times = 2
    node.set_do_child(behavior_call.Action(skill_id='skill_0'))
    node.set_while_condition(bt.Blackboard('foo'))
    self.assertEqual(
        str(node),
        'Loop(while_condition=Blackboard(foo), max_times=2, '
        'do_child=Task(action=behavior_call.Action(skill_id="skill_0")))',
    )

  def test_to_proto_empty_child(self):
    """Tests if converting a node without the do child to a proto fails."""
    node = bt.Loop()
    with self.assertRaises(ValueError):
      # We disable the warning because this is statement is necessary as it will
      # raise the expected ValueError
      node.proto  # pylint: disable=pointless-statement

  def test_construct_while_and_for_each_fails(self):
    """Tests that one cannot create a node that is both while and for_each."""
    # set for_each on while
    node = bt.Loop(do_child=bt.Fail())
    with self.assertRaises(solutions_errors.InvalidArgumentError):
      node.set_while_condition(
          bt.Blackboard('foo')
      ).set_for_each_generator_cel_expression('skill.result')
    node = bt.Loop(do_child=bt.Fail())
    with self.assertRaises(solutions_errors.InvalidArgumentError):
      msg = test_message_pb2.TestMessage()
      node.set_while_condition(bt.Blackboard('foo')).set_for_each_protos([msg])
    # set while on for_each
    node = bt.Loop(do_child=bt.Fail())
    with self.assertRaises(solutions_errors.InvalidArgumentError):
      node.set_for_each_generator_cel_expression(
          'skill.result'
      ).set_while_condition(bt.Blackboard('foo'))

  def test_construct_for_each_unique(self):
    """Tests that only one way to define a for_each node is used."""
    node = bt.Loop(do_child=bt.Fail())
    with self.assertRaises(solutions_errors.InvalidArgumentError):
      msg = test_message_pb2.TestMessage()
      node.set_for_each_generator_cel_expression(
          'skill.result'
      ).set_for_each_protos([msg])

  def test_construct_for_each_invalid_fails(self):
    """Tests that at least one way to define a for_each node is used."""
    node = bt.Loop(do_child=bt.Fail()).set_for_each_value_key(
        'i_want_to_be_for_each'
    )
    # Note: No method for generating for_each is set.
    with self.assertRaises(solutions_errors.InvalidArgumentError):
      node.proto  # pylint: disable=pointless-statement

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""

    node = bt.Loop(max_times=2, name='foo')
    node.set_do_child(behavior_call.Action(skill_id='skill_0'))

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.loop.max_times = 2
    node_proto.loop.do.task.call_behavior.skill_id = 'skill_0'
    node_proto.loop.loop_counter_blackboard_key = str(node.loop_counter)

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
        ignored_fields=['loop.loop_counter_blackboard_key'],
    )

    node.set_while_condition(bt.Blackboard('foo'))
    condition = getattr(node_proto.loop, 'while')
    condition.CopyFrom(node.while_condition.proto)

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
        ignored_fields=['loop.loop_counter_blackboard_key'],
    )

    node.set_decorators(_create_test_decorator())
    node_proto.decorators.condition.blackboard.cel_expression = 'foo'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
        ignored_fields=['loop.loop_counter_blackboard_key'],
    )

  def test_to_proto_and_from_proto_for_each(self):
    """Tests if conversion to and from a proto works for for_each nodes."""
    node = bt.Loop()
    node.set_do_child(bt.Fail()).set_for_each_generator_cel_expression(
        'skill.result.poses'
    )

    node_proto = text_format.Parse(
        """
    loop {
      do {
        fail {}
      }
      max_times: 0
      for_each {
        generator_cel_expression: "skill.result.poses"
      }
    }
    """,
        behavior_tree_pb2.BehaviorTree.Node(),
    )
    node_proto.loop.loop_counter_blackboard_key = str(node.loop_counter)
    node_proto.loop.for_each.value_blackboard_key = node.for_each_value_key

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

    msg1 = test_message_pb2.TestMessage(int32_value=1)
    msg2 = test_message_pb2.TestMessage(int32_value=2)
    node = bt.Loop()
    node.set_do_child(bt.Fail()).set_for_each_protos([msg1, msg2])

    node_proto = text_format.Parse(
        """
    loop {
      do {
        fail {}
      }
      max_times: 0
      for_each {
        protos {
          items {
            [type.googleapis.com/intrinsic_proto.test_data.TestMessage] {
              int32_value: 1
            }
          }
          items {
            [type.googleapis.com/intrinsic_proto.test_data.TestMessage] {
              int32_value: 2
            }
          }
        }
      }
    }
    """,
        behavior_tree_pb2.BehaviorTree.Node(),
    )
    node_proto.loop.loop_counter_blackboard_key = str(node.loop_counter)
    node_proto.loop.for_each.value_blackboard_key = node.for_each_value_key

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

  def test_to_proto_and_from_proto_for_each_accepts_world_objects(self):
    """Tests if conversion from WorldObjects happens automatically."""
    stub = mock.MagicMock()
    w1 = object_world_resources.WorldObject(
        world_object=object_world_service_pb2.Object(
            name='n1',
            object_component=object_world_service_pb2.ObjectComponent(),
            name_is_global_alias=True,
            id='1',
        ),
        stub=stub,
    )
    w2 = object_world_resources.WorldObject(
        world_object=object_world_service_pb2.Object(
            name='n2',
            object_component=object_world_service_pb2.ObjectComponent(),
            name_is_global_alias=True,
            id='2',
        ),
        stub=stub,
    )
    stub.GetObject.return_value = object_world_service_pb2.Object(
        name='n4',
        object_component=object_world_service_pb2.ObjectComponent(),
        name_is_global_alias=True,
        id='4',
    )
    w3 = object_world_resources.Frame(
        world_frame=object_world_service_pb2.Frame(
            name='n3',
            id='3',
            object=object_world_service_pb2.IdAndName(id='4', name='n4'),
        ),
        stub=stub,
    )

    node = bt.Loop()
    node.set_do_child(bt.Fail()).set_for_each_protos([w1, w2, w3])

    node_proto = text_format.Parse(
        """
    loop {
      do {
        fail {}
      }
      max_times: 0
      for_each {
        protos {
          items {
            [type.googleapis.com/intrinsic_proto.world.ObjectReference] {
              by_name {
                object_name: "n1"
              }
            }
          }
          items {
            [type.googleapis.com/intrinsic_proto.world.ObjectReference] {
              by_name {
                object_name: "n2"
              }
            }
          }
          items {
            [type.googleapis.com/intrinsic_proto.world.FrameReference] {
              by_name {
                object_name: "n4"
                frame_name: "n3"
              }
              debug_hint: "Created from path world.n3"
            }
          }
        }
      }
    }
    """,
        behavior_tree_pb2.BehaviorTree.Node(),
    )
    node_proto.loop.loop_counter_blackboard_key = str(node.loop_counter)
    node_proto.loop.for_each.value_blackboard_key = node.for_each_value_key

    compare.assertProto2Equal(
        self,
        node.proto,
        node_proto,
    )
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

  def test_from_proto_with_state(self):
    """Tests if conversion from a proto representation maintains the state."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(
        name='foo', state=behavior_tree_pb2.BehaviorTree.State.SUCCEEDED
    )

    node_proto.loop.max_times = 2
    node_proto.loop.do.task.call_behavior.skill_id = 'skill_0'

    self.assertEqual(
        bt.Node.create_from_proto(node_proto).state, bt.NodeState.SUCCEEDED
    )

  def test_attributes(self):
    """Tests the name and node_id attributes."""
    my_node = bt.Loop(max_times=2, name='foo')
    self.assertIsNone(my_node.node_id)
    my_node.name = 'foo'
    my_node.node_id = 42
    self.assertEqual(my_node.name, 'foo')
    self.assertEqual(my_node.node_id, 42)

  def test_attribute_state(self):
    """Tests the state attribute."""
    my_node = bt.Loop(max_times=2, name='foo')
    self.assertIsNone(my_node.state)
    with self.assertRaises(AttributeError):
      my_node.state = bt.NodeState.SUCCEEDED

  def test_generates_node_id(self):
    """Tests if generate_and_set_unique_id generates a node_id."""
    my_node = bt.Loop(max_times=2, name='foo')
    expected_id = my_node.generate_and_set_unique_id()

    self.assertIsNotNone(my_node.node_id)
    self.assertNotEqual(my_node.node_id, '')
    self.assertEqual(my_node.node_id, expected_id)

  def test_to_proto_and_from_proto_retains_node_id(self):
    """Tests if node conversion to/from proto respects node_id."""
    my_node = bt.Loop(max_times=2, name='foo')
    my_node.set_do_child(behavior_call.Action(skill_id='skill_0'))
    my_node.node_id = 42

    my_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo', id=42)
    my_proto.loop.max_times = 2
    my_proto.loop.do.task.call_behavior.skill_id = 'skill_0'
    my_proto.loop.loop_counter_blackboard_key = str(my_node.loop_counter)

    compare.assertProto2Equal(self, my_node.proto, my_proto)
    compare.assertProto2Equal(
        self, bt.Node.create_from_proto(my_proto).proto, my_proto
    )

  def test_dot_graph_empty_node(self):
    """Tests if empty node conversion to a dot representation works."""
    node = bt.Loop()

    dot_string = """digraphcluster_ {
      graph [label="" labeljust=l labelloc=t] {
        loop [label=loop shape=hexagon]
      }
    }"""

    node_dot, node_root_name = node.dot_graph()
    self.assertEqual(node_root_name, 'loop')
    self.assertEqual(
        ''.join(str(node_dot).split()), ''.join(dot_string.split())
    )

  def test_dot_graph(self):
    """Tests if node conversion to a dot representation works."""
    node = bt.Loop(while_condition=bt.Blackboard('true'), max_times=2)
    node.set_do_child(behavior_call.Action(skill_id='skill_0'))

    dot_string = """digraphcluster_ {
      graph [label="" labeljust=l labelloc=t] {
        loop [label="loop 2 + while condition" shape=hexagon]
        {
          task_0 [label="Skill skill_0" shape=box]
        }
        loop -> task_0 [label=""]
      }
    }"""

    self.assertEqual(
        ''.join(str(node.dot_graph()[0]).split()), ''.join(dot_string.split())
    )

  def test_dot_graph_for_each(self):
    """Tests if node conversion to a dot representation works."""
    node = bt.Loop(
        for_each_generator_cel_expression='skill.result', max_times=2
    )
    node.set_do_child(behavior_call.Action(skill_id='skill_0'))

    dot_string = """digraphcluster_ {
      graph [label="" labeljust=l labelloc=t] {
        loop [label="loop 2 + for_each" shape=hexagon]
        {
          task_0 [label="Skill skill_0" shape=box]
        }
        loop -> task_0 [label=""]
      }
    }"""

    self.assertEqual(
        ''.join(str(node.dot_graph()[0]).split()), ''.join(dot_string.split())
    )

  def test_has_child(self):
    node = bt.Loop(
        do_child=bt.Task(behavior_call.Action(skill_id='skill_0')),
    )

    node.do_child.generate_and_set_unique_id()

    self.assertTrue(node.has_child(node.do_child.node_id))
    self.assertFalse(node.has_child(123))

  def test_remove_child(self):
    """Tests child can be removed."""
    node = bt.Loop(
        do_child=bt.Task(behavior_call.Action(skill_id='skill_0')),
    )

    node.do_child.generate_and_set_unique_id()

    self.assertIsNotNone(node.do_child)
    node.remove_child(node.do_child.node_id)
    self.assertIsNone(node.do_child)

  def test_loop_counter_string_coercion(self):
    """Tests if loop_counter works with string concatenations and CEL
    expressions.
    """
    node = bt.Loop()

    self.assertEqual(
        f'prefix_{node.loop_counter}',
        f'prefix_{node.loop_counter.value_access_path()}',
    )
    self.assertEqual(
        'prefix_' + node.loop_counter,
        f'prefix_{node.loop_counter.value_access_path()}',
    )
    self.assertEqual(
        node.loop_counter + '_suffix',
        f'{node.loop_counter.value_access_path()}_suffix',
    )

    expr = cel.CelExpression(node.loop_counter)
    self.assertEqual(str(expr), node.loop_counter.value_access_path())


class BehaviorTreeBranchTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.Branch."""

  def test_init(self):
    """Tests if BehaviorTree.Branch is correctly constructed."""
    node = bt.Branch(name='foo')
    node.set_then_child(bt.Task(behavior_call.Action(skill_id='skill_0')))
    node.set_if_condition(bt.Blackboard('foo'))

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.branch.then.task.call_behavior.skill_id = 'skill_0'

    condition_proto = bt.Blackboard('foo').proto
    condition = getattr(node_proto.branch, 'if')
    condition.CopyFrom(condition_proto)

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_node_type(self):
    self.assertEqual(bt.Branch.node_type, 'branch')
    node = bt.Branch()
    self.assertEqual(node.node_type, 'branch')

  def test_init_from_action(self):
    """Tests if BehaviorTree.Branch is correctly constructed from actions."""
    node = bt.Branch(else_child=behavior_call.Action(skill_id='skill_0'))
    node.set_if_condition(bt.Blackboard('bar'))

    node_proto = behavior_tree_pb2.BehaviorTree.Node()

    else_proto = bt.Task(behavior_call.Action(skill_id='skill_0')).proto
    child = getattr(node_proto.branch, 'else')
    child.CopyFrom(else_proto)

    condition_proto = bt.Blackboard('bar').proto
    condition = getattr(node_proto.branch, 'if')
    condition.CopyFrom(condition_proto)

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_with_code_execution(self):
    script_1 = code_execution.PythonScript(
        proto_building.Signature().with_args(), function_body='print("1")'
    )
    script_2 = code_execution.PythonScript(
        proto_building.Signature().with_args(), function_body='print("2")'
    )
    script_3 = code_execution.PythonScript(
        proto_building.Signature().with_args(), function_body='print("3")'
    )
    script_4 = code_execution.PythonScript(
        proto_building.Signature().with_args(), function_body='print("4")'
    )

    # Test constructor with code execution
    node = bt.Branch(
        then_child=script_1,
        else_child=script_2,
        if_condition=bt.Blackboard('bar'),
    )

    expected_node_proto = behavior_tree_pb2.BehaviorTree.Node()
    expected_node_proto.branch.then.task.execute_code.CopyFrom(script_1.proto)
    getattr(expected_node_proto.branch, 'else').task.execute_code.CopyFrom(
        script_2.proto
    )
    getattr(expected_node_proto.branch, 'if').blackboard.cel_expression = 'bar'

    compare.assertProto2Equal(self, node.proto, expected_node_proto)

    # Test set_then_child with code execution
    node.set_then_child(script_3)
    expected_node_proto.branch.then.task.execute_code.CopyFrom(script_3.proto)

    compare.assertProto2Equal(self, node.proto, expected_node_proto)

    # Test set_else_child with code execution
    node.set_else_child(script_4)
    getattr(expected_node_proto.branch, 'else').task.execute_code.CopyFrom(
        script_4.proto
    )

    compare.assertProto2Equal(self, node.proto, expected_node_proto)

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    node = bt.Branch()
    self.assertEqual(str(node), 'Branch()')
    node.set_then_child(behavior_call.Action(skill_id='skill_0'))
    node.set_if_condition(bt.Blackboard('foo'))
    self.assertEqual(
        str(node),
        'Branch(if_condition=Blackboard(foo), then_child='
        'Task(action=behavior_call.Action(skill_id="skill_0")), )',
    )

    node.set_else_child(behavior_call.Action(skill_id='skill_1'))
    self.assertEqual(
        str(node),
        'Branch(if_condition=Blackboard(foo), then_child='
        'Task(action=behavior_call.Action(skill_id="skill_0")), else_child='
        'Task(action=behavior_call.Action(skill_id="skill_1")))',
    )

  def test_to_proto_no_then_or_else(self):
    """Tests if converting a node without a then or else to a proto fails."""
    node = bt.Branch()
    node.set_if_condition(bt.Blackboard('foo'))
    with self.assertRaises(ValueError):
      # We disable the warning because this is statement is necessary as it will
      # raise the expected ValueError
      node.proto  # pylint: disable=pointless-statement

  def test_to_proto_no_condition(self):
    """Tests if converting a node without a if_condition to a proto fails."""
    node = bt.Branch()
    node.set_then_child(behavior_call.Action(skill_id='skill_0'))
    with self.assertRaises(ValueError):
      # We disable the warning because this is statement is necessary as it will
      # raise the expected ValueError
      node.proto  # pylint: disable=pointless-statement

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    node = bt.Branch(name='foo')
    node.set_then_child(behavior_call.Action(skill_id='skill_0'))
    node.set_if_condition(bt.Blackboard('foo'))

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.branch.then.task.call_behavior.skill_id = 'skill_0'
    condition = getattr(node_proto.branch, 'if')
    condition.CopyFrom(bt.Blackboard('foo').proto)

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

    node.set_decorators(_create_test_decorator())
    node_proto.decorators.condition.blackboard.cel_expression = 'foo'

    compare.assertProto2Equal(self, node.proto, node_proto)
    compare.assertProto2Equal(
        self,
        bt.Node.create_from_proto(node_proto).proto,
        node_proto,
    )

  def test_from_proto_with_state(self):
    """Tests if conversion from a proto representation maintains the state."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(
        name='foo', state=behavior_tree_pb2.BehaviorTree.State.SUCCEEDED
    )
    node_proto.branch.then.task.call_behavior.skill_id = 'skill_0'
    condition = getattr(node_proto.branch, 'if')
    condition.CopyFrom(bt.Blackboard('foo').proto)

    self.assertEqual(
        bt.Node.create_from_proto(node_proto).state, bt.NodeState.SUCCEEDED
    )

  def test_attributes(self):
    """Tests the name and node_id attributes."""
    my_node = bt.Branch(name='foo')
    self.assertIsNone(my_node.node_id)
    my_node.name = 'foo'
    my_node.node_id = 42
    self.assertEqual(my_node.name, 'foo')
    self.assertEqual(my_node.node_id, 42)

  def test_attribute_state(self):
    """Tests the state attribute."""
    my_node = bt.Branch(name='foo')
    self.assertIsNone(my_node.state)
    with self.assertRaises(AttributeError):
      my_node.state = bt.NodeState.SUCCEEDED

  def test_generates_node_id(self):
    """Tests if generate_and_set_unique_id generates a node_id."""
    my_node = bt.Branch(name='foo')
    expected_id = my_node.generate_and_set_unique_id()

    self.assertIsNotNone(my_node.node_id)
    self.assertNotEqual(my_node.node_id, '')
    self.assertEqual(my_node.node_id, expected_id)

  def test_to_proto_and_from_proto_retains_node_id(self):
    """Tests if node conversion to/from proto respects node_id."""
    my_node = bt.Branch(name='foo')
    my_node.set_then_child(behavior_call.Action(skill_id='skill_0'))
    my_node.set_if_condition(bt.Blackboard('foo'))
    my_node.node_id = 42

    my_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo', id=42)
    my_proto.branch.then.task.call_behavior.skill_id = 'skill_0'
    condition = getattr(my_proto.branch, 'if')
    condition.CopyFrom(bt.Blackboard('foo').proto)

    compare.assertProto2Equal(self, my_node.proto, my_proto)
    compare.assertProto2Equal(
        self, bt.Node.create_from_proto(my_proto).proto, my_proto
    )

  def test_dot_graph_empty_node(self):
    """Tests if empty node conversion to a dot representation works."""
    node = bt.Branch()

    dot_string = """digraphcluster_ {
      graph [label="" labeljust=l labelloc=t] {
        branch [label=branch shape=diamond]
      }
    }"""

    node_dot, node_root_name = node.dot_graph()
    self.assertEqual(node_root_name, 'branch')
    self.assertEqual(
        ''.join(str(node_dot).split()), ''.join(dot_string.split())
    )

  def test_dot_graph(self):
    """Tests if node conversion to a dot representation works."""
    node = bt.Branch()
    node.set_then_child(behavior_call.Action(skill_id='skill_0'))

    dot_string = """digraph cluster_ {
      graph [label="" labeljust=l labelloc=t] {
        branch [label=branch shape=diamond]
        {
          task_1 [label="Skill skill_0" shape=box]
        }
        branch -> task_1 [label=then]
      }
    }"""

    self.assertEqual(
        ''.join(str(node.dot_graph()[0]).split()), ''.join(dot_string.split())
    )

  def test_has_child(self):
    node = bt.Branch(
        then_child=bt.Task(behavior_call.Action(skill_id='skill_0')),
        else_child=bt.Task(behavior_call.Action(skill_id='skill_1')),
    )

    node.then_child.generate_and_set_unique_id()
    node.else_child.generate_and_set_unique_id()

    self.assertTrue(node.has_child(node.then_child.node_id))
    self.assertTrue(node.has_child(node.else_child.node_id))
    self.assertFalse(node.has_child(123))

  def test_remove_child(self):
    """Tests child can be removed."""
    node = bt.Branch(
        then_child=bt.Task(behavior_call.Action(skill_id='skill_0')),
        else_child=bt.Task(behavior_call.Action(skill_id='skill_1')),
    )

    node.then_child.generate_and_set_unique_id()
    node.else_child.generate_and_set_unique_id()

    self.assertIsNotNone(node.then_child)
    node.remove_child(node.then_child.node_id)
    self.assertIsNone(node.then_child)

    self.assertIsNotNone(node.else_child)
    node.remove_child(node.else_child.node_id)
    self.assertIsNone(node.else_child)


class BehaviorTreeDataTest(parameterized.TestCase):
  """Tests the method functions of BehaviorTree.Data."""

  def test_init_from_cel_expression(self):
    """Tests if BehaviorTree.Data is correctly constructed."""
    node = bt.Data(name='foo')
    node.set_blackboard_key('bbfoo')
    node.set_operation(bt.Data.OperationType.CREATE_OR_UPDATE)
    node.set_cel_expression('bar')

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.data.create_or_update.cel_expression = 'bar'
    node_proto.data.create_or_update.blackboard_key = 'bbfoo'

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_node_type(self):
    self.assertEqual(bt.Data.node_type, 'data')
    node = bt.Data()
    self.assertEqual(node.node_type, 'data')

  def test_init_from_proto(self):
    """Tests if BehaviorTree.Data is correctly constructed."""
    test_msg = test_message_pb2.TestMessage(int64_value=123)
    node = bt.Data(name='foo')
    node.set_operation(bt.Data.OperationType.CREATE_OR_UPDATE)
    node.set_blackboard_key('bbfoo')
    node.set_input_proto(test_msg)

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.data.create_or_update.proto.Pack(test_msg)
    node_proto.data.create_or_update.blackboard_key = 'bbfoo'

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_from_protos(self):
    """Tests if BehaviorTree.Data is correctly constructed."""
    test_msg_1 = test_message_pb2.TestMessage(int64_value=123)
    test_msg_2 = test_message_pb2.TestMessage(int32_value=345)
    node = bt.Data(name='foo')
    node.set_operation(bt.Data.OperationType.CREATE_OR_UPDATE)
    node.set_blackboard_key('bbfoo')
    node.set_input_protos([test_msg_1, test_msg_2])

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.data.create_or_update.protos.items.add().Pack(test_msg_1)
    node_proto.data.create_or_update.protos.items.add().Pack(test_msg_2)
    node_proto.data.create_or_update.blackboard_key = 'bbfoo'

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_message_wrapper(self):
    """Tests if BehaviorTree.Data is correctly constructed."""
    skill = skill_test_utils.create_skill_asset(
        'ai.intrinsic.my_skill',
        parameter_message=test_skill_params_pb2.TestSkillParams,
    )
    skills = skill_providing.Skills(
        skill_test_utils.create_empty_skill_registry(),
        skill_test_utils.create_empty_resource_registry(),
        skill_test_utils.create_installed_assets([skill]),
        skill_test_utils.create_asset_configuration_client(),
    )

    test_msg = (
        skills.ai.intrinsic.my_skill.intrinsic_proto.test_data.TestSkillParams(
            my_int32=5,
        )
    )
    node = bt.Data(name='foo')
    node.set_operation(bt.Data.OperationType.CREATE_OR_UPDATE)
    node.set_blackboard_key('bbfoo')
    node.set_input_proto(test_msg)

    expected_test_msg = test_skill_params_pb2.TestSkillParams(
        my_int32=5,
    )

    expected_node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    expected_node_proto.data.create_or_update.proto.Pack(
        expected_test_msg,
        type_url_prefix='type.intrinsic.ai/assets/ai.intrinsic.my_skill',
    )
    expected_node_proto.data.create_or_update.blackboard_key = 'bbfoo'

    compare.assertProto2Equal(self, node.proto, expected_node_proto)

    node_direct = bt.Data(name='foo', blackboard_key='bbfoo', proto=test_msg)
    compare.assertProto2Equal(self, node_direct.proto, expected_node_proto)

  def test_init_message_wrapper_list(self):
    """Tests if BehaviorTree.Data is correctly constructed."""
    skill = skill_test_utils.create_skill_asset(
        'ai.intrinsic.my_skill',
        parameter_message=test_skill_params_pb2.TestSkillParams,
    )
    skills = skill_providing.Skills(
        skill_test_utils.create_empty_skill_registry(),
        skill_test_utils.create_empty_resource_registry(),
        skill_test_utils.create_installed_assets([skill]),
        skill_test_utils.create_asset_configuration_client(),
    )

    node = bt.Data(name='foo')
    node.set_operation(bt.Data.OperationType.CREATE_OR_UPDATE)
    node.set_blackboard_key('bbfoo')
    node.set_input_protos([
        skills.ai.intrinsic.my_skill.intrinsic_proto.test_data.TestSkillParams(
            my_int32=i,
        )
        for i in range(5)
    ])

    expected_node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    for i in range(5):
      expected_test_msg = test_skill_params_pb2.TestSkillParams(
          my_int32=i,
      )
      expected_node_proto.data.create_or_update.protos.items.add().Pack(
          expected_test_msg,
          type_url_prefix='type.intrinsic.ai/assets/ai.intrinsic.my_skill',
      )
    expected_node_proto.data.create_or_update.blackboard_key = 'bbfoo'

    compare.assertProto2Equal(self, node.proto, expected_node_proto)

    node_direct = bt.Data(
        name='foo',
        blackboard_key='bbfoo',
        protos=[
            skills.ai.intrinsic.my_skill.intrinsic_proto.test_data.TestSkillParams(
                my_int32=i,
            )
            for i in range(5)
        ],
    )
    compare.assertProto2Equal(self, node_direct.proto, expected_node_proto)

  @parameterized.named_parameters(
      dict(
          testcase_name='child_frames',
          query_field='child_frames_of',
      ),
      dict(
          testcase_name='child_objects',
          query_field='child_objects_of',
      ),
      dict(
          testcase_name='children_of',
          query_field='children_of',
      ),
  )
  def test_init_from_world_query(self, query_field):
    """Tests if BehaviorTree.Data is correctly constructed."""
    node = bt.Data(
        name='foo',
        operation=bt.Data.OperationType.CREATE_OR_UPDATE,
        blackboard_key='bbfoo',
    )
    select_args = {
        query_field: object_world_refs_pb2.ObjectReference(
            by_name=object_world_refs_pb2.ObjectReferenceByName(
                object_name='bar'
            )
        )
    }
    world_query = (
        bt.WorldQuery()
        .select(**select_args)
        .filter(name_regex='xyz.*')
        .order(
            by=bt.WorldQuery.OrderCriterion.NAME,
            direction=bt.WorldQuery.OrderDirection.DESCENDING,
        )
    )
    node.set_world_query(world_query)

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    world_query_proto = world_query_pb2.WorldQuery()
    getattr(world_query_proto.select, query_field).by_name.object_name = 'bar'
    world_query_proto.filter.name_regex = 'xyz.*'
    world_query_proto.order.by = world_query_pb2.WorldQuery.Order.NAME
    world_query_proto.order.direction = (
        world_query_pb2.WorldQuery.Order.DESCENDING
    )
    node_proto.data.create_or_update.from_world.proto.Pack(world_query_proto)
    node_proto.data.create_or_update.blackboard_key = 'bbfoo'

    compare.assertProto2Equal(self, node.proto, node_proto)

  @parameterized.named_parameters(
      dict(
          testcase_name='child_frames',
          query_field='child_frames_of',
      ),
      dict(
          testcase_name='child_objects',
          query_field='child_objects_of',
      ),
      dict(
          testcase_name='children_of',
          query_field='children_of',
      ),
  )
  def test_init_from_world_query_with_blackboard_values(self, query_field):
    """Tests if BehaviorTree.Data is correctly constructed."""
    node = bt.Data(
        name='foo',
        operation=bt.Data.OperationType.CREATE_OR_UPDATE,
        blackboard_key='bbfoo',
    )
    select_args = {
        query_field: blackboard_value.BlackboardValue.create_toplevel_value(
            empty_pb2.Empty, 'bar'
        )
    }
    world_query = (
        bt.WorldQuery()
        .select(**select_args)
        .filter(
            name_regex=blackboard_value.BlackboardValue.create_toplevel_value(
                empty_pb2.Empty, 'name_key'
            )
        )
        .order(
            by=bt.WorldQuery.OrderCriterion.NAME,
            direction=bt.WorldQuery.OrderDirection.DESCENDING,
        )
    )
    node.set_world_query(world_query)

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    world_query_proto = world_query_pb2.WorldQuery()
    getattr(
        world_query_proto.select, query_field
    ).Clear()  # field is set, but empty
    world_query_proto.order.by = world_query_pb2.WorldQuery.Order.NAME
    world_query_proto.order.direction = (
        world_query_pb2.WorldQuery.Order.DESCENDING
    )
    node_proto.data.create_or_update.from_world.proto.Pack(world_query_proto)
    node_proto.data.create_or_update.from_world.assign.append(
        any_with_assignments_pb2.AnyWithAssignments.Assignment(
            path='select.' + query_field, cel_expression='bar'
        )
    )
    node_proto.data.create_or_update.from_world.assign.append(
        any_with_assignments_pb2.AnyWithAssignments.Assignment(
            path='filter.name_regex', cel_expression='name_key'
        )
    )
    node_proto.data.create_or_update.blackboard_key = 'bbfoo'

    compare.assertProto2Equal(self, node.proto, node_proto)

  @parameterized.named_parameters(
      dict(
          testcase_name='child_frames_of',
          query_field='child_frames_of',
      ),
      dict(
          testcase_name='child_objects_of',
          query_field='child_objects_of',
      ),
      dict(
          testcase_name='children_of',
          query_field='children_of',
      ),
  )
  def test_create_from_proto_create_or_update(self, query_field):
    """Tests if BehaviorTree.Data is correctly constructed."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')

    world_query_proto = world_query_pb2.WorldQuery()
    getattr(world_query_proto.select, query_field).by_name.object_name = 'bar'
    world_query_proto.filter.name_regex = 'xyz.*'
    world_query_proto.order.by = world_query_pb2.WorldQuery.Order.NAME
    world_query_proto.order.direction = (
        world_query_pb2.WorldQuery.Order.DESCENDING
    )
    node_proto.data.create_or_update.from_world.proto.Pack(world_query_proto)
    node_proto.data.create_or_update.blackboard_key = 'bbfoo'

    node = bt.Node.create_from_proto(node_proto)

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_create_from_proto_remove(self):
    """Tests if BehaviorTree.Data is correctly constructed."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.data.remove.blackboard_key = 'bbfoo'

    node = bt.Node.create_from_proto(node_proto)

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_create_from_proto_with_proto_roundtrip(self):
    """Tests if BehaviorTree.Data roundtrip preserves a single packed proto."""
    test_msg = test_message_pb2.TestMessage(int64_value=123)
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.data.create_or_update.proto.Pack(test_msg)
    node_proto.data.create_or_update.blackboard_key = 'bbfoo'

    node = bt.Node.create_from_proto(node_proto)
    self.assertIsInstance(node, bt.Data)
    compare.assertProto2Equal(self, node.proto, node_proto)

    with self.assertRaises(solutions_errors.FailedPreconditionError):
      _ = node.result

  def test_create_from_proto_with_protos_roundtrip(self):
    """Tests if BehaviorTree.Data roundtrip preserves a list of packed
    protos.
    """
    test_msg_1 = test_message_pb2.TestMessage(int64_value=123)
    test_msg_2 = test_message_pb2.TestMessage(int32_value=345)
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.data.create_or_update.protos.items.add().Pack(test_msg_1)
    node_proto.data.create_or_update.protos.items.add().Pack(test_msg_2)
    node_proto.data.create_or_update.blackboard_key = 'bbfoo'

    node = bt.Node.create_from_proto(node_proto)
    self.assertIsInstance(node, bt.Data)
    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_with_any_proto(self):
    """Tests initializing BehaviorTree.Data directly with an Any proto."""
    test_msg = test_message_pb2.TestMessage(int64_value=123)
    any_msg = any_pb2.Any()
    any_msg.Pack(test_msg)

    node = bt.Data(name='foo', blackboard_key='bbfoo', proto=any_msg)
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.data.create_or_update.proto.CopyFrom(any_msg)
    node_proto.data.create_or_update.blackboard_key = 'bbfoo'

    compare.assertProto2Equal(self, node.proto, node_proto)

    with self.assertRaises(solutions_errors.FailedPreconditionError):
      _ = node.result

  def test_init_with_any_protos(self):
    """Tests initializing BehaviorTree.Data directly with a list of Any
    protos.
    """
    test_msg_1 = test_message_pb2.TestMessage(int64_value=123)
    test_msg_2 = test_message_pb2.TestMessage(int32_value=345)
    any_msg_1 = any_pb2.Any()
    any_msg_1.Pack(test_msg_1)
    any_msg_2 = any_pb2.Any()
    any_msg_2.Pack(test_msg_2)

    node = bt.Data(
        name='foo', blackboard_key='bbfoo', protos=[any_msg_1, any_msg_2]
    )
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.data.create_or_update.protos.items.add().CopyFrom(any_msg_1)
    node_proto.data.create_or_update.protos.items.add().CopyFrom(any_msg_2)
    node_proto.data.create_or_update.blackboard_key = 'bbfoo'

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_result_with_proto(self):
    """Tests BehaviorTree.Data.result with a regular protobuf message."""
    test_msg = test_message_pb2.TestMessage(int64_value=123)
    node = bt.Data(name='foo', blackboard_key='bbfoo', proto=test_msg)
    result = node.result
    self.assertIsNotNone(result)
    self.assertEqual(result.value_access_path(), 'bbfoo')
    self.assertEqual(
        result.int64_value.value_access_path(), 'bbfoo.int64_value'
    )

  def test_create_from_proto_without_data_node_fails(self):
    """Tests if BehaviorTree.Data is correctly constructed."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')

    with self.assertRaises(TypeError):
      _ = bt.Node.create_from_proto(node_proto)

  def test_create_from_proto_without_operation_fails(self):
    """Tests if BehaviorTree.Data is correctly constructed."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.data.CopyFrom(behavior_tree_pb2.BehaviorTree.DataNode())

    with self.assertRaises(solutions_errors.InvalidArgumentError):
      _ = bt.Node.create_from_proto(node_proto)

  def test_from_proto_with_state(self):
    """Tests if conversion from a proto representation maintains the state."""
    node_proto = behavior_tree_pb2.BehaviorTree.Node(
        name='foo', state=behavior_tree_pb2.BehaviorTree.State.SUCCEEDED
    )
    node_proto.data.remove.blackboard_key = 'bbfoo'

    self.assertEqual(
        bt.Node.create_from_proto(node_proto).state, bt.NodeState.SUCCEEDED
    )

  def test_attributes(self):
    """Tests the name and node_id attributes."""
    my_node = bt.Data(
        name='foo',
        operation=bt.Data.OperationType.REMOVE,
        blackboard_key='bbfoo',
    )
    self.assertIsNone(my_node.node_id)
    my_node.name = 'foo'
    my_node.node_id = 42
    self.assertEqual(my_node.name, 'foo')
    self.assertEqual(my_node.node_id, 42)

  def test_attribute_state(self):
    """Tests the state attribute."""
    my_node = bt.Data(
        name='foo',
        operation=bt.Data.OperationType.REMOVE,
        blackboard_key='bbfoo',
    )
    self.assertIsNone(my_node.state)
    with self.assertRaises(AttributeError):
      my_node.state = bt.NodeState.SUCCEEDED

  def test_generates_node_id(self):
    """Tests if generate_and_set_unique_id generates a node_id."""
    my_node = bt.Data(
        name='foo',
        operation=bt.Data.OperationType.REMOVE,
        blackboard_key='bbfoo',
    )
    expected_id = my_node.generate_and_set_unique_id()

    self.assertIsNotNone(my_node.node_id)
    self.assertNotEqual(my_node.node_id, '')
    self.assertEqual(my_node.node_id, expected_id)

  def test_to_proto_and_from_proto_retains_node_id(self):
    """Tests if node conversion to/from proto respects node_id."""
    my_node = bt.Data(
        name='foo',
        operation=bt.Data.OperationType.REMOVE,
        blackboard_key='bbfoo',
    )
    my_node.node_id = 42

    my_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo', id=42)
    my_proto.data.remove.blackboard_key = 'bbfoo'

    compare.assertProto2Equal(self, my_node.proto, my_proto)
    compare.assertProto2Equal(
        self, bt.Node.create_from_proto(my_proto).proto, my_proto
    )

  def test_init_remove_ctor(self):
    """Tests if BehaviorTree.Data is correctly for removal."""
    node = bt.Data(
        name='foo',
        operation=bt.Data.OperationType.REMOVE,
        blackboard_key='bbfoo',
    )

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.data.remove.blackboard_key = 'bbfoo'

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_init_remove_builder(self):
    """Tests if BehaviorTree.Data is correctly for removal."""
    node = (
        bt.Data(name='foo')
        .set_operation(bt.Data.OperationType.REMOVE)
        .set_blackboard_key('bbfoo')
    )

    node_proto = behavior_tree_pb2.BehaviorTree.Node(name='foo')
    node_proto.data.remove.blackboard_key = 'bbfoo'

    compare.assertProto2Equal(self, node.proto, node_proto)

  def test_proto_error_on_no_input(self):
    """Tests if BehaviorTree.Data is correctly constructed."""
    node = bt.Data(name='foo')
    node.set_blackboard_key('bbfoo')
    node.set_operation(bt.Data.OperationType.CREATE_OR_UPDATE)

    with self.assertRaises(solutions_errors.InvalidArgumentError):
      _ = node.proto

  def test_proto_error_on_missing_blackboard_key(self):
    """Tests if BehaviorTree.Data is correctly constructed."""
    node = bt.Data(name='foo')
    node.set_operation(bt.Data.OperationType.CREATE_OR_UPDATE)
    node.set_cel_expression('bar')

    with self.assertRaises(solutions_errors.InvalidArgumentError):
      _ = node.proto


class BehaviorTreeSubTreeConditionTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.SubTreeCondition."""

  def test_init(self):
    """Tests if BehaviorTree.SubTreeCondition is correctly constructed."""
    condition = bt.SubTreeCondition(
        bt.BehaviorTree(
            root=behavior_call.Action(skill_id='ai.intrinsic.skill-0')
        )
    )
    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    condition_proto.behavior_tree.root.task.call_behavior.skill_id = (
        'ai.intrinsic.skill-0'
    )
    compare.assertProto2Equal(
        self,
        condition.proto,
        condition_proto,
        ignored_fields=['behavior_tree.tree_id'],
    )

  def test_init_from_skill(self):
    """Tests if SubTreeCondition is correctly constructed from a skill."""
    condition = bt.SubTreeCondition(
        behavior_call.Action(skill_id='ai.intrinsic.skill-0')
    )
    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    condition_proto.behavior_tree.root.task.call_behavior.skill_id = (
        'ai.intrinsic.skill-0'
    )
    compare.assertProto2Equal(
        self,
        condition.proto,
        condition_proto,
        ignored_fields=['behavior_tree.tree_id'],
    )

  def test_init_from_code_execution(self):
    script = code_execution.PythonScript(
        proto_building.Signature().with_args(), function_body='pass'
    )
    condition = bt.SubTreeCondition(script)
    expected_condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    expected_condition_proto.behavior_tree.root.task.execute_code.CopyFrom(
        script.proto
    )
    compare.assertProto2Equal(
        self,
        condition.proto,
        expected_condition_proto,
    )

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    condition = bt.SubTreeCondition(
        behavior_call.Action(skill_id='ai.intrinsic.skill-0')
    )
    self.assertEqual(
        str(condition),
        'SubTreeCondition(BehaviorTree(root=Task(action=behavior_call.Action'
        + '(skill_id="ai.intrinsic.skill-0"))))',
    )

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    condition = bt.SubTreeCondition(
        behavior_call.Action(skill_id='ai.intrinsic.skill-0')
    )

    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    condition_proto.behavior_tree.root.task.call_behavior.skill_id = (
        'ai.intrinsic.skill-0'
    )

    compare.assertProto2Equal(
        self,
        condition.proto,
        condition_proto,
        ignored_fields=['behavior_tree.tree_id'],
    )
    compare.assertProto2Equal(
        self,
        bt.Condition.create_from_proto(condition_proto).proto,
        condition_proto,
        ignored_fields=['behavior_tree.tree_id'],
    )


class BehaviorTreeBlackboardConditionTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.Blackboard."""

  def test_init(self):
    """Tests if BehaviorTree.Blackboard is correctly constructed."""
    condition = bt.Blackboard('result.accepted')
    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    condition_proto.blackboard.cel_expression = 'result.accepted'
    compare.assertProto2Equal(self, condition.proto, condition_proto)

  def test_init_from_cel_expression(self):
    """Tests if BehaviorTree.Blackboard is correctly constructed."""
    condition = bt.Blackboard(cel.CelExpression('result.accepted'))
    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    condition_proto.blackboard.cel_expression = 'result.accepted'
    compare.assertProto2Equal(self, condition.proto, condition_proto)

  def test_init_from_cel_expression_proto(self):
    """Tests if BehaviorTree.Blackboard is correctly constructed."""
    # equivalent to 'result.accepted'
    expr = syntax_pb2.Expr(
        select_expr=syntax_pb2.Expr.Select(
            operand=syntax_pb2.Expr(
                ident_expr=syntax_pb2.Expr.Ident(name='result')
            ),
            field='accepted',
        )
    )
    condition = bt.Blackboard(expr)
    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    condition_proto.blackboard.cel_expression_proto.CopyFrom(expr)
    compare.assertProto2Equal(self, condition.proto, condition_proto)

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    condition = bt.Blackboard('result.accepted')
    self.assertEqual(str(condition), 'Blackboard(result.accepted)')

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    condition = bt.Blackboard('result.accepted')

    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    condition_proto.blackboard.cel_expression = 'result.accepted'

    compare.assertProto2Equal(self, condition.proto, condition_proto)
    compare.assertProto2Equal(
        self,
        bt.Condition.create_from_proto(condition_proto).proto,
        condition_proto,
    )

  def test_to_proto_and_from_proto_with_expression_proto(self):
    """Tests if conversion to and from a proto representation works."""
    # equivalent to 'result.accepted'
    expr = syntax_pb2.Expr(
        select_expr=syntax_pb2.Expr.Select(
            operand=syntax_pb2.Expr(
                ident_expr=syntax_pb2.Expr.Ident(name='result')
            ),
            field='accepted',
        )
    )
    condition = bt.Blackboard(expr)

    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    condition_proto.blackboard.cel_expression_proto.CopyFrom(expr)

    compare.assertProto2Equal(self, condition.proto, condition_proto)
    compare.assertProto2Equal(
        self,
        bt.Condition.create_from_proto(condition_proto).proto,
        condition_proto,
    )


class BehaviorTreeAllOfConditionTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.AllOf."""

  def test_init(self):
    """Tests if BehaviorTree.AllOf is correctly constructed."""
    condition = bt.AllOf()
    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    condition_proto.all_of.CopyFrom(
        behavior_tree_pb2.BehaviorTree.Condition.LogicalCompound()
    )
    compare.assertProto2Equal(self, condition.proto, condition_proto)

    condition.set_conditions([bt.Blackboard('foo'), bt.Blackboard('bar')])
    condition_proto.all_of.conditions.add().blackboard.cel_expression = 'foo'
    condition_proto.all_of.conditions.add().blackboard.cel_expression = 'bar'
    compare.assertProto2Equal(self, condition.proto, condition_proto)

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    condition = bt.AllOf()
    condition.set_conditions([bt.Blackboard('foo'), bt.Blackboard('bar')])
    self.assertEqual(
        str(condition), 'AllOf([ Blackboard(foo) Blackboard(bar) ])'
    )

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    condition = bt.AllOf()
    condition.set_conditions([bt.Blackboard('foo'), bt.Blackboard('bar')])

    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    condition_proto.all_of.conditions.add().blackboard.cel_expression = 'foo'
    condition_proto.all_of.conditions.add().blackboard.cel_expression = 'bar'

    compare.assertProto2Equal(self, condition.proto, condition_proto)
    compare.assertProto2Equal(
        self,
        bt.Condition.create_from_proto(condition_proto).proto,
        condition_proto,
    )


class BehaviorTreeAnyOfConditionTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.AnyOf."""

  def test_init(self):
    """Tests if BehaviorTree.AnyOf is correctly constructed."""
    condition = bt.AnyOf()
    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    condition_proto.any_of.CopyFrom(
        behavior_tree_pb2.BehaviorTree.Condition.LogicalCompound()
    )
    compare.assertProto2Equal(self, condition.proto, condition_proto)

    condition.set_conditions([bt.Blackboard('foo'), bt.Blackboard('bar')])
    condition_proto.any_of.conditions.add().blackboard.cel_expression = 'foo'
    condition_proto.any_of.conditions.add().blackboard.cel_expression = 'bar'
    compare.assertProto2Equal(self, condition.proto, condition_proto)

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    condition = bt.AnyOf()
    condition.set_conditions([bt.Blackboard('foo'), bt.Blackboard('bar')])
    self.assertEqual(
        str(condition), 'AnyOf([ Blackboard(foo) Blackboard(bar) ])'
    )

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    condition = bt.AnyOf()
    condition.set_conditions([bt.Blackboard('foo'), bt.Blackboard('bar')])

    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    condition_proto.any_of.conditions.add().blackboard.cel_expression = 'foo'
    condition_proto.any_of.conditions.add().blackboard.cel_expression = 'bar'

    compare.assertProto2Equal(self, condition.proto, condition_proto)
    compare.assertProto2Equal(
        self,
        bt.Condition.create_from_proto(condition_proto).proto,
        condition_proto,
    )


class BehaviorTreeNotConditionTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.Not."""

  def test_init(self):
    """Tests if BehaviorTree.AnyOf is correctly constructed."""
    condition = bt.Not(bt.Blackboard('foo'))
    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    not_proto = getattr(condition_proto, 'not')
    not_proto.blackboard.cel_expression = 'foo'
    compare.assertProto2Equal(self, condition.proto, condition_proto)

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    condition = bt.Not(bt.Blackboard('foo'))
    self.assertEqual(str(condition), 'Not(Blackboard(foo))')

  def test_create_from_proto_prevents_accidental_call_from_subclass(self):
    """create_from_proto should only be called on the base Condition."""
    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    not_proto = getattr(condition_proto, 'not')
    not_proto.blackboard.cel_expression = 'foo'
    with self.assertRaises(TypeError):
      bt.Not.create_from_proto(condition_proto)
    bt.Condition.create_from_proto(condition_proto)

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    condition = bt.Not(bt.Blackboard('foo'))

    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    not_proto = getattr(condition_proto, 'not')
    not_proto.blackboard.cel_expression = 'foo'

    compare.assertProto2Equal(self, condition.proto, condition_proto)
    compare.assertProto2Equal(
        self,
        bt.Condition.create_from_proto(condition_proto).proto,
        condition_proto,
    )


class BehaviorTreeExtendedStatusMatchConditionTest(absltest.TestCase):
  """Tests the method functions of BehaviorTree.ExtendedStatusMatch."""

  def test_init(self):
    """Tests if BehaviorTree.AnyOf is correctly constructed."""
    condition = bt.ExtendedStatusMatch(
        'blackboard_x',
        bt.ExtendedStatusMatch.MatchStatusCode('ai.intrinsic.testing', 2345),
    )
    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    status_match_proto = getattr(condition_proto, 'status_match')
    status_match_proto.blackboard_key = 'blackboard_x'
    status_match_proto.status_code.component = 'ai.intrinsic.testing'
    status_match_proto.status_code.code = 2345
    compare.assertProto2Equal(self, condition.proto, condition_proto)

  def test_str_conversion(self):
    """Tests if conversion to string works."""
    condition = bt.ExtendedStatusMatch(
        'blackboard_x',
        bt.ExtendedStatusMatch.MatchStatusCode('ai.intrinsic.testing', 2345),
    )
    self.assertEqual(
        str(condition),
        'ExtendedStatusMatch("blackboard_x",'
        ' ExtendedStatusMatch.MatchStatusCode("ai.intrinsic.testing",'
        ' 2345))',
    )

  def test_create_from_proto_prevents_accidental_call_from_subclass(self):
    """create_from_proto should only be called on the base Condition."""
    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    status_match_proto = getattr(condition_proto, 'status_match')
    status_match_proto.blackboard_key = 'foo'
    status_match_proto.status_code.component = 'ai.intrinsic.testing'
    status_match_proto.status_code.code = 2345
    with self.assertRaises(TypeError):
      bt.ExtendedStatusMatch.create_from_proto(condition_proto)
    bt.Condition.create_from_proto(condition_proto)

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    condition = bt.ExtendedStatusMatch(
        'blackboard_x',
        bt.ExtendedStatusMatch.MatchStatusCode('ai.intrinsic.testing', 2345),
    )

    condition_proto = behavior_tree_pb2.BehaviorTree.Condition()
    status_match_proto = getattr(condition_proto, 'status_match')
    status_match_proto.blackboard_key = 'blackboard_x'
    status_match_proto.status_code.component = 'ai.intrinsic.testing'
    status_match_proto.status_code.code = 2345

    compare.assertProto2Equal(self, condition.proto, condition_proto)
    compare.assertProto2Equal(
        self,
        bt.Condition.create_from_proto(condition_proto).proto,
        condition_proto,
    )


class DecoratorsTest(absltest.TestCase):
  """Tests the method functions of Decorators."""

  def test_init(self):
    """Tests if Decorators object is correctly constructed."""
    decorators = bt.Decorators()

    decorators_proto = behavior_tree_pb2.BehaviorTree.Node.Decorators()
    compare.assertProto2Equal(self, decorators.proto, decorators_proto)

    decorators = _create_test_decorator('foo')
    decorators_proto.condition.blackboard.cel_expression = 'foo'
    compare.assertProto2Equal(self, decorators.proto, decorators_proto)

  def test_to_proto_and_from_proto(self):
    """Tests if conversion to and from a proto representation works."""
    decorators = bt.Decorators(
        condition=bt.Blackboard(cel_expression='foo'),
        breakpoint_type=bt.BreakpointType.BEFORE,
        execution_mode=bt.NodeExecutionMode.DISABLED,
        disabled_result_state=bt.DisabledResultState.FAILED,
    )

    decorators_proto = behavior_tree_pb2.BehaviorTree.Node.Decorators()
    decorators_proto.condition.blackboard.cel_expression = 'foo'
    decorators_proto.breakpoint = (
        behavior_tree_pb2.BehaviorTree.Breakpoint.BEFORE
    )
    execution_settings_proto = (
        behavior_tree_pb2.BehaviorTree.Node.ExecutionSettings(
            mode=behavior_tree_pb2.BehaviorTree.Node.ExecutionSettings.DISABLED,
            disabled_result_state=(
                behavior_tree_pb2.BehaviorTree.Node.ExecutionSettings.FAILED
            ),
        )
    )
    decorators_proto.execution_settings.CopyFrom(execution_settings_proto)

    compare.assertProto2Equal(self, decorators.proto, decorators_proto)
    compare.assertProto2Equal(
        self,
        bt.Decorators.create_from_proto(decorators_proto).proto,
        decorators_proto,
    )


if __name__ == '__main__':
  absltest.main()
