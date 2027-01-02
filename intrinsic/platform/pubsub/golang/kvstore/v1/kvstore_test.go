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
	"slices"
	"strings"
	"testing"
	"time"

	"intrinsic/platform/pubsub/golang/internal/kvstorev1"
	v0kvstore "intrinsic/platform/pubsub/golang/kvstore"
	kvstore "intrinsic/platform/pubsub/golang/kvstore/v1"
	"intrinsic/platform/pubsub/golang/kvstore/v1/fakekvstore"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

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
	if _, err := kvstore.Open(ctx, typedNilFake, kvstore.Local()); !errors.Is(err, kvstore.ErrInvalidArgument) || !strings.Contains(err.Error(), "Open requires a non-nil Opener") {
		t.Fatalf("Open(typed-nil opener) = %v, want ErrInvalidArgument mentioning Open requires a non-nil Opener", err)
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

	// GetAllProto, ListKeys, Delete (idempotent), DeleteMatching.
	allVals, err := store.GetAllProto(ctx, "items/**")
	if err != nil {
		t.Fatalf("GetAllProto failed: %v", err)
	}
	wantAll := map[string]string{
		"items/any":     "already_any",
		"items/nil_ctx": "ok",
	}
	if len(allVals) != len(wantAll) {
		t.Fatalf("GetAllProto len = %d, want %d (%v)", len(allVals), len(wantAll), allVals)
	}
	for k, wantVal := range wantAll {
		anyVal, ok := allVals[k]
		if !ok {
			t.Fatalf("GetAllProto missing key %q", k)
		}
		var sv wrapperspb.StringValue
		if err := anyVal.UnmarshalTo(&sv); err != nil {
			t.Fatalf("GetAllProto[%q].UnmarshalTo failed: %v", k, err)
		}
		if sv.GetValue() != wantVal {
			t.Errorf("GetAllProto[%q] = %q, want %q", k, sv.GetValue(), wantVal)
		}
	}
	keys, err := store.ListKeys(ctx, "**")
	if err != nil {
		t.Fatalf("ListKeys failed: %v", err)
	}
	slices.Sort(keys)
	wantKeys := []string{"items/any", "items/nil_ctx"}
	if !slices.Equal(keys, wantKeys) {
		t.Errorf("ListKeys = %v, want %v", keys, wantKeys)
	}
	if err := store.Delete(ctx, "does/not/exist"); err != nil {
		t.Errorf("idempotent Delete failed: %v", err)
	}
	if err := store.DeleteMatching(ctx, "items/**"); err != nil {
		t.Fatalf("DeleteMatching failed: %v", err)
	}
	remaining, err := store.ListKeys(ctx, "**")
	if err != nil {
		t.Fatalf("ListKeys after DeleteMatching failed: %v", err)
	}
	if len(remaining) != 0 {
		t.Errorf("remaining keys = %v, want empty", remaining)
	}
}

