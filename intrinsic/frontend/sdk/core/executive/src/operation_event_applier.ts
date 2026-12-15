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

import {clone, create, equals, fromBinary, isMessage} from '@bufbuild/protobuf';
import {type Any, AnySchema, TimestampSchema} from '@bufbuild/protobuf/wkt';
import {
  type BehaviorTree,
  BehaviorTreeSchema,
  BehaviorTree_Breakpoint_Type,
  type BehaviorTree_Condition,
  BehaviorTree_ConditionSchema,
  type BehaviorTree_ElementPath,
  type BehaviorTree_Node,
  BehaviorTree_NodeSchema,
  BehaviorTree_Node_DecoratorsSchema,
  BehaviorTree_Node_ExecutionSettingsSchema,
  BehaviorTree_Node_ExecutionSettings_Mode,
  BehaviorTree_Node_State,
  BehaviorTree_State,
  type BehaviorTree_TaskNode,
} from '@intrinsic-ai/types/executive/proto/behavior_tree_pb';
import type {CodeExecution} from '@intrinsic-ai/types/executive/proto/code_execution_pb';
import type {
  OperationEvent,
  OperationEvents,
  OperationResultChangeEvent,
} from '@intrinsic-ai/types/executive/proto/executive_events_pb';
import {
  type RunMetadata,
  RunMetadataSchema,
  RunMetadata_State,
} from '@intrinsic-ai/types/executive/proto/run_metadata_pb';
import type {Operation} from '@intrinsic-ai/types/google/longrunning/operations_pb';
import {StatusSchema} from '@intrinsic-ai/types/google/rpc/status_pb';

import {assumeExhaustive} from '../../typescript';
import {
  type BehaviorTreeElement,
  unwrapVisitElement,
} from './behavior_tree_lookup';
import {isVisitNode, visitBehaviorTree} from './behavior_tree_visitor';
import {DEFAULT_RECURSION_LIMIT} from './client';
import type {OperationResult, OperationSnapshot} from './operation_snapshot';

/** Reason why an `OperationEvents` batch requires a resync. */
export type OperationEventResyncReason =
  | 'sequence_gap'
  | 'unknown_event'
  | 'element_not_found'
  | 'element_type_mismatch';

/**
 * Return value of {@link OperationEventApplier.apply}.
 *
 * `already_applied` means the state already includes the batch. After
 * `resync_required`, fetch the operation again and construct a new
 * {@link OperationEventApplier} from it.
 */
export type ApplyResult =
  | {readonly status: 'applied' | 'already_applied'}
  | {
      readonly status: 'resync_required';
      readonly reason: OperationEventResyncReason;
    };

/**
 * Applies `OperationEvents` batches to the state of one executive operation,
 * in sequence order.
 *
 * Construct it from the `Operation` that `GetOperation` returns. Each batch
 * updates the internal state in place. Read the state with
 * {@link OperationEventApplier.snapshot}.
 */
export class OperationEventApplier {
  private readonly name: string;
  private readonly metadata: RunMetadata;
  private result: OperationResult | undefined;
  // One index serves every batch. Element paths can't change during an
  // operation, because the executive imports nested Processes when it creates
  // the operation.
  private readonly elementsByPath = new Map<string, BehaviorTreeElement>();
  private cachedSnapshot: OperationSnapshot | undefined;

  /**
   * Unpacks the `RunMetadata` of `operation` and indexes every tree element by
   * its path. Uses empty `RunMetadata` if `operation` has none.
   */
  constructor(operation: Operation) {
    this.name = operation.name;
    this.metadata = unpackRunMetadata(operation.metadata);
    this.result = cloneOperationResult(operation.result);
    if (this.metadata.runnableType.case === 'behaviorTree') {
      indexProcess(this.metadata.runnableType.value, [], this.elementsByPath);
    }
  }

  /** Sequence number of the current state. */
  get sequenceNumber(): bigint {
    return this.metadata.sequenceNumber;
  }

