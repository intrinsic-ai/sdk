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

// Package fakekvstore provides a 100% pure-Go, shared-state in-memory KVStore
// backend for unit tests using intrinsic/platform/pubsub/golang/kvstore/v1.
//
// Pass *Fake directly into kvstore.Open(ctx, fake, target) to test single-store
// and cross-store flows (including StorageLocation + FromStoreName) without
// linking CGo or starting Zenoh.
package fakekvstore

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"intrinsic/platform/pubsub/golang/internal/kvstorev1"
	v0kvstore "intrinsic/platform/pubsub/golang/kvstore"

	"google.golang.org/protobuf/proto"

	workcellinfopb "intrinsic/platform/common/proto/workcell_info_go_proto"

	anypb "google.golang.org/protobuf/types/known/anypb"
)

// Option configures a Fake backend created by New.
type Option interface {
	apply(*fakeConfig)
}

type fakeConfig struct {
	workcellName string
}

type optionFunc func(*fakeConfig)

func (f optionFunc) apply(c *fakeConfig) {
	f(c)
}

// WithWorkcellName configures the workcell name resolved when callers open
// kvstore.WorkcellReplicated() against this Fake. If unset, Open checks whether
// "workcell_info" was seeded in the local store before returning ErrNotFound.
func WithWorkcellName(name string) Option {
	return optionFunc(func(c *fakeConfig) {
		c.workcellName = name
	})
}

type subscriptionRecord struct {
	storePrefix     string
	fullPatternSegs []string
	onPut           func(key string, val *anypb.Any)
	onDelete        func(key string)
	wg              sync.WaitGroup
}

type sharedState struct {
	workcellName string

	mu            sync.RWMutex
	entries       map[string]*anypb.Any
	nextSubID     uint64
	subscriptions map[uint64]*subscriptionRecord
}

// Fake is a PubSub-free, shared-state in-memory KVStore backend that implements
// kvstore.Opener without CGo.
type Fake struct {
	state *sharedState
}

var _ kvstorev1.Opener = (*Fake)(nil)

// New returns a new shared-state Fake backend.
func New(opts ...Option) *Fake {
	cfg := fakeConfig{}
	for _, opt := range opts {
		if opt != nil {
			opt.apply(&cfg)
		}
	}
	return &Fake{
		state: &sharedState{
			workcellName:  cfg.workcellName,
			entries:       make(map[string]*anypb.Any),
			subscriptions: make(map[uint64]*subscriptionRecord),
		},
	}
}

// OpenKVStoreV1 satisfies kvstore.Opener. Call kvstore.Open(ctx, fake, target)
// instead of calling this method directly.
func (f *Fake) OpenKVStoreV1(ctx context.Context, storePrefix string) (kvstorev1.Backend, error) {
	if f == nil || f.state == nil {
		return nil, fmt.Errorf("fakekvstore.Fake is nil or uninitialized (construct via fakekvstore.New): %w", kvstorev1.ErrInvalidArgument)
	}
	if err := kvstorev1.CheckContext(ctx, "open", storePrefix); err != nil {
		return nil, err
	}
	return &fakeBackend{
		state:       f.state,
		storePrefix: storePrefix,
	}, nil
}

// ResolveWorkcellNameV1 satisfies kvstore.Opener.
func (f *Fake) ResolveWorkcellNameV1(ctx context.Context) (string, error) {
	if f == nil || f.state == nil {
		return "", fmt.Errorf("fakekvstore.Fake is nil or uninitialized (construct via fakekvstore.New): %w", kvstorev1.ErrInvalidArgument)
	}
	if err := kvstorev1.CheckContext(ctx, "resolve workcell name", kvstorev1.WorkcellInfoKey); err != nil {
		return "", err
	}
	if f.state.workcellName != "" {
		return f.state.workcellName, nil
	}
	infoKey := kvstorev1.LocalStorePrefix + "/" + kvstorev1.WorkcellInfoKey
	f.state.mu.RLock()
	val, ok := f.state.entries[infoKey]
	if ok {
		val = proto.Clone(val).(*anypb.Any)
	}
	f.state.mu.RUnlock()
	if !ok {
		return "", fmt.Errorf("workcell name is not configured in fakekvstore (use WithWorkcellName or seed kv_store/workcell_info): %w", v0kvstore.ErrNotFound)
	}
	info := &workcellinfopb.WorkcellInfo{}
	if err := val.UnmarshalTo(info); err != nil {
		return "", fmt.Errorf("seeded kv_store/workcell_info entry is not a WorkcellInfo proto: %w: %w", kvstorev1.ErrInvalidArgument, err)
	}
	return info.GetWorkcellName(), nil
}

