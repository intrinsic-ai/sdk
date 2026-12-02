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

import {create, createRegistry, toJson} from '@bufbuild/protobuf';
import {StringValueSchema, anyPack, anyUnpack} from '@bufbuild/protobuf/wkt';
import {
  CreateOperationRequestSchema,
  StartOperationRequestSchema,
} from '@intrinsic-ai/types/executive/proto/executive_service_pb';
import {
  RunMetadataSchema,
  RunMetadata_State,
} from '@intrinsic-ai/types/executive/proto/run_metadata_pb';
import {RunResponseSchema} from '@intrinsic-ai/types/executive/proto/run_response_pb';
import {
  ListOperationsResponseSchema,
  OperationSchema,
} from '@intrinsic-ai/types/google/longrunning/operations_pb';
import {
  ExtendedStatusSchema,
  ExtendedStatus_Severity,
} from '@intrinsic-ai/types/util/status/extended_status_pb';
import assert from 'node:assert/strict';
import {type Mock, afterEach, beforeEach, describe, it, mock} from 'node:test';

import {ExecutiveClient} from './client';
import {ExecutiveError} from './errors';

// StringValueSchema is used as a stand-in for a custom skill or behavior tree
// parameter message for testing purposes.
const MOCK_RESPONSE_REGISTRY = createRegistry(
  RunMetadataSchema,
  RunResponseSchema,
  ExtendedStatusSchema,
  StringValueSchema,
);

function createErrorResponse(body: string, status: number): Response {
  return new Response(body, {
    status,
    headers: {'Content-Type': 'text/plain'},
  });
}

