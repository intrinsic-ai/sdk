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

/// <reference types="jasmine" />
import {
  type Registry,
  equals,
  isMessage,
  toJsonString,
} from '@bufbuild/protobuf';

/**
 * Registers Jasmine custom equality testers and object formatters for
 * protobuf-es messages using the provided {@link Registry}.
 *
 * Call inside `beforeAll`, `beforeEach`, or an individual test. Lookups read
 * directly from `registry`, so additions to a `MutableRegistry` remain visible.
 */
export function setupProtoTesting(registry: Registry): void {
  jasmine.addCustomEqualityTester((actual, expected) =>
    areMessagesEqual(registry, actual, expected),
  );
  jasmine.addCustomObjectFormatter((value) => formatMessage(registry, value));
}

function areMessagesEqual(
  registry: Registry,
  actual: unknown,
  expected: unknown,
): boolean | undefined {
  if (!isMessage(actual) || !isMessage(expected)) {
    return undefined;
  }
  if (actual.$typeName !== expected.$typeName) {
    return false;
  }
  const schema = registry.getMessage(actual.$typeName);
  if (schema === undefined) {
    // Alerts test authors when a protobuf-es comparison falls back to default
    // Jasmine object equality because the message schema was not registered.
    console.warn(
      `Cannot compare proto messages of type ${actual.$typeName} due to missing schema`,
    );
    return undefined;
  }
  return equals(schema, actual, expected);
}

function formatMessage(registry: Registry, value: unknown): string | undefined {
  if (!isMessage(value)) {
    return undefined;
  }
  const schema = registry.getMessage(value.$typeName);
  if (schema === undefined) {
    return undefined;
  }
  try {
    return toJsonString(schema, value, {registry, prettySpaces: 2});
  } catch {
    return undefined;
  }
}