  /**
   * Applies the next `OperationEvents` batch to the state.
   *
   * The state changes only if the returned status is `applied`.
   */
  apply(events: OperationEvents): ApplyResult {
    const currentSequence = this.metadata.sequenceNumber;
    // Applying a batch twice would duplicate append-only events such as
    // `taskNodeExecuteCodeStdout`.
    if (events.sequenceNumber <= currentSequence) {
      return {status: 'already_applied'};
    }
    if (events.sequenceNumber > currentSequence + 1n) {
      return {status: 'resync_required', reason: 'sequence_gap'};
    }

    // Resolve all events before mutating anything, so a batch that requires a
    // resync leaves the state unchanged.
    const updates: OperationUpdate[] = [];
    for (const event of events.events) {
      const update = this.resolveUpdate(event);
      if (typeof update === 'string') {
        return {status: 'resync_required', reason: update};
      }
      updates.push(update);
    }
    for (const update of updates) {
      update();
    }

    this.metadata.sequenceNumber = events.sequenceNumber;
    // The cached snapshot no longer matches the state.
    this.cachedSnapshot = undefined;
    return {status: 'applied'};
  }

  /**
   * Returns a copy of the current state. Do not mutate it.
   *
   * Calls between two applied batches return the same copy, so reading as
   * often as rendering needs stays cheap.
   */
  snapshot(): OperationSnapshot {
    if (this.cachedSnapshot === undefined) {
      this.cachedSnapshot = {
        name: this.name,
        // Later batches mutate `metadata` in place. The copy keeps snapshots
        // that consumers already hold unchanged.
        metadata: clone(RunMetadataSchema, this.metadata),
        // No copy needed. `OperationResult` fields are readonly, so changes
        // always replace `result`.
        result: this.result,
      };
    }
    return this.cachedSnapshot;
  }

  private resolveUpdate(
    event: OperationEvent,
  ): OperationUpdate | OperationEventResyncReason {
    const {eventType} = event;
    switch (eventType.case) {
      case 'treeState':
        return this.resolveElementUpdate(
          eventType.value.elementPath,
          asBehaviorTree,
          (tree) => {
            tree.state = eventType.value.state;
          },
        );

      case 'nodeState':
        return this.resolveElementUpdate(
          eventType.value.elementPath,
          asNode,
          (node) => {
            node.state = eventType.value.state;
            node.recovered = eventType.value.recovered;
            // An absent `failureReason` clears the previous failure.
            node.failureReason = eventType.value.failureReason;
            if (eventType.value.state === BehaviorTree_Node_State.ACCEPTED) {
              resetTaskExecutionInfo(node);
            }
          },
        );

      case 'conditionState':
        return this.resolveElementUpdate(
          eventType.value.elementPath,
          asCondition,
          (condition) => {
            condition.state = eventType.value.state;
            // Events set `satisfied` only in `FINISHED`. Other states clear it.
            condition.satisfied = eventType.value.satisfied;
          },
        );

      case 'breakpoint':
        return this.resolveElementUpdate(
          eventType.value.elementPath,
          asNode,
          (node) => {
            const breakpointType =
              eventType.value.breakpoint?.type ??
              BehaviorTree_Breakpoint_Type.TYPE_UNSPECIFIED;
            // Removed breakpoints arrive as `TYPE_UNSPECIFIED`.
            if (
              breakpointType === BehaviorTree_Breakpoint_Type.TYPE_UNSPECIFIED
            ) {
              if (node.decorators !== undefined) {
                node.decorators.breakpoint = undefined;
                clearUnusedDecorators(node);
              }
            } else {
              node.decorators ??= create(BehaviorTree_Node_DecoratorsSchema);
              node.decorators.breakpoint = breakpointType;
            }
          },
        );

      case 'nodeExecutionSettings':
        return this.resolveElementUpdate(
          eventType.value.elementPath,
          asNode,
          (node) => {
            const {settings} = eventType.value;
            // Store the default `NORMAL` mode as an unset decorator.
            if (
              settings === undefined ||
              settings.mode === BehaviorTree_Node_ExecutionSettings_Mode.NORMAL
            ) {
              if (node.decorators !== undefined) {
                node.decorators.executionSettings = undefined;
                clearUnusedDecorators(node);
              }
            } else {
              node.decorators ??= create(BehaviorTree_Node_DecoratorsSchema);
              // Replace the whole submessage so an omitted
              // `disabledResultState` clears the old value. Copy to avoid
              // aliasing the event payload.
              node.decorators.executionSettings = clone(
                BehaviorTree_Node_ExecutionSettingsSchema,
                settings,
              );
            }
          },
        );

      case 'taskNodeState':
        return this.resolveElementUpdate(
          eventType.value.elementPath,
          asTaskNode,
          (task) => {
            task.state = eventType.value.state;
          },
        );

      case 'taskNodeExecuteCodeStdout':
        return this.resolveElementUpdate(
          eventType.value.elementPath,
          asCodeExecution,
          (codeExecution) => {
            codeExecution.stdout.push(eventType.value.stdout);
          },
        );

      case 'counter':
        return this.resolveElementUpdate(
          eventType.value.elementPath,
          asCounterNodeType,
          (counter) => {
            if (counter.case === 'loop') {
              counter.value.numTimes = eventType.value.value;
            } else {
              counter.value.numTries = eventType.value.value;
            }
          },
        );

      case 'runMetadata':
        return () => {
          // Events carry all seven fields, so an omitted optional field clears
          // its old value.
          const {value} = eventType;
          this.metadata.worldId = value.worldId;
          this.metadata.sceneId = value.sceneId;
          this.metadata.executionMode = value.executionMode;
          this.metadata.simulationMode = value.simulationMode;
          this.metadata.startTreeId = value.startTreeId;
          this.metadata.startNodeId = value.startNodeId;
          this.metadata.startTime =
            value.startTime !== undefined
              ? clone(TimestampSchema, value.startTime)
              : undefined;
        };

      case 'operationState':
        return () => {
          const {operationState} = eventType.value;
          this.metadata.operationState = operationState;
          this.metadata.stateType = {
            case: 'behaviorTreeState',
            value:
              OPERATION_STATE_TO_BEHAVIOR_TREE_STATE[operationState] ??
              BehaviorTree_State.UNSPECIFIED,
          };
        };

      case 'operationResult':
        return () => {
          // Replace `result` entirely, so a reset clears `error` or
          // `response`.
          this.result = cloneOperationResult(eventType.value.result);
        };

      // Unset when a newer executive sends an event type that this version
      // doesn't know.
      case undefined:
        return 'unknown_event';

      default:
        assumeExhaustive(eventType);
        return 'unknown_event';
    }
  }

