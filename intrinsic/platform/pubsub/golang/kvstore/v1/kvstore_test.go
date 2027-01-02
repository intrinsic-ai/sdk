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

package kvstore_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"intrinsic/platform/pubsub/golang/internal/kvstorev1"
	v0kvstore "intrinsic/platform/pubsub/golang/kvstore"
	kvstore "intrinsic/platform/pubsub/golang/kvstore/v1"
	"intrinsic/platform/pubsub/golang/kvstore/v1/fakekvstore"

	"google.golang.org/protobuf/proto"

	workcellinfopb "intrinsic/platform/common/proto/workcell_info_go_proto"

	anypb "google.golang.org/protobuf/types/known/anypb"
	wrapperspb "google.golang.org/protobuf/types/known/wrapperspb"
)

func TestOpenTargetsAndValidation(t *testing.T) {
	ctx := context.Background()
	fake := fakekvstore.New(fakekvstore.WithWorkcellName("cell_1"))

	if _, err := kvstore.Open(ctx, nil, kvstore.Local()); !errors.Is(err, kvstore.ErrInvalidArgument) {
		t.Fatalf("Open(nil opener) = %v, want ErrInvalidArgument", err)
	}
	var typedNilFake *fakekvstore.Fake
	if _, err := kvstore.Open(ctx, typedNilFake, kvstore.Local()); !errors.Is(err, kvstore.ErrInvalidArgument) {
		t.Fatalf("Open(typed-nil opener) = %v, want ErrInvalidArgument", err)
	}

	checkVal := func(name string, s *kvstore.Store, want string) {
		t.Helper()
		var got wrapperspb.StringValue
		if err := s.GetProto(ctx, "item", &got); err != nil {
			t.Fatalf("%s.GetProto failed: %v", name, err)
		}
		if got.GetValue() != want {
			t.Errorf("%s.GetProto = %q, want %q", name, got.GetValue(), want)
		}
	}

	// Default zero-value Target targets Local(); all targets are isolated despite
	// sharing one Fake, and round-trip through MakeStorageLocation + FromStoreName.
	targetCases := []struct {
		name      string
		target    kvstore.Target
		wantStore string
		wantVal   string
	}{
		{"local", kvstore.Target{}, "kv_store", "local"},
		{"repl", kvstore.WorkcellReplicated(), "kv_store_repl/cell_1", "cell_1"},
		{"explicitRepl", kvstore.WorkcellReplicatedFor("cell_2"), "kv_store_repl/cell_2", "cell_2"},
		{"global", kvstore.GlobalReplicated(), "kv_store_repl/global", "global"},
		{"custom", kvstore.Custom("capture_results"), "capture_results", "custom"},
	}
	opened := make([]*kvstore.Store, len(targetCases))
	for i, tc := range targetCases {
		s, err := kvstore.Open(ctx, fake, tc.target)
		if err != nil {
			t.Fatalf("Open(%s) failed: %v", tc.name, err)
		}
		if err := s.SetProto(ctx, "item", wrapperspb.String(tc.wantVal)); err != nil {
			t.Fatalf("%s.SetProto failed: %v", tc.name, err)
		}
		opened[i] = s
	}
	for i, tc := range targetCases {
		checkVal(tc.name, opened[i], tc.wantVal)
		loc, err := opened[i].MakeStorageLocation("item")
		if err != nil {
			t.Fatalf("%s.MakeStorageLocation failed: %v", tc.name, err)
		}
		if loc.GetStore() != tc.wantStore || loc.GetKey() != "item" {
			t.Fatalf("%s.MakeStorageLocation = (%q, %q), want (%q, %q)", tc.name, loc.GetStore(), loc.GetKey(), tc.wantStore, "item")
		}
		reopened, err := kvstore.Open(ctx, fake, kvstore.FromStoreName(loc.GetStore()))
		if err != nil {
			t.Fatalf("FromStoreName(%q) failed: %v", loc.GetStore(), err)
		}
		checkVal(tc.wantStore, reopened, tc.wantVal)
	}

	// Empty store name in FromStoreName maps to Local().
	fromEmpty, err := kvstore.Open(ctx, fake, kvstore.FromStoreName(""))
	if err != nil {
		t.Fatalf("FromStoreName(\"\") failed: %v", err)
	}
	checkVal("fromEmpty", fromEmpty, "local")

	// Invalid targets are rejected.
	invalidTargets := []kvstore.Target{
		kvstore.WorkcellReplicatedFor(""),
		kvstore.WorkcellReplicatedFor("global"),
		kvstore.WorkcellReplicatedFor("a/b"),
		kvstore.WorkcellReplicatedFor("cell*"),
		kvstore.WorkcellReplicatedFor("."),
		kvstore.WorkcellReplicatedFor(".."),
		kvstore.WorkcellReplicatedFor("@cell"),
		kvstore.WorkcellReplicatedFor("cell\u0085"),
		kvstore.WorkcellReplicatedFor("cell\xff"),
		kvstore.Custom(""),
		kvstore.Custom("kv_store"),
		kvstore.Custom("kv_store/sub"),
		kvstore.Custom("kv_store_repl"),
		kvstore.Custom("kv_store_repl/cell_1"),
		kvstore.Custom("in"),
		kvstore.Custom("in/sub"),
		kvstore.Custom("interipc_ps"),
		kvstore.Custom("interipc_ps/sub"),
		kvstore.Custom("."),
		kvstore.Custom("@admin"),
		kvstore.Custom("bad/*"),
		kvstore.FromStoreName("kv_store_repl"),
		kvstore.FromStoreName("kv_store/sub"),
		kvstore.FromStoreName("kv_store_repl/cell/extra"),
		kvstore.FromStoreName("kv_store_repl/cell/"),
		kvstore.FromStoreName("kv_store_repl/.."),
		kvstore.FromStoreName("kv_store_repl/@cell"),
		kvstore.FromStoreName("in"),
		kvstore.FromStoreName("interipc_ps"),
		kvstore.FromStoreName("/kv_store"),
		kvstore.FromStoreName("bad/*"),
	}
	for _, target := range invalidTargets {
		if _, err := kvstore.Open(ctx, fake, target); !errors.Is(err, kvstore.ErrInvalidArgument) {
			t.Errorf("Open(%+v) = %v, want ErrInvalidArgument", target, err)
		}
	}

	// Non-reserved custom prefixes stay valid.
	for _, validPrefix := range []string{"interipc_kv", "interipc_ps_custom"} {
		if _, err := kvstore.Open(ctx, fake, kvstore.Custom(validPrefix)); err != nil {
			t.Errorf("Open(Custom(%q)) failed: %v", validPrefix, err)
		}
	}
}

