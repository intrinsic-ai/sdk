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

"""Tests for the KeyValueStore Python bindings."""

from collections.abc import Callable
from collections.abc import Iterator
import contextlib
import ctypes
import gc
import os
import subprocess
import sys
import threading
import time
import weakref

from absl.testing import absltest
from absl.testing import parameterized
from google.protobuf import any_pb2
from google.protobuf import wrappers_pb2
import numpy as np

from intrinsic.platform.pubsub.python import pubsub

# Import pubsub first so pybind11 status exception translation initializes there.
from intrinsic.platform.pubsub.python import fake_kvstore  # isort: skip  # pylint: disable=g-bad-import-order


class _Sentinel:
  """Weak-referenceable object captured by Python query callbacks."""


class _BytesSubclass(bytes):
  """Bytes subclass used to exercise the non-exact Py_buffer write path."""


def _make_test_pool(
    *,
    max_cached_bytes: int = 512 * 1024,
    min_pooled_bytes: int = 64 * 1024,
    max_block_bytes: int = 256 * 1024,
    idle_ttl: float = 30.0,
) -> pubsub.HeapBufferPool:
  return pubsub.HeapBufferPool(
      max_cached_bytes=max_cached_bytes,
      min_pooled_bytes=min_pooled_bytes,
      max_block_bytes=max_block_bytes,
      idle_ttl=idle_ttl,
  )


def _total_pool_allocs(pool: pubsub.HeapBufferPool) -> int:
  stats = pool.stats()
  return stats.cache_misses + stats.cache_hits


def _invalid_size_arg_cases() -> (
    list[tuple[str, str, object, type[Exception], str]]
):
  cases = []
  size_kwargs = ("max_cached_bytes", "min_pooled_bytes", "max_block_bytes")
  invalid_values = (
      ("negative", -1, ValueError, r"^{kwarg} must be non-negative$"),
      (
          "negative_overflow",
          -(1 << 80),
          ValueError,
          r"^{kwarg} must be non-negative$",
      ),
      ("bool", True, TypeError, r"^{kwarg} must be an int, not bool$"),
      ("float", 1.5, TypeError, r"cannot be interpreted as an integer"),
      ("overflow", 1 << 80, OverflowError, r"too big to convert"),
  )
  for kwarg in size_kwargs:
    for label, value, exc_type, pattern in invalid_values:
      cases.append((
          f"{kwarg}_{label}",
          kwarg,
          value,
          exc_type,
          pattern.format(kwarg=kwarg),
      ))
  return cases


