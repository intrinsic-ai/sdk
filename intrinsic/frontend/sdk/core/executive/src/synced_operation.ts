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

import type {OperationEvents} from '@intrinsic-ai/types/executive/proto/executive_events_pb';
import {RunMetadata_State} from '@intrinsic-ai/types/executive/proto/run_metadata_pb';
import type {Operation} from '@intrinsic-ai/types/google/longrunning/operations_pb';

import {assumeExhaustive} from '../../typescript';
import {OperationEventApplier} from './operation_event_applier';
import type {OperationSnapshot} from './operation_snapshot';

/**
 * Fetches the full state of an operation.
 *
 * Implemented implicitly by `ExecutiveClient`.
 */
export interface OperationFetcher {
  getOperation(name: string): Promise<Operation>;
}

/** Delivers `OperationEvents` batches for one operation over a transport. */
export interface OperationEventSource {
  /**
   * Subscribes to batches for `operationName` until the caller unsubscribes.
   */
  subscribe(
    operationName: string,
    receiver: OperationEventReceiver,
  ): OperationEventSubscription;
}

/** Receives callbacks from an {@link OperationEventSource}. */
export interface OperationEventReceiver {
  /**
   * Called once the subscription is active and again after every reconnect.
   * Every batch published after this call must reach `onEvents`.
   */
  onReady(): void;

  /** Called for every received batch, in delivery order. */
  onEvents(events: OperationEvents): void;
}

/** Active subscription of an {@link OperationEventSource}. */
export interface OperationEventSubscription {
  unsubscribe(): void;
}

/** Receives updates from a {@link SyncedOperation}. */
export interface SyncedOperationListener {
  /**
   * Called with fresh state after the initial fetch and after every resync.
   * Discard any state derived from earlier updates.
   */
  onReset(snapshot: OperationSnapshot): void;

  /**
   * Called with every batch applied after the latest reset, in sequence order
   * without gaps.
   *
   * {@link SyncedOperation.snapshot} already reflects every batch up to and
   * including `events`. Listeners can read the updated state directly and use
   * `events` to see what changed.
   */
  onEvents(events: OperationEvents): void;

  /**
   * Called when fetching the operation fails. The next received batch, the
   * next reconnect, or {@link SyncedOperation.resync} triggers another fetch.
   */
  onFetchError(error: unknown): void;
}

/**
 * Executive operation that stays in sync through an event source.
 *
 * Subscribes on construction and reports updates to the listener until
 * {@link SyncedOperation.stop}. Fetches the full operation in these cases:
 *
 * - On first connect and after every reconnect
 * - When the operation pauses, finishes, or gets reset
 * - When a batch can't be applied
 *
 * Create a new instance to sync another operation or to start over after
 * {@link SyncedOperation.stop}.
 */
export class SyncedOperation {
  private readonly subscription: OperationEventSubscription;
  private ready = false;
  private stopped = false;

  // Cleared before listener callbacks, so they can start another fetch.
  private fetching = false;
  // Set by resync requests during a fetch.
  private resyncRequested = false;

  private applier: OperationEventApplier | undefined;
  // Batches that arrive before the state is current. Applied in arrival order
  // once the fetch completes.
  private pending: OperationEvents[] = [];

  /**
   * Subscribes to `source` and reports updates to `listener`.
   *
   * Listener callbacks never run before the constructor returns, so they can
   * safely use the new instance.
   */
  constructor(
    source: OperationEventSource,
    private readonly fetcher: OperationFetcher,
    private readonly operationName: string,
    private readonly listener: SyncedOperationListener,
  ) {
    this.subscription = source.subscribe(operationName, {
      onReady: () => {
        this.ready = true;
        this.resync();
      },
      onEvents: (events) => {
        this.receive(events);
      },
    });
  }

  /**
   * Sequence number of the latest state, or `undefined` before the first fetch
   * completes.
   */
  get sequenceNumber(): bigint | undefined {
    return this.applier?.sequenceNumber;
  }

  /**
   * Unsubscribes from the event source and drops any pending updates. No
   * listener callbacks run afterwards.
   */
  stop(): void {
    this.stopped = true;
    this.subscription.unsubscribe();
    this.pending = [];
  }

