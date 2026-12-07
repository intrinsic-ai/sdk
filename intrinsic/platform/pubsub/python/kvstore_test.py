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

      with self.assertRaisesRegex(Exception, "Error getting a key"):
        store.get_all("invalid?key", err_cb, err_done)
      del err_sentinel, err_cb, err_done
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


if __name__ == "__main__":
  absltest.main()