  private resolveElementUpdate<T>(
    // Optional like every message field, but unset only in malformed events.
    elementPath: BehaviorTree_ElementPath | undefined,
    narrow: (element: BehaviorTreeElement) => T | undefined,
    update: (target: T) => void,
  ): OperationUpdate | OperationEventResyncReason {
    if (elementPath === undefined) {
      return 'element_not_found';
    }
    const element = this.elementsByPath.get(pathKey(elementPath.ids));
    if (element === undefined) {
      return 'element_not_found';
    }
    const target = narrow(element);
    if (target === undefined) {
      return 'element_type_mismatch';
    }
    return () => {
      update(target);
    };
  }
}

/** Mutation for one event, deferred until every event in the batch resolves. */
type OperationUpdate = () => void;

type CounterNodeType = Extract<
  BehaviorTree_Node['nodeType'],
  {case: 'loop' | 'retry'}
>;

// Keeps deprecated `behaviorTreeState` in sync with `operationState`.
const OPERATION_STATE_TO_BEHAVIOR_TREE_STATE: {
  readonly [K in RunMetadata_State]: BehaviorTree_State;
} = {
  [RunMetadata_State.UNSPECIFIED]: BehaviorTree_State.UNSPECIFIED,
  [RunMetadata_State.ACCEPTED]: BehaviorTree_State.ACCEPTED,
  [RunMetadata_State.PREPARING]: BehaviorTree_State.RUNNING,
  [RunMetadata_State.RUNNING]: BehaviorTree_State.RUNNING,
  [RunMetadata_State.SUSPENDING]: BehaviorTree_State.SUSPENDING,
  [RunMetadata_State.SUSPENDED]: BehaviorTree_State.SUSPENDED,
  [RunMetadata_State.CANCELING]: BehaviorTree_State.CANCELING,
  [RunMetadata_State.SUCCEEDED]: BehaviorTree_State.SUCCEEDED,
  [RunMetadata_State.FAILED]: BehaviorTree_State.FAILED,
  [RunMetadata_State.CANCELED]: BehaviorTree_State.CANCELED,
};

// Element IDs contain only decimal digits, so `/` can't appear inside an ID.
function pathKey(ids: readonly string[]): string {
  return ids.join('/');
}