  /**
   * Fetches the operation again, for example after noticing newer state through
   * another channel. Does nothing before the source is ready or after
   * {@link SyncedOperation.stop}.
   *
   * Returns nothing to await. The listener receives the result, like for every
   * other fetch. A call during a fetch makes it fetch once more rather than
   * starting a second one.
   */
  resync(): void {
    if (!this.ready || this.stopped) {
      return;
    }
    if (this.fetching) {
      this.resyncRequested = true;
      return;
    }
    this.fetching = true;
    // Results and fetch errors go to the listener.
    void this.fetchUntilCurrent();
  }

  /**
   * Returns a copy of the latest state, or `undefined` before the first fetch
   * completes.
   *
   * Calls without an applied batch in between return the same copy. Mutations
   * would show up in later calls, so treat it as read-only.
   */
  snapshot(): OperationSnapshot | undefined {
    return this.applier?.snapshot();
  }

  private receive(events: OperationEvents): void {
    if (this.fetching) {
      this.pending.push(events);
      return;
    }
    if (this.applier === undefined) {
      this.pending.push(events);
      // Retries a failed first fetch. Without a reconnect, `onReady` doesn't
      // fire again.
      this.resync();
      return;
    }
    this.applyOrResync(this.applier, events);
  }

  // Callers pass in `this.applier` after narrowing it from `undefined`.
  private applyOrResync(
    applier: OperationEventApplier,
    events: OperationEvents,
  ): void {
    const result = applier.apply(events);
    switch (result.status) {
      case 'applied':
        this.listener.onEvents(events);
        // Fields without events, such as `executionTime`, `logContext` and
        // `diagnostics`, only update with a fetch. Their values settle when the
        // operation pauses or finishes, and a reset clears them.
        if (needsRefetch(events)) {
          this.resync();
        }
        return;
      case 'already_applied':
        // Happens for batches buffered during a fetch that returned newer
        // state.
        return;
      case 'resync_required':
        // Keep a batch after a gap. It may still be newer than the fetched
        // state. Other failed batches get dropped. The fetch includes their
        // changes, or the next batch reveals a gap. Retrying them would only
        // refetch in a loop.
        if (result.reason === 'sequence_gap') {
          this.pending.push(events);
        }
        this.resync();
        return;
      default:
        assumeExhaustive(result);
    }
  }

  // Fetches until no resync request is left, then applies the batches buffered
  // in the meantime.
  private async fetchUntilCurrent(): Promise<void> {
    let applier: OperationEventApplier;
    try {
      let operation: Operation;
      // Fetch again if `resync()` ran during the fetch. The response may miss
      // the change that caused that call.
      do {
        this.resyncRequested = false;
        operation = await this.fetchOperation();
        if (this.stopped) {
          return;
        }
      } while (this.resyncRequested);
      // Decoding the metadata throws for trees deeper than the recursion limit.
      applier = new OperationEventApplier(operation);
    } catch (error: unknown) {
      if (this.stopped) {
        return;
      }
      this.fetching = false;
      this.listener.onFetchError(error);
      return;
    }

    this.applier = applier;
    this.fetching = false;
    this.listener.onReset(applier.snapshot());

    const pending = this.pending;
    this.pending = [];
    // Listener callbacks may stop syncing or start another fetch.
    for (const events of pending) {
      if (this.stopped) {
        return;
      }
      if (this.fetching) {
        // Keep the remaining batches for after the next fetch.
        this.pending.push(events);
        continue;
      }
      this.applyOrResync(applier, events);
    }
  }

  // Async, so a fetcher that throws synchronously still yields a rejection.
  // `onFetchError` then never runs inside the constructor.
  private async fetchOperation(): Promise<Operation> {
    return this.fetcher.getOperation(this.operationName);
  }
}

// `ACCEPTED` after a reset, `SUSPENDED` when paused, and the terminal states.
const REFETCH_STATES: ReadonlySet<RunMetadata_State> = new Set([
  RunMetadata_State.ACCEPTED,
  RunMetadata_State.SUSPENDED,
  RunMetadata_State.SUCCEEDED,
  RunMetadata_State.FAILED,
  RunMetadata_State.CANCELED,
]);

function needsRefetch(events: OperationEvents): boolean {
  return events.events.some(
    (event) =>
      event.eventType.case === 'operationState' &&
      REFETCH_STATES.has(event.eventType.value.operationState),
  );
}
