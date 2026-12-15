# Copyright 2026 Intrinsic Innovation LLC
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     https://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

"""In-memory fakes for the PubSub key-value store.

These fakes mirror `intrinsic.platform.pubsub.python.pubsub.PubSub` and
`KeyValueStore` (including `google.protobuf.Any` packing, raw binary `bytes`
storage with cross-encoding checks, Zenoh key/timeout validation, store-prefixed
`list_all_keys` results, `StatusNotOk` error codes, and Zenoh `*`/`**`/`$*`
wildcard deletions) so clients and services can be tested without a live Zenoh
session.
"""

import math
import random
import threading
from typing import TypeVar

from google.protobuf import any_pb2
from google.protobuf import message
from pybind11_abseil import status

_DEFAULT_STORE = "kv_store"
_REPLICATION_STORE = "kv_store_repl"
_T = TypeVar("_T")


def _validate_keyexpr_wildcards(part: str) -> None:
  """Validates wildcard placement inside a non-`*`/`**` keyexpr segment."""
  idx = 0
  while idx < len(part):
    ch = part[idx]
    if ch == "$":
      if idx + 1 >= len(part) or part[idx + 1] != "*":
        raise status.BuildStatusNotOk(
            status.StatusCode.INVALID_ARGUMENT,
            "Keyexpr may only use $ as part of $*",
        )
      idx += 2
      continue
    if ch == "*":
      raise status.BuildStatusNotOk(
          status.StatusCode.INVALID_ARGUMENT,
          "Keyexpr may only use * as a full * or ** segment, or as $*",
      )
    idx += 1


def _validate_zenoh_segment(part: str, *, allow_wildcards: bool) -> None:
  """Validates a single `/`-delimited Zenoh key or keyexpr segment."""
  if not part:
    raise status.BuildStatusNotOk(
        status.StatusCode.INVALID_ARGUMENT,
        "Keyexpr must not contain empty parts",
    )
  if allow_wildcards and part in ("*", "**"):
    return
  if "?" in part or "#" in part:
    raise status.BuildStatusNotOk(
        status.StatusCode.INVALID_ARGUMENT,
        "Keyexpr must not contain ? or #",
    )
  if allow_wildcards:
    _validate_keyexpr_wildcards(part)
  elif "*" in part or "$" in part:
    raise status.BuildStatusNotOk(
        status.StatusCode.INVALID_ARGUMENT,
        "Key must not contain *, $, ?, or #",
    )


def _validate_zenoh_path(value: str, *, allow_wildcards: bool) -> None:
  """Validates `value` against `ValidZenohKey` or `ValidZenohKeyexpr` rules."""
  if not value:
    raise status.BuildStatusNotOk(
        status.StatusCode.INVALID_ARGUMENT, "Keyexpr must not be empty"
    )
  if value.startswith("/"):
    raise status.BuildStatusNotOk(
        status.StatusCode.INVALID_ARGUMENT, "Keyexpr must not start with /"
    )
  if value.endswith("/"):
    raise status.BuildStatusNotOk(
        status.StatusCode.INVALID_ARGUMENT, "Keyexpr must not end with /"
    )
  if "\x00" in value:
    raise status.BuildStatusNotOk(
        status.StatusCode.INVALID_ARGUMENT,
        "Keyexpr must not contain NUL bytes",
    )
  try:
    value.encode("utf-8")
  except UnicodeEncodeError as exc:
    raise status.BuildStatusNotOk(
        status.StatusCode.INVALID_ARGUMENT, "Keyexpr must be valid UTF-8"
    ) from exc
  for part in value.split("/"):
    _validate_zenoh_segment(part, allow_wildcards=allow_wildcards)


def _validate_zenoh_key(key: str) -> None:
  """Validates `key` against `ValidZenohKey` rules."""
  _validate_zenoh_path(key, allow_wildcards=False)


def _validate_zenoh_keyexpr(keyexpr: str) -> None:
  """Validates `keyexpr` against `ValidZenohKeyexpr` rules."""
  _validate_zenoh_path(keyexpr, allow_wildcards=True)


def _validate_non_negative_int_timeout(timeout: int) -> None:
  """Validates an integer `timeout` (matching pybind11 `int` bindings)."""
  if isinstance(timeout, bool) or not isinstance(timeout, int):
    raise TypeError(f"Expected int timeout, got {type(timeout)}.")
  if timeout < 0:
    raise status.BuildStatusNotOk(
        status.StatusCode.INVALID_ARGUMENT, "Timeout must be zero or positive"
    )


