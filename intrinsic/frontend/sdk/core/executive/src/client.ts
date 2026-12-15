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

import {
  type JsonReadOptions,
  type JsonWriteStringOptions,
  type Registry,
  create,
  createRegistry,
  fromJson,
  toJsonString,
} from '@bufbuild/protobuf';
import {
  type CreateOperationRequest,
  CreateOperationRequestSchema,
  type StartOperationRequest,
  StartOperationRequestSchema,
} from '@intrinsic-ai/types/executive/proto/executive_service_pb';
import {RunMetadataSchema} from '@intrinsic-ai/types/executive/proto/run_metadata_pb';
import {RunResponseSchema} from '@intrinsic-ai/types/executive/proto/run_response_pb';
import {
  type ListOperationsResponse,
  ListOperationsResponseSchema,
  type Operation,
  OperationSchema,
} from '@intrinsic-ai/types/google/longrunning/operations_pb';
import {ExtendedStatusSchema} from '@intrinsic-ai/types/util/status/extended_status_pb';

import {ExecutiveError} from './errors';

const DEFAULT_BASE_URL = '/api/http-gateway';

/**
 * Registry required to deserialize `Operation` metadata, response, and error
 * details.
 */
const DEFAULT_REGISTRY = createRegistry(
  RunMetadataSchema,
  RunResponseSchema,
  ExtendedStatusSchema,
);

/**
 * Recursion limit for deserializing protos, since deep behavior trees exceed
 * the protobuf default (100).
 */
export const DEFAULT_RECURSION_LIMIT = 10_000;

/** Configuration options for initializing an ExecutiveClient. */
export interface ExecutiveClientOptions {
  /**
   * Base URL for the Executive Service HTTP endpoints.
   * Defaults to the standard cluster gateway path. Must be same-origin when
   * relying on browser cookie authentication, as requests use default `fetch`
   * credentials (`same-origin`).
   */
  baseUrl?: string;
  /**
   * Maximum nesting depth when deserializing protobuf responses.
   * Defaults to 10000 to accommodate deep behavior trees.
   */
  recursionLimit?: number;
  /**
   * Custom protobuf type registry for serializing and deserializing
   * `google.protobuf.Any` payloads (such as skill or behavior tree parameters).
   * It is merged with the default registry.
   */
  registry?: Registry;
}

/**
 * Client for communicating with the Intrinsic Executive Service.
 *
 * Provides methods to inspect and monitor operations running on the workcell.
 */
export class ExecutiveClient {
  private readonly baseUrl: string;
  private readonly jsonReadOptions: JsonReadOptions;
  private readonly jsonWriteOptions: Partial<JsonWriteStringOptions>;

  /**
   * Creates a new ExecutiveClient instance.
   * @param options Configuration options for the client. If omitted, the client
   *     defaults to the standard cluster gateway path.
   */
  constructor(options?: ExecutiveClientOptions) {
    this.baseUrl = options?.baseUrl ?? DEFAULT_BASE_URL;
    const registry = options?.registry
      ? createRegistry(DEFAULT_REGISTRY, options.registry)
      : DEFAULT_REGISTRY;
    this.jsonReadOptions = {
      registry,
      // Ignore unknown fields for compatibility in case backend and client proto schemas differ.
      ignoreUnknownFields: true,
      recursionLimit: options?.recursionLimit ?? DEFAULT_RECURSION_LIMIT,
    };
    this.jsonWriteOptions = {
      registry,
    };
  }

  /**
   * Lists active operations on the workcell.
   *
   * Pagination and filtering parameters from `ListOperationsRequest` are
   * omitted because the Executive Service currently supports at most one
   * operation at a time.
   *
   * @returns A promise resolving to the ListOperationsResponse containing operations.
   * @throws {ExecutiveError} If the request returns a non-2xx status.
   */
  async listOperations(): Promise<ListOperationsResponse> {
    const response = await fetch(`${this.baseUrl}/executive/v0/operations`, {
      headers: {Accept: 'application/json'},
    });

    if (!response.ok) {
      throw new ExecutiveError(
        'Failed to list operations',
        response.status,
        await response.text(),
      );
    }

    const json = await response.json();
    return fromJson(ListOperationsResponseSchema, json, this.jsonReadOptions);
  }