func TestSubscribeProtoTypedAnyAndGuards(t *testing.T) {
	ctx := context.Background()
	fake := fakekvstore.New()
	store, err := kvstore.Open(ctx, fake, kvstore.Local())
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	// Guard: nil callback, interface proto.Message, bad keyexpr, and WithOnError
	// on *anypb.Any.
	if _, err := kvstore.SubscribeProto[*wrapperspb.StringValue](store, "robots/*", nil); !errors.Is(err, kvstore.ErrInvalidArgument) || !strings.Contains(err.Error(), "SubscribeProto requires a non-nil onPut") {
		t.Errorf("SubscribeProto(nil cb) = %v, want ErrInvalidArgument mentioning SubscribeProto", err)
	}
	if _, err := kvstore.SubscribeProto[proto.Message](store, "robots/*", func(string, proto.Message) {}); !errors.Is(err, kvstore.ErrInvalidArgument) || !strings.Contains(err.Error(), "SubscribeProto requires a concrete") {
		t.Errorf("SubscribeProto[proto.Message] = %v, want ErrInvalidArgument mentioning SubscribeProto", err)
	}
	if _, err := kvstore.SubscribeProto(store, "kv_store/robots/*", func(string, *wrapperspb.StringValue) {}); !errors.Is(err, kvstore.ErrInvalidArgument) {
		t.Errorf("SubscribeProto(prefixed expr) = %v, want ErrInvalidArgument", err)
	}
	if _, err := kvstore.SubscribeProto(store, "robots/*", func(string, *anypb.Any) {}, kvstore.WithOnError(func(string, error) {})); !errors.Is(err, kvstore.ErrInvalidArgument) {
		t.Errorf("SubscribeProto(*anypb.Any with WithOnError) = %v, want ErrInvalidArgument", err)
	}

	// Type inference without explicit type arguments.
	var gotKeys, gotVals, deletedKeys []string
	var errKeys []string
	var errStatuses []error
	typedSub, err := kvstore.SubscribeProto(
		store,
		"robots/*",
		func(key string, msg *wrapperspb.StringValue) {
			gotKeys = append(gotKeys, key)
			gotVals = append(gotVals, msg.GetValue())
		},
		kvstore.WithOnDelete(func(key string) { deletedKeys = append(deletedKeys, key) }),
		kvstore.WithOnError(func(key string, err error) {
			errKeys = append(errKeys, key)
			errStatuses = append(errStatuses, err)
		}),
	)
	if err != nil {
		t.Fatalf("SubscribeProto(typed) failed: %v", err)
	}
	if typedSub.KeyExpr() != "robots/*" {
		t.Errorf("KeyExpr = %q, want %q", typedSub.KeyExpr(), "robots/*")
	}

	var anyKeys []string
	anySub, err := kvstore.SubscribeProto(store, "robots/**", func(key string, _ *anypb.Any) {
		anyKeys = append(anyKeys, key)
	})
	if err != nil {
		t.Fatalf("SubscribeProto(Any) failed: %v", err)
	}

	if err := store.SetProto(ctx, "robots/arm_1", wrapperspb.String("ready")); err != nil {
		t.Fatalf("SetProto(StringValue) failed: %v", err)
	}
	if err := store.SetProto(ctx, "robots/arm_2", wrapperspb.Int32(42)); err != nil {
		t.Fatalf("SetProto(Int32Value) failed: %v", err)
	}
	if err := store.Delete(ctx, "robots/arm_1"); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	if !slices.Equal(gotKeys, []string{"robots/arm_1"}) || !slices.Equal(gotVals, []string{"ready"}) {
		t.Errorf("typed sub got (%v, %v), want ([robots/arm_1], [ready])", gotKeys, gotVals)
	}
	if !slices.Equal(errKeys, []string{"robots/arm_2"}) || len(errStatuses) != 1 || !errors.Is(errStatuses[0], kvstore.ErrInvalidArgument) {
		t.Errorf("typed sub errors = (%v, %v), want ([robots/arm_2], [ErrInvalidArgument])", errKeys, errStatuses)
	}
	if !slices.Equal(deletedKeys, []string{"robots/arm_1"}) {
		t.Errorf("deletedKeys = %v, want [robots/arm_1]", deletedKeys)
	}
	if !slices.Equal(anyKeys, []string{"robots/arm_1", "robots/arm_2"}) {
		t.Errorf("anyKeys = %v, want [robots/arm_1 robots/arm_2]", anyKeys)
	}

	// Closing is idempotent and stops further deliveries.
	if err := typedSub.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if err := typedSub.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
	if err := anySub.Close(); err != nil {
		t.Fatalf("anySub.Close failed: %v", err)
	}
	if err := store.SetProto(ctx, "robots/arm_3", wrapperspb.String("after_close")); err != nil {
		t.Fatalf("SetProto after close failed: %v", err)
	}
	if len(gotKeys) != 1 || len(anyKeys) != 2 {
		t.Errorf("received callback after Close: typed=%v, any=%v", gotKeys, anyKeys)
	}
}