type fakeSubscription struct {
	state  *sharedState
	id     uint64
	mu     sync.Mutex
	closed bool
}

func (s *fakeSubscription) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	s.state.mu.Lock()
	rec, ok := s.state.subscriptions[s.id]
	delete(s.state.subscriptions, s.id)
	s.state.mu.Unlock()
	if ok {
		rec.wg.Wait()
	}
	return nil
}

type fakeBackend struct {
	state       *sharedState
	storePrefix string
}

func (b *fakeBackend) StorePrefix() string {
	return b.storePrefix
}

func (b *fakeBackend) SetAny(ctx context.Context, key string, value *anypb.Any, _ kvstorev1.SetOptions) error {
	if err := kvstorev1.CheckContext(ctx, "set", key); err != nil {
		return err
	}
	if value == nil {
		return fmt.Errorf("value must not be nil: %w", kvstorev1.ErrInvalidArgument)
	}
	fullKey := b.storePrefix + "/" + key
	stored := proto.Clone(value).(*anypb.Any)

	b.state.mu.Lock()
	b.state.entries[fullKey] = stored
	matches := b.state.collectMatchingLocked(fullKey, nil, false)
	b.state.mu.Unlock()

	b.state.dispatchMatches(matches, func(rec *subscriptionRecord, unprefixed string) {
		if rec.onPut != nil {
			rec.onPut(unprefixed, proto.Clone(stored).(*anypb.Any))
		}
	})
	return nil
}

func (b *fakeBackend) GetAny(ctx context.Context, key string) (*anypb.Any, error) {
	if err := kvstorev1.CheckContext(ctx, "get", key); err != nil {
		return nil, err
	}
	fullKey := b.storePrefix + "/" + key
	b.state.mu.RLock()
	val, ok := b.state.entries[fullKey]
	if ok {
		val = proto.Clone(val).(*anypb.Any)
	}
	b.state.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%q not found: %w", key, v0kvstore.ErrNotFound)
	}
	return val, nil
}

func (b *fakeBackend) forEachMatchingLocked(keyExpr string, visit func(fullKey, unprefixed string, val *anypb.Any)) {
	patternSegs := strings.Split(b.storePrefix+"/"+keyExpr, "/")
	for fullKey, val := range b.state.entries {
		unprefixed, ok := kvstorev1.StripStorePrefix(fullKey, b.storePrefix)
		if !ok {
			continue
		}
		if kvstorev1.MatchesKeyExprSegments(patternSegs, strings.Split(fullKey, "/")) {
			visit(fullKey, unprefixed, val)
		}
	}
}

func (b *fakeBackend) GetAllAny(ctx context.Context, keyExpr string) (map[string]*anypb.Any, error) {
	if err := kvstorev1.CheckContext(ctx, "get all", keyExpr); err != nil {
		return nil, err
	}
	result := make(map[string]*anypb.Any)
	b.state.mu.RLock()
	b.forEachMatchingLocked(keyExpr, func(_, unprefixed string, val *anypb.Any) {
		result[unprefixed] = proto.Clone(val).(*anypb.Any)
	})
	b.state.mu.RUnlock()
	return result, nil
}

func (b *fakeBackend) ListKeys(ctx context.Context, keyExpr string) ([]string, error) {
	if err := kvstorev1.CheckContext(ctx, "list keys", keyExpr); err != nil {
		return nil, err
	}
	var keys []string
	b.state.mu.RLock()
	b.forEachMatchingLocked(keyExpr, func(_, unprefixed string, _ *anypb.Any) {
		keys = append(keys, unprefixed)
	})
	b.state.mu.RUnlock()
	return keys, nil
}

