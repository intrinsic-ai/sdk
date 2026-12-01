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

/**
 * Interface for material properties.
 */
export interface MaterialProperties {
  color: string;
  metalness: number;
  roughness: number;
  transmission: number;
}

/** Returns true if the (optional) material properties are equal. */
export function materialPropertiesEqual(
  a: MaterialProperties | undefined,
  b: MaterialProperties | undefined,
): boolean {
  if (!a || !b) return a === b;
  return (
    a.color === b.color &&
    a.metalness === b.metalness &&
    a.roughness === b.roughness &&
    a.transmission === b.transmission
  );
}