func TestWorkcellSeededAndMissing(t *testing.T) {
	ctx := context.Background()
	fake := fakekvstore.New()

	if _, err := kvstore.Open(ctx, fake, kvstore.WorkcellReplicated()); !errors.Is(err, kvstore.ErrNotFound) || !errors.Is(err, v0kvstore.ErrNotFound) {
		t.Fatalf("Open(WorkcellReplicated) without config = %v, want ErrNotFound (matching V0)", err)
	}

	local, err := kvstore.Open(ctx, fake, kvstore.Local())
	if err != nil {
		t.Fatalf("Open(Local) failed: %v", err)
	}
	if err := local.SetProto(ctx, "workcell_info", &workcellinfopb.WorkcellInfo{WorkcellName: "seeded_cell"}); err != nil {
		t.Fatalf("seed workcell_info failed: %v", err)
	}

	repl, err := kvstore.Open(ctx, fake, kvstore.WorkcellReplicated())
	if err != nil {
		t.Fatalf("Open(WorkcellReplicated) after seeding failed: %v", err)
	}
	loc, err := repl.MakeStorageLocation("cfg")
	if err != nil {
		t.Fatalf("MakeStorageLocation failed: %v", err)
	}
	if loc.GetStore() != "kv_store_repl/seeded_cell" {
		t.Errorf("loc.Store = %q, want %q", loc.GetStore(), "kv_store_repl/seeded_cell")
	}
}