  /**
   * Retrieves the current state and metadata of an operation by name.
   * @param name The resource name of the operation.
   * @returns A promise resolving to the Operation message.
   * @throws {ExecutiveError} If the request returns a non-2xx status.
   */
  async getOperation(name: string): Promise<Operation> {
    const response = await fetch(
      `${this.baseUrl}/executive/v0/operations/${encodeURIComponent(name)}`,
      {
        headers: {Accept: 'application/json'},
      },
    );

    if (!response.ok) {
      throw new ExecutiveError(
        `Failed to get operation "${name}"`,
        response.status,
        await response.text(),
      );
    }

    const json = await response.json();
    return fromJson(OperationSchema, json, this.jsonReadOptions);
  }

  /**
   * Loads a behavior tree and creates a new operation.
   * @param request Configuration options and runnable tree to create the operation with.
   * @returns A promise resolving to the created Operation.
   * @throws {ExecutiveError} If the request returns a non-2xx status.
   */
  async createOperation(request: CreateOperationRequest): Promise<Operation> {
    const response = await fetch(`${this.baseUrl}/executive/v0/operations`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Accept: 'application/json',
      },
      body: toJsonString(
        CreateOperationRequestSchema,
        request,
        this.jsonWriteOptions,
      ),
    });

    if (!response.ok) {
      throw new ExecutiveError(
        'Failed to create operation',
        response.status,
        await response.text(),
      );
    }

    const json = await response.json();
    return fromJson(OperationSchema, json, this.jsonReadOptions);
  }

  /**
   * Starts execution of an operation in the ACCEPTED state.
   * @param name The resource name of the operation.
   * @param request Optional parameters and execution mode settings.
   * @returns A promise resolving to the started Operation.
   * @throws {ExecutiveError} If the request returns a non-2xx status.
   */
  async startOperation(
    name: string,
    request?: StartOperationRequest,
  ): Promise<Operation> {
    const response = await fetch(
      `${this.baseUrl}/executive/v0/operations/${encodeURIComponent(name)}:start`,
      {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Accept: 'application/json',
        },
        body: toJsonString(
          StartOperationRequestSchema,
          request ?? create(StartOperationRequestSchema),
          this.jsonWriteOptions,
        ),
      },
    );

    if (!response.ok) {
      throw new ExecutiveError(
        `Failed to start operation "${name}"`,
        response.status,
        await response.text(),
      );
    }

    const json = await response.json();
    return fromJson(OperationSchema, json, this.jsonReadOptions);
  }

  /**
   * Initiates cancellation of an active operation.
   * @param name The resource name of the operation to cancel.
   * @throws {ExecutiveError} If the request returns a non-2xx status.
   */
  async cancelOperation(name: string): Promise<void> {
    const response = await fetch(
      `${this.baseUrl}/executive/v0/operations/${encodeURIComponent(name)}:cancel`,
      {
        method: 'POST',
        headers: {Accept: 'application/json'},
      },
    );

    if (!response.ok) {
      throw new ExecutiveError(
        `Failed to cancel operation "${name}"`,
        response.status,
        await response.text(),
      );
    }
  }

  /**
   * Deletes an operation.
   * @param name The resource name of the operation to delete.
   * @throws {ExecutiveError} If the request returns a non-2xx status.
   */
  async deleteOperation(name: string): Promise<void> {
    const response = await fetch(
      `${this.baseUrl}/executive/v0/operations/${encodeURIComponent(name)}`,
      {
        method: 'DELETE',
        headers: {Accept: 'application/json'},
      },
    );

    if (!response.ok) {
      throw new ExecutiveError(
        `Failed to delete operation "${name}"`,
        response.status,
        await response.text(),
      );
    }
  }
}
