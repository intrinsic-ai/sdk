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

// Package kvstore provides the v1 Go client API for Intrinsic's KeyValueStore.
//
// This package is 100% pure Go: callers pass either a live *pubsub.Handle or a
// pure-Go *fakekvstore.Fake into Open without linking CGo into pure-Go code or
// unit tests. Every key accepted or returned by Store is unprefixed.
package kvstore

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"intrinsic/platform/pubsub/golang/internal/kvstorev1"
	v0kvstore "intrinsic/platform/pubsub/golang/kvstore"

	"google.golang.org/protobuf/proto"

	storagelocationpb "intrinsic/platform/pubsub/storage_location_go_proto"

	anypb "google.golang.org/protobuf/types/known/anypb"
)

const (
	// DefaultGetTimeout is applied to reads and dynamic workcell lookups
	// when the caller's context has no deadline.
	DefaultGetTimeout = 10 * time.Second

	// DefaultVerificationTimeout is applied to verified SetProto calls when the
	// caller's context has no deadline.
	DefaultVerificationTimeout = 30 * time.Second
)

var (
	// ErrDeadlineExceeded aliases V0 kvstore.ErrDeadlineExceeded so errors.Is
	// works across mixed V0 and v1 code. Timeout errors also wrap
	// context.DeadlineExceeded.
	ErrDeadlineExceeded = v0kvstore.ErrDeadlineExceeded

	// ErrNotFound aliases V0 kvstore.ErrNotFound.
	ErrNotFound = v0kvstore.ErrNotFound

	// ErrAborted aliases V0 kvstore.ErrAborted.
	ErrAborted = v0kvstore.ErrAborted

	// ErrWrongEncoding aliases V0 kvstore.ErrWrongEncoding.
	ErrWrongEncoding = v0kvstore.ErrWrongEncoding

	// ErrInvalidArgument indicates an invalid key, store target,
	// argument, or Protobuf type mismatch.
	ErrInvalidArgument = kvstorev1.ErrInvalidArgument
)

// Opener is a sealed interface implemented by *pubsub.Handle (production Zenoh)
// and *fakekvstore.Fake (pure-Go unit tests).
type Opener interface {
	kvstorev1.Opener
}

type targetKind int

const (
	targetLocal targetKind = iota
	targetWorkcellReplicated
	targetWorkcellReplicatedExplicit
	targetGlobalReplicated
	targetCustom
	targetStoreName
)

// Target specifies which backing KVStore bucket Open binds to.
// Zero value targets Local(). Construct via Local(), WorkcellReplicated(),
// WorkcellReplicatedFor(), GlobalReplicated(), Custom(), or FromStoreName().
type Target struct {
	kind  targetKind
	value string
}

// Local targets the default workcell-local store ("kv_store").
func Local() Target {
	return Target{kind: targetLocal}
}

// WorkcellReplicated targets the cloud-replicated store for the current
// workcell ("kv_store_repl/<workcell>"), resolving the workcell name in Open.
func WorkcellReplicated() Target {
	return Target{kind: targetWorkcellReplicated}
}

// WorkcellReplicatedFor targets the cloud-replicated store for an explicit
// workcell name ("kv_store_repl/<workcellName>").
func WorkcellReplicatedFor(workcellName string) Target {
	return Target{kind: targetWorkcellReplicatedExplicit, value: workcellName}
}

// GlobalReplicated targets the organization-wide cloud-replicated store
// ("kv_store_repl/global").
func GlobalReplicated() Target {
	return Target{kind: targetGlobalReplicated}
}

// Custom targets a custom configured Zenoh storage prefix (e.g.
// "capture_results"). Built-in and transport-reserved prefixes ("kv_store",
// "kv_store_repl", "in", "interipc_ps") are rejected in Open.
func Custom(prefix string) Target {
	return Target{kind: targetCustom, value: prefix}
}

// FromStoreName parses a runtime StorageLocation.GetStore() string in Open:
//   - "" or "kv_store" -> Local()
//   - "kv_store_repl/global" -> GlobalReplicated()
//   - "kv_store_repl/<cell>" -> WorkcellReplicatedFor(<cell>)
//   - Any other valid prefix -> Custom(<prefix>)
func FromStoreName(storeName string) Target {
	return Target{kind: targetStoreName, value: storeName}
}

type openOptions struct{}

// OpenOption configures Open.
type OpenOption interface {
	applyOpen(*openOptions)
}

// SetOption configures Store.SetProto.
type SetOption interface {
	applySet(*kvstorev1.SetOptions)
}

type setOptionFunc func(*kvstorev1.SetOptions)

func (f setOptionFunc) applySet(o *kvstorev1.SetOptions) {
	f(o)
}