def _validate_non_negative_float_timeout(timeout: float) -> None:
  """Validates a `float` `timeout` (matching pybind11 `double` bindings)."""
  if isinstance(timeout, bool) or not isinstance(timeout, (int, float)):
    raise TypeError(f"Expected float timeout, got {type(timeout)}.")
  if not math.isfinite(timeout) or timeout < 0:
    raise status.BuildStatusNotOk(
        status.StatusCode.INVALID_ARGUMENT, "Timeout must be zero or positive"
    )


def _validate_verification_options(options: object) -> None:
  """Validates `options.timeout` when a verification options object is given."""
  timeout = getattr(options, "timeout", None)
  if timeout is not None:
    if isinstance(timeout, bool) or not isinstance(timeout, (int, float)):
      raise TypeError(f"Expected numeric options.timeout, got {type(timeout)}.")
    if not math.isfinite(timeout) or timeout <= 0:
      raise status.BuildStatusNotOk(
          status.StatusCode.INVALID_ARGUMENT,
          "SetWithVerificationOptions::timeout must be positive",
      )


def _matches_segment(pattern: str, segment: str) -> bool:
  """Returns whether `segment` matches a single Zenoh keyexpr segment `pattern`.

  `*` and `$*` match any complete segment, while `$*` inside a segment (such as
  `frame_$*2`) matches any zero-or-more-character substring within that segment.

  Args:
    pattern: Single `/`-delimited segment from a Zenoh key expression.
    segment: Single `/`-delimited segment from a stored key.

  Returns:
    `True` if `segment` matches `pattern`.
  """
  if pattern in ("*", "$*"):
    return True
  if "$*" not in pattern:
    return pattern == segment
  parts = pattern.split("$*")
  prefix = parts[0]
  suffix = parts[-1]
  if (
      len(segment) < len(prefix) + len(suffix)
      or not segment.startswith(prefix)
      or not segment.endswith(suffix)
  ):
    return False
  pos = len(prefix)
  end = len(segment) - len(suffix)
  for part in parts[1:-1]:
    if not part:
      continue
    pos = segment.find(part, pos, end)
    if pos == -1:
      return False
    pos += len(part)
  return True


def _matches_segments(
    pattern_segments: list[str], key_segments: list[str]
) -> bool:
  """Returns whether `key_segments` matches `pattern_segments` with `**` globs.

  Each `**` segment matches zero or more complete key segments, while all other
  segments are matched individually via `_matches_segment`. Tracks the most
  recent `**` position iteratively in `O(len(pattern_segments) *
  len(key_segments))` worst-case time without recursion.

  Args:
    pattern_segments: `/`-split segments of the Zenoh key expression.
    key_segments: `/`-split segments of the stored key.

  Returns:
    `True` if `key_segments` matches `pattern_segments`.
  """
  pattern_idx = 0
  key_idx = 0
  wildcard_pattern_idx = -1
  wildcard_key_idx = 0
  while key_idx < len(key_segments):
    if (
        pattern_idx < len(pattern_segments)
        and pattern_segments[pattern_idx] == "**"
    ):
      wildcard_pattern_idx = pattern_idx
      wildcard_key_idx = key_idx
      pattern_idx += 1
    elif pattern_idx < len(pattern_segments) and _matches_segment(
        pattern_segments[pattern_idx], key_segments[key_idx]
    ):
      pattern_idx += 1
      key_idx += 1
    elif wildcard_pattern_idx != -1:
      wildcard_key_idx += 1
      key_idx = wildcard_key_idx
      pattern_idx = wildcard_pattern_idx + 1
    else:
      return False
  while (
      pattern_idx < len(pattern_segments)
      and pattern_segments[pattern_idx] == "**"
  ):
    pattern_idx += 1
  return pattern_idx == len(pattern_segments)


