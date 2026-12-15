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

import type {
  BehaviorTree,
  BehaviorTree_Condition,
  BehaviorTree_ElementPath,
  BehaviorTree_Node,
} from '@intrinsic-ai/types/executive/proto/behavior_tree_pb';

import {assumeExhaustive} from '../../typescript';
import {
  type VisitElement,
  isVisitBehaviorTree,
  isVisitCondition,
  isVisitNode,
  visitBehaviorTree,
} from './behavior_tree_visitor';

/** An element within a {@link BehaviorTree} addressable by `ElementPath`. */
export type BehaviorTreeElement =
  BehaviorTree | BehaviorTree_Node | BehaviorTree_Condition;

/** Returns the tree, node, or condition wrapped by a visitor element. */
export function unwrapVisitElement(
  element: VisitElement,
): BehaviorTreeElement | undefined {
  if (isVisitBehaviorTree(element)) {
    return element.tree;
  }
  if (isVisitNode(element)) {
    return element.node;
  }
  if (isVisitCondition(element)) {
    return element.condition;
  }
  assumeExhaustive(element);
  return undefined;
}

function isElementPath(
  value: BehaviorTree_ElementPath | readonly string[],
): value is BehaviorTree_ElementPath {
  return !Array.isArray(value);
}

/**
 * Resolves an `ElementPath` (or its raw `ids` list) against a root
 * {@link BehaviorTree}.
 *
 * Element IDs are unique within a single Process (including inline subtrees and
 * condition trees), so paths only add segments at nested Process boundaries
 * (`calledTreeState`). Each prefix segment identifies the calling task node,
 * and the final segment identifies the target tree, node, or condition.
 *
 * Returns `undefined` when the path is empty, a prefix segment does not match
 * a task node with `calledTreeState`, or the final element is missing.
 */
export function findElementByPath(
  tree: BehaviorTree,
  elementPath: BehaviorTree_ElementPath | readonly string[],
): BehaviorTreeElement | undefined {
  const ids = isElementPath(elementPath) ? elementPath.ids : elementPath;
  if (ids.length === 0) {
    return undefined;
  }

  let currentTree: BehaviorTree = tree;

  // Walk prefix segments through calling task nodes.
  for (const taskElementId of ids.slice(0, -1)) {
    const taskNode = visitBehaviorTree(currentTree, {
      include: ['node'],
      // Stay inside the current Process so overlapping element IDs in nested
      // Processes cannot match early.
      visitCalledTreeState: false,
      visit: (visitNode) =>
        visitNode.node.elementId === taskElementId ? visitNode.node : undefined,
    });
    // Only task nodes with a populated `calledTreeState` can contain a nested
    // Process.
    if (
      taskNode === undefined ||
      taskNode.nodeType.case !== 'task' ||
      taskNode.nodeType.value.calledTreeState === undefined
    ) {
      return undefined;
    }
    currentTree = taskNode.nodeType.value.calledTreeState;
  }

  // Final segment may be a tree, node, or condition inside `currentTree`.
  const targetElementId = ids[ids.length - 1];
  return visitBehaviorTree(currentTree, {
    visitCalledTreeState: false,
    visit: (element) => {
      const unwrapped = unwrapVisitElement(element);
      return unwrapped?.elementId === targetElementId ? unwrapped : undefined;
    },
  });
}