// Indexes every element once instead of calling `findElementByPath` per event,
// which walks the tree on each call. Adds path segments only at nested Process
// boundaries (`calledTreeState`), like `findElementByPath`.
function indexProcess(
  tree: BehaviorTree,
  prefix: readonly string[],
  index: Map<string, BehaviorTreeElement>,
): void {
  visitBehaviorTree(tree, {
    visitCalledTreeState: false,
    visit: (visitElement) => {
      const element = unwrapVisitElement(visitElement);
      if (element?.elementId === undefined) {
        return;
      }
      const ids = [...prefix, element.elementId];
      const key = pathKey(ids);
      // First match wins, like `findElementByPath`.
      if (!index.has(key)) {
        index.set(key, element);
      }
      if (
        isVisitNode(visitElement) &&
        visitElement.node.nodeType.case === 'task' &&
        visitElement.node.nodeType.value.calledTreeState !== undefined
      ) {
        indexProcess(
          visitElement.node.nodeType.value.calledTreeState,
          ids,
          index,
        );
      }
    },
  });
}

function asBehaviorTree(
  element: BehaviorTreeElement,
): BehaviorTree | undefined {
  return isMessage(element, BehaviorTreeSchema) ? element : undefined;
}

function asNode(element: BehaviorTreeElement): BehaviorTree_Node | undefined {
  return isMessage(element, BehaviorTree_NodeSchema) ? element : undefined;
}

function asCondition(
  element: BehaviorTreeElement,
): BehaviorTree_Condition | undefined {
  return isMessage(element, BehaviorTree_ConditionSchema) ? element : undefined;
}

function asTaskNode(
  element: BehaviorTreeElement,
): BehaviorTree_TaskNode | undefined {
  const nodeType = asNode(element)?.nodeType;
  return nodeType?.case === 'task' ? nodeType.value : undefined;
}

function asCodeExecution(
  element: BehaviorTreeElement,
): CodeExecution | undefined {
  const taskType = asTaskNode(element)?.taskType;
  return taskType?.case === 'executeCode' ? taskType.value : undefined;
}

function asCounterNodeType(
  element: BehaviorTreeElement,
): CounterNodeType | undefined {
  const nodeType = asNode(element)?.nodeType;
  return nodeType?.case === 'loop' || nodeType?.case === 'retry'
    ? nodeType
    : undefined;
}

// Unsets an all-default `decorators` submessage to match `GetOperation`, which
// omits it.
function clearUnusedDecorators(node: BehaviorTree_Node): void {
  if (
    node.decorators !== undefined &&
    equals(
      BehaviorTree_Node_DecoratorsSchema,
      node.decorators,
      create(BehaviorTree_Node_DecoratorsSchema),
    )
  ) {
    node.decorators = undefined;
  }
}

// Clears task execution fields when a node returns to `ACCEPTED`, for example
// on operation reset or between loop or retry iterations. No events clear these
// fields.
function resetTaskExecutionInfo(node: BehaviorTree_Node): void {
  if (node.nodeType.case !== 'task') {
    return;
  }
  const {taskType} = node.nodeType.value;
  switch (taskType.case) {
    case 'executeCode':
      taskType.value.stdout = [];
      break;
    case 'callBehavior':
      taskType.value.resourcesCurrent = {};
      taskType.value.skillExecutionData = undefined;
      break;
    case undefined:
      break;
    default:
      assumeExhaustive(taskType);
      break;
  }
}

// Uses the recursion limit of `ExecutiveClient`. Deep behavior trees exceed the
// protobuf default.
function unpackRunMetadata(metadata: Any | undefined): RunMetadata {
  if (metadata === undefined) {
    return create(RunMetadataSchema);
  }
  return fromBinary(RunMetadataSchema, metadata.value, {
    recursionLimit: DEFAULT_RECURSION_LIMIT,
  });
}

// Copies the result so internal state never aliases the caller's `Operation`
// or event payload.
function cloneOperationResult(
  result: Operation['result'] | OperationResultChangeEvent['result'],
): OperationResult | undefined {
  switch (result.case) {
    case 'error':
      return {case: 'error', value: clone(StatusSchema, result.value)};
    case 'response':
      return {case: 'response', value: clone(AnySchema, result.value)};
    case undefined:
      return undefined;
    default:
      assumeExhaustive(result);
      return undefined;
  }
}
