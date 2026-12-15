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

package kvstore

import (
	"testing"
)

func TestMakeKey(t *testing.T) {
	tests := []struct {
		name     string
		parts    []string
		expected string
	}{
		{
			name:     "some parts without slashes and some without",
			parts:    []string{"/foo", "bar", "baz/"},
			expected: "foo/bar/baz",
		},
		{
			name:     "no slashes present",
			parts:    []string{"foo", "bar", "baz"},
			expected: "foo/bar/baz",
		},
		{
			name:     "multiple slashes",
			parts:    []string{"///foo", "bar///", "///baz///"},
			expected: "foo/bar/baz",
		},
		{
			name:     "single slashes on both sides",
			parts:    []string{"/foo/", "/bar/", "/baz/"},
			expected: "foo/bar/baz",
		},
		{
			name:     "empty part in middle",
			parts:    []string{"foo", "", "bar"},
			expected: "foo/bar",
		},
		{
			name:     "slashes only part in middle",
			parts:    []string{"foo", "///", "bar"},
			expected: "foo/bar",
		},
		{
			name:     "only slashes across all parts",
			parts:    []string{"///", "///", "///"},
			expected: "",
		},
		{
			name:     "no parts",
			parts:    []string{},
			expected: "",
		},
		{
			name:     "internal slash preserved",
			parts:    []string{"foo/bar", "baz"},
			expected: "foo/bar/baz",
		},
		{
			name:     "dot-dot does not collapse preceding namespace",
			parts:    []string{"tenant_a", "..", "tenant_b"},
			expected: "tenant_a/../tenant_b",
		},
		{
			name:     "leading dot-dot preserved without slash normalization collapse",
			parts:    []string{"..", "0", "0"},
			expected: "../0/0",
		},
		{
			name:     "single dot preserved literally",
			parts:    []string{"a", ".", "b"},
			expected: "a/./b",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			actual := MakeKey(tc.parts...)
			if actual != tc.expected {
				t.Errorf("MakeKey() = %v, expected %v", actual, tc.expected)
			}
		})
	}
}

func TestValidZenohKeyAndKeyexpr(t *testing.T) {
	cases := []struct {
		in       string
		wantKey  bool
		wantExpr bool
	}{
		// Valid keys (also valid keyexprs).
		{"a", true, true},
		{"a/b/c", true, true},
		{"kv_store/workcell-1/config.v2", true, true},
		{"bracket[0]/paren(1)", true, true},
		{"utf8/caf\xc3\xa9/\xf0\x9f\x9a\x80", true, true},
		// Valid wildcard keyexprs only.
		{"*", false, true},
		{"**", false, true},
		{"$*", false, true},
		{"a/*/b", false, true},
		{"a/**/b", false, true},
		{"a/**/**/missing", false, true},
		{"cam_a/$*/meta", false, true},
		{"cam_a/frame_$*2/*", false, true},
		{"a/b$*/c", false, true},
		{"grp/a$*$*c", false, true},
		{"key_$*", false, true},
		// Invalid for both keys and keyexprs.
		{"", false, false},
		{"/", false, false},
		{"/a/b", false, false},
		{"a/b/", false, false},
		{"/a/*", false, false},
		{"a/*/", false, false},
		{"a//b", false, false},
		{"?", false, false},
		{"#", false, false},
		{"a?b", false, false},
		{"a#b", false, false},
		{"a/?/b", false, false},
		{"a/#/b", false, false},
		{"a*b", false, false},
		{"*a", false, false},
		{"a*", false, false},
		{"***", false, false},
		{"$", false, false},
		{"a$b", false, false},
		{"a$", false, false},
		{"$$*", false, false},
		{"a$**", false, false},
		{"a\x00b", false, false},
		{"a/\x00/b", false, false},
		{"\xff", false, false},
		{"a/\xff/b", false, false},
		{"a/\xed\xa0\x80/b", false, false},
	}
	for _, tc := range cases {
		if got := ValidZenohKey(tc.in) == nil; got != tc.wantKey {
			t.Errorf("ValidZenohKey(%q) ok = %v, want %v", tc.in, got, tc.wantKey)
		}
		if got := ValidZenohKeyexpr(tc.in) == nil; got != tc.wantExpr {
			t.Errorf("ValidZenohKeyexpr(%q) ok = %v, want %v", tc.in, got, tc.wantExpr)
		}
	}
}
