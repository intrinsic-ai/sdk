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
// unit tests. Every key and key expression accepted or returned by Store and
// Subscription is unprefixed.
package kvstore

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"time"

	"intrinsic/platform/pubsub/golang/internal/kvstorev1"
	v0kvstore "intrinsic/platform/pubsub/golang/kvstore"

	log "github.com/golang/glog"
	"golang.org/x/time/rate"
	"google.golang.org/protobuf/proto"

	storagelocationpb "intrinsic/platform/pubsub/storage_location_go_proto"

	anypb "google.golang.org/protobuf/types/known/anypb"
)

const (
	// DefaultGetTimeout is applied to reads, lists, and dynamic workcell lookups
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

	// ErrInvalidArgument indicates an invalid key, key expression, store target,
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

type getAllOptions struct{}

// GetAllOption configures Store.GetAllProto.
type GetAllOption interface {
	applyGetAll(*getAllOptions)
}

type listOptions struct{}

// ListOption configures Store.ListKeys.
type ListOption interface {
	applyList(*listOptions)
}

type deleteMatchingOptions struct{}

// DeleteMatchingOption configures Store.DeleteMatching.
type DeleteMatchingOption interface {
	applyDeleteMatching(*deleteMatchingOptions)
}

type subscribeOptions struct {
	onDelete func(key string)
	onError  func(key string, err error)
}

// SubscribeOption configures SubscribeProto.
type SubscribeOption interface {
	applySubscribe(*subscribeOptions)
}

type subscribeOptionFunc func(*subscribeOptions)

func (f subscribeOptionFunc) applySubscribe(o *subscribeOptions) {
	f(o)
}

// WithOnDelete registers a callback invoked once per deletion under this
// store's prefix whose target intersects the subscription's key expression:
//   - Store.Delete(key) delivers the exact unprefixed key.
//   - Store.DeleteMatching(keyExpr) delivers keyExpr itself (unprefixed,
//     possibly containing wildcards even when subscribed to an exact key) once
//     per call, not once per deleted entry, because Zenoh publishes a single
//     wildcard DELETE.
//
// Notifications carry no value, fire whether or not a stored entry matched,
// and fire regardless of the deleted entry's value encoding (including
// raw-byte keys). Broader wildcard deletions issued through a different store
// prefix (for example Custom("a").DeleteMatching("**") observed from
// Custom("a/b")) cannot be stripped to this store's prefix and are not
// delivered.
func WithOnDelete(fn func(key string)) SubscribeOption {
	return subscribeOptionFunc(func(o *subscribeOptions) {
		o.onDelete = fn
	})
}

// WithOnError registers a callback invoked when an incoming Protobuf Any fails
// to unpack into T. If unset, mismatches are logged with rate limiting instead
// of silently dropped. Not valid when subscribing to *anypb.Any.
func WithOnError(fn func(key string, err error)) SubscribeOption {
	return subscribeOptionFunc(func(o *subscribeOptions) {
		o.onError = fn
	})
}

// Subscription is a handle for a live KVStore v1 subscription.
//
// Subscription does not retain the underlying PubSub handle lifetime: callers
// must call Close before closing the PubSub handle. Callbacks run on backend
// threads and must not synchronously call Close on their own Subscription or
// any Subscription whose callback is currently executing on the same call stack
// (in fakekvstore, nested SetProto -> callback chains count; use `go sub.Close()`
// instead). Two callbacks that concurrently close each other's Subscriptions
// can also deadlock. Close blocks until in-flight callbacks on other goroutines
// return.
type Subscription struct {
	mu      sync.Mutex
	keyExpr string
	inner   kvstorev1.Subscription
}

// KeyExpr returns the unprefixed key expression this subscription was created
// with.
func (s *Subscription) KeyExpr() string {
	if s == nil {
		return ""
	}
	return s.keyExpr
}

// Close unsubscribes and releases transport resources. Safe to call multiple
// times or on a nil handle. Concurrent callers serialize until drain completes.
func (s *Subscription) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inner == nil {
		return nil
	}
	if err := s.inner.Close(); err != nil {
		return err
	}
	s.inner = nil
	return nil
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

func isNilInterface(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return rv.IsNil()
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
	if isNilInterface(opener) {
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

// GetAllProto synchronously queries all Protobuf entries matching keyExpr,
// returning a map keyed by unprefixed keys. Entries whose stored bytes cannot
// be parsed as google.protobuf.Any are skipped; inner payloads are not
// unpacked. If ctx has no deadline, DefaultGetTimeout (10s) is applied.
func (s *Store) GetAllProto(ctx context.Context, keyExpr string, opts ...GetAllOption) (map[string]*anypb.Any, error) {
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	var options getAllOptions
	for _, opt := range opts {
		if opt != nil {
			opt.applyGetAll(&options)
		}
	}
	if err := validateKeyExpr(keyExpr, s.backend.StorePrefix()); err != nil {
		return nil, err
	}
	ctx, cancel := withDefaultTimeout(ctx, DefaultGetTimeout)
	defer cancel()
	if err := kvstorev1.CheckContext(ctx, "get all", keyExpr); err != nil {
		return nil, err
	}
	res, err := s.backend.GetAllAny(ctx, keyExpr)
	if err != nil {
		return nil, kvstorev1.NormalizeDeadlineErr(err)
	}
	return res, nil
}

// ListKeys lists all live keys (Protobuf and raw) matching the explicit
// unprefixed keyExpr (pass "**" explicitly if a full-store scan is required).
// Returned keys are unprefixed and deduplicated; order is unspecified.
// If ctx has no deadline, DefaultGetTimeout (10s) is applied.
func (s *Store) ListKeys(ctx context.Context, keyExpr string, opts ...ListOption) ([]string, error) {
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	var options listOptions
	for _, opt := range opts {
		if opt != nil {
			opt.applyList(&options)
		}
	}
	if err := validateKeyExpr(keyExpr, s.backend.StorePrefix()); err != nil {
		return nil, err
	}
	ctx, cancel := withDefaultTimeout(ctx, DefaultGetTimeout)
	defer cancel()
	if err := kvstorev1.CheckContext(ctx, "list keys", keyExpr); err != nil {
		return nil, err
	}
	keys, err := s.backend.ListKeys(ctx, keyExpr)
	if err != nil {
		return nil, kvstorev1.NormalizeDeadlineErr(err)
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	return keys, nil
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

// DeleteMatching performs a fire-and-forget wildcard deletion matching keyExpr
// (e.g. "calibration/sessions/**" or "**"). Intersecting subscriptions under
// this store's prefix registered with WithOnDelete receive a single
// notification carrying keyExpr itself (unprefixed), not one notification per
// deleted key.
func (s *Store) DeleteMatching(ctx context.Context, keyExpr string, opts ...DeleteMatchingOption) error {
	if err := s.ensureOpen(); err != nil {
		return err
	}
	var options deleteMatchingOptions
	for _, opt := range opts {
		if opt != nil {
			opt.applyDeleteMatching(&options)
		}
	}
	ctx = normalizeContext(ctx)
	if err := validateKeyExpr(keyExpr, s.backend.StorePrefix()); err != nil {
		return err
	}
	if err := kvstorev1.CheckContext(ctx, "delete matching", keyExpr); err != nil {
		return err
	}
	return kvstorev1.NormalizeDeadlineErr(s.backend.DeleteMatching(ctx, keyExpr))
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

func parseSubscribeOptions(opts []SubscribeOption) subscribeOptions {
	var options subscribeOptions
	for _, opt := range opts {
		if opt != nil {
			opt.applySubscribe(&options)
		}
	}
	return options
}

func reportSubscriptionError(
	onError func(key string, err error),
	mismatchLog *rate.Sometimes,
	key string,
	err error,
) {
	if onError != nil {
		onError(key, err)
		return
	}
	mismatchLog.Do(func() {
		log.Errorf("KVStore v1 subscription unpack mismatch: %v", err)
	})
}

func buildTypedPutCallback[T proto.Message](
	onPut func(key string, msg T),
	onError func(key string, err error),
) (func(key string, val *anypb.Any), error) {
	var zero T
	if _, isAny := any(zero).(*anypb.Any); isAny {
		if onError != nil {
			return nil, fmt.Errorf("WithOnError is only supported for concrete protobuf message types, not *anypb.Any: %w", ErrInvalidArgument)
		}
		return func(key string, val *anypb.Any) {
			onPut(key, any(val).(T))
		}, nil
	}
	if any(zero) == nil {
		return nil, fmt.Errorf("SubscribeProto requires a concrete protobuf message pointer or *anypb.Any, not interface proto.Message: %w", ErrInvalidArgument)
	}
	goType := reflect.TypeOf(zero)
	if goType.Kind() != reflect.Pointer {
		return nil, fmt.Errorf("SubscribeProto requires a concrete protobuf message pointer or *anypb.Any, not %T: %w", zero, ErrInvalidArgument)
	}
	// Probe a freshly allocated *M rather than the nil zero value: generated
	// messages are nil-receiver safe, but non-generated types such as
	// (*dynamicpb.Message)(nil).Type() panic on a nil receiver.
	refl := reflect.New(goType.Elem()).Interface().(T).ProtoReflect()
	if isNilInterface(refl) {
		return nil, fmt.Errorf("SubscribeProto requires a concrete protobuf message type with a valid descriptor: %w", ErrInvalidArgument)
	}
	protoType := refl.Type()
	if isNilInterface(protoType) || protoType.Descriptor() == nil {
		return nil, fmt.Errorf("SubscribeProto requires a concrete protobuf message type with a valid descriptor: %w", ErrInvalidArgument)
	}
	newMsg := protoType.New()
	if isNilInterface(newMsg) {
		return nil, fmt.Errorf("SubscribeProto requires a concrete protobuf message type with a valid descriptor: %w", ErrInvalidArgument)
	}
	if _, ok := newMsg.Interface().(T); !ok {
		return nil, fmt.Errorf("SubscribeProto target type %T does not match protobuf reflection instance: %w", zero, ErrInvalidArgument)
	}
	mismatchLog := &rate.Sometimes{Interval: 10 * time.Second}
	return func(key string, val *anypb.Any) {
		msg := protoType.New().Interface().(T)
		if err := val.UnmarshalTo(msg); err != nil {
			wrapped := fmt.Errorf("type mismatch for key %q (got %q): %w: %w", key, val.GetTypeUrl(), ErrInvalidArgument, err)
			reportSubscriptionError(onError, mismatchLog, key, wrapped)
			return
		}
		onPut(key, msg)
	}, nil
}

// SubscribeProto creates a KVStore v1 subscription delivering unprefixed keys to
// onPut. Type parameter T is inferred from onPut's signature and must be either
// a concrete generated Protobuf message pointer (*MyProto) or *anypb.Any;
// interface types, non-pointer values, *dynamicpb.Message, and wrapper types
// whose reflected instance does not match T return ErrInvalidArgument.
func SubscribeProto[T proto.Message](
	store *Store,
	keyExpr string,
	onPut func(key string, msg T),
	opts ...SubscribeOption,
) (*Subscription, error) {
	if err := store.ensureOpen(); err != nil {
		return nil, err
	}
	if onPut == nil {
		return nil, fmt.Errorf("SubscribeProto requires a non-nil onPut callback: %w", ErrInvalidArgument)
	}
	if err := validateKeyExpr(keyExpr, store.backend.StorePrefix()); err != nil {
		return nil, err
	}
	options := parseSubscribeOptions(opts)
	rawOnPut, err := buildTypedPutCallback(onPut, options.onError)
	if err != nil {
		return nil, err
	}
	inner, err := store.backend.SubscribeAny(keyExpr, rawOnPut, options.onDelete)
	if err != nil {
		return nil, err
	}
	return &Subscription{
		keyExpr: keyExpr,
		inner:   inner,
	}, nil
}