class KVStoreTest(parameterized.TestCase):

  def _assert_releases_gil(self, blocking_call: Callable[[], None]) -> None:
    """Asserts that `blocking_call` releases the Python GIL while executing."""
    call_started = threading.Event()
    call_done = threading.Event()
    progressed_during_call = threading.Event()

    def check_gil_released() -> None:
      call_started.wait(5)
      ticks = 0
      while not call_done.is_set():
        time.sleep(0.01)
        if not call_done.is_set():
          ticks += 1
          if ticks >= 5:
            progressed_during_call.set()
            return

    worker = threading.Thread(target=check_gil_released, daemon=True)
    worker.start()
    try:
      call_started.set()
      blocking_call()
    finally:
      call_done.set()
      worker.join(timeout=5)
    self.assertTrue(progressed_during_call.is_set())

  def test_make_key(self):
    self.assertEqual(
        pubsub.KeyValueStore.make_key("/foo", "bar", "baz/"), "foo/bar/baz"
    )
    self.assertEqual(
        pubsub.KeyValueStore.make_key("foo", "bar", "baz"), "foo/bar/baz"
    )
    self.assertEqual(
        pubsub.KeyValueStore.make_key("///foo", "bar///", "///baz///"),
        "foo/bar/baz",
    )
    self.assertEqual(
        pubsub.KeyValueStore.make_key("/foo/", "/bar/", "/baz/"), "foo/bar/baz"
    )
    self.assertEqual(pubsub.KeyValueStore.make_key("foo", "", "bar"), "foo/bar")
    self.assertEqual(
        pubsub.KeyValueStore.make_key("foo", "///", "bar"), "foo/bar"
    )
    self.assertEqual(pubsub.KeyValueStore.make_key("///", "///", "///"), "")
    self.assertEqual(pubsub.KeyValueStore.make_key(), "")
    self.assertEqual(
        pubsub.KeyValueStore.make_key("foo/bar", "baz"), "foo/bar/baz"
    )

  def test_set_with_verification_options(self):
    mode = pubsub.SetWithVerificationOptions.VerificationMode
    self.assertCountEqual(
        [m.name for m in mode], ["FIRST_REPLY", "HIGH_CONSISTENCY"]
    )

    options = pubsub.SetWithVerificationOptions()
    self.assertEqual(options.mode, mode.HIGH_CONSISTENCY)
    self.assertEqual(options.timeout, 30.0)

    options.mode = mode.FIRST_REPLY
    options.timeout = 5.0
    self.assertEqual(options.mode, mode.FIRST_REPLY)
    self.assertEqual(options.timeout, 5.0)

  def test_get_all_destroys_python_callbacks_with_gil_and_releases_on_error(
      self,
  ):
    ps = pubsub.PubSub()
    store = ps.key_value_store()
    try:
      # Repeated async queries followed immediately by list_all_keys exercise
      # background-thread callback destruction under the GIL without deadlock.
      for i in range(10):
        done = threading.Event()
        sentinel = _Sentinel()
        weak_sentinel = weakref.ref(sentinel)

        def on_kv(key, value, pin=sentinel):
          del key, value, pin

        def on_done(ev=done, pin=sentinel):
          del pin
          ev.set()

        query = store.get_all(f"py_gil_test/{i}/**", on_kv, on_done)
        del sentinel, on_kv, on_done
        self.assertTrue(done.wait(5))
        del query
        self.assertIsInstance(store.list_all_keys(1), list)
        # Wait briefly if the Zenoh background thread is still running the
        # deleter after on_done returned.
        for _ in range(50):
          gc.collect()
          if weak_sentinel() is None:
            break
          threading.Event().wait(0.01)
        self.assertIsNone(weak_sentinel())

      # Synchronous startup failure must immediately release Python closures.
      err_sentinel = _Sentinel()
      weak_err = weakref.ref(err_sentinel)

      def err_cb(key, value, pin=err_sentinel):
        del key, value, pin

      def err_done(pin=err_sentinel):
        del pin

      bad_prefix_store = ps.key_value_store("invalid?prefix")
      with self.assertRaisesRegex(Exception, "Error getting a key"):
        bad_prefix_store.get_all("transport_err_key", err_cb, err_done)
      del bad_prefix_store, err_sentinel, err_cb, err_done
      gc.collect()
      self.assertIsNone(weak_err())
    finally:
      del store
      del ps
      pubsub.PubSub.destroy_session_when_unused()

  def test_set_with_verification_and_delete_release_gil(self):
    ps = pubsub.PubSub()
    store = ps.key_value_store()
    try:
      # Plain set and delete succeed with call_guard<gil_scoped_release>().
      store.set("py_gil_test/plain", any_pb2.Any())
      store.delete("py_gil_test/plain")

      # A blocking set_with_verification must release the GIL so another Python
      # thread (or Zenoh callback teardown) can make progress during the poll.
      opts = pubsub.SetWithVerificationOptions()
      opts.timeout = 0.5

      def blocking_write() -> None:
        with self.assertRaisesRegex(
            Exception, "Timeout waiting for verification"
        ):
          store.set_with_verification(
              "py_gil_test/blocking", any_pb2.Any(), opts
          )

      self._assert_releases_gil(blocking_write)
    finally:
      del store
      del ps
      pubsub.PubSub.destroy_session_when_unused()

  def test_set_and_set_with_verification_do_not_double_pack_any(self):
    ps = pubsub.PubSub()
    store = ps.key_value_store()
    received: list[tuple[str, any_pb2.Any]] = []
    got_all = threading.Event()

    def on_kv(key: str, value: any_pb2.Any) -> None:
      received.append((key, value))
      if len(received) >= 4:
        got_all.set()

    sub = None
    try:
      sub = store.create_subscription(
          "py_any_test/*", pubsub.TopicConfig(), on_kv, None
      )
      payload = wrappers_pb2.StringValue(value="already_packed")
      packed = any_pb2.Any()
      packed.Pack(payload)

      store.set("py_any_test/direct", packed)
      store.set("py_any_test/direct_hc", packed, high_consistency=False)
      store.set("py_any_test/unpacked", payload)

      # No KV storage queryable runs in this unit test, so read-back
      # verification times out after publishing the Any payload to subscribers.
      opts = pubsub.SetWithVerificationOptions()
      opts.timeout = 0.05
      with self.assertRaisesRegex(
          Exception, "Timeout waiting for verification"
      ):
        store.set_with_verification("py_any_test/verified", packed, opts)

      self.assertTrue(got_all.wait(5))
      self.assertCountEqual(
          [key for key, _ in received],
          [
              "kv_store/py_any_test/direct",
              "kv_store/py_any_test/direct_hc",
              "kv_store/py_any_test/unpacked",
              "kv_store/py_any_test/verified",
          ],
      )
      for _, wire_any in received:
        self.assertTrue(wire_any.Is(wrappers_pb2.StringValue.DESCRIPTOR))
        unpacked = wrappers_pb2.StringValue()
        self.assertTrue(wire_any.Unpack(unpacked))
        self.assertEqual(unpacked.value, "already_packed")
    finally:
      if sub is not None:
        sub.unsubscribe()
        del sub
      del store
      del ps
      pubsub.PubSub.destroy_session_when_unused()

  def test_raw_methods_validate_inputs_and_missing_key(self):
    ps = pubsub.PubSub()
    kvstore = ps.key_value_store("kvstore_get_raw_test")
    try:
      for bad_value in ("text", 123, any_pb2.Any(), None):
        with self.subTest(bad_value=bad_value):
          with self.assertRaises(TypeError):
            kvstore.set_raw("valid/key", bad_value)
          with self.assertRaises(TypeError):
            kvstore.set_raw_with_verification("valid/key", bad_value)

      for bad_key, expected in (
          ("", "Keyexpr must not be empty"),
          ("/leading_slash", "Keyexpr must not start with /"),
      ):
        with self.subTest(bad_key=bad_key):
          with self.assertRaisesRegex(
              RuntimeError, f"INVALID_ARGUMENT:.*{expected}"
          ):
            kvstore.set_raw(bad_key, b"raw")
          with self.assertRaisesRegex(
              RuntimeError, f"INVALID_ARGUMENT:.*{expected}"
          ):
            kvstore.set_raw_with_verification(bad_key, b"raw")
          with self.assertRaisesRegex(
              RuntimeError, f"INVALID_ARGUMENT:.*{expected}"
          ):
            kvstore.get_raw(bad_key, timeout=0.05)
          with self.assertRaisesRegex(
              RuntimeError, f"INVALID_ARGUMENT:.*{expected}"
          ):
            kvstore.get_raw_buffer(bad_key, timeout=0.05)

      for bad_verify_timeout in (
          0.0,
          -1.0,
          float("nan"),
          float("inf"),
          float("-inf"),
      ):
        with self.subTest(bad_verify_timeout=bad_verify_timeout):
          bad_opts = pubsub.SetWithVerificationOptions()
          bad_opts.timeout = bad_verify_timeout
          with self.assertRaisesRegex(
              RuntimeError,
              "INVALID_ARGUMENT:.*SetWithVerificationOptions::timeout must be"
              " positive",
          ):
            kvstore.set_raw_with_verification("valid/key", b"raw", bad_opts)

      for bad_timeout in (-1.0, float("nan"), float("inf"), float("-inf")):
        with self.subTest(bad_timeout=bad_timeout):
          with self.assertRaisesRegex(
              RuntimeError,
              "INVALID_ARGUMENT:.*Timeout must be zero or positive",
          ):
            kvstore.get_raw("valid/key", timeout=bad_timeout)
          with self.assertRaisesRegex(
              RuntimeError,
              "INVALID_ARGUMENT:.*Timeout must be zero or positive",
          ):
            kvstore.get_raw_buffer("valid/key", timeout=bad_timeout)

      # Fire-and-forget set_raw accepts bytes (including empty and subclasses),
      # bytearray, and strided memoryview.
      kvstore.set_raw("valid/empty", b"")
      kvstore.set_raw("valid/bytes", b"\x00\x01\xff")
      kvstore.set_raw("valid/bytes_subclass", _BytesSubclass(b"sub"))
      kvstore.set_raw("valid/bytearray", bytearray(b"abc"))
      kvstore.set_raw("valid/strided", memoryview(b"a0b1c2")[::2])

      for missing_timeout in (0.0, 0.05):
        with self.subTest(missing_timeout=missing_timeout):
          with self.assertRaisesRegex(RuntimeError, "NOT_FOUND:"):
            kvstore.get_raw("missing/key", timeout=missing_timeout)
          with self.assertRaisesRegex(RuntimeError, "NOT_FOUND:"):
            kvstore.get_raw_buffer("missing/key", timeout=missing_timeout)
    finally:
      del kvstore
      del ps
      pubsub.PubSub.destroy_session_when_unused()

  def _assert_refcount_returns_to(
      self, obj: object, baseline: int, timeout_s: float = 5.0
  ) -> None:
    """Polls until the caller's refcount for `obj` returns to `baseline`."""
    # Account for the extra reference held by this helper's `obj` parameter.
    expected = baseline + 1
    deadline = time.monotonic() + timeout_s
    while sys.getrefcount(obj) != expected and time.monotonic() < deadline:
      gc.collect()
      threading.Event().wait(0.01)
    self.assertEqual(sys.getrefcount(obj), expected)

  @contextlib.contextmanager
  def _open_raw_kvstore(
      self, prefix: str = "kvstore_get_raw_test"
  ) -> Iterator[pubsub.KeyValueStore]:
    ps = pubsub.PubSub()
    kvstore = ps.key_value_store(prefix)
    try:
      yield kvstore
    finally:
      del kvstore
      del ps
      pubsub.PubSub.destroy_session_when_unused()

  def test_set_raw_exact_bytes_releases_refcount(self):
    with self._open_raw_kvstore() as kvstore:
      payload = os.urandom(2 * 1024 * 1024)
      baseline = sys.getrefcount(payload)
      kvstore.set_raw("valid/large_bytes", payload)
      self._assert_refcount_returns_to(payload, baseline)

  def test_set_raw_exact_bytes_releases_refcount_on_invalid_key(self):
    with self._open_raw_kvstore() as kvstore:
      payload = os.urandom(2 * 1024 * 1024)
      baseline = sys.getrefcount(payload)
      # Synchronous rejection while the GIL is released must immediately invoke
      # the adopted buffer deleter without deadlocking or leaking a reference.
      with self.assertRaisesRegex(RuntimeError, "INVALID_ARGUMENT:"):
        kvstore.set_raw("", payload)
      self.assertEqual(sys.getrefcount(payload), baseline)

  def test_set_raw_with_verification_exact_bytes_releases_refcount_on_invalid_key(
      self,
  ):
    with self._open_raw_kvstore() as kvstore:
      payload = os.urandom(2 * 1024 * 1024)
      baseline = sys.getrefcount(payload)
      with self.assertRaisesRegex(RuntimeError, "INVALID_ARGUMENT:"):
        kvstore.set_raw_with_verification("/leading_slash", payload)
      self.assertEqual(sys.getrefcount(payload), baseline)

  @parameterized.named_parameters(
      (
          "first_reply",
          pubsub.SetWithVerificationOptions.VerificationMode.FIRST_REPLY,
      ),
      (
          "high_consistency",
          pubsub.SetWithVerificationOptions.VerificationMode.HIGH_CONSISTENCY,
      ),
  )
  def test_set_raw_with_verification_exact_bytes_releases_refcount_on_timeout(
      self, mode: pubsub.SetWithVerificationOptions.VerificationMode
  ):
    with self._open_raw_kvstore() as kvstore:
      payload = os.urandom(2 * 1024 * 1024)
      baseline = sys.getrefcount(payload)
      opts = pubsub.SetWithVerificationOptions()
      opts.mode = mode
      opts.timeout = 0.05
      with self.assertRaisesRegex(
          RuntimeError, "Timeout waiting for verification"
      ):
        kvstore.set_raw_with_verification("valid/timeout_bytes", payload, opts)
      self._assert_refcount_returns_to(payload, baseline)

  def test_set_raw_empty_exact_bytes_round_trips(self):
    store = fake_kvstore.FakeKeyValueStore()
    store.set_raw("valid/empty_bytes", b"")
    self.assertEqual(store.get_raw("valid/empty_bytes"), b"")

  def test_set_raw_exact_bytes_clean_exit_without_session_destroy(self):
    # Register a LIFO atexit callback *before* importing pubsub so it runs
    # *after* pubsub's own atexit shutdown gate, deterministically verifying
    # clean exit with live Zenoh threads, post-gate deleter bypass, and the
    # 4 KiB / PyBytes_CheckExact adoption boundary.
    script = (
        "import atexit, os, sys, threading\n"
        "kv_holder = []\n"
        "class _Sub(bytes):\n"
        "  pass\n"
        "def verify_post_gate_bypass():\n"
        "  def check_case(buf, expected_delta):\n"
        "    before = sys.getrefcount(buf)\n"
        "    try:\n"
        "      kv_holder[0].set_raw('', buf)\n"
        "    except RuntimeError as exc:\n"
        "      assert 'INVALID_ARGUMENT:' in str(exc), str(exc)\n"
        "    else:\n"
        "      raise AssertionError('Expected INVALID_ARGUMENT RuntimeError')\n"
        "    delta = sys.getrefcount(buf) - before\n"
        "    assert delta == expected_delta, (\n"
        "        len(buf), type(buf).__name__, delta, expected_delta\n"
        "    )\n"
        "  check_case(os.urandom(4095), 0)\n"
        "  check_case(os.urandom(4096), 1)\n"
        "  check_case(_Sub(os.urandom(4096)), 0)\n"
        "  print('POST_GATE_BYPASS_OK', flush=True)\n"
        "atexit.register(verify_post_gate_bypass)\n"
        "from intrinsic.platform.pubsub.python import pubsub\n"
        "ps = pubsub.PubSub()\n"
        "kv = ps.key_value_store('kvstore_shutdown_test')\n"
        "kv_holder.append(kv)\n"
        "payload = os.urandom(256 * 1024)\n"
        "def spam():\n"
        "  for i in range(50):\n"
        "    kv.set_raw(f'k/{i}', payload)\n"
        "threads = [threading.Thread(target=spam) for _ in range(2)]\n"
        "for t in threads:\n"
        "  t.start()\n"
        "for i in range(20):\n"
        "  kv.set_raw(f'main/{i}', payload)\n"
        "for t in threads:\n"
        "  t.join()\n"
    )
    env = {**os.environ, "PYTHONPATH": os.pathsep.join(sys.path)}
    result = subprocess.run(
        [sys.executable, "-c", script],
        check=False,
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        env=env,
        timeout=30,
    )
    diag = f"stdout={result.stdout!r}\nstderr={result.stderr!r}"
    self.assertEqual(result.returncode, 0, msg=diag)
    self.assertEqual(result.stdout.strip(), "POST_GATE_BYPASS_OK", msg=diag)
    self.assertNotIn("Error in atexit", result.stderr, msg=diag)

  def test_set_raw_releases_bytearray_export_on_success(self):
    with self._open_raw_kvstore() as kvstore:
      # Resizing a bytearray raises BufferError if PyBuffer_Release was missed.
      ba = bytearray(b"abcdef")
      kvstore.set_raw("valid/ba", ba)
      ba.extend(b"gh")
      ba.clear()

  def test_set_raw_releases_bytearray_export_on_error(self):
    with self._open_raw_kvstore() as kvstore:
      err_ba = bytearray(b"abcdef")
      with self.assertRaisesRegex(RuntimeError, "INVALID_ARGUMENT:"):
        kvstore.set_raw("", err_ba)
      err_ba.clear()

  def test_set_raw_releases_contiguous_memoryview_export(self):
    with self._open_raw_kvstore() as kvstore:
      contig_backing = bytearray(b"abcd")
      with memoryview(contig_backing) as contig_mv:
        self.assertTrue(contig_mv.c_contiguous)
        kvstore.set_raw("valid/mv_contig", contig_mv)
      contig_backing.clear()

  def test_set_raw_releases_strided_memoryview_export(self):
    with self._open_raw_kvstore() as kvstore:
      strided_backing = bytearray(b"a0b1c2d3")
      with memoryview(strided_backing)[::2] as strided_mv:
        self.assertFalse(strided_mv.c_contiguous)
        kvstore.set_raw("valid/mv_strided", strided_mv)
      strided_backing.clear()

  def test_set_raw_with_verification_releases_gil(self):
    with self._open_raw_kvstore() as kvstore:
      opts = pubsub.SetWithVerificationOptions()
      opts.timeout = 0.5

      def blocking_raw_write() -> None:
        with self.assertRaisesRegex(
            RuntimeError, "Timeout waiting for verification"
        ):
          kvstore.set_raw_with_verification("valid/blocking", b"raw", opts)

      self._assert_releases_gil(blocking_raw_write)

  def _assert_readonly_byte_buffer(
      self, raw_buf: pubsub.RawBuffer, expected: bytes
  ) -> None:
    self.assertIsInstance(raw_buf, pubsub.RawBuffer)
    self.assertEqual(len(raw_buf), len(expected))
    self.assertEqual(bytes(raw_buf), expected)
    self.assertEqual(raw_buf.tobytes(), expected)
    with memoryview(raw_buf) as mv:
      self.assertTrue(mv.readonly)
      self.assertEqual(mv.format, "B")
      self.assertEqual(mv.itemsize, 1)
      self.assertEqual(mv.ndim, 1)
      self.assertEqual(mv.shape, (len(expected),))
      self.assertEqual(mv.strides, (1,))
      self.assertEqual(bytes(mv), expected)

  def test_get_raw_buffer_exposes_readonly_zero_copy_view_and_round_trips(self):
    store = fake_kvstore.FakeKeyValueStore()
    payload = b"\x00\x01\x02raw_zero_copy\xfe\xff"
    store.set_raw("cam0/frame", payload)

    raw_buf = store.get_raw_buffer("cam0/frame", timeout=1.0)
    self._assert_readonly_byte_buffer(raw_buf, payload)

    # Round-trip RawBuffer back into set_raw via the PEP 3118 buffer protocol.
    store.set_raw("cam0/copy", raw_buf)
    self.assertEqual(store.get_raw("cam0/copy"), payload)

    with memoryview(raw_buf) as mv:
      with self.assertRaises(TypeError):
        mv[0] = 0xAA
    with self.assertRaises(TypeError):
      ctypes.c_char.from_buffer(raw_buf)

    arr = np.frombuffer(raw_buf, dtype=np.uint8)
    arr2 = np.frombuffer(raw_buf, dtype=np.uint8)
    self.assertFalse(arr.flags.writeable)
    self.assertEqual(arr.ctypes.data, arr2.ctypes.data)
    with self.assertRaises(ValueError):
      arr[0] = 0xAA

  def test_get_raw_buffer_numpy_slice_keeps_buffer_alive(self):
    store = fake_kvstore.FakeKeyValueStore()
    payload = b"\x00\x01\x02raw_zero_copy\xfe\xff"
    store.set_raw("cam0/frame", payload)

    raw_buf = store.get_raw_buffer("cam0/frame", timeout=1.0)
    arr_slice = np.frombuffer(raw_buf, dtype=np.uint8)[3:-2]

    # Drop both the store entry and Python RawBuffer reference; the NumPy slice
    # must keep both the RawBuffer and underlying ImmutableBuffer alive.
    raw_ref = weakref.ref(raw_buf)
    store.delete("cam0/frame")
    del raw_buf
    gc.collect()
    self.assertIsNotNone(raw_ref())
    self.assertEqual(arr_slice.tobytes(), payload[3:-2])

    del arr_slice
    gc.collect()
    self.assertIsNone(raw_ref())

  def test_get_raw_buffer_empty_payload(self):
    store = fake_kvstore.FakeKeyValueStore()
    store.set_raw("cam0/empty", b"")

    empty_buf = store.get_raw_buffer("cam0/empty")
    self._assert_readonly_byte_buffer(empty_buf, b"")

    empty_arr = np.frombuffer(empty_buf, dtype=np.uint8)
    self.assertFalse(empty_arr.flags.writeable)
    self.assertEqual(empty_arr.shape, (0,))
    self.assertNotEqual(empty_arr.ctypes.data, 0)
    self.assertEqual(empty_arr.tobytes(), b"")

    empty_ref = weakref.ref(empty_buf)
    del empty_buf
    gc.collect()
    self.assertIsNotNone(empty_ref())
    del empty_arr
    gc.collect()
    self.assertIsNone(empty_ref())

  def test_get_raw_buffer_rejects_protobuf_entry(self):
    store = fake_kvstore.FakeKeyValueStore()
    store.set("cam0/proto", wrappers_pb2.StringValue(value="meta"))
    with self.assertRaisesRegex(
        RuntimeError,
        "INVALID_ARGUMENT:.*stores a Protobuf message, not raw bytes",
    ):
      store.get_raw_buffer("cam0/proto")

  def test_heap_buffer_pool_defaults_and_stats_value_semantics(self):
    pool = pubsub.HeapBufferPool()
    self.assertEqual(pool.max_cached_bytes, 256 * 1024 * 1024)
    self.assertEqual(pool.min_pooled_bytes, 4 * 1024 * 1024)
    self.assertEqual(pool.max_block_bytes, 256 * 1024 * 1024)
    self.assertEqual(pool.idle_ttl, 30.0)
    self.assertIn("HeapBufferPool(", repr(pool))

    stats = pool.stats()
    self.assertFalse(stats.bypassed)
    self.assertEqual(stats.cached_bytes, 0)
    self.assertEqual(stats.cached_blocks, 0)
    self.assertEqual(stats.cache_hits, 0)
    self.assertEqual(stats.cache_misses, 0)
    self.assertEqual(stats.uncached_allocations, 0)
    self.assertEqual(stats, pool.stats())
    self.assertNotEqual(
        stats, pubsub.HeapBufferPool(max_cached_bytes=0).stats()
    )
    self.assertNotEqual(stats, "not_stats")
    self.assertIn("HeapBufferPoolStats(", repr(stats))

  def test_heap_buffer_pool_equality_and_hash(self):
    original_default = pubsub.get_default_heap_buffer_pool()
    self.addCleanup(pubsub.set_default_heap_buffer_pool, original_default)
    pool = _make_test_pool()
    other_pool = _make_test_pool()
    pubsub.set_default_heap_buffer_pool(pool)
    fetched = pubsub.get_default_heap_buffer_pool()

    self.assertEqual(pool, pool)
    self.assertEqual(fetched, pool)
    self.assertEqual(fetched, pubsub.get_default_heap_buffer_pool())
    self.assertEqual(hash(fetched), hash(pool))
    self.assertNotEqual(pool, other_pool)
    self.assertNotEqual(pool, "not_a_pool")

  def test_heap_buffer_pool_infinite_idle_ttl(self):
    inf_pool = pubsub.HeapBufferPool(idle_ttl=float("inf"))
    self.assertEqual(inf_pool.idle_ttl, float("inf"))
    self.assertFalse(inf_pool.stats().bypassed)

  def test_heap_buffer_pool_clamps_sub_tick_positive_idle_ttl(self):
    pool = pubsub.HeapBufferPool(idle_ttl=1e-10)
    self.assertFalse(pool.stats().bypassed)
    self.assertAlmostEqual(pool.idle_ttl, 1e-9)

  def test_heap_buffer_pool_rejects_positional_constructor_args(self):
    with self.assertRaises(TypeError):
      pubsub.HeapBufferPool(512 * 1024)  # pylint: disable=too-many-function-args

  @parameterized.named_parameters(
      ("zero_max_cached_bytes", {"max_cached_bytes": 0}),
      ("zero_max_block_bytes", {"max_block_bytes": 0}),
      ("zero_idle_ttl", {"idle_ttl": 0.0}),
      (
          "min_pooled_exceeds_max_cached",
          {
              "max_cached_bytes": 1024 * 1024,
              "min_pooled_bytes": 4 * 1024 * 1024,
          },
      ),
  )
  def test_heap_buffer_pool_bypassed_configs(self, kwargs):
    self.assertTrue(pubsub.HeapBufferPool(**kwargs).stats().bypassed)

  @parameterized.named_parameters(*_invalid_size_arg_cases())
  def test_heap_buffer_pool_rejects_invalid_size_arg(
      self, kwarg, value, exc_type, pattern
  ):
    with self.assertRaisesRegex(exc_type, pattern):
      pubsub.HeapBufferPool(**{kwarg: value})

  @parameterized.named_parameters(
      (
          "negative",
          -0.1,
          ValueError,
          r"^idle_ttl must be zero, positive, or float\('inf'\)$",
      ),
      (
          "nan",
          float("nan"),
          ValueError,
          r"^idle_ttl must be zero, positive, or float\('inf'\)$",
      ),
      (
          "neg_inf",
          float("-inf"),
          ValueError,
          r"^idle_ttl must be zero, positive, or float\('inf'\)$",
      ),
      (
          "bool",
          True,
          TypeError,
          r"^idle_ttl must be a float or int, not bool$",
      ),
      ("str", "30", TypeError, r"must be real number"),
  )
  def test_heap_buffer_pool_rejects_invalid_idle_ttl(
      self, value, exc_type, pattern
  ):
    with self.assertRaisesRegex(exc_type, pattern):
      pubsub.HeapBufferPool(idle_ttl=value)

  def test_heap_buffer_pool_reuses_released_block_on_verified_write(self):
    pool = _make_test_pool()
    store = fake_kvstore.FakeKeyValueStore()
    arr = np.full(64 * 1024, 0x5A, dtype=np.uint8)

    store.set_raw("cam0/a", arr, buffer_pool=pool)
    s1 = pool.stats()
    self.assertFalse(s1.bypassed)
    self.assertEqual(s1.cache_misses, 1)
    self.assertEqual(s1.cache_hits, 0)

    store.delete("cam0/a")
    s2 = pool.stats()
    self.assertEqual(s2.cached_blocks, 1)
    self.assertGreaterEqual(s2.cached_bytes, len(arr))

    opts = pubsub.SetWithVerificationOptions()
    opts.timeout = 1.0
    store.set_raw_with_verification("cam0/b", arr, opts, buffer_pool=pool)
    s3 = pool.stats()
    self.assertEqual(s3.cache_hits, 1)
    self.assertEqual(s3.cached_blocks, 0)

  def test_heap_buffer_pool_allocates_from_pool_for_strided_write(self):
    pool = _make_test_pool()
    store = fake_kvstore.FakeKeyValueStore()
    expected = bytes(np.full(64 * 1024, 0x5A, dtype=np.uint8))
    strided_backing = bytearray(128 * 1024)
    strided_backing[::2] = expected

    with memoryview(strided_backing)[::2] as strided_view:
      self.assertFalse(strided_view.c_contiguous)
      store.set_raw("cam0/strided", strided_view, buffer_pool=pool)
    self.assertEqual(pool.stats().cache_misses, 1)
    self.assertEqual(store.get_raw("cam0/strided", buffer_pool=pool), expected)

  def test_heap_buffer_pool_reuses_256b_aligned_address_for_get_raw_buffer(
      self,
  ):
    pool = _make_test_pool()
    store = fake_kvstore.FakeKeyValueStore()
    expected = bytes(np.full(64 * 1024, 0x5A, dtype=np.uint8))
    store.set_raw("cam0/b", expected)

    buf1 = store.get_raw_buffer("cam0/b", timeout=1.0, buffer_pool=pool)
    addr1 = np.frombuffer(buf1, dtype=np.uint8).ctypes.data
    self.assertEqual(addr1 % 256, 0)
    self.assertEqual(bytes(buf1), expected)
    del buf1
    gc.collect()
    self.assertEqual(pool.stats().cached_blocks, 1)

    buf2 = store.get_raw_buffer("cam0/b", timeout=1.0, buffer_pool=pool)
    addr2 = np.frombuffer(buf2, dtype=np.uint8).ctypes.data
    self.assertEqual(addr2, addr1)
    self.assertEqual(pool.stats().cache_hits, 1)

  def test_heap_buffer_pool_exact_bytes_write_is_zero_copy(self):
    zero_copy_pool = _make_test_pool()
    store = fake_kvstore.FakeKeyValueStore()
    expected = bytes(np.full(64 * 1024, 0x5A, dtype=np.uint8))

    store.set_raw("cam0/from_bytes", expected, buffer_pool=zero_copy_pool)
    zc_stats = zero_copy_pool.stats()
    self.assertEqual(zc_stats.cache_hits, 0)
    self.assertEqual(zc_stats.cache_misses, 0)
    self.assertEqual(zc_stats.uncached_allocations, 0)

  def test_heap_buffer_pool_get_raw_reuses_and_returns_temporary_buffer(self):
    pool = _make_test_pool()
    store = fake_kvstore.FakeKeyValueStore()
    expected = bytes(np.full(64 * 1024, 0x5A, dtype=np.uint8))
    store.set_raw("cam0/b", expected)

    self.assertEqual(store.get_raw("cam0/b", buffer_pool=pool), expected)
    self.assertEqual(pool.stats().cache_misses, 1)
    self.assertEqual(pool.stats().cached_blocks, 1)

    self.assertEqual(store.get_raw("cam0/b", buffer_pool=pool), expected)
    self.assertEqual(pool.stats().cache_hits, 1)
    self.assertEqual(pool.stats().cached_blocks, 1)

  def test_heap_buffer_pool_small_payload_bypasses_buckets(self):
    pool = _make_test_pool()
    store = fake_kvstore.FakeKeyValueStore()
    small = np.full(1024, 0x11, dtype=np.uint8)

    store.set_raw("cam0/small", small, buffer_pool=pool)
    self.assertEqual(pool.stats().uncached_allocations, 1)
    self.assertEqual(_total_pool_allocs(pool), 0)

  def test_heap_buffer_pool_trim_all_evicts_cached_blocks(self):
    pool = _make_test_pool()
    store = fake_kvstore.FakeKeyValueStore()
    payload = b"\x5a" * (64 * 1024)
    store.set_raw("cam0/frame", payload)
    buf = store.get_raw_buffer("cam0/frame", buffer_pool=pool)
    del buf
    gc.collect()
    self.assertEqual(pool.stats().cached_blocks, 1)

    freed = pool.trim_all()
    self.assertGreaterEqual(freed, len(payload))
    self.assertEqual(pool.stats().cached_bytes, 0)
    self.assertEqual(pool.stats().cached_blocks, 0)

  def test_heap_buffer_pool_enforces_max_cached_bytes_cap(self):
    pool = _make_test_pool(
        max_cached_bytes=128 * 1024,
        min_pooled_bytes=64 * 1024,
        max_block_bytes=128 * 1024,
        idle_ttl=30.0,
    )
    store = fake_kvstore.FakeKeyValueStore()
    store.set_raw("cam0/frame", b"\x3c" * (64 * 1024))

    held = [
        store.get_raw_buffer("cam0/frame", buffer_pool=pool) for _ in range(3)
    ]
    del held
    gc.collect()
    stats = pool.stats()
    self.assertFalse(stats.bypassed)
    self.assertEqual(stats.cache_misses, 3)
    self.assertEqual(stats.cached_blocks, 2)
    self.assertEqual(stats.cached_bytes, 128 * 1024)

  def test_heap_buffer_pool_reclaims_expired_blocks_in_background(self):
    pool = _make_test_pool(
        max_cached_bytes=128 * 1024,
        min_pooled_bytes=64 * 1024,
        max_block_bytes=128 * 1024,
        idle_ttl=0.05,
    )
    store = fake_kvstore.FakeKeyValueStore()
    store.set_raw("cam0/frame", b"\x3c" * (64 * 1024))

    held = [
        store.get_raw_buffer("cam0/frame", buffer_pool=pool) for _ in range(3)
    ]
    del held
    gc.collect()
    stats = pool.stats()
    self.assertFalse(stats.bypassed)
    self.assertEqual(stats.cache_misses, 3)
    self.assertLessEqual(stats.cached_bytes, 128 * 1024)

    deadline = time.monotonic() + 5.0
    while pool.stats().cached_bytes > 0 and time.monotonic() < deadline:
      time.sleep(0.02)
    self.assertEqual(pool.stats().cached_bytes, 0)
    self.assertEqual(pool.stats().cached_blocks, 0)
    self.assertEqual(pool.trim_idle(), 0)

  def test_heap_buffer_pool_trim_idle_retains_unexpired_block(self):
    pool = _make_test_pool(
        max_cached_bytes=128 * 1024,
        min_pooled_bytes=64 * 1024,
        max_block_bytes=128 * 1024,
        idle_ttl=30.0,
    )
    store = fake_kvstore.FakeKeyValueStore()
    store.set_raw("cam0/frame", b"\x3c" * (64 * 1024))
    buf = store.get_raw_buffer("cam0/frame", buffer_pool=pool)
    del buf
    gc.collect()

    self.assertEqual(pool.stats().cached_blocks, 1)
    self.assertEqual(pool.trim_idle(), 0)
    self.assertEqual(pool.stats().cached_blocks, 1)

  def test_raw_buffer_view_outlives_pool_and_default_replacement(self):
    original_default = pubsub.get_default_heap_buffer_pool()
    try:
      custom_pool = _make_test_pool(max_cached_bytes=256 * 1024)
      pubsub.set_default_heap_buffer_pool(custom_pool)
      store = fake_kvstore.FakeKeyValueStore()
      payload = bytes(np.arange(64 * 1024, dtype=np.uint8))
      store.set_raw("cam0/frame", payload)

      raw_buf = store.get_raw_buffer("cam0/frame")
      arr_slice = np.frombuffer(raw_buf, dtype=np.uint8)[17:-29]
      self.assertEqual(custom_pool.stats().cache_misses, 1)

      # Replace the default pool and drop every reference to custom_pool,
      # store, and raw_buf while arr_slice remains live.
      pubsub.set_default_heap_buffer_pool(original_default)
      pool_ref = weakref.ref(custom_pool)
      del custom_pool, store, raw_buf
      gc.collect()
      self.assertIsNone(pool_ref())
      self.assertEqual(arr_slice.tobytes(), payload[17:-29])
      del arr_slice
      gc.collect()
    finally:
      pubsub.set_default_heap_buffer_pool(original_default)

  def test_heap_buffer_pool_default_and_per_call_routing(self):
    original_default = pubsub.get_default_heap_buffer_pool()
    self.addCleanup(pubsub.set_default_heap_buffer_pool, original_default)
    default_pool = _make_test_pool()
    call_pool = _make_test_pool()
    pubsub.set_default_heap_buffer_pool(default_pool)

    store = fake_kvstore.FakeKeyValueStore()
    arr = np.full(64 * 1024, 0x22, dtype=np.uint8)
    opts = pubsub.SetWithVerificationOptions()
    opts.timeout = 1.0

    store.set_raw("k/0", arr)
    self.assertEqual(_total_pool_allocs(default_pool), 1)
    self.assertEqual(_total_pool_allocs(call_pool), 0)

    store.set_raw_with_verification("k/0v", arr, opts)
    self.assertEqual(_total_pool_allocs(default_pool), 2)
    self.assertEqual(_total_pool_allocs(call_pool), 0)

    self.assertEqual(len(store.get_raw("k/0")), len(arr))
    self.assertEqual(_total_pool_allocs(default_pool), 3)
    self.assertEqual(_total_pool_allocs(call_pool), 0)

    default_buf = store.get_raw_buffer("k/0")
    self.assertEqual(len(default_buf), len(arr))
    del default_buf
    self.assertEqual(_total_pool_allocs(default_pool), 4)
    self.assertEqual(_total_pool_allocs(call_pool), 0)

    store.set_raw("k/1", arr, buffer_pool=call_pool)
    self.assertEqual(_total_pool_allocs(call_pool), 1)
    self.assertEqual(_total_pool_allocs(default_pool), 4)

    store.set_raw_with_verification("k/1v", arr, opts, buffer_pool=call_pool)
    self.assertEqual(_total_pool_allocs(call_pool), 2)
    self.assertEqual(_total_pool_allocs(default_pool), 4)

    self.assertEqual(len(store.get_raw("k/1", buffer_pool=call_pool)), len(arr))
    self.assertEqual(_total_pool_allocs(call_pool), 3)
    self.assertEqual(_total_pool_allocs(default_pool), 4)

    call_buf = store.get_raw_buffer("k/1", buffer_pool=call_pool)
    self.assertEqual(len(call_buf), len(arr))
    del call_buf
    self.assertEqual(_total_pool_allocs(call_pool), 4)
    self.assertEqual(_total_pool_allocs(default_pool), 4)

  @parameterized.named_parameters(
      ("set_raw", "set_raw"),
      ("set_raw_with_verification", "set_raw_with_verification"),
      ("get_raw", "get_raw"),
      ("get_raw_buffer", "get_raw_buffer"),
  )
  def test_heap_buffer_pool_rejects_positional_arg(self, method_name):
    store = fake_kvstore.FakeKeyValueStore()
    arr = np.full(64 * 1024, 0x22, dtype=np.uint8)
    opts = pubsub.SetWithVerificationOptions()
    opts.timeout = 1.0
    call_pool = _make_test_pool()
    positional_args = {
        "set_raw": ("k/bad", arr, call_pool),
        "set_raw_with_verification": ("k/bad", arr, opts, call_pool),
        "get_raw": ("k/bad", 1.0, call_pool),
        "get_raw_buffer": ("k/bad", 1.0, call_pool),
    }[method_name]
    with self.assertRaises(TypeError):
      getattr(store, method_name)(*positional_args)

  def test_heap_buffer_pool_rejects_invalid_buffer_pool_type(self):
    store = fake_kvstore.FakeKeyValueStore()
    arr = np.full(64 * 1024, 0x22, dtype=np.uint8)
    with self.assertRaises(TypeError):
      store.set_raw("k/bad", arr, buffer_pool="not_a_pool")

  def test_set_default_heap_buffer_pool_rejects_none(self):
    with self.assertRaises(TypeError):
      pubsub.set_default_heap_buffer_pool(None)

  def test_heap_buffer_pool_multithreaded_concurrent_access(self):
    pool = _make_test_pool()
    store = fake_kvstore.FakeKeyValueStore()
    errors: list[BaseException] = []
    errors_lock = threading.Lock()

    def worker(tid: int) -> None:
      try:
        arr = np.full(64 * 1024, tid + 1, dtype=np.uint8)
        expected = arr.tobytes()
        for step in range(25):
          key = f"t{tid}/k"
          store.set_raw(key, arr, buffer_pool=pool)
          buf = store.get_raw_buffer(key, timeout=1.0, buffer_pool=pool)
          if step % 5 == 0:
            self.assertEqual(bytes(buf), expected)
          del buf
      except BaseException as exc:  # pylint: disable=broad-exception-caught
        with errors_lock:
          errors.append(exc)

    threads = [threading.Thread(target=worker, args=(i,)) for i in range(4)]
    for t in threads:
      t.start()
    for t in threads:
      t.join(timeout=15)
      self.assertFalse(t.is_alive())
    self.assertEmpty(errors)
    self.assertGreater(pool.stats().cache_hits, 0)

  def test_default_heap_buffer_pool_clean_exit_and_post_atexit_fallback(self):
    # Register a LIFO atexit callback *before* importing pubsub so it runs
    # *after* pubsub's own atexit shutdown hook, verifying clean background
    # sleeper teardown and post-shutdown heap fallback.
    script = (
        "import atexit, gc, numpy as np\n"
        "holders = []\n"
        "def verify_post_shutdown():\n"
        "  ps_mod, store, live_slice, expected = holders\n"
        "  assert live_slice.tobytes() == expected\n"
        "  assert ps_mod.get_default_heap_buffer_pool().stats().bypassed\n"
        "  ps_mod.set_default_heap_buffer_pool(\n"
        "      ps_mod.HeapBufferPool(\n"
        "          max_cached_bytes=256 * 1024,\n"
        "          min_pooled_bytes=64 * 1024,\n"
        "          max_block_bytes=256 * 1024,\n"
        "      )\n"
        "  )\n"
        "  assert ps_mod.get_default_heap_buffer_pool().stats().bypassed\n"
        "  arr = np.full(64 * 1024, 0x44, dtype=np.uint8)\n"
        "  store.set_raw('late/k', arr)\n"
        "  late_buf = store.get_raw_buffer('late/k')\n"
        "  assert bytes(late_buf) == arr.tobytes()\n"
        "  print('POOL_SHUTDOWN_OK', flush=True)\n"
        "atexit.register(verify_post_shutdown)\n"
        "from intrinsic.platform.pubsub.python import pubsub\n"
        "from intrinsic.platform.pubsub.python import fake_kvstore\n"
        "pool = pubsub.HeapBufferPool(\n"
        "    max_cached_bytes=512 * 1024,\n"
        "    min_pooled_bytes=64 * 1024,\n"
        "    max_block_bytes=256 * 1024,\n"
        "    idle_ttl=30.0,\n"
        ")\n"
        "pubsub.set_default_heap_buffer_pool(pool)\n"
        "store = fake_kvstore.FakeKeyValueStore()\n"
        "arr = np.full(64 * 1024, 0x33, dtype=np.uint8)\n"
        "store.set_raw('early/k', arr)\n"
        "rb1 = store.get_raw_buffer('early/k')\n"
        "del rb1\n"
        "gc.collect()\n"
        "assert pool.stats().cached_blocks == 1\n"
        "rb2 = store.get_raw_buffer('early/k')\n"
        "live_slice = np.frombuffer(rb2, dtype=np.uint8)[8:-8]\n"
        "del rb2, pool\n"
        "gc.collect()\n"
        "holders.extend([pubsub, store, live_slice, arr.tobytes()[8:-8]])\n"
    )
    env = {**os.environ, "PYTHONPATH": os.pathsep.join(sys.path)}
    result = subprocess.run(
        [sys.executable, "-c", script],
        check=False,
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        env=env,
        timeout=30,
    )
    diag = f"stdout={result.stdout!r}\nstderr={result.stderr!r}"
    self.assertEqual(result.returncode, 0, msg=diag)
    self.assertEqual(result.stdout.strip(), "POOL_SHUTDOWN_OK", msg=diag)
    self.assertNotIn("Error in atexit", result.stderr, msg=diag)

  def test_set_raw_shares_exact_raw_buffer_zero_copy(self):
    read_pool = _make_test_pool()
    write_pool = _make_test_pool()
    store = fake_kvstore.FakeKeyValueStore()
    expected = bytes(np.full(64 * 1024, 0x6D, dtype=np.uint8))
    store.set_raw("cam0/src", expected)

    raw_buf = store.get_raw_buffer("cam0/src", buffer_pool=read_pool)
    self.assertEqual(read_pool.stats().cache_misses, 1)

    # Forwarding an exact pubsub.RawBuffer shares its ImmutableBuffer zero-copy
    # without allocating from write_pool.
    store.set_raw("cam0/dst", raw_buf, buffer_pool=write_pool)
    opts = pubsub.SetWithVerificationOptions()
    opts.timeout = 1.0
    store.set_raw_with_verification(
        "cam0/dst_verified", raw_buf, opts, buffer_pool=write_pool
    )
    ws = write_pool.stats()
    self.assertEqual(ws.cache_hits, 0)
    self.assertEqual(ws.cache_misses, 0)
    self.assertEqual(ws.uncached_allocations, 0)
    self.assertEqual(store.get_raw("cam0/dst"), expected)
    self.assertEqual(store.get_raw("cam0/dst_verified"), expected)

    # The pooled block stays checked out while forwarded keys retain refs, and
    # returns to read_pool once the last ref drops.
    del raw_buf
    gc.collect()
    self.assertEqual(read_pool.stats().cached_blocks, 0)
    store.delete("cam0/dst")
    self.assertEqual(read_pool.stats().cached_blocks, 0)
    store.delete("cam0/dst_verified")
    self.assertEqual(read_pool.stats().cached_blocks, 1)


