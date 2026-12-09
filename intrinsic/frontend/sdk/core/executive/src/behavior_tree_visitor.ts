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
  BehaviorTree_Node,
} from '@intrinsic-ai/types/executive/proto/behavior_tree_pb';

import {assumeExhaustive} from '../../typescript';

/**
 * Condition being visited. Includes the ancestor of the condition.
 */
export interface VisitCondition {
  readonly condition: BehaviorTree_Condition;

  /**
   * Direct ancestor of the {@link condition}.
   */
  readonly ancestor: VisitNode | VisitCondition;
}

/**
 * Node being visited. Includes the ancestor of the node.
 */
export interface VisitNode {
  readonly node: BehaviorTree_Node;

  /**
   * Direct ancestor of the {@link node}.
   */
  readonly ancestor: VisitBehaviorTree | VisitNode;
}

/**
 * BehaviorTree being visited. Includes the ancestor of the behavior tree.
 */
export interface VisitBehaviorTree {
  readonly tree: BehaviorTree;

  /**
   * Direct ancestor of the {@link tree}. Will only be `undefined` for the root
   * behavior tree.
   */
  readonly ancestor: VisitNode | VisitCondition | undefined;
}

/**
 * Kind of element that can be visited by the behavior tree visitor.
 */
export type VisitElementKind = 'condition' | 'node' | 'tree';

interface VisitElementMap {
  'condition': VisitCondition;
  'node': VisitNode;
  'tree': VisitBehaviorTree;
}

/**
 * Element that can be visited by the behavior tree visitor.
 */
export type VisitElement = VisitElementMap[keyof VisitElementMap];

/**
 * Whether the provided visit element is a {@link VisitCondition}.
 * @param visit Visit element.
 * @returns True if the element is a {@link VisitCondition}.
 */
export function isVisitCondition(visit: VisitElement): visit is VisitCondition {
  return (visit as VisitCondition).condition !== undefined;
}

/**
 * Whether the provided visit element is a {@link VisitNode}.
 * @param visit Visit element.
 * @returns True if the element is a {@link VisitNode}.
 */
export function isVisitNode(visit: VisitElement): visit is VisitNode {
  return (visit as VisitNode).node !== undefined;
}

/**
 * Whether the provided visit element is a {@link VisitBehaviorTree}.
 * @param visit Visit element.
 * @returns True if the element is a {@link VisitBehaviorTree}.
 */
export function isVisitBehaviorTree(
  visit: VisitElement,
): visit is VisitBehaviorTree {
  return (visit as VisitBehaviorTree).tree !== undefined;
}

/**
 * Visitor implementation for the behavior tree visitor.
 */
export interface BehaviorTreeVisitor<
  R = void,
  K extends VisitElementKind = VisitElementKind,
> {
  /**
   * Called for every element. If the `include` option is specified, called only
   * for included elements.
   *
   * If this returns any value except `undefined` / `void`, the visitor will be
   * stopped immediately and the returned value will be returned by the visitor
   * function.
   *
   * Helpers to distinguish the type of the visited element:
   * * {@link isVisitCondition}
   * * {@link isVisitNode}
   * * {@link isVisitBehaviorTree}
   */
  visit(
    element: VisitElementMap[NoInfer<K>],
  ): Exclude<R, undefined> | undefined;

  /**
   * Whether to visit nested reusable Processes (and their nodes/conditions)
   * called from a task node. Only available for behavior trees that are
   * returned by the executive.
   *
   * Defaults to `false`.
   */
  readonly visitCalledTreeState?: boolean;

  /**
   * When specified, restricts what kinds of elements the visitors visits. All
   * elements are still traversed, but elements that aren't included will not
   * have {@link BehaviorTreeVisitor.visit} called for them. Note that an empty
   * array means that no elements will be visited.
   *
   * Defaults to all elements.
   */
  readonly include?: readonly K[];
}

/**
 * Visits a condition and its children.
 * @param condition The condition being visited.
 * @param visitor The visitor implementation.
 */
function visitCondition<R>(
  condition: VisitCondition,
  visitor: BehaviorTreeVisitor<R, VisitElementKind>,
): Exclude<R, undefined> | undefined {
  if (!visitor.include || visitor.include.includes('condition')) {
    const result = visitor.visit(condition);
    if (result !== undefined) {
      return result;
    }
  }

  const {conditionType} = condition.condition;
  switch (conditionType.case) {
    case 'behaviorTree': {
      const result = visitTree(
        {tree: conditionType.value, ancestor: condition},
        visitor,
      );
      if (result !== undefined) {
        return result;
      }
      break;
    }
    case 'allOf':
    case 'anyOf':
      for (const child of conditionType.value.conditions) {
        const result = visitCondition(
          {condition: child, ancestor: condition},
          visitor,
        );
        if (result !== undefined) {
          return result;
        }
      }
      break;
    case 'not': {
      const result = visitCondition(
        {condition: conditionType.value, ancestor: condition},
        visitor,
      );
      if (result !== undefined) {
        return result;
      }
      break;
    }
    case 'blackboard':
    case 'statusMatch':
    case undefined:
      break;
    default:
      assumeExhaustive(conditionType);
      break;
  }

  return undefined;
}

/**
 * Visits a node and its children.
 * @param node The node being visited.
 * @param visitor The visitor implementation.
 */