class FakeKeyValueStore:
  """Thread-safe dict-backed stand-in for `pubsub.KeyValueStore`.

  Protobuf values are stored packed in `google.protobuf.Any`, exactly like the
  real store, so readers unpack them with `get(key).Unpack(message)`. Raw binary
  payloads written via `set_raw` or `set_raw_with_verification` share the same
  keyspace and are read via `get_raw` or `get_raw_buffer`, matching C++
  `KeyValueStore` cross-encoding checks.
  """

  def __init__(self, prefix_override: str | None = None):
    self._key_prefix = (
        _DEFAULT_STORE if prefix_override is None else prefix_override
    )
    self._lock = threading.Lock()
    self._entries: dict[str, any_pb2.Any | bytes] = {}

  def _validate_prefixed_key(self, key: str) -> None:
    """Validates `key` and the configured store prefix as Zenoh keys."""
    _validate_zenoh_key(key)
    _validate_zenoh_key(self._key_prefix)

  def _validate_prefixed_keyexpr(self, keyexpr: str) -> None:
    """Validates `keyexpr` as a Zenoh keyexpr and the store prefix as a key."""
    _validate_zenoh_keyexpr(keyexpr)
    _validate_zenoh_key(self._key_prefix)

  def set(
      self,
      key: str,
      value: message.Message,
      high_consistency: bool | None = None,
  ) -> None:
    """Stores `value` at `key`, packing non-`Any` messages into an `Any`.

    Args:
      key: Key to write.
      value: Protobuf message to store. `Any` values are copied as-is.
      high_consistency: Accepted for signature compatibility; ignored.

    Raises:
      status.StatusNotOk: With `StatusCode.INVALID_ARGUMENT` if `key` or the
        configured store prefix is not a valid Zenoh key.
    """
    del high_consistency  # Unused.
    self._validate_prefixed_key(key)
    packed = any_pb2.Any()
    if isinstance(value, any_pb2.Any):
      packed.CopyFrom(value)
    else:
      packed.Pack(value)
    with self._lock:
      self._entries[key] = packed

  def set_with_verification(
      self,
      key: str,
      value: message.Message,
      options: object = None,
  ) -> None:
    """Stores `value` at `key`, mirroring `KeyValueStore.set_with_verification`.

    Args:
      key: Key to write.
      value: Protobuf message to store. `Any` values are copied as-is.
      options: Optional `SetWithVerificationOptions`-compatible object; if it
        exposes a `.timeout` attribute, `timeout` must be positive.

    Raises:
      TypeError: If `options.timeout` is not a numeric value.
      status.StatusNotOk: With `StatusCode.INVALID_ARGUMENT` if `key`, the store
        prefix, or `options.timeout` is invalid.
    """
    _validate_verification_options(options)
    self.set(key, value)

  def _set_raw_bytes(self, key: str, raw: bytes) -> None:
    """Validates `key` and stores normalized immutable `raw` bytes."""
    self._validate_prefixed_key(key)
    with self._lock:
      self._entries[key] = raw

  def set_raw(
      self,
      key: str,
      value: bytes | bytearray | memoryview,
      *,
      buffer_pool: object = None,
  ) -> None:
    """Stores raw binary `bytes` at `key`, mirroring `KeyValueStore.set_raw`.

    Args:
      key: Key to write.
      value: Buffer-protocol payload (`bytes`, `bytearray`, `memoryview`, etc.).
      buffer_pool: Accepted for signature compatibility; ignored.

    Raises:
      TypeError: If `value` does not support the Python buffer protocol.
      status.StatusNotOk: With `StatusCode.INVALID_ARGUMENT` if `key` or the
        configured store prefix is not a valid Zenoh key.
    """
    del buffer_pool  # Unused.
    if type(value) is bytes:  # pylint: disable=unidiomatic-typecheck
      raw = value
    else:
      with memoryview(value) as view:
        raw = bytes(view)
    self._set_raw_bytes(key, raw)

  def set_raw_with_verification(
      self,
      key: str,
      value: bytes | bytearray | memoryview,
      options: object = None,
      *,
      buffer_pool: object = None,
  ) -> None:
    """Stores raw `bytes` at `key`, mirroring `set_raw_with_verification`.

    Args:
      key: Key to write.
      value: Buffer-protocol payload (`bytes`, `bytearray`, `memoryview`, etc.).
      options: Optional `SetWithVerificationOptions`-compatible object; if it
        exposes a `.timeout` attribute, `timeout` must be positive.
      buffer_pool: Accepted for signature compatibility; ignored.

    Raises:
      TypeError: If `value` does not support the Python buffer protocol or
        `options.timeout` is not a numeric value.
      status.StatusNotOk: With `StatusCode.INVALID_ARGUMENT` if `key`, the store
        prefix, or `options.timeout` is invalid.
    """
    del buffer_pool  # Unused.
    if type(value) is bytes:  # pylint: disable=unidiomatic-typecheck
      _validate_verification_options(options)
      raw = value
    else:
      with memoryview(value) as view:
        _validate_verification_options(options)
        raw = bytes(view)
    self._set_raw_bytes(key, raw)

  def _get_typed(
      self, key: str, expected_type: type[_T], mismatch_suffix: str
  ) -> _T:
    """Validates `key`, fetches its entry, and checks its stored encoding."""
    self._validate_prefixed_key(key)
    with self._lock:
      entry = self._entries.get(key)
    if entry is None:
      raise status.BuildStatusNotOk(
          status.StatusCode.NOT_FOUND,
          f"Key '{key}' not found in fake KV store.",
      )
    if not isinstance(entry, expected_type):
      raise status.BuildStatusNotOk(
          status.StatusCode.INVALID_ARGUMENT,
          f"Key '{self._key_prefix}/{key}' {mismatch_suffix}",
      )
    return entry

  def get(self, key: str, timeout: int = 10) -> any_pb2.Any:
    """Returns a copy of the `Any` stored at `key`.

    Args:
      key: Key to read.
      timeout: Integer query timeout in seconds (must be zero or positive).

    Returns:
      The stored message packed in an `Any`.

    Raises:
      TypeError: If `timeout` is not an `int`.
      status.StatusNotOk: With `StatusCode.INVALID_ARGUMENT` if `key`, the store
        prefix, or `timeout` is invalid or `key` stores raw bytes, or
        `StatusCode.NOT_FOUND` if `key` was never set.
    """
    _validate_non_negative_int_timeout(timeout)
    entry = self._get_typed(
        key, any_pb2.Any, "stores raw bytes, not a Protobuf message"
    )
    result = any_pb2.Any()
    result.CopyFrom(entry)
    return result

  def get_raw(
      self,
      key: str,
      timeout: float = 10.0,
      *,
      buffer_pool: object = None,
  ) -> bytes:
    """Returns the raw `bytes` payload stored at `key`.

    Args:
      key: Key to read.
      timeout: Query timeout in seconds (must be finite and zero or positive).
      buffer_pool: Accepted for signature compatibility; ignored.

    Returns:
      The stored raw bytes.

    Raises:
      TypeError: If `timeout` is not an `int` or `float`.
      status.StatusNotOk: With `StatusCode.INVALID_ARGUMENT` if `key`, the store
        prefix, or `timeout` is invalid or `key` stores a Protobuf message, or
        `StatusCode.NOT_FOUND` if `key` was never set.
    """
    del buffer_pool  # Unused.
    _validate_non_negative_float_timeout(timeout)
    return self._get_typed(
        key, bytes, "stores a Protobuf message, not raw bytes"
    )

  def get_raw_buffer(
      self,
      key: str,
      timeout: float = 10.0,
      *,
      buffer_pool: object = None,
  ) -> memoryview:
    """Returns a read-only `memoryview` of the raw `bytes` stored at `key`.

    Portable contract with `pubsub.KeyValueStore.get_raw_buffer` (which returns
    a `pubsub.RawBuffer`): callers that run against both the fake and the C++
    binding should rely only on `len(buf)`, `bytes(buf)`, `buf.tobytes()`, and
    wrapping `buf` in `memoryview(buf)` or `np.frombuffer(buf, ...)` (read-only
    1D unsigned-byte `"B"` PEP 3118 buffer). Avoid `memoryview`-only APIs on the
    returned object directly—such as `with buf:`, `.readonly`/`.format`/
    `.shape`, indexing/slicing, or `buf == b"..."` value equality (which
    silently evaluates to `False` on `pubsub.RawBuffer`).

    Args:
      key: Key to read.
      timeout: Query timeout in seconds (must be finite and zero or positive).
      buffer_pool: Accepted for signature compatibility; ignored.

    Returns:
      A read-only 1D unsigned-byte (`"B"`) `memoryview` over the stored bytes.

    Raises:
      TypeError: If `timeout` is not an `int` or `float`.
      status.StatusNotOk: With `StatusCode.INVALID_ARGUMENT` if `key`, the store
        prefix, or `timeout` is invalid or `key` stores a Protobuf message, or
        `StatusCode.NOT_FOUND` if `key` was never set.
    """
    del buffer_pool  # Unused.
    return memoryview(self.get_raw(key, timeout=timeout))

  def delete(self, key: str) -> None:
    """Removes `key` (or all keys matching a Zenoh `*`/`**`/`$*` keyexpr)."""
    self._validate_prefixed_keyexpr(key)
    with self._lock:
      if "*" not in key:
        self._entries.pop(key, None)
        return
      pattern_segments = key.split("/")
      matching = [
          stored_key
          for stored_key in self._entries
          if _matches_segments(pattern_segments, stored_key.split("/"))
      ]
      for stored_key in matching:
        self._entries.pop(stored_key, None)

  def list_all_keys(self, timeout: int = 10) -> list[str]:
    """Returns all store-prefixed keys (`<store>/<key>`) in unspecified order.

    Args:
      timeout: Query timeout in seconds (must be zero or positive).

    Returns:
      Store-prefixed keys matching `<prefix>/**`, in randomized order.

    Raises:
      TypeError: If `timeout` is not an `int`.
      status.StatusNotOk: With `StatusCode.UNIMPLEMENTED` on replicated stores
        (`kv_store_repl`), or `StatusCode.INVALID_ARGUMENT` if `timeout < 0` or
        the store prefix is not a valid Zenoh key.
    """
    _validate_non_negative_int_timeout(timeout)
    if self._key_prefix == _REPLICATION_STORE:
      raise status.BuildStatusNotOk(
          status.StatusCode.UNIMPLEMENTED,
          "ListAllKeys is not supported for replicated KV store; use "
          "ListAllOnpremKeys or ListAllGlobalKeys instead.",
      )
    _validate_zenoh_key(self._key_prefix)
    with self._lock:
      keys = [f"{self._key_prefix}/{key}" for key in self._entries]
    random.shuffle(keys)
    return keys