// WithUnverified selects fire-and-forget writes without read-back verification
// (the default behavior when no verification option is passed).
func WithUnverified() SetOption {
	return setOptionFunc(func(o *kvstorev1.SetOptions) {
		o.Verified = false
		o.Mode = kvstorev1.HighConsistency
	})
}

// WithFirstReplyVerification blocks until any Protobuf reply is read back.
// If ctx has no deadline, DefaultVerificationTimeout (30s) is applied.
func WithFirstReplyVerification() SetOption {
	return setOptionFunc(func(o *kvstorev1.SetOptions) {
		o.Verified = true
		o.Mode = kvstorev1.FirstReply
	})
}

// WithHighConsistencyVerification blocks until read-back bytes match the
// written payload and aborts on concurrent conflicting writes.
// If ctx has no deadline, DefaultVerificationTimeout (30s) is applied.
func WithHighConsistencyVerification() SetOption {
	return setOptionFunc(func(o *kvstorev1.SetOptions) {
		o.Verified = true
		o.Mode = kvstorev1.HighConsistency
	})
}

type getOptions struct{}

// GetOption configures Store.GetProto.
type GetOption interface {
	applyGet(*getOptions)
}

type deleteOptions struct{}

// DeleteOption configures Store.Delete.
type DeleteOption interface {
	applyDelete(*deleteOptions)
}

// Store is a thread-safe handle bound to a single KVStore target.
// Store does not own the underlying PubSub lifecycle and therefore has no
// Close() method. All accepted and returned keys are unprefixed.
type Store struct {
	backend kvstorev1.Backend
}

func normalizeContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func withDefaultTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	ctx = normalizeContext(ctx)
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

func isNilOpener(opener Opener) bool {
	if opener == nil {
		return true
	}
	v := reflect.ValueOf(opener)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return v.IsNil()
	default:
		return false
	}
}

func packMessageToAny(key string, value proto.Message) (*anypb.Any, error) {
	if value == nil || !value.ProtoReflect().IsValid() {
		return nil, fmt.Errorf("cannot set nil protobuf value for key %q: %w", key, ErrInvalidArgument)
	}
	if anyVal, ok := value.(*anypb.Any); ok {
		// Backends treat the returned *anypb.Any as read-only (marshaling or
		// cloning before storing), so no defensive clone is needed here.
		return anyVal, nil
	}
	packed, err := anypb.New(value)
	if err != nil {
		return nil, fmt.Errorf("failed to pack value for key %q: %w", key, err)
	}
	return packed, nil
}

func resolveTargetPrefix(ctx context.Context, opener Opener, target Target) (string, error) {
	switch target.kind {
	case targetLocal:
		return localStorePrefix, nil
	case targetGlobalReplicated:
		return replicationStorePrefix + "/" + globalReplicationNamespace, nil
	case targetWorkcellReplicatedExplicit:
		if err := validateWorkcellName(target.value); err != nil {
			return "", err
		}
		return replicationStorePrefix + "/" + target.value, nil
	case targetWorkcellReplicated:
		lookupCtx, cancel := withDefaultTimeout(ctx, DefaultGetTimeout)
		defer cancel()
		name, err := opener.ResolveWorkcellNameV1(lookupCtx)
		if err != nil {
			return "", kvstorev1.NormalizeDeadlineErr(err)
		}
		if err := validateWorkcellName(name); err != nil {
			return "", err
		}
		return replicationStorePrefix + "/" + name, nil
	case targetCustom:
		if err := validateCustomPrefix(target.value); err != nil {
			return "", err
		}
		return target.value, nil
	case targetStoreName:
		return resolveStoreNamePrefix(target.value)
	default:
		return "", fmt.Errorf("unsupported store target kind %d: %w", target.kind, ErrInvalidArgument)
	}
}

// Open binds a Store handle to target using opener (*pubsub.Handle or
// *fakekvstore.Fake). Target validation and dynamic workcell-name lookup
// (bounded by ctx, defaulting to DefaultGetTimeout when ctx has no deadline)
// happen once here.
func Open(ctx context.Context, opener Opener, target Target, opts ...OpenOption) (*Store, error) {
	var options openOptions
	for _, opt := range opts {
		if opt != nil {
			opt.applyOpen(&options)
		}
	}
	ctx = normalizeContext(ctx)
	if isNilOpener(opener) {
		return nil, fmt.Errorf("Open requires a non-nil Opener: %w", ErrInvalidArgument)
	}
	if err := kvstorev1.CheckContext(ctx, "open", ""); err != nil {
		return nil, err
	}
	storePrefix, err := resolveTargetPrefix(ctx, opener, target)
	if err != nil {
		return nil, err
	}
	backend, err := opener.OpenKVStoreV1(ctx, storePrefix)
	if err != nil {
		return nil, kvstorev1.NormalizeDeadlineErr(err)
	}
	return &Store{backend: backend}, nil
}