func TestCanonicalKeyExprValidation(t *testing.T) {
	ctx := context.Background()
	fake := fakekvstore.New()
	store, err := kvstore.Open(ctx, fake, kvstore.Local())
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	if err := store.SetProto(ctx, "prefix_1/leaf", wrapperspb.String("ok")); err != nil {
		t.Fatalf("SetProto failed: %v", err)
	}

	// Canonical wildcards `*/**`, in-segment `$*`, and mid-segment `@` succeed.
	for _, good := range []string{"*/**", "prefix_$*/leaf"} {
		keys, err := store.ListKeys(ctx, good)
		if err != nil {
			t.Fatalf("ListKeys(%q) failed: %v", good, err)
		}
		if !slices.Equal(keys, []string{"prefix_1/leaf"}) {
			t.Errorf("ListKeys(%q) = %v, want [prefix_1/leaf]", good, keys)
		}
	}
	if _, err := store.ListKeys(ctx, "user@host/*"); err != nil {
		t.Errorf("ListKeys(\"user@host/*\") failed: %v", err)
	}

	// Non-canonical and malformed keyexprs fail with ErrInvalidArgument.
	for _, bad := range []string{
		// Structure.
		"", "/", "/a", "a/", "a//b",
		// Forbidden characters.
		"a?b/*", "a#b", "a[b", "a]b/**",
		// Control bytes and invalid UTF-8.
		"a\x00b/*", "a\nb", "a\x7fb/*", "a\xc2\x85b/*", "a\xff/*",
		// Navigation and admin segments.
		".", "..", "a/./b", "a/../b", "@admin", "a/@b/*",
		// Non-canonical or malformed wildcards.
		"$*", "a/$*/b", "a$*$*b", "a/**/**", "a/**/*", "a*b", "a$b", "a$",
		// Reserved store prefixes.
		"kv_store", "kv_store/a/*", "kv_store_repl/a/*",
	} {
		if _, err := store.ListKeys(ctx, bad); !errors.Is(err, kvstore.ErrInvalidArgument) {
			t.Errorf("ListKeys(%q) err = %v, want ErrInvalidArgument", bad, err)
		}
	}

	// Every key-expression entry point shares the same validation.
	for _, bad := range []string{"", "a//b", "a?b", "a/**/**", "kv_store/a/*"} {
		if _, err := store.GetAllProto(ctx, bad); !errors.Is(err, kvstore.ErrInvalidArgument) {
			t.Errorf("GetAllProto(%q) err = %v, want ErrInvalidArgument", bad, err)
		}
		if err := store.DeleteMatching(ctx, bad); !errors.Is(err, kvstore.ErrInvalidArgument) {
			t.Errorf("DeleteMatching(%q) err = %v, want ErrInvalidArgument", bad, err)
		}
		if _, err := kvstore.SubscribeProto(store, bad, func(string, *anypb.Any) {}); !errors.Is(err, kvstore.ErrInvalidArgument) {
			t.Errorf("SubscribeProto(%q) err = %v, want ErrInvalidArgument", bad, err)
		}
	}

	// A custom store rejects expressions carrying its own prefix while accepting
	// look-alikes that only share leading characters or segments.
	custom, err := kvstore.Open(ctx, fake, kvstore.Custom("capture/results"))
	if err != nil {
		t.Fatalf("Open(Custom) failed: %v", err)
	}
	for _, bad := range []string{"capture/results", "capture/results/*", "capture/results/a/**"} {
		if _, err := custom.ListKeys(ctx, bad); !errors.Is(err, kvstore.ErrInvalidArgument) {
			t.Errorf("custom.ListKeys(%q) err = %v, want ErrInvalidArgument", bad, err)
		}
		if _, err := custom.GetAllProto(ctx, bad); !errors.Is(err, kvstore.ErrInvalidArgument) {
			t.Errorf("custom.GetAllProto(%q) err = %v, want ErrInvalidArgument", bad, err)
		}
		if err := custom.DeleteMatching(ctx, bad); !errors.Is(err, kvstore.ErrInvalidArgument) {
			t.Errorf("custom.DeleteMatching(%q) err = %v, want ErrInvalidArgument", bad, err)
		}
		if _, err := kvstore.SubscribeProto(custom, bad, func(string, *anypb.Any) {}); !errors.Is(err, kvstore.ErrInvalidArgument) {
			t.Errorf("custom.SubscribeProto(%q) err = %v, want ErrInvalidArgument", bad, err)
		}
	}
	for _, good := range []string{"capture/*", "capture/results_2/*", "capture_results/*"} {
		if _, err := custom.ListKeys(ctx, good); err != nil {
			t.Errorf("custom.ListKeys(%q) failed: %v", good, err)
		}
	}
}

