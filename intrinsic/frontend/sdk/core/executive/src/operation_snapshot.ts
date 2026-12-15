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

import type {Any} from '@bufbuild/protobuf/wkt';
import type {RunMetadata} from '@intrinsic-ai/types/executive/proto/run_metadata_pb';
import type {Status} from '@intrinsic-ai/types/google/rpc/status_pb';

/** State of an executive operation at one sequence number. */
export interface OperationSnapshot {
  /** Operation name, as used in `GetOperation` requests. */
  readonly name: string;

  /**
   * Unpacked `RunMetadata` of the operation.
   *
   * Events never set the following fields, so they keep their values from the
   * latest fetch:
   *
   * - `executionTime`
   * - `logContext`
   * - `tracingInfo`
   * - `diagnostics`
   * - `resourcesCurrent` and `skillExecutionData` of `callBehavior` tasks
   *
   * Node resets still clear the task fields.
   */
  readonly metadata: RunMetadata;

  /**
   * Result of the operation once it finishes. Unset before that and again
   * after a reset. See `metadata.operationState` for the current state.
   */
  readonly result: OperationResult | undefined;
}

/** Result of a finished executive operation. */
export type OperationResult =
  | {readonly case: 'error'; readonly value: Status}
  | {readonly case: 'response'; readonly value: Any};