func (b *fakeBackend) notifyDeletes(matches []matchedSub) {
	b.state.dispatchMatches(matches, func(rec *subscriptionRecord, unprefixed string) {
		if rec.onDelete != nil {
			rec.onDelete(unprefixed)
		}
	})
}

func (b *fakeBackend) Delete(ctx context.Context, key string) error {
	if err := kvstorev1.CheckContext(ctx, "delete", key); err != nil {
		return err
	}
	fullKey := b.storePrefix + "/" + key
	b.state.mu.Lock()
	delete(b.state.entries, fullKey)
	matches := b.state.collectMatchingLocked(fullKey, nil, false)
	b.state.mu.Unlock()
	b.notifyDeletes(matches)
	return nil
}

func (b *fakeBackend) DeleteMatching(ctx context.Context, keyExpr string) error {
	if err := kvstorev1.CheckContext(ctx, "delete matching", keyExpr); err != nil {
		return err
	}
	fullPattern := b.storePrefix + "/" + keyExpr
	var matchSegs []string
	if keyExpr == "**" {
		// Every concrete key in storePrefix has at least one segment after
		// storePrefix/, so match storePrefix/*/** to avoid notifying parent-store
		// boundary subscriptions (e.g. store "a" key "b" vs child store "a/b").
		matchSegs = append(strings.Split(b.storePrefix, "/"), "*", "**")
	}

	b.state.mu.Lock()
	var deletedKeys []string
	b.forEachMatchingLocked(keyExpr, func(fullKey, _ string, _ *anypb.Any) {
		deletedKeys = append(deletedKeys, fullKey)
	})
	for _, fullKey := range deletedKeys {
		delete(b.state.entries, fullKey)
	}
	// Match real Zenoh z_delete(keyexpr) by delivering one wildcard deletion
	// event to every intersecting subscription.
	matches := b.state.collectMatchingLocked(fullPattern, matchSegs, true)
	b.state.mu.Unlock()
	b.notifyDeletes(matches)
	return nil
}

func (b *fakeBackend) SubscribeAny(
	keyExpr string,
	onPut func(key string, val *anypb.Any),
	onDelete func(key string),
) (kvstorev1.Subscription, error) {
	rec := &subscriptionRecord{
		storePrefix:     b.storePrefix,
		fullPatternSegs: strings.Split(b.storePrefix+"/"+keyExpr, "/"),
		onPut:           onPut,
		onDelete:        onDelete,
	}
	b.state.mu.Lock()
	b.state.nextSubID++
	id := b.state.nextSubID
	b.state.subscriptions[id] = rec
	b.state.mu.Unlock()
	return &fakeSubscription{
		state: b.state,
		id:    id,
	}, nil
}

type matchedSub struct {
	id            uint64
	unprefixedKey string
}

func (s *sharedState) dispatchMatches(matches []matchedSub, invoke func(rec *subscriptionRecord, unprefixed string)) {
	for _, match := range matches {
		s.mu.RLock()
		rec, active := s.subscriptions[match.id]
		if active {
			rec.wg.Add(1)
		}
		s.mu.RUnlock()
		if !active {
			continue
		}
		func() {
			defer rec.wg.Done()
			invoke(rec, match.unprefixedKey)
		}()
	}
}

func (s *sharedState) collectMatchingLocked(fullKeyOrPattern string, targetSegs []string, isPattern bool) []matchedSub {
	if len(s.subscriptions) == 0 {
		return nil
	}
	if targetSegs == nil {
		targetSegs = strings.Split(fullKeyOrPattern, "/")
	}
	var matches []matchedSub
	for id, rec := range s.subscriptions {
		matched := false
		if isPattern {
			matched = kvstorev1.KeyExprSegmentsIntersect(rec.fullPatternSegs, targetSegs)
		} else {
			matched = kvstorev1.MatchesKeyExprSegments(rec.fullPatternSegs, targetSegs)
		}
		if !matched {
			continue
		}
		if unprefixed, ok := kvstorev1.StripStorePrefix(fullKeyOrPattern, rec.storePrefix); ok {
			matches = append(matches, matchedSub{id: id, unprefixedKey: unprefixed})
		}
	}
	return matches
}