func TestSubscribeProtoOnDeleteReceivesDeleteMatchingKeyExpr(t *testing.T) {
	ctx := context.Background()
	store, err := kvstore.Open(ctx, fakekvstore.New(), kvstore.Local())
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	var exact, wild []string
	for _, tc := range []struct {
		expr string
		got  *[]string
	}{{"ns/a/1", &exact}, {"ns/**", &wild}} {
		sub, err := kvstore.SubscribeProto(
			store,
			tc.expr,
			func(string, *anypb.Any) {},
			kvstore.WithOnDelete(func(key string) { *tc.got = append(*tc.got, key) }),
		)
		if err != nil {
			t.Fatalf("SubscribeProto(%q) failed: %v", tc.expr, err)
		}
		t.Cleanup(func() {
			if err := sub.Close(); err != nil {
				t.Errorf("Close(%q) failed: %v", tc.expr, err)
			}
		})
	}
	for _, k := range []string{"ns/a/1", "ns/a/2"} {
		if err := store.SetProto(ctx, k, wrapperspb.String(k)); err != nil {
			t.Fatalf("SetProto(%q) failed: %v", k, err)
		}
	}
	if err := store.Delete(ctx, "ns/a/1"); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	// The second DeleteMatching deletes nothing and must still deliver the
	// wildcard notification once.
	for range 2 {
		if err := store.DeleteMatching(ctx, "ns/a/**"); err != nil {
			t.Fatalf("DeleteMatching failed: %v", err)
		}
	}
	want := []string{"ns/a/1", "ns/a/**", "ns/a/**"}
	if !slices.Equal(exact, want) {
		t.Errorf("onDelete for %q = %v, want %v", "ns/a/1", exact, want)
	}
	if !slices.Equal(wild, want) {
		t.Errorf("onDelete for %q = %v, want %v", "ns/**", wild, want)
	}

	// Broader parent-store wildcard deletes cannot be stripped to a nested child
	// store's prefix and are not delivered to the child subscriber.
	nestedFake := fakekvstore.New()
	parentStore, err := kvstore.Open(ctx, nestedFake, kvstore.Custom("a"))
	if err != nil {
		t.Fatalf("Open(Custom(a)) failed: %v", err)
	}
	childStore, err := kvstore.Open(ctx, nestedFake, kvstore.Custom("a/b"))
	if err != nil {
		t.Fatalf("Open(Custom(a/b)) failed: %v", err)
	}
	var childDeletes []string
	childSub, err := kvstore.SubscribeProto(
		childStore,
		"c",
		func(string, *anypb.Any) {},
		kvstore.WithOnDelete(func(key string) { childDeletes = append(childDeletes, key) }),
	)
	if err != nil {
		t.Fatalf("child SubscribeProto failed: %v", err)
	}
	t.Cleanup(func() {
		if err := childSub.Close(); err != nil {
			t.Errorf("childSub.Close failed: %v", err)
		}
	})
	if err := childStore.SetProto(ctx, "c", wrapperspb.String("v")); err != nil {
		t.Fatalf("child SetProto failed: %v", err)
	}
	if err := parentStore.DeleteMatching(ctx, "**"); err != nil {
		t.Fatalf("parent DeleteMatching failed: %v", err)
	}
	if len(childDeletes) != 0 {
		t.Errorf("child store received parent-prefix wildcard delete notifications: %v", childDeletes)
	}
}

type embeddedDynamic struct {
	*dynamicpb.Message
}

type embeddedGenerated struct {
	*wrapperspb.StringValue
}

type nilTypeMessageType struct {
	protoreflect.MessageType
}

type nilTypeReflect struct {
	protoreflect.Message
}

func (nilTypeReflect) Type() protoreflect.MessageType {
	return (*nilTypeMessageType)(nil)
}

type nilTypeMessage struct {
	wrapperspb.StringValue
}

func (m *nilTypeMessage) ProtoReflect() protoreflect.Message {
	return nilTypeReflect{m.StringValue.ProtoReflect()}
}

type nilNewMessageType struct {
	protoreflect.MessageType
}

func (nilNewMessageType) New() protoreflect.Message {
	return nil
}

