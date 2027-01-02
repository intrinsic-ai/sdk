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

package fakekvstore_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"intrinsic/platform/pubsub/golang/internal/kvstorev1"
	v0kvstore "intrinsic/platform/pubsub/golang/kvstore"
	"intrinsic/platform/pubsub/golang/kvstore/v1/fakekvstore"

	workcellinfopb "intrinsic/platform/common/proto/workcell_info_go_proto"

	anypb "google.golang.org/protobuf/types/known/anypb"
	wrapperspb "google.golang.org/protobuf/types/known/wrapperspb"
)

func mustPackAny(t *testing.T, msg *wrapperspb.StringValue) *anypb.Any {
	t.Helper()
	packed, err := anypb.New(msg)
	if err != nil {
		t.Fatalf("anypb.New failed: %v", err)
	}
	return packed
}

func TestSharedStateWildcardsAndReentrantCallbacks(t *testing.T) {
	ctx := context.Background()
	fake := fakekvstore.New(fakekvstore.WithWorkcellName("cell_alpha"))

	wc, err := fake.ResolveWorkcellNameV1(ctx)
	if err != nil || wc != "cell_alpha" {
		t.Fatalf("ResolveWorkcellNameV1 = (%q, %v), want (%q, nil)", wc, err, "cell_alpha")
	}

	writer, err := fake.OpenKVStoreV1(ctx, "kv_store")
	if err != nil {
		t.Fatalf("OpenKVStoreV1 writer failed: %v", err)
	}
	reader, err := fake.OpenKVStoreV1(ctx, "kv_store")
	if err != nil {
		t.Fatalf("OpenKVStoreV1 reader failed: %v", err)
	}

	// Re-entrant callback invoking reader.GetAny and async sub.Close must not deadlock.
	var observed string
	closedCh := make(chan error, 1)
	var sub kvstorev1.Subscription
	sub, err = reader.SubscribeAny("frames/cam_$*_rgb", func(key string, _ *anypb.Any) {
		defer func() {
			go func() {
				closedCh <- sub.Close()
			}()
		}()
		gotAny, err := reader.GetAny(ctx, key)
		if err != nil {
			t.Errorf("re-entrant GetAny(%q) failed: %v", key, err)
			return
		}
		var readBack wrapperspb.StringValue
		if err := gotAny.UnmarshalTo(&readBack); err != nil {
			t.Errorf("UnmarshalTo failed: %v", err)
			return
		}
		observed = key + "=" + readBack.GetValue()
	}, nil)
	if err != nil {
		t.Fatalf("SubscribeAny failed: %v", err)
	}

	if err := writer.SetAny(ctx, "frames/cam_left_rgb", mustPackAny(t, wrapperspb.String("v1")), kvstorev1.SetOptions{}); err != nil {
		t.Fatalf("SetAny failed: %v", err)
	}
	select {
	case err := <-closedCh:
		if err != nil {
			t.Fatalf("async sub.Close failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for async sub.Close")
	}
	if observed != "frames/cam_left_rgb=v1" {
		t.Errorf("observed = %q, want %q", observed, "frames/cam_left_rgb=v1")
	}

	// Nil value returns ErrInvalidArgument instead of panicking.
	if err := writer.SetAny(ctx, "nil/k", nil, kvstorev1.SetOptions{}); !errors.Is(err, kvstorev1.ErrInvalidArgument) {
		t.Errorf("SetAny(nil) = %v, want ErrInvalidArgument", err)
	}

	// Verify cloning isolates caller in-place mutations from stored state.
	orig := mustPackAny(t, wrapperspb.String("immutable"))
	if err := writer.SetAny(ctx, "iso/k", orig, kvstorev1.SetOptions{Verified: true, Mode: kvstorev1.HighConsistency}); err != nil {
		t.Fatalf("SetAny failed: %v", err)
	}
	orig.Value[0] ^= 0xff

	gotAny, err := reader.GetAny(ctx, "iso/k")
	if err != nil {
		t.Fatalf("GetAny failed: %v", err)
	}
	var read1 wrapperspb.StringValue
	if err := gotAny.UnmarshalTo(&read1); err != nil {
		t.Fatalf("UnmarshalTo failed: %v", err)
	}
	if read1.GetValue() != "immutable" {
		t.Errorf("stored value was mutated: got %q, want %q", read1.GetValue(), "immutable")
	}

	// Verify $*, *, and ** wildcard matching in ListKeys and DeleteMatching.
	for _, k := range []string{"ns/a/1", "ns/a/2", "ns/b/1", "ns/deep/x/y", "cam_a_mid_b_rgb", "cam_a_rgb", "a", "aba"} {
		if err := writer.SetAny(ctx, k, mustPackAny(t, wrapperspb.String(k)), kvstorev1.SetOptions{}); err != nil {
			t.Fatalf("SetAny(%q) failed: %v", k, err)
		}
	}
	listTests := []struct {
		expr string
		want []string
	}{
		{"cam_$*_mid_$*_rgb", []string{"cam_a_mid_b_rgb"}},
		{"a$*a", []string{"aba"}},
		{"ns/*/1", []string{"ns/a/1", "ns/b/1"}},
		{"ns/**", []string{"ns/a/1", "ns/a/2", "ns/b/1", "ns/deep/x/y"}},
	}
	for _, tc := range listTests {
		got, err := reader.ListKeys(ctx, tc.expr)
		if err != nil {
			t.Fatalf("ListKeys(%q) failed: %v", tc.expr, err)
		}
		slices.Sort(got)
		if !slices.Equal(got, tc.want) {
			t.Errorf("ListKeys(%q) = %v, want %v", tc.expr, got, tc.want)
		}
	}

	var deletedEvents []string
	delSub, err := reader.SubscribeAny("ns/**", nil, func(key string) {
		deletedEvents = append(deletedEvents, key)
	})
	if err != nil {
		t.Fatalf("SubscribeAny(ns/**) failed: %v", err)
	}
	defer func() {
		if err := delSub.Close(); err != nil {
			t.Errorf("delSub.Close failed: %v", err)
		}
	}()

	if err := writer.DeleteMatching(ctx, "ns/a/**"); err != nil {
		t.Fatalf("DeleteMatching failed: %v", err)
	}
	if !slices.Equal(deletedEvents, []string{"ns/a/**"}) {
		t.Errorf("DeleteMatching onDelete events = %v, want [ns/a/**]", deletedEvents)
	}
	remaining, err := reader.ListKeys(ctx, "ns/**")
	if err != nil {
		t.Fatalf("ListKeys after delete failed: %v", err)
	}
	slices.Sort(remaining)
	if !slices.Equal(remaining, []string{"ns/b/1", "ns/deep/x/y"}) {
		t.Errorf("remaining = %v, want [ns/b/1 ns/deep/x/y]", remaining)
	}

	// Nested custom store DeleteMatching("**") must not erase or notify parent
	// boundary keys ("b" / "*").
	parentStore, err := fake.OpenKVStoreV1(ctx, "a")
	if err != nil {
		t.Fatalf("OpenKVStoreV1(a) failed: %v", err)
	}
	childStore, err := fake.OpenKVStoreV1(ctx, "a/b")
	if err != nil {
		t.Fatalf("OpenKVStoreV1(a/b) failed: %v", err)
	}
	if err := parentStore.SetAny(ctx, "b", mustPackAny(t, wrapperspb.String("keep")), kvstorev1.SetOptions{}); err != nil {
		t.Fatalf("parent.SetAny failed: %v", err)
	}
	if err := childStore.SetAny(ctx, "c", mustPackAny(t, wrapperspb.String("drop")), kvstorev1.SetOptions{}); err != nil {
		t.Fatalf("child.SetAny failed: %v", err)
	}
	var parentDeletes []string
	parentExactSub, err := parentStore.SubscribeAny("b", nil, func(key string) {
		parentDeletes = append(parentDeletes, key)
	})
	if err != nil {
		t.Fatalf("parentStore.SubscribeAny(b) failed: %v", err)
	}
	defer func() {
		if err := parentExactSub.Close(); err != nil {
			t.Errorf("parentExactSub.Close failed: %v", err)
		}
	}()
	parentWildSub, err := parentStore.SubscribeAny("*", nil, func(key string) {
		parentDeletes = append(parentDeletes, key)
	})
	if err != nil {
		t.Fatalf("parentStore.SubscribeAny(*) failed: %v", err)
	}
	defer func() {
		if err := parentWildSub.Close(); err != nil {
			t.Errorf("parentWildSub.Close failed: %v", err)
		}
	}()
	if err := childStore.DeleteMatching(ctx, "**"); err != nil {
		t.Fatalf("child.DeleteMatching failed: %v", err)
	}
	if childKeys, err := childStore.ListKeys(ctx, "**"); err != nil || len(childKeys) != 0 {
		t.Errorf("childStore.ListKeys(**) = (%v, %v), want ([], nil)", childKeys, err)
	}
	if _, err := parentStore.GetAny(ctx, "b"); err != nil {
		t.Errorf("parent key b was unexpectedly erased: %v", err)
	}
	if len(parentDeletes) != 0 {
		t.Errorf("parent store received spurious delete notifications: %v", parentDeletes)
	}
}

func TestOverlappingSubscriptionsAllReceiveKeyAndValue(t *testing.T) {
	ctx := context.Background()
	fake := fakekvstore.New()
	open := func(prefix string) kvstorev1.Backend {
		t.Helper()
		b, err := fake.OpenKVStoreV1(ctx, prefix)
		if err != nil {
			t.Fatalf("OpenKVStoreV1(%q) failed: %v", prefix, err)
		}
		return b
	}
	writer, readerA, readerB := open("kv_store"), open("kv_store"), open("kv_store")
	otherStore := open("capture_results")

	type rec struct{ puts, dels []string }
	subs := []struct {
		backend            kvstorev1.Backend
		expr               string
		wantPuts, wantDels []string
	}{
		{readerA, "ev/*", []string{"ev/one=ping"}, []string{"ev/one", "ev/**"}},
		{readerA, "ev/*", []string{"ev/one=ping"}, []string{"ev/one", "ev/**"}},
		{readerB, "ev/**", []string{"ev/one=ping", "ev/deep/x=deep"}, []string{"ev/one", "ev/**"}},
		{writer, "ev/one", []string{"ev/one=ping"}, []string{"ev/one", "ev/**"}},
		{readerB, "other/*", nil, nil},
		{otherStore, "ev/*", nil, nil},
	}
	got := make([]rec, len(subs))
	for i, s := range subs {
		sub, err := s.backend.SubscribeAny(s.expr, func(key string, val *anypb.Any) {
			var sv wrapperspb.StringValue
			if err := val.UnmarshalTo(&sv); err != nil {
				t.Errorf("sub %d (%q) UnmarshalTo(%q) failed: %v", i, s.expr, key, err)
				return
			}
			got[i].puts = append(got[i].puts, key+"="+sv.GetValue())
			// Corrupt in place to catch both shared pointers and shallow slice copies.
			val.TypeUrl = "mutated"
			if len(val.Value) > 0 {
				val.Value[0] ^= 0xff
			}
		}, func(key string) {
			got[i].dels = append(got[i].dels, key)
		})
		if err != nil {
			t.Fatalf("SubscribeAny(%q) failed: %v", s.expr, err)
		}
		t.Cleanup(func() {
			if err := sub.Close(); err != nil {
				t.Errorf("sub %d (%q) Close failed: %v", i, s.expr, err)
			}
		})
	}

	for _, kv := range []struct{ k, v string }{{"ev/one", "ping"}, {"ev/deep/x", "deep"}} {
		if err := writer.SetAny(ctx, kv.k, mustPackAny(t, wrapperspb.String(kv.v)), kvstorev1.SetOptions{}); err != nil {
			t.Fatalf("SetAny(%q) failed: %v", kv.k, err)
		}
	}
	stored, err := readerA.GetAny(ctx, "ev/one")
	if err != nil {
		t.Fatalf("GetAny(ev/one) after callbacks failed: %v", err)
	}
	var storedVal wrapperspb.StringValue
	if err := stored.UnmarshalTo(&storedVal); err != nil || storedVal.GetValue() != "ping" {
		t.Errorf("stored value after callbacks = (%q, %v), want (%q, nil)", storedVal.GetValue(), err, "ping")
	}
	if err := writer.Delete(ctx, "ev/one"); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if err := writer.DeleteMatching(ctx, "ev/**"); err != nil {
		t.Fatalf("DeleteMatching failed: %v", err)
	}

	for i, s := range subs {
		if !slices.Equal(got[i].puts, s.wantPuts) {
			t.Errorf("sub %d (%q) puts = %v, want %v", i, s.expr, got[i].puts, s.wantPuts)
		}
		if !slices.Equal(got[i].dels, s.wantDels) {
			t.Errorf("sub %d (%q) deletes = %v, want %v", i, s.expr, got[i].dels, s.wantDels)
		}
	}
}

func TestResolveWorkcellNameFallback(t *testing.T) {
	ctx := context.Background()
	fake := fakekvstore.New()
	if _, err := fake.ResolveWorkcellNameV1(ctx); !errors.Is(err, v0kvstore.ErrNotFound) {
		t.Fatalf("ResolveWorkcellNameV1 without config = %v, want ErrNotFound", err)
	}

	store, err := fake.OpenKVStoreV1(ctx, "kv_store")
	if err != nil {
		t.Fatalf("OpenKVStoreV1 failed: %v", err)
	}
	infoAny, err := anypb.New(&workcellinfopb.WorkcellInfo{WorkcellName: "seeded_cell"})
	if err != nil {
		t.Fatalf("anypb.New WorkcellInfo failed: %v", err)
	}
	if err := store.SetAny(ctx, "workcell_info", infoAny, kvstorev1.SetOptions{}); err != nil {
		t.Fatalf("SetAny workcell_info failed: %v", err)
	}
	wc, err := fake.ResolveWorkcellNameV1(ctx)
	if err != nil || wc != "seeded_cell" {
		t.Fatalf("ResolveWorkcellNameV1(seeded) = (%q, %v), want (%q, nil)", wc, err, "seeded_cell")
	}
}

func TestSiblingCloseFromCallback(t *testing.T) {
	ctx := context.Background()
	store, err := fakekvstore.New().OpenKVStoreV1(ctx, "kv_store")
	if err != nil {
		t.Fatalf("OpenKVStoreV1 failed: %v", err)
	}

	// Closing a sibling subscription from a callback must not deadlock (dispatch
	// releases state.mu before invoking callbacks), and the closed sibling must
	// not be invoked for the in-flight event (matching IMWZenohSubscription for
	// identical key expressions). Dispatch order is unspecified, so only the
	// total invocation count is asserted.
	var subA, subB kvstorev1.Subscription
	aCalls, bCalls := 0, 0
	subA, err = store.SubscribeAny("ev/*", func(_ string, _ *anypb.Any) {
		aCalls++
		if subB != nil {
			if err := subB.Close(); err != nil {
				t.Errorf("subB.Close failed: %v", err)
			}
		}
	}, nil)
	if err != nil {
		t.Fatalf("SubscribeAny A failed: %v", err)
	}
	t.Cleanup(func() {
		if err := subA.Close(); err != nil {
			t.Errorf("subA.Close cleanup failed: %v", err)
		}
	})
	subB, err = store.SubscribeAny("ev/*", func(_ string, _ *anypb.Any) {
		bCalls++
		if subA != nil {
			if err := subA.Close(); err != nil {
				t.Errorf("subA.Close failed: %v", err)
			}
		}
	}, nil)
	if err != nil {
		t.Fatalf("SubscribeAny B failed: %v", err)
	}
	t.Cleanup(func() {
		if err := subB.Close(); err != nil {
			t.Errorf("subB.Close cleanup failed: %v", err)
		}
	})

	if err := store.SetAny(ctx, "ev/one", mustPackAny(t, wrapperspb.String("ping")), kvstorev1.SetOptions{}); err != nil {
		t.Fatalf("SetAny failed: %v", err)
	}
	if aCalls+bCalls != 1 {
		t.Errorf("aCalls + bCalls = %d, want 1 (a=%d, b=%d)", aCalls+bCalls, aCalls, bCalls)
	}
}

func TestCloseBlocksUntilInFlightCallbackReturns(t *testing.T) {
	ctx := context.Background()
	store, err := fakekvstore.New().OpenKVStoreV1(ctx, "kv_store")
	if err != nil {
		t.Fatalf("OpenKVStoreV1 failed: %v", err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	closeRelease := sync.OnceFunc(func() { close(release) })
	defer closeRelease()
	closeDone := make(chan error, 1)
	blockingSub, err := store.SubscribeAny("sync/*", func(_ string, _ *anypb.Any) {
		close(entered)
		<-release
	}, nil)
	if err != nil {
		t.Fatalf("SubscribeAny sync failed: %v", err)
	}
	writerDone := make(chan error, 1)
	go func() {
		writerDone <- store.SetAny(ctx, "sync/k", mustPackAny(t, wrapperspb.String("v")), kvstorev1.SetOptions{})
	}()
	select {
	case <-entered:
	case err := <-writerDone:
		t.Fatalf("writer finished without invoking callback: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for callback entry")
	}
	go func() {
		closeDone <- blockingSub.Close()
	}()
	select {
	case err := <-closeDone:
		t.Fatalf("Close returned before in-flight callback finished: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	closeRelease()
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatalf("blockingSub.Close failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for blockingSub.Close")
	}
	select {
	case err := <-writerDone:
		if err != nil {
			t.Fatalf("writer SetAny failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for writer SetAny")
	}
}
