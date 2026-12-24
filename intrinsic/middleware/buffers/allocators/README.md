<!--
Copyright 2026 Intrinsic Innovation LLC

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    https://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
-->
# Middleware Buffer Allocators

`MutableBuffer` and `ImmutableBuffer` separate *how callers hold and share
bytes* from *where those bytes live*. This directory defines `BufferAllocator`,
the interface that allocates 256-byte-aligned backing memory for new buffers,
`HeapBufferAllocator`, the default stateless heap implementation,
`PooledHeapBufferAllocator`, an opt-in bounded pool for large host buffers, and
`ShmBufferAllocator`, an RAII shared-memory pool backed by a session-scoped
Zenoh POSIX SHM provider.

Separating allocation behind an interface lets factory helpers such as
`AllocateMutableBuffer` and `CopyToImmutableBuffer` default to normal heap
memory today (`HeapBufferAllocator::Instance()`) while allowing pooled heap,
shared memory, or device allocators to plug into the exact same buffer types
without changing caller signatures.

## Why BufferAllocator Is Designed This Way

*   Only trusted in-tree allocators can subclass `BufferAllocator`. Every valid
    buffer depends on an internal reference-counted control block
    (`buffer_internal::BufferControlBlock`) and strict 256-byte alignment.
    Keeping the base constructor private with explicit `friend` declarations
    prevents outside code from subclassing the allocator with unaligned memory
    or broken lifetime hooks.
*   Callers own concrete allocators and pass them by `const BufferAllocator&`
    rather than through heap pointers. Allocators live as stateless singletons
    (such as `HeapBufferAllocator::Instance()`) or long-lived client-,
    service-, or pipeline-scoped members (such as `PooledHeapBufferAllocator`),
    so `~BufferAllocator()` is protected and non-virtual to block accidental
    `delete` calls while keeping stateless allocators trivially destructible.
    Blocking calls only touch the allocator before returning; async or
    callback-based APIs document that callers must keep the allocator alive
    until all callbacks finish, while already-allocated buffers always manage
    their own backing storage and safely outlive the allocator.
*   Factory helpers (`AllocateMutableBuffer`, `CopyToImmutableBuffer`,
    `UnfreezeOrCopy`) delete rvalue `const BufferAllocator&&` overloads so
    passing a temporary pool inline fails to compile instead of creating and
    destroying a fresh pool on every call.
*   Every allocator implementation must be thread-safe so multiple threads can
    call `Allocate(size)` concurrently without external locking.

## How HeapBufferAllocator Works

*   For non-empty requests (`size > 0`), `HeapBufferAllocator::Allocate`
    allocates 256-byte-aligned host memory (`is_shm() == false`) via
    non-throwing aligned `::operator new[]` paired with a matching aligned
    deleter inside a heap-specific `BufferControlBlock` subclass.
*   For zero-byte requests (`size == 0`), it avoids a heap allocation for the
    payload by pointing `data()` at a single shared 256-byte-aligned static byte
    (`kEmptyAlignedByte`), while still creating a control block so the returned
    `MutableBuffer` stays `valid()` and non-null.
*   If either the payload allocation or control-block allocation fails, it
    returns `absl::StatusCode::kResourceExhausted` instead of throwing.

## Files in This Directory

*   `buffer_allocator.h`: Header-only closed abstract base class declaring
    `BufferAllocator::Allocate(size)` (`:buffer_allocator`).
*   `heap_buffer_allocator.h`, `heap_buffer_allocator.cc`: Stateless host heap
    allocator and process-wide `HeapBufferAllocator::Instance()` singleton
    (`:heap_buffer_allocator`).
*   `heap_buffer_allocator_test.cc`: Unit tests covering closed base-class
    traits, 256-byte aligned allocations, and zero-byte sentinel sharing
    (`:heap_buffer_allocator_test`).
*   `pooled_heap_buffer_allocator.{h,cc}`: Opt-in bounded, thread-safe pooled
    host heap allocator (`:pooled_heap_buffer_allocator`) with quarter-octave
    buckets (4 MiB floor, 256 MiB cap), LIFO reuse, oldest-first cap and
    monotonic idle TTL eviction (`TrimIdle()`, `TrimAll()`, and a persistent
    background eviction thread), `Stats` counters, and lazy runtime TCMalloc
    bypass (`TcmallocBypassPolicy::kBypassWhenNotReleasing` bypasses only when
    TCMalloc is active and its background page release rate is 0 bytes/sec).
*   `pooled_heap_buffer_allocator_test.cc`: Unit tests for options, rvalue
    rejection, alignment, LIFO reuse, eviction, monotonic TTL and background
    sleeper shrinking, outliving buffers, TSan/ASan concurrency races, and lazy
    TCMalloc release-rate bypass policies
    (`:pooled_heap_buffer_allocator_test`).
*   `pooled_heap_buffer_allocator_model_test.cc`: Fixed-seed shadow-cache
    stateful model check across 7 option profiles, cross-thread slice handoff
    and live-sleeper concurrency soak, and barriered lazy-init/teardown race
    tests (`:pooled_heap_buffer_allocator_model_test`).
*   `shm_buffer_allocator.{h,cc}`: RAII, fail-fast shared-memory allocator
    (`:shm_buffer_allocator`) backed by a dedicated session-scoped Zenoh POSIX
    SHM provider (`imw_create_shm_provider` / `imw_allocate_shm_buffer` /
    `imw_destroy_shm_provider`). Kept in its own Bazel target so non-SHM
    allocator targets stay independent of `imw_zenoh`.
*   `shm_buffer_allocator_test.cc`: Unit tests covering closed-base and
    non-movable traits, session/option validation, factory helper integration,
    alignment, pool exhaustion, thread-safe concurrent allocation, provider
    reclamation on destruction, and buffers outliving allocator and session
    teardown (`:shm_buffer_allocator_test`).

## Building and Testing

Run the allocator unit tests with:

```bash
bazel test //intrinsic/middleware/buffers/allocators/...
```