function visitNode<R>(
  node: VisitNode,
  visitor: BehaviorTreeVisitor<R, VisitElementKind>,
): Exclude<R, undefined> | undefined {
  if (!visitor.include || visitor.include.includes('node')) {
    const result = visitor.visit(node);
    if (result !== undefined) {
      return result;
    }
  }

  // Visit decorator conditions
  const decoratorCondition = node.node.decorators?.condition;
  if (decoratorCondition !== undefined) {
    const result = visitCondition(
      {condition: decoratorCondition, ancestor: node},
      visitor,
    );
    if (result !== undefined) {
      return result;
    }
  }

  // Recursively visit children
  const {nodeType} = node.node;
  switch (nodeType.case) {
    case 'sequence':
    case 'parallel':
      for (const child of nodeType.value.children) {
        const result = visitNode({node: child, ancestor: node}, visitor);
        if (result !== undefined) {
          return result;
        }
      }
      break;
    case 'selector':
      // Legacy selector nodes may still store children in the deprecated field
      // before migration to `branches`.
      for (const child of nodeType.value.children) {
        const result = visitNode({node: child, ancestor: node}, visitor);
        if (result !== undefined) {
          return result;
        }
      }
      for (const branch of nodeType.value.branches) {
        if (branch.condition !== undefined) {
          const result = visitCondition(
            {condition: branch.condition, ancestor: node},
            visitor,
          );
          if (result !== undefined) {
            return result;
          }
        }
        if (branch.node !== undefined) {
          const result = visitNode(
            {node: branch.node, ancestor: node},
            visitor,
          );
          if (result !== undefined) {
            return result;
          }
        }
      }
      break;
    case 'fallback':
      for (const child of nodeType.value.children) {
        const result = visitNode({node: child, ancestor: node}, visitor);
        if (result !== undefined) {
          return result;
        }
      }
      for (const tryItem of nodeType.value.tries) {
        if (tryItem.condition !== undefined) {
          const result = visitCondition(
            {condition: tryItem.condition, ancestor: node},
            visitor,
          );
          if (result !== undefined) {
            return result;
          }
        }
        if (tryItem.node !== undefined) {
          const result = visitNode(
            {node: tryItem.node, ancestor: node},
            visitor,
          );
          if (result !== undefined) {
            return result;
          }
        }
      }
      break;
    case 'branch':
      if (nodeType.value.if !== undefined) {
        const result = visitCondition(
          {condition: nodeType.value.if, ancestor: node},
          visitor,
        );
        if (result !== undefined) {
          return result;
        }
      }
      if (nodeType.value.then !== undefined) {
        const result = visitNode(
          {node: nodeType.value.then, ancestor: node},
          visitor,
        );
        if (result !== undefined) {
          return result;
        }
      }
      if (nodeType.value.else !== undefined) {
        const result = visitNode(
          {node: nodeType.value.else, ancestor: node},
          visitor,
        );
        if (result !== undefined) {
          return result;
        }
      }
      break;
    case 'loop':
      if (nodeType.value.loopType.case === 'while') {
        const result = visitCondition(
          {condition: nodeType.value.loopType.value, ancestor: node},
          visitor,
        );
        if (result !== undefined) {
          return result;
        }
      }
      if (nodeType.value.do !== undefined) {
        const result = visitNode(
          {node: nodeType.value.do, ancestor: node},
          visitor,
        );
        if (result !== undefined) {
          return result;
        }
      }
      break;
    case 'retry':
      if (nodeType.value.child !== undefined) {
        const result = visitNode(
          {node: nodeType.value.child, ancestor: node},
          visitor,
        );
        if (result !== undefined) {
          return result;
        }
      }
      if (nodeType.value.recovery !== undefined) {
        const result = visitNode(
          {node: nodeType.value.recovery, ancestor: node},
          visitor,
        );
        if (result !== undefined) {
          return result;
        }
      }
      break;
    case 'subTree':
      if (nodeType.value.tree !== undefined) {
        const result = visitTree(
          {tree: nodeType.value.tree, ancestor: node},
          visitor,
        );
        if (result !== undefined) {
          return result;
        }
      }
      break;
    case 'task':
      if (
        visitor.visitCalledTreeState &&
        nodeType.value.calledTreeState !== undefined
      ) {
        const result = visitTree(
          {tree: nodeType.value.calledTreeState, ancestor: node},
          visitor,
        );
        if (result !== undefined) {
          return result;
        }
      }
      break;
    case 'fail':
    case 'data':
    case 'debug':
    case undefined:
      break;
    default:
      assumeExhaustive(nodeType);
      break;
  }

  return undefined;
}

/**
 * Visits a tree and its children.
 * @param tree The tree being visited.
 * @param visitor The visitor implementation.
 */
function visitTree<R>(
  tree: VisitBehaviorTree,
  visitor: BehaviorTreeVisitor<R, VisitElementKind>,
): Exclude<R, undefined> | undefined {
  if (!visitor.include || visitor.include.includes('tree')) {
    const result = visitor.visit(tree);
    if (result !== undefined) {
      return result;
    }
  }

  // Visit all nodes starting at the root
  const {root} = tree.tree;
  if (root !== undefined) {
    return visitNode({node: root, ancestor: tree}, visitor);
  }

  return undefined;
}

/**
 * Visits a BehaviorTree, as well as its contained nodes and conditions.
 *
 * The tree is walked in pre-order, i.e., first the tree/node/condition itself,
 * then its descendants.
 *
 * If the `visit` method of the visitor returns any value except `undefined` /
 * `void`, the visitor stops immediately and returns the value returned by
 * `visit`.
 * @param tree The behavior tree that encloses the node.
 * @param visitor The visitor implementation.
 */
export function visitBehaviorTree<R, K extends VisitElementKind>(
  tree: BehaviorTree,
  visitor: BehaviorTreeVisitor<R, K>,
): Exclude<R, undefined> | undefined {
  return visitTree({tree, ancestor: undefined}, visitor);
}