await describe('ExecutiveClient', async () => {
  let fetchMock: Mock<typeof fetch>;

  beforeEach(() => {
    fetchMock = mock.method(globalThis, 'fetch');
  });

  afterEach(() => {
    mock.restoreAll();
  });

  await describe('listOperations', async () => {
    await it('returns active operations', async () => {
      const metadata = create(RunMetadataSchema, {
        operationState: RunMetadata_State.RUNNING,
        sceneId: 'scene-1',
        runnableType: {
          case: 'behaviorTree',
          value: {
            name: 'tree-1',
            treeId: 'tree-1',
            root: {
              nodeType: {
                case: 'task',
                value: {
                  taskType: {
                    case: 'callBehavior',
                    value: {
                      skillId: 'skill-1',
                      parameters: anyPack(
                        StringValueSchema,
                        create(StringValueSchema, {value: 'param-1'}),
                      ),
                    },
                  },
                },
              },
            },
          },
        },
      });
      const operationProto = create(OperationSchema, {
        name: 'op-1',
        done: false,
        metadata: anyPack(RunMetadataSchema, metadata),
      });
      const jsonPayload = {
        operations: [
          toJson(OperationSchema, operationProto, {
            registry: MOCK_RESPONSE_REGISTRY,
          }),
        ],
      };
      fetchMock.mock.mockImplementation(async () => Response.json(jsonPayload));

      const client = new ExecutiveClient({
        registry: createRegistry(StringValueSchema),
      });
      const result = await client.listOperations();

      assert.equal(fetchMock.mock.callCount(), 1);
      const [url, init] = fetchMock.mock.calls[0].arguments;
      assert.equal(url, '/api/http-gateway/executive/v0/operations');
      assert.deepEqual(init, {
        headers: {
          Accept: 'application/json',
        },
      });

      assert.equal(result.operations.length, 1);
      assert.equal(result.operations[0].name, 'op-1');
      assert.equal(result.operations[0].done, false);
      assert.ok(result.operations[0].metadata);
      const unpackedMetadata = anyUnpack(
        result.operations[0].metadata,
        RunMetadataSchema,
      );
      assert.equal(unpackedMetadata?.operationState, RunMetadata_State.RUNNING);
      assert.equal(unpackedMetadata?.sceneId, 'scene-1');
      assert.equal(unpackedMetadata?.runnableType.case, 'behaviorTree');
      const rootNode = unpackedMetadata?.runnableType.value.root;
      assert.equal(rootNode?.nodeType.case, 'task');
      assert.equal(rootNode?.nodeType.value.taskType.case, 'callBehavior');
      const unpackedParams =
        rootNode?.nodeType.value.taskType.value.parameters &&
        anyUnpack(
          rootNode.nodeType.value.taskType.value.parameters,
          StringValueSchema,
        );
      assert.equal(unpackedParams?.value, 'param-1');
    });

    await it('ignores unknown fields in the response', async () => {
      const operationProto = create(OperationSchema, {name: 'op-1'});
      const jsonPayload = {
        operations: [toJson(OperationSchema, operationProto)],
        unknownTopLevelField: 'ignored',
      };
      fetchMock.mock.mockImplementation(async () => Response.json(jsonPayload));

      const client = new ExecutiveClient();
      const result = await client.listOperations();

      assert.deepEqual(
        result,
        create(ListOperationsResponseSchema, {
          operations: [operationProto],
        }),
      );
    });

    await it('throws ExecutiveError on non-2xx response', async () => {
      fetchMock.mock.mockImplementation(async () =>
        createErrorResponse('Service unavailable', 503),
      );

      const client = new ExecutiveClient();
      await assert.rejects(
        () => client.listOperations(),
        (err: unknown) => {
          assert.ok(err instanceof ExecutiveError);
          assert.equal(err.status, 503);
          assert.equal(err.body, 'Service unavailable');
          return true;
        },
      );
    });
  });

  await describe('getOperation', async () => {
    await it('returns an operation by name', async () => {
      const metadata = create(RunMetadataSchema, {
        operationState: RunMetadata_State.SUCCEEDED,
      });
      const runResponse = create(RunResponseSchema, {});
      const operationProto = create(OperationSchema, {
        name: 'op-1',
        done: true,
        metadata: anyPack(RunMetadataSchema, metadata),
        result: {
          case: 'response',
          value: anyPack(RunResponseSchema, runResponse),
        },
      });
      fetchMock.mock.mockImplementation(async () =>
        Response.json(
          toJson(OperationSchema, operationProto, {
            registry: MOCK_RESPONSE_REGISTRY,
          }),
        ),
      );

      const client = new ExecutiveClient();
      const result = await client.getOperation('op-1');

      assert.equal(fetchMock.mock.callCount(), 1);
      const [url, init] = fetchMock.mock.calls[0].arguments;
      assert.equal(url, '/api/http-gateway/executive/v0/operations/op-1');
      assert.deepEqual(init, {
        headers: {
          Accept: 'application/json',
        },
      });

      assert.equal(result.name, 'op-1');
      assert.equal(result.done, true);
      assert.ok(result.metadata);
      const unpackedMetadata = anyUnpack(result.metadata, RunMetadataSchema);
      assert.equal(
        unpackedMetadata?.operationState,
        RunMetadata_State.SUCCEEDED,
      );
      assert.equal(result.result.case, 'response');
      const unpackedResponse = anyUnpack(
        result.result.value,
        RunResponseSchema,
      );
      assert.ok(unpackedResponse);
    });

    await it('returns a failed operation with ExtendedStatus', async () => {
      const metadata = create(RunMetadataSchema, {
        operationState: RunMetadata_State.FAILED,
      });
      const extendedStatus = create(ExtendedStatusSchema, {
        statusCode: {
          component: 'ai.intrinsic.executive',
          code: 13001,
        },
        severity: ExtendedStatus_Severity.ERROR,
        title: 'Behavior tree execution failed',
      });
      const operationProto = create(OperationSchema, {
        name: 'op-1',
        done: true,
        metadata: anyPack(RunMetadataSchema, metadata),
        result: {
          case: 'error',
          value: {
            code: 10,
            message: 'Behavior tree execution failed',
            details: [anyPack(ExtendedStatusSchema, extendedStatus)],
          },
        },
      });
      fetchMock.mock.mockImplementation(async () =>
        Response.json(
          toJson(OperationSchema, operationProto, {
            registry: MOCK_RESPONSE_REGISTRY,
          }),
        ),
      );

      const client = new ExecutiveClient();
      const result = await client.getOperation('op-1');

      assert.equal(result.result.case, 'error');
      assert.equal(result.result.value.code, 10);
      assert.equal(result.result.value.details.length, 1);
      const unpackedStatus = anyUnpack(
        result.result.value.details[0],
        ExtendedStatusSchema,
      );
      assert.equal(unpackedStatus?.title, 'Behavior tree execution failed');
      assert.equal(unpackedStatus?.statusCode?.code, 13001);
    });

    await it('throws ExecutiveError on non-2xx response', async () => {
      fetchMock.mock.mockImplementation(async () =>
        createErrorResponse('Operation not found', 404),
      );

      const client = new ExecutiveClient();
      await assert.rejects(
        () => client.getOperation('op-missing'),
        (err: unknown) => {
          assert.ok(err instanceof ExecutiveError);
          assert.equal(err.status, 404);
          assert.equal(err.body, 'Operation not found');
          return true;
        },
      );
    });
  });

  await describe('createOperation', async () => {
    await it('creates a new operation', async () => {
      const request = create(CreateOperationRequestSchema, {
        runnableType: {
          case: 'behaviorTree',
          value: {
            name: 'tree-1',
            treeId: 'tree-1',
            root: {
              nodeType: {
                case: 'task',
                value: {
                  taskType: {
                    case: 'callBehavior',
                    value: {
                      skillId: 'skill-1',
                      parameters: anyPack(
                        StringValueSchema,
                        create(StringValueSchema, {value: 'param-1'}),
                      ),
                    },
                  },
                },
              },
            },
          },
        },
      });
      const createdOp = create(OperationSchema, {
        name: 'op-created',
        done: false,
      });
      fetchMock.mock.mockImplementation(async () =>
        Response.json(toJson(OperationSchema, createdOp)),
      );

      const client = new ExecutiveClient({
        registry: createRegistry(StringValueSchema),
      });
      const result = await client.createOperation(request);

      assert.equal(fetchMock.mock.callCount(), 1);
      const [url, init] = fetchMock.mock.calls[0].arguments;
      assert.equal(url, '/api/http-gateway/executive/v0/operations');
      assert.equal(init?.method, 'POST');
      assert.deepEqual(init?.headers, {
        'Content-Type': 'application/json',
        Accept: 'application/json',
      });
      assert.deepEqual(JSON.parse(init?.body as string), {
        behaviorTree: {
          name: 'tree-1',
          treeId: 'tree-1',
          root: {
            task: {
              callBehavior: {
                skillId: 'skill-1',
                parameters: {
                  '@type': 'type.googleapis.com/google.protobuf.StringValue',
                  value: 'param-1',
                },
              },
            },
          },
        },
      });
      assert.equal(result.name, 'op-created');
    });

    await it('throws ExecutiveError on non-2xx response', async () => {
      fetchMock.mock.mockImplementation(async () =>
        createErrorResponse('Invalid behavior tree', 400),
      );

      const client = new ExecutiveClient();
      await assert.rejects(
        () => client.createOperation(create(CreateOperationRequestSchema)),
        (err: unknown) => {
          assert.ok(err instanceof ExecutiveError);
          assert.equal(err.status, 400);
          assert.equal(err.body, 'Invalid behavior tree');
          return true;
        },
      );
    });
  });

  await describe('startOperation', async () => {
    await it('starts an operation', async () => {
      const startedOp = create(OperationSchema, {
        name: 'op-1',
        done: false,
      });
      fetchMock.mock.mockImplementation(async () =>
        Response.json(toJson(OperationSchema, startedOp)),
      );

      const client = new ExecutiveClient();
      const result = await client.startOperation('op-1');

      assert.equal(fetchMock.mock.callCount(), 1);
      const [url, init] = fetchMock.mock.calls[0].arguments;
      assert.equal(url, '/api/http-gateway/executive/v0/operations/op-1:start');
      assert.equal(init?.method, 'POST');
      assert.deepEqual(init?.headers, {
        'Content-Type': 'application/json',
        Accept: 'application/json',
      });
      assert.equal(init?.body, '{}');
      assert.equal(result.name, 'op-1');
    });

    await it('starts an operation with a request', async () => {
      const startedOp = create(OperationSchema, {
        name: 'op-1',
        done: false,
      });
      fetchMock.mock.mockImplementation(async () =>
        Response.json(toJson(OperationSchema, startedOp)),
      );

      const client = new ExecutiveClient({
        registry: createRegistry(StringValueSchema),
      });
      const request = create(StartOperationRequestSchema, {
        startTreeId: 'tree-1',
        sceneId: 'scene-2',
        parameters: anyPack(
          StringValueSchema,
          create(StringValueSchema, {value: 'param-1'}),
        ),
      });
      await client.startOperation('op-1', request);

      assert.equal(fetchMock.mock.callCount(), 1);
      const [, init] = fetchMock.mock.calls[0].arguments;
      assert.deepEqual(JSON.parse(init?.body as string), {
        startTreeId: 'tree-1',
        sceneId: 'scene-2',
        parameters: {
          '@type': 'type.googleapis.com/google.protobuf.StringValue',
          value: 'param-1',
        },
      });
    });

    await it('throws ExecutiveError on non-2xx response', async () => {
      fetchMock.mock.mockImplementation(async () =>
        createErrorResponse('Precondition failed', 412),
      );

      const client = new ExecutiveClient();
      await assert.rejects(
        () => client.startOperation('op-1'),
        (err: unknown) => {
          assert.ok(err instanceof ExecutiveError);
          assert.equal(err.status, 412);
          assert.equal(err.body, 'Precondition failed');
          return true;
        },
      );
    });
  });

  await describe('cancelOperation', async () => {
    await it('cancels an operation by name', async () => {
      fetchMock.mock.mockImplementation(async () => Response.json({}));

      const client = new ExecutiveClient();
      await client.cancelOperation('op-1');

      assert.equal(fetchMock.mock.callCount(), 1);
      const [url, init] = fetchMock.mock.calls[0].arguments;
      assert.equal(
        url,
        '/api/http-gateway/executive/v0/operations/op-1:cancel',
      );
      assert.deepEqual(init, {
        method: 'POST',
        headers: {
          Accept: 'application/json',
        },
      });
    });

    await it('throws ExecutiveError on non-2xx response', async () => {
      fetchMock.mock.mockImplementation(async () =>
        createErrorResponse('Cannot cancel completed operation', 409),
      );

      const client = new ExecutiveClient();
      await assert.rejects(
        () => client.cancelOperation('op-1'),
        (err: unknown) => {
          assert.ok(err instanceof ExecutiveError);
          assert.equal(err.status, 409);
          assert.equal(err.body, 'Cannot cancel completed operation');
          return true;
        },
      );
    });
  });

  await describe('deleteOperation', async () => {
    await it('deletes an operation by name', async () => {
      fetchMock.mock.mockImplementation(async () => Response.json({}));

      const client = new ExecutiveClient();
      await client.deleteOperation('op-1');

      assert.equal(fetchMock.mock.callCount(), 1);
      const [url, init] = fetchMock.mock.calls[0].arguments;
      assert.equal(url, '/api/http-gateway/executive/v0/operations/op-1');
      assert.deepEqual(init, {
        method: 'DELETE',
        headers: {
          Accept: 'application/json',
        },
      });
    });

    await it('throws ExecutiveError on non-2xx response', async () => {
      fetchMock.mock.mockImplementation(async () =>
        createErrorResponse('Permission denied', 403),
      );

      const client = new ExecutiveClient();
      await assert.rejects(
        () => client.deleteOperation('op-1'),
        (err: unknown) => {
          assert.ok(err instanceof ExecutiveError);
          assert.equal(err.status, 403);
          assert.equal(err.body, 'Permission denied');
          return true;
        },
      );
    });
  });

  await describe('ExecutiveClientOptions', async () => {
    await it('uses custom baseUrl when configured', async () => {
      fetchMock.mock.mockImplementation(async () => Response.json({}));

      const client = new ExecutiveClient({
        baseUrl: 'https://workcell.local/gateway',
      });
      await client.listOperations();

      assert.equal(fetchMock.mock.callCount(), 1);
      const [url] = fetchMock.mock.calls[0].arguments;
      assert.equal(
        url,
        'https://workcell.local/gateway/executive/v0/operations',
      );
    });

    await it('forwards recursionLimit to protobuf JSON deserialization', async () => {
      const metadata = create(RunMetadataSchema, {
        operationState: RunMetadata_State.RUNNING,
      });
      const op = create(OperationSchema, {
        name: 'op-1',
        metadata: anyPack(RunMetadataSchema, metadata),
      });
      fetchMock.mock.mockImplementation(async () =>
        Response.json(
          toJson(OperationSchema, op, {registry: MOCK_RESPONSE_REGISTRY}),
        ),
      );

      const client = new ExecutiveClient({recursionLimit: 1});
      await assert.rejects(
        () => client.getOperation('op-1'),
        /maximum recursion depth of 1 reached/,
      );
    });
  });
});
