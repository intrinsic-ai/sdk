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

import type {PubSubClient} from '@intrinsic-ai/core/pubsub';
import {
  type WorldStateUpdate,
  WorldStateUpdateSchema,
} from '@intrinsic-ai/types/world/proto/world_state_pb';
import {Observable, defer, map, switchMap} from 'rxjs';

import type {WorldStreamingSource} from './object_world_service_backend_interfaces';

/** Returns the pubsub topic that the ObjectWorldService publishes to. */
export function worldStateTopic(worldId: string): string {
  return `/world/${worldId}/state`;
}

/**
 * A WorldStreamingSource that streams world state from the ObjectWorldService
 * over pubsub. Connects the given client when subscribed to, if it isn't
 * connected yet.
 */
export class PubSubWorldStreamingSource implements WorldStreamingSource {
  constructor(private readonly client: PubSubClient) {}

  subscribeToWorldState(worldId: string): Observable<WorldStateUpdate> {
    // Calling `connect` on every subscription is safe: it returns right away
    // if the client is already connected, and the pending attempt if it's
    // connecting. If connecting fails, it rejects (and resets the client, so
    // that a later call connects again), which errors the returned stream.
    return defer(() => this.client.connect()).pipe(
      switchMap(
        () =>
          // `observe` returns an RxJS-compatible observable, which subscribes
          // to the topic when subscribed to. It emits each message with its
          // metadata (e.g. its publish time), of which only the message is
          // needed.
          new Observable<{message: WorldStateUpdate}>((subscriber) =>
            this.client
              .observe({
                topic: worldStateTopic(worldId),
                schema: WorldStateUpdateSchema,
              })
              .subscribe(subscriber),
          ),
      ),
      map(({message}) => message),
    );
  }
}