class PubSubHeapBufferPoolScopingTest(absltest.TestCase):
  """Tests PubSub/store/call HeapBufferPool scoping on a shared Zenoh session."""

  _ps: pubsub.PubSub

  @classmethod
  def setUpClass(cls):
    super().setUpClass()
    cls._ps = pubsub.PubSub()

  @classmethod
  def tearDownClass(cls):
    try:
      del cls._ps
      gc.collect()
      pubsub.PubSub.destroy_session_when_unused()
    finally:
      super().tearDownClass()

  def setUp(self):
    super().setUp()
    original_default = pubsub.get_default_heap_buffer_pool()
    self._default_pool = _make_test_pool()
    self._arr = np.full(64 * 1024, 0x22, dtype=np.uint8)
    pubsub.set_default_heap_buffer_pool(self._default_pool)
    self._ps.heap_buffer_pool = None
    self.addCleanup(setattr, self._ps, "heap_buffer_pool", None)
    self.addCleanup(pubsub.set_default_heap_buffer_pool, original_default)

  def test_unbound_store_uses_default_pool(self):
    self.assertIsNone(self._ps.heap_buffer_pool)
    kv_default = self._ps.key_value_store("pool_prec_default")
    kv_default.set_raw("k/0", self._arr)
    self.assertEqual(_total_pool_allocs(self._default_pool), 1)

  def test_new_stores_inherit_pubsub_heap_buffer_pool(self):
    pubsub_pool = _make_test_pool()
    self._ps.heap_buffer_pool = pubsub_pool
    self.assertEqual(self._ps.heap_buffer_pool, pubsub_pool)
    self.assertEqual(hash(self._ps.heap_buffer_pool), hash(pubsub_pool))
    self.assertEqual(self._ps.heap_buffer_pool.max_cached_bytes, 512 * 1024)

    kv_ps = self._ps.key_value_store("pool_prec_inherited")
    kv_repl = self._ps.replication_key_value_store()
    kv_ps.set_raw("k/1", self._arr)
    kv_repl.set_raw("k/inherited_repl", self._arr)
    self.assertEqual(_total_pool_allocs(pubsub_pool), 2)
    self.assertEqual(_total_pool_allocs(self._default_pool), 0)

  def test_existing_unbound_store_keeps_default_pool_after_setting_property(
      self,
  ):
    pubsub_pool = _make_test_pool()
    kv_default = self._ps.key_value_store("pool_prec_snap_default")

    self._ps.heap_buffer_pool = pubsub_pool
    kv_default.set_raw("k/after_set", self._arr)
    self.assertEqual(_total_pool_allocs(self._default_pool), 1)
    self.assertEqual(_total_pool_allocs(pubsub_pool), 0)

  def test_existing_inherited_stores_keep_pubsub_pool_after_clearing_property(
      self,
  ):
    pubsub_pool = _make_test_pool()
    self._ps.heap_buffer_pool = pubsub_pool
    kv_ps = self._ps.key_value_store("pool_prec_snap_ps")
    kv_repl = self._ps.replication_key_value_store()

    self._ps.heap_buffer_pool = None
    kv_ps.set_raw("k/after_clear", self._arr)
    kv_repl.set_raw("k/snap_repl_after_clear", self._arr)
    self.assertEqual(_total_pool_allocs(pubsub_pool), 2)
    self.assertEqual(_total_pool_allocs(self._default_pool), 0)

  def test_concurrent_stores_route_independently_by_handle(self):
    pool_a = _make_test_pool()
    pool_b = _make_test_pool()
    kv_unbound = self._ps.key_value_store("pool_prec_conc_unbound")
    kv_a = self._ps.key_value_store("pool_prec_conc_a", buffer_pool=pool_a)
    kv_b = self._ps.key_value_store("pool_prec_conc_b", buffer_pool=pool_b)

    kv_a.set_raw("k/a", self._arr)
    kv_b.set_raw("k/b", self._arr)
    kv_unbound.set_raw("k/default", self._arr)

    self.assertEqual(_total_pool_allocs(pool_a), 1)
    self.assertEqual(_total_pool_allocs(pool_b), 1)
    self.assertEqual(_total_pool_allocs(self._default_pool), 1)

  def test_store_buffer_pool_overrides_pubsub_pool(self):
    pubsub_pool = _make_test_pool()
    store_pool = _make_test_pool()
    self._ps.heap_buffer_pool = pubsub_pool

    kv_store_bound = self._ps.key_value_store(
        "pool_prec_store_override", buffer_pool=store_pool
    )
    kv_store_bound.set_raw("k/2", self._arr)
    self.assertEqual(_total_pool_allocs(store_pool), 1)
    self.assertEqual(_total_pool_allocs(pubsub_pool), 0)

  def test_replication_store_buffer_pool_overrides_pubsub_pool(self):
    pubsub_pool = _make_test_pool()
    store_pool = _make_test_pool()
    self._ps.heap_buffer_pool = pubsub_pool

    kv_repl_bound = self._ps.replication_key_value_store(buffer_pool=store_pool)
    kv_repl_bound.set_raw("k/repl_override", self._arr)
    self.assertEqual(_total_pool_allocs(store_pool), 1)
    self.assertEqual(_total_pool_allocs(pubsub_pool), 0)

  def test_call_buffer_pool_overrides_store_pool(self):
    store_pool = _make_test_pool()
    call_pool = _make_test_pool()
    kv_store_bound = self._ps.key_value_store(
        "pool_prec_call_override", buffer_pool=store_pool
    )
    kv_store_bound.set_raw("k/3", self._arr, buffer_pool=call_pool)
    self.assertEqual(_total_pool_allocs(call_pool), 1)
    self.assertEqual(_total_pool_allocs(store_pool), 0)

  def test_clearing_pubsub_heap_buffer_pool_reverts_new_stores_to_default(self):
    pubsub_pool = _make_test_pool()
    self._ps.heap_buffer_pool = pubsub_pool
    self._ps.heap_buffer_pool = None
    self.assertIsNone(self._ps.heap_buffer_pool)

    kv_after_clear = self._ps.key_value_store("pool_prec_after_clear")
    kv_after_clear.set_raw("k/4", self._arr)
    self.assertEqual(_total_pool_allocs(self._default_pool), 1)
    self.assertEqual(_total_pool_allocs(pubsub_pool), 0)

  def test_store_factories_reject_positional_buffer_pool(self):
    store_pool = _make_test_pool()
    with self.assertRaises(TypeError):
      self._ps.key_value_store("pool_prec_pos", store_pool)  # pylint: disable=too-many-function-args
    with self.assertRaises(TypeError):
      self._ps.replication_key_value_store(store_pool)  # pylint: disable=too-many-function-args

  def test_bound_store_pool_drained_at_atexit_and_post_shutdown_fallback(self):
    # Register a LIFO atexit callback *before* importing pubsub so it runs
    # *after* pubsub's own atexit shutdown hook, verifying that store-bound
    # pools are drained cleanly even when a store handle stays pinned, and that
    # post-shutdown writes/new stores fall back to the host heap allocator.
    script = (
        "import atexit, gc, numpy as np\nholders = []\ndef"
        " verify_post_shutdown():\n  ps_mod, ps, kv_bound, bound_pool ="
        " holders\n  arr = np.full(64 * 1024, 0x55, dtype=np.uint8)\n "
        " kv_bound.set_raw('late/existing', arr)\n  late_kv ="
        " ps.key_value_store('late_bound', buffer_pool=bound_pool)\n "
        " late_kv.set_raw('late/new', arr)\n  stats = bound_pool.stats()\n "
        " assert stats.cache_misses + stats.cache_hits == 1, stats\n "
        " holders.clear()\n  del late_kv, kv_bound, bound_pool, ps\n "
        " gc.collect()\n  ps_mod.PubSub.destroy_session_when_unused()\n "
        " print('BOUND_SHUTDOWN_OK',"
        " flush=True)\natexit.register(verify_post_shutdown)\nfrom"
        " intrinsic.platform.pubsub.python import pubsub\nps ="
        " pubsub.PubSub()\nbound_pool = pubsub.HeapBufferPool(\n   "
        " max_cached_bytes=512 * 1024,\n    min_pooled_bytes=64 * 1024,\n   "
        " max_block_bytes=256 * 1024,\n    idle_ttl=30.0,\n)\nkv_bound ="
        " ps.key_value_store('atexit_bound', buffer_pool=bound_pool)\narr ="
        " np.full(64 * 1024, 0x33, dtype=np.uint8)\nkv_bound.set_raw('early/k',"
        " arr)\nassert bound_pool.stats().cache_misses =="
        " 1\nholders.extend([pubsub, ps, kv_bound, bound_pool])\n"
    )
    env = {**os.environ, "PYTHONPATH": os.pathsep.join(sys.path)}
    result = subprocess.run(
        [sys.executable, "-c", script],
        check=False,
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        env=env,
        timeout=30,
    )
    diag = f"stdout={result.stdout!r}\nstderr={result.stderr!r}"
    self.assertEqual(result.returncode, 0, msg=diag)
    self.assertEqual(result.stdout.strip(), "BOUND_SHUTDOWN_OK", msg=diag)
    self.assertNotIn("Error in atexit", result.stderr, msg=diag)


if __name__ == "__main__":
  absltest.main()