type nilNewReflect struct {
	protoreflect.Message
}

func (r nilNewReflect) Type() protoreflect.MessageType {
	return nilNewMessageType{r.Message.Type()}
}

type nilNewMessage struct {
	wrapperspb.StringValue
}

func (m *nilNewMessage) ProtoReflect() protoreflect.Message {
	return nilNewReflect{m.StringValue.ProtoReflect()}
}

func TestSubscribeProtoRejectsUnsupportedMessageTypes(t *testing.T) {
	store, err := kvstore.Open(context.Background(), fakekvstore.New(), kvstore.Local())
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	tests := []struct {
		name      string
		wantMsg   string
		subscribe func() (*kvstore.Subscription, error)
	}{
		{
			name:    "dynamicpb",
			wantMsg: "valid descriptor",
			subscribe: func() (*kvstore.Subscription, error) {
				return kvstore.SubscribeProto(store, "k/*", func(string, *dynamicpb.Message) {})
			},
		},
		{
			name:    "embedded_nil_dynamicpb",
			wantMsg: "valid descriptor",
			subscribe: func() (*kvstore.Subscription, error) {
				return kvstore.SubscribeProto(store, "k/*", func(string, *embeddedDynamic) {})
			},
		},
		{
			name:    "typed_nil_message_type",
			wantMsg: "valid descriptor",
			subscribe: func() (*kvstore.Subscription, error) {
				return kvstore.SubscribeProto(store, "k/*", func(string, *nilTypeMessage) {})
			},
		},
		{
			name:    "nil_new_message",
			wantMsg: "valid descriptor",
			subscribe: func() (*kvstore.Subscription, error) {
				return kvstore.SubscribeProto(store, "k/*", func(string, *nilNewMessage) {})
			},
		},
		{
			name:    "embedded_generated",
			wantMsg: "does not match protobuf reflection instance",
			subscribe: func() (*kvstore.Subscription, error) {
				return kvstore.SubscribeProto(store, "k/*", func(string, *embeddedGenerated) {})
			},
		},
		{
			name:    "non_pointer_value",
			wantMsg: "concrete protobuf message pointer",
			subscribe: func() (*kvstore.Subscription, error) {
				return kvstore.SubscribeProto(store, "k/*", func(string, embeddedGenerated) {})
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sub, err := tc.subscribe()
			if !errors.Is(err, kvstore.ErrInvalidArgument) || !strings.Contains(err.Error(), "SubscribeProto") || !strings.Contains(err.Error(), tc.wantMsg) {
				t.Errorf("SubscribeProto err = %v, want ErrInvalidArgument mentioning SubscribeProto and %q", err, tc.wantMsg)
			}
			if sub != nil {
				t.Errorf("SubscribeProto returned a non-nil Subscription alongside err = %v", err)
			}
		})
	}
}

type spyBackend struct {
	kvstorev1.Backend
	calls       int
	got         kvstorev1.SetOptions
	hasDeadline bool
	listKeys    []string
}

func (s *spyBackend) SetAny(ctx context.Context, key string, value *anypb.Any, opts kvstorev1.SetOptions) error {
	s.calls++
	s.got = opts
	_, s.hasDeadline = ctx.Deadline()
	return s.Backend.SetAny(ctx, key, value, opts)
}

func (s *spyBackend) ListKeys(ctx context.Context, keyExpr string) ([]string, error) {
	if s.listKeys != nil {
		return slices.Clone(s.listKeys), nil
	}
	return s.Backend.ListKeys(ctx, keyExpr)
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

func TestListKeysDeduplicatesUnsortedReplies(t *testing.T) {
	op := &spyOpener{Fake: fakekvstore.New()}
	store, err := kvstore.Open(context.Background(), op, kvstore.Local())
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	op.spy.listKeys = []string{"dup/b", "dup/a", "dup/b", "dup/a", "dup/c"}
	got, err := store.ListKeys(context.Background(), "dup/**")
	if err != nil {
		t.Fatalf("ListKeys failed: %v", err)
	}
	slices.Sort(got)
	want := []string{"dup/a", "dup/b", "dup/c"}
	if !slices.Equal(got, want) {
		t.Errorf("ListKeys = %v, want %v", got, want)
	}
}