func (s *Store) ensureOpen() error {
	if s == nil || s.backend == nil {
		return fmt.Errorf("kvstore.Store is nil or uninitialized: %w", ErrInvalidArgument)
	}
	return nil
}

// SetProto writes value at key. Defaults to fire-and-forget writes; pass
// WithFirstReplyVerification() or WithHighConsistencyVerification() for
// verified writes (applying DefaultVerificationTimeout when ctx has no
// deadline). Rejects wildcards, reserved prefixes, and nil or typed-nil values.
// Note that an in-flight CGo Zenoh put cannot be interrupted mid-call, but ctx
// is checked before dispatch.
func (s *Store) SetProto(ctx context.Context, key string, value proto.Message, opts ...SetOption) error {
	if err := s.ensureOpen(); err != nil {
		return err
	}
	var options kvstorev1.SetOptions
	for _, opt := range opts {
		if opt != nil {
			opt.applySet(&options)
		}
	}
	if err := validateKey(key, s.backend.StorePrefix()); err != nil {
		return err
	}
	packed, err := packMessageToAny(key, value)
	if err != nil {
		return err
	}
	if options.Verified {
		var cancel context.CancelFunc
		ctx, cancel = withDefaultTimeout(ctx, DefaultVerificationTimeout)
		defer cancel()
	} else {
		ctx = normalizeContext(ctx)
	}
	if err := kvstorev1.CheckContext(ctx, "set", key); err != nil {
		return err
	}
	return kvstorev1.NormalizeDeadlineErr(s.backend.SetAny(ctx, key, packed, options))
}

// getAny reads the packed google.protobuf.Any stored at key. If ctx has no
// deadline, DefaultGetTimeout (10s) is applied.
func (s *Store) getAny(ctx context.Context, key string, opts ...GetOption) (*anypb.Any, error) {
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	var options getOptions
	for _, opt := range opts {
		if opt != nil {
			opt.applyGet(&options)
		}
	}
	if err := validateKey(key, s.backend.StorePrefix()); err != nil {
		return nil, err
	}
	ctx, cancel := withDefaultTimeout(ctx, DefaultGetTimeout)
	defer cancel()
	if err := kvstorev1.CheckContext(ctx, "get", key); err != nil {
		return nil, err
	}
	val, err := s.backend.GetAny(ctx, key)
	if err != nil {
		return nil, kvstorev1.NormalizeDeadlineErr(err)
	}
	return val, nil
}

// GetProto reads the Protobuf value stored at key and unpacks it into dst (or copies
// the packed Any directly when dst is *anypb.Any). Returns an error wrapping
// ErrInvalidArgument on nil/typed-nil dst or Protobuf type mismatch, and
// ErrNotFound if key is missing.
func (s *Store) GetProto(ctx context.Context, key string, dst proto.Message, opts ...GetOption) error {
	if err := s.ensureOpen(); err != nil {
		return err
	}
	if dst == nil || !dst.ProtoReflect().IsValid() {
		return fmt.Errorf("GetProto requires a non-nil destination proto for key %q: %w", key, ErrInvalidArgument)
	}
	anyVal, err := s.getAny(ctx, key, opts...)
	if err != nil {
		return err
	}
	if dstAny, ok := dst.(*anypb.Any); ok {
		proto.Reset(dstAny)
		proto.Merge(dstAny, anyVal)
		return nil
	}
	if err := anyVal.UnmarshalTo(dst); err != nil {
		return fmt.Errorf("type mismatch for key %q (got %q): %w: %w", key, anyVal.GetTypeUrl(), ErrInvalidArgument, err)
	}
	return nil
}

// Delete performs a fire-and-forget exact-key deletion. Rejects wildcards and
// reserved prefixes; idempotent when the key does not exist.
func (s *Store) Delete(ctx context.Context, key string, opts ...DeleteOption) error {
	if err := s.ensureOpen(); err != nil {
		return err
	}
	var options deleteOptions
	for _, opt := range opts {
		if opt != nil {
			opt.applyDelete(&options)
		}
	}
	ctx = normalizeContext(ctx)
	if err := validateKey(key, s.backend.StorePrefix()); err != nil {
		return err
	}
	if err := kvstorev1.CheckContext(ctx, "delete", key); err != nil {
		return err
	}
	return kvstorev1.NormalizeDeadlineErr(s.backend.Delete(ctx, key))
}

// MakeStorageLocation builds a StorageLocation proto carrying this handle's
// backing store name and the validated unprefixed key for cross-service gRPC
// handoffs.
func (s *Store) MakeStorageLocation(key string) (*storagelocationpb.StorageLocation, error) {
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	if err := validateKey(key, s.backend.StorePrefix()); err != nil {
		return nil, err
	}
	return &storagelocationpb.StorageLocation{
		Store: s.backend.StorePrefix(),
		Key:   key,
	}, nil
}
