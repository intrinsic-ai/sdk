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

/** Test spec function for a parameterized `it` test. */
export type ItSpecFn<T> = (param: T) => void | Promise<void>;

/** Test spec function for a parameterized `describe` suite. */
export type DescribeSpecFn<T> = (param: T) => void;

/** Function encapsulating a single test. */
export type ItFn = (
  title: string,
  specFn: () => void | Promise<void>,
  timeout?: number,
) => void;

/** Function encapsulating a test suite. */
export type DescribeFn = (
  description: string,
  specDefinitions: () => void,
) => void;

// Provided as globals by the test framework.
declare const describe: DescribeFn;
declare const fdescribe: DescribeFn;
declare const xdescribe: DescribeFn;
declare const it: ItFn;
declare const fit: ItFn;
declare const xit: ItFn;

/**
 * Parameters for parameterized tests. Array values are formatted into the test
 * title. When using an object, the keys are used in test titles.
 */
export type Params<T> = readonly T[] | {readonly [key: string]: T};

/** Test cases for parameterized tests. */
export interface TestCases<T> {
  readonly params: Params<T>;
  readonly prefix?: string;
  readonly suffix?: string;
}

/**
 * Parameterized version of `describe`. Calls `describe` once per test case.
 *
 * @param cases The test cases to run.
 * @param describeSpecFn The suite body, called with each case's parameter.
 * @param describeFn The test framework's `describe` function. Defaults to the
 *     global `describe`.
 */
export function pdescribe<T>(
  cases: TestCases<T>,
  describeSpecFn: DescribeSpecFn<T>,
  describeFn: DescribeFn = describe,
): void {
  runParameterizedDescribe(cases, describeSpecFn, describeFn);
}

/**
 * Parameterized version of `fdescribe` (focused `describe`). Calls `fdescribe`
 * once per test case.
 *
 * @param cases The test cases to run.
 * @param describeSpecFn The suite body, called with each case's parameter.
 * @param describeFn The test framework's `fdescribe` function. Defaults to the
 *     global `fdescribe`.
 */
export function fpdescribe<T>(
  cases: TestCases<T>,
  describeSpecFn: DescribeSpecFn<T>,
  describeFn: DescribeFn = fdescribe,
): void {
  runParameterizedDescribe(cases, describeSpecFn, describeFn);
}

/**
 * Parameterized version of `xdescribe` (skipped `describe`). Calls `xdescribe`
 * once per test case.
 *
 * @param cases The test cases to run.
 * @param describeSpecFn The suite body, called with each case's parameter.
 * @param describeFn The test framework's `xdescribe` function. Defaults to the
 *     global `xdescribe`.
 */
export function xpdescribe<T>(
  cases: TestCases<T>,
  describeSpecFn: DescribeSpecFn<T>,
  describeFn: DescribeFn = xdescribe,
): void {
  runParameterizedDescribe(cases, describeSpecFn, describeFn);
}

/**
 * Parameterized version of `it`. Calls `it` once per test case.
 *
 * @param cases The test cases to run.
 * @param itSpecFn The test body, called with each case's parameter.
 * @param itFn The test framework's `it` function. Defaults to the global `it`.
 */
export function pit<T>(
  cases: TestCases<T>,
  itSpecFn: ItSpecFn<T>,
  itFn: ItFn = it,
): void {
  runParameterizedIt(cases, itSpecFn, itFn);
}

/**
 * Parameterized version of `fit` (focused `it`). Calls `fit` once per test
 * case.
 *
 * @param cases The test cases to run.
 * @param itSpecFn The test body, called with each case's parameter.
 * @param itFn The test framework's `fit` function. Defaults to the global
 *     `fit`.
 */
export function fpit<T>(
  cases: TestCases<T>,
  itSpecFn: ItSpecFn<T>,
  itFn: ItFn = fit,
): void {
  runParameterizedIt(cases, itSpecFn, itFn);
}

/**
 * Parameterized version of `xit` (skipped `it`). Calls `xit` once per test
 * case.
 *
 * @param cases The test cases to run.
 * @param itSpecFn The test body, called with each case's parameter.
 * @param itFn The test framework's `xit` function. Defaults to the global
 *     `xit`.
 */
export function xpit<T>(
  cases: TestCases<T>,
  itSpecFn: ItSpecFn<T>,
  itFn: ItFn = xit,
): void {
  runParameterizedIt(cases, itSpecFn, itFn);
}

/**
 * Runs a test for each of the given cases.
 *
 * @deprecated Use `pit` instead.
 */
export const pitMigration = pit;

function runParameterizedDescribe<T>(
  cases: TestCases<T>,
  describeSpecFn: DescribeSpecFn<T>,
  describeFn: DescribeFn,
): void {
  for (const [name, param] of toEntries(cases.params)) {
    const description = buildDescription(name, cases.prefix, cases.suffix);
    describeFn(description, () => {
      describeSpecFn(param);
    });
  }
}

function runParameterizedIt<T>(
  cases: TestCases<T>,
  itSpecFn: ItSpecFn<T>,
  itFn: ItFn,
): void {
  for (const [name, param] of toEntries(cases.params)) {
    const description = buildDescription(name, cases.prefix, cases.suffix);
    itFn(description, () => itSpecFn(param));
  }
}

function isReadonlyArray<T>(params: Params<T>): params is readonly T[] {
  return Array.isArray(params);
}

function toEntries<T>(params: Params<T>): Array<readonly [string, T]> {
  const entries: Array<readonly [string, T]> = isReadonlyArray(params)
    ? params.map((param) => [formatParam(param), param])
    : Object.entries(params);

  if (entries.length === 0) {
    throw new Error('Test cases must contain at least one parameter.');
  }

  return entries;
}

function formatParam(param: unknown): string {
  if (param !== null && typeof param === 'object') {
    try {
      return JSON.stringify(param);
    } catch {
      return String(param);
    }
  }
  return String(param);
}

function buildDescription(
  description: string,
  prefix?: string,
  suffix?: string,
): string {
  const parts = [description];
  if (prefix) {
    parts.unshift(prefix);
  }
  if (suffix) {
    parts.push(suffix);
  }
  return parts.join(' ');
}