func TestCrudNilGuardsAndSentinels(t *testing.T) {
	ctx := context.Background()
	fake := fakekvstore.New()
	store, err := kvstore.Open(ctx, fake, kvstore.Local())
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	// Nil and typed-nil values must be rejected with ErrInvalidArgument.
	var typedNil *wrapperspb.StringValue
	var typedNilAny *anypb.Any
	if err := store.SetProto(ctx, "k", nil); !errors.Is(err, kvstore.ErrInvalidArgument) {
		t.Errorf("SetProto(nil) = %v, want ErrInvalidArgument", err)
	}
	if err := store.SetProto(ctx, "k", typedNil); !errors.Is(err, kvstore.ErrInvalidArgument) {
		t.Errorf("SetProto(typed nil) = %v, want ErrInvalidArgument", err)
	}
	if err := store.SetProto(ctx, "k", typedNilAny); !errors.Is(err, kvstore.ErrInvalidArgument) {
		t.Errorf("SetProto(typed nil Any) = %v, want ErrInvalidArgument", err)
	}

	// Valid keys preserve mid-segment `.` and `@` and valid UTF-8 (including U+FFFD).
	for _, goodKey := range []string{"a b", ".hidden", "...", "ai.intrinsic", "user@host/item", "café/item", "euro/€", "a/\u00a0", "a/\xef\xbf\xbd"} {
		if err := store.SetProto(ctx, goodKey, wrapperspb.String("v")); err != nil {
			t.Errorf("SetProto(%q) failed: %v", goodKey, err)
		}
		if err := store.Delete(ctx, goodKey); err != nil {
			t.Errorf("Delete(%q) failed: %v", goodKey, err)
		}
	}

	// Double-prefixed, control-byte, invalid-UTF8, navigation/admin segments, and
	// forbidden/wildcard characters are rejected on SetProto (full matrix) and
	// smoke-checked on Delete/GetProto.
	for _, badKey := range []string{
		"", "/", "/a", "a/", "a//b", "a\x00b", "a\nb", "a\x7fb",
		"a\xc2\x80b", "a\xc2\x85b", "a\xc2\x9fb", "a\xff", "\x80", "\xc2",
		"\xc0\xaf", "\xe0\x80\xaf", "\xed\xa0\x80", "\xf4\x90\x80\x80",
		".", "..", "a/./b", "a/../b", "@admin", "a/@b",
		"a/*", "a/**", "a$b", "a?b", "a#b", "a[b", "a]b",
		"kv_store/a", "kv_store_repl/a",
	} {
		if err := store.SetProto(ctx, badKey, wrapperspb.String("v")); !errors.Is(err, kvstore.ErrInvalidArgument) {
			t.Errorf("SetProto(%q) = %v, want ErrInvalidArgument", badKey, err)
		}
	}
	for _, badKey := range []string{"", "a/*", "kv_store/a"} {
		if err := store.Delete(ctx, badKey); !errors.Is(err, kvstore.ErrInvalidArgument) {
			t.Errorf("Delete(%q) = %v, want ErrInvalidArgument", badKey, err)
		}
		var dst anypb.Any
		if err := store.GetProto(ctx, badKey, &dst); !errors.Is(err, kvstore.ErrInvalidArgument) {
			t.Errorf("GetProto(%q) = %v, want ErrInvalidArgument", badKey, err)
		}
	}

	// Nil *Store guard.
	var nilStore *kvstore.Store
	if err := nilStore.SetProto(ctx, "k", wrapperspb.String("v")); !errors.Is(err, kvstore.ErrInvalidArgument) {
		t.Errorf("nilStore.SetProto = %v, want ErrInvalidArgument", err)
	}

	// Pre-packed Any is not double-wrapped.
	packed, err := anypb.New(wrapperspb.String("already_any"))
	if err != nil {
		t.Fatalf("anypb.New failed: %v", err)
	}
	if err := store.SetProto(ctx, "items/any", packed); err != nil {
		t.Fatalf("SetProto(Any) failed: %v", err)
	}
	var unpacked wrapperspb.StringValue
	if err := store.GetProto(ctx, "items/any", &unpacked); err != nil {
		t.Fatalf("GetProto(StringValue) failed: %v", err)
	}
	if unpacked.GetValue() != "already_any" {
		t.Errorf("GetProto = %q, want %q", unpacked.GetValue(), "already_any")
	}

	// GetProto into *anypb.Any preserves exact TypeUrl and Value bytes.
	var gotAny anypb.Any
	if err := store.GetProto(ctx, "items/any", &gotAny); err != nil {
		t.Fatalf("GetProto(*anypb.Any) failed: %v", err)
	}
	if !proto.Equal(&gotAny, packed) {
		t.Errorf("GetProto(*anypb.Any) = %v, want %v", &gotAny, packed)
	}

	// GetProto type mismatch returns ErrInvalidArgument; missing returns ErrNotFound.
	var wrong wrapperspb.Int32Value
	if err := store.GetProto(ctx, "items/any", &wrong); !errors.Is(err, kvstore.ErrInvalidArgument) {
		t.Errorf("GetProto(wrong type) = %v, want ErrInvalidArgument", err)
	}
	if err := store.GetProto(ctx, "items/any", nil); !errors.Is(err, kvstore.ErrInvalidArgument) || !strings.Contains(err.Error(), "GetProto requires") {
		t.Errorf("GetProto(nil dst) = %v, want ErrInvalidArgument mentioning GetProto", err)
	}
	if err := store.GetProto(ctx, "items/any", typedNil); !errors.Is(err, kvstore.ErrInvalidArgument) || !strings.Contains(err.Error(), "GetProto requires") {
		t.Errorf("GetProto(typed nil dst) = %v, want ErrInvalidArgument mentioning GetProto", err)
	}
	if err := store.GetProto(ctx, "missing/key", &gotAny); !errors.Is(err, kvstore.ErrNotFound) || !errors.Is(err, v0kvstore.ErrNotFound) {
		t.Errorf("GetProto(missing) = %v, want ErrNotFound", err)
	}

	// Expired deadline wraps BOTH ErrDeadlineExceeded and context.DeadlineExceeded.
	expiredCtx, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	err = store.SetProto(expiredCtx, "items/expired", wrapperspb.String("x"))
	if !errors.Is(err, kvstore.ErrDeadlineExceeded) || !errors.Is(err, v0kvstore.ErrDeadlineExceeded) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("SetProto(expired ctx) = %v, want ErrDeadlineExceeded + context.DeadlineExceeded", err)
	}

	// Nil context is accepted gracefully.
	if err := store.SetProto(nil, "items/nil_ctx", wrapperspb.String("ok")); err != nil { //nolint:staticcheck // Intentionally testing nil-ctx guard.
		t.Fatalf("SetProto(nil ctx) failed: %v", err)
	}

	if err := store.Delete(ctx, "does/not/exist"); err != nil {
		t.Errorf("idempotent Delete failed: %v", err)
	}
	if err := store.Delete(ctx, "items/any"); err != nil {
		t.Fatalf("Delete(existing) failed: %v", err)
	}
	if err := store.GetProto(ctx, "items/any", &gotAny); !errors.Is(err, kvstore.ErrNotFound) {
		t.Errorf("GetProto(after Delete) = %v, want ErrNotFound", err)
	}
}

