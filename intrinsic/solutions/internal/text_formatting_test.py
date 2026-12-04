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

"""Tests of the text_formatting module."""

import textwrap

from absl.testing import absltest

from intrinsic.solutions.internal import text_formatting

TreeNode = text_formatting.TreeNode


class TreeNodeTest(absltest.TestCase):

  def test_format_single_node(self):
    self.assertEqual(
        TreeNode('root', text_above='above root').format(), 'above root\nroot'
    )

  def test_format_tree(self):
    tree = TreeNode(
        'root',
        children=[
            TreeNode(
                'child 1 line 1\nchild 1 line 2',
                text_above='above child 1 line 1\n\nabove child 1 line 3',
                children=[
                    # Trailing newlines are ignored.
                    TreeNode(
                        'grandchild 1\n', text_above='above grandchild 1\n'
                    ),
                    TreeNode('grandchild 2 line 1\ngrandchild 2 line 2\n'),
                ],
            ),
            TreeNode(
                'child 2 line 1\nchild 2 line 2',
                text_above='above child 2',
                children=[TreeNode('grandchild 3')],
            ),
        ],
    )

    self.assertEqual(
        tree.format(),
        textwrap.dedent("""\
            root
            │  above child 1 line 1
            │
            │  above child 1 line 3
            ├─ child 1 line 1
            │  child 1 line 2
            │  │  above grandchild 1
            │  ├─ grandchild 1
            │  └─ grandchild 2 line 1
            │     grandchild 2 line 2
            │  above child 2
            └─ child 2 line 1
               child 2 line 2
               └─ grandchild 3"""),
    )


if __name__ == '__main__':
  absltest.main()