class FakePubSub:
  """Thread-safe stand-in for `pubsub.PubSub` handing out `FakeKeyValueStore`s.

  Matches `pubsub.PubSub.key_value_store`: `prefix_override=None` selects the
  default `"kv_store"` namespace, whereas an explicit string selects that exact
  store prefix (and an empty `""` prefix fails Zenoh key validation on store
  operations just like live Zenoh).
  """

  def __init__(self, participant_name: str = "", config: str = ""):
    del participant_name, config  # Unused.
    self._lock = threading.Lock()
    self._stores: dict[str, FakeKeyValueStore] = {}
    self._heap_buffer_pool: object = None

  @property
  def heap_buffer_pool(self) -> object:
    """Optional pool binding mirrored for signature compatibility.

    Note: unlike `FakePubSub`, the live C++ `PubSub.heap_buffer_pool` getter
    constructs a fresh wrapper handle on each read, so callers and tests should
    compare pools with `==` rather than `is`.
    """
    with self._lock:
      return self._heap_buffer_pool

  @heap_buffer_pool.setter
  def heap_buffer_pool(self, pool: object) -> None:
    with self._lock:
      self._heap_buffer_pool = pool

  @staticmethod
  def destroy_session_when_unused() -> None:
    """No-op stand-in for `pubsub.PubSub.destroy_session_when_unused`."""

  def key_value_store(
      self,
      prefix_override: str | None = None,
      *,
      buffer_pool: object = None,
  ) -> FakeKeyValueStore:
    """Returns the (lazily created) fake store for `prefix_override`.

    Args:
      prefix_override: Store name. `None` maps to the default `"kv_store"`
        namespace; explicit strings map to their own store prefix.
      buffer_pool: Accepted for signature compatibility; ignored.

    Returns:
      The `FakeKeyValueStore` shared by all callers using the same store prefix.
    """
    del buffer_pool  # Unused.
    name = _DEFAULT_STORE if prefix_override is None else prefix_override
    with self._lock:
      store = self._stores.get(name)
      if store is None:
        store = FakeKeyValueStore(name)
        self._stores[name] = store
      return store

  def replication_key_value_store(
      self, *, buffer_pool: object = None
  ) -> FakeKeyValueStore:
    """Returns the fake replicated store (`kv_store_repl`).

    Args:
      buffer_pool: Accepted for signature compatibility; ignored.

    Returns:
      The shared `FakeKeyValueStore` for the replication namespace.
    """
    del buffer_pool  # Unused.
    return self.key_value_store(_REPLICATION_STORE)
