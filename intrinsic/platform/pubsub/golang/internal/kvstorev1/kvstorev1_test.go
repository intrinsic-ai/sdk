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

package kvstorev1_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"intrinsic/platform/pubsub/golang/internal/kvstorev1"
	v0kvstore "intrinsic/platform/pubsub/golang/kvstore"
)

func TestStripStorePrefix(t *testing.T) {
	tests := []struct {
		fullKey     string
		storePrefix string
		wantKey     string
		wantOK      bool
	}{
		{"kv_store/a/b", "kv_store", "a/b", true},
		{"kv_store/a", "kv_store", "a", true},
		{"kv_store_repl/cell_1/cfg", "kv_store_repl/cell_1", "cfg", true},
		{"kv_store", "kv_store", "", false},
		{"kv_store/", "kv_store", "", false},
		{"/a", "", "", false},
		{"kv_store_other/a", "kv_store", "", false},
		{"other/a", "kv_store", "", false},
	}
	for _, tc := range tests {
		got, ok := kvstorev1.StripStorePrefix(tc.fullKey, tc.storePrefix)
		if got != tc.wantKey || ok != tc.wantOK {
			t.Errorf("StripStorePrefix(%q, %q) = (%q, %v), want (%q, %v)",
				tc.fullKey, tc.storePrefix, got, ok, tc.wantKey, tc.wantOK)
		}
	}
}

func TestCheckContext(t *testing.T) {
	if err := kvstorev1.CheckContext(nil, "get", "k"); err != nil {
		t.Errorf("CheckContext(nil) = %v, want nil", err)
	}
	if err := kvstorev1.CheckContext(context.Background(), "get", "k"); err != nil {
		t.Errorf("CheckContext(Background) = %v, want nil", err)
	}

	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelErr := kvstorev1.CheckContext(cancelCtx, "get", "k")
	if !errors.Is(cancelErr, context.Canceled) {
		t.Errorf("CheckContext(canceled) = %v, want context.Canceled", cancelErr)
	}
	if errors.Is(cancelErr, v0kvstore.ErrDeadlineExceeded) {
		t.Errorf("CheckContext(canceled) = %v, must not match ErrDeadlineExceeded", cancelErr)
	}

	deadlineCtx, deadlineCancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer deadlineCancel()
	deadlineErr := kvstorev1.CheckContext(deadlineCtx, "get", "k")
	if !errors.Is(deadlineErr, v0kvstore.ErrDeadlineExceeded) || !errors.Is(deadlineErr, context.DeadlineExceeded) {
		t.Errorf("CheckContext(expired) = %v, want both ErrDeadlineExceeded and context.DeadlineExceeded", deadlineErr)
	}
}

func TestNormalizeDeadlineErr(t *testing.T) {
	if err := kvstorev1.NormalizeDeadlineErr(nil); err != nil {
		t.Errorf("NormalizeDeadlineErr(nil) = %v, want nil", err)
	}

	other := errors.New("other")
	if got := kvstorev1.NormalizeDeadlineErr(other); got != other {
		t.Errorf("NormalizeDeadlineErr(other) = %v, want %v", got, other)
	}

	fromKV := kvstorev1.NormalizeDeadlineErr(v0kvstore.ErrDeadlineExceeded)
	if !errors.Is(fromKV, v0kvstore.ErrDeadlineExceeded) || !errors.Is(fromKV, context.DeadlineExceeded) {
		t.Errorf("NormalizeDeadlineErr(ErrDeadlineExceeded) = %v, want both deadline errors", fromKV)
	}

	fromCtx := kvstorev1.NormalizeDeadlineErr(context.DeadlineExceeded)
	if !errors.Is(fromCtx, v0kvstore.ErrDeadlineExceeded) || !errors.Is(fromCtx, context.DeadlineExceeded) {
		t.Errorf("NormalizeDeadlineErr(context.DeadlineExceeded) = %v, want both deadline errors", fromCtx)
	}

	alreadyBoth := kvstorev1.NormalizeDeadlineErr(fromKV)
	if alreadyBoth != fromKV {
		t.Errorf("NormalizeDeadlineErr(alreadyBoth) re-wrapped error: got %v, want %v", alreadyBoth, fromKV)
	}
}

func TestMatchesKeyExprAndIntersect(t *testing.T) {
	matchTests := []struct {
		pattern string
		key     string
		want    bool
	}{
		{"a/b", "a/b", true},
		{"a/*", "a/b", true},
		{"a/*", "a/b/c", false},
		{"a/**", "a", true},
		{"a/**/z", "a/b/c/z", true},
		{"a/**/z", "a/b/y", false},
		{"a$*a", "a", false},
		{"a$*a", "aba", true},
		{"cam_$*_mid_$*_rgb", "cam_1_mid_2_rgb", true},
		{"cam_$*_mid_$*_rgb", "cam_1_rgb", false},
	}
	for _, tc := range matchTests {
		if got := kvstorev1.MatchesKeyExpr(tc.pattern, tc.key); got != tc.want {
			t.Errorf("MatchesKeyExpr(%q, %q) = %v, want %v", tc.pattern, tc.key, got, tc.want)
		}
	}

	intersectTests := []struct {
		a, b string
		want bool
	}{
		{"a/b", "a/b", true},
		{"a/b", "a/c", false},
		{"a/**", "a/b/c", true},
		{"a/**", "b/**", false},
		{"a/*/c", "a/b/**", true},
		{"a/foo$*", "a/$*bar", true},
		{"a/foo$*", "a/baz$*", false},
		{"a/$*foo", "a/$*bar", false},
		{"**", "x/y", true},
	}
	for _, tc := range intersectTests {
		aSegs, bSegs := strings.Split(tc.a, "/"), strings.Split(tc.b, "/")
		if got := kvstorev1.KeyExprSegmentsIntersect(aSegs, bSegs); got != tc.want {
			t.Errorf("KeyExprSegmentsIntersect(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
		if got := kvstorev1.KeyExprSegmentsIntersect(bSegs, aSegs); got != tc.want {
			t.Errorf("KeyExprSegmentsIntersect(%q, %q) = %v, want %v", tc.b, tc.a, got, tc.want)
		}
	}
}