type spyBackend struct {
	kvstorev1.Backend
	calls       int
	got         kvstorev1.SetOptions
	hasDeadline bool
}

func (s *spyBackend) SetAny(ctx context.Context, key string, value *anypb.Any, opts kvstorev1.SetOptions) error {
	s.calls++
	s.got = opts
	_, s.hasDeadline = ctx.Deadline()
	return s.Backend.SetAny(ctx, key, value, opts)
}

type spyOpener struct {
	*fakekvstore.Fake
	spy *spyBackend
}

func (o *spyOpener) OpenKVStoreV1(ctx context.Context, storePrefix string) (kvstorev1.Backend, error) {
	b, err := o.Fake.OpenKVStoreV1(ctx, storePrefix)
	if err != nil {
		return nil, err
	}
	o.spy = &spyBackend{Backend: b}
	return o.spy, nil
}

func TestSetOptionsForwarded(t *testing.T) {
	op := &spyOpener{Fake: fakekvstore.New()}
	store, err := kvstore.Open(context.Background(), op, kvstore.Local())
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	tests := []struct {
		name         string
		opts         []kvstore.SetOption
		want         kvstorev1.SetOptions
		wantDeadline bool
	}{
		{
			name:         "default",
			opts:         nil,
			want:         kvstorev1.SetOptions{Verified: false, Mode: kvstorev1.HighConsistency},
			wantDeadline: false,
		},
		{
			name:         "unverified",
			opts:         []kvstore.SetOption{kvstore.WithUnverified()},
			want:         kvstorev1.SetOptions{Verified: false, Mode: kvstorev1.HighConsistency},
			wantDeadline: false,
		},
		{
			name:         "first_reply",
			opts:         []kvstore.SetOption{kvstore.WithFirstReplyVerification()},
			want:         kvstorev1.SetOptions{Verified: true, Mode: kvstorev1.FirstReply},
			wantDeadline: true,
		},
		{
			name:         "high_consistency",
			opts:         []kvstore.SetOption{kvstore.WithHighConsistencyVerification()},
			want:         kvstorev1.SetOptions{Verified: true, Mode: kvstorev1.HighConsistency},
			wantDeadline: true,
		},
		{
			name:         "last_wins_first_reply",
			opts:         []kvstore.SetOption{nil, kvstore.WithHighConsistencyVerification(), kvstore.WithFirstReplyVerification()},
			want:         kvstorev1.SetOptions{Verified: true, Mode: kvstorev1.FirstReply},
			wantDeadline: true,
		},
		{
			name:         "last_wins_unverified_from_high_consistency",
			opts:         []kvstore.SetOption{kvstore.WithHighConsistencyVerification(), kvstore.WithUnverified()},
			want:         kvstorev1.SetOptions{Verified: false, Mode: kvstorev1.HighConsistency},
			wantDeadline: false,
		},
		{
			name:         "last_wins_unverified_from_first_reply",
			opts:         []kvstore.SetOption{kvstore.WithFirstReplyVerification(), kvstore.WithUnverified()},
			want:         kvstorev1.SetOptions{Verified: false, Mode: kvstorev1.HighConsistency},
			wantDeadline: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before := op.spy.calls
			if err := store.SetProto(context.Background(), "opts/k", wrapperspb.String("v"), tc.opts...); err != nil {
				t.Fatalf("SetProto failed: %v", err)
			}
			if op.spy.calls != before+1 {
				t.Fatalf("SetAny call count delta = %d, want 1", op.spy.calls-before)
			}
			if op.spy.got != tc.want || op.spy.hasDeadline != tc.wantDeadline {
				t.Errorf("SetAny received (%+v, hasDeadline=%v), want (%+v, hasDeadline=%v)",
					op.spy.got, op.spy.hasDeadline, tc.want, tc.wantDeadline)
			}
		})
	}
}
