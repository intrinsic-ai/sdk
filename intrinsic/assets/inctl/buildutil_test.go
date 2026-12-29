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

package buildutil

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bazelbuild/buildtools/build"
	"github.com/google/go-cmp/cmp"
)

func TestEnsureVisibility(t *testing.T) {
	tests := []struct {
		name   string
		rule   string
		labels []string
		want   string
	}{
		{
			name:   "no_labels",
			rule:   `filegroup(name = "a")`,
			labels: nil,
			want:   `filegroup(name = "a")`,
		},
		{
			name:   "no_visibility",
			rule:   `filegroup(name = "a")`,
			labels: []string{"//foo:__pkg__"},
			want: `filegroup(
    name = "a",
    visibility = ["//foo:__pkg__"],
)`,
		},
		{
			name: "already_visible",
			rule: `filegroup(
    name = "a",
    visibility = ["//foo:__pkg__"],  # keep
)`,
			labels: []string{"//foo:__pkg__"},
			want: `filegroup(
    name = "a",
    visibility = ["//foo:__pkg__"],  # keep
)`,
		},
		{
			name: "label_added",
			rule: `filegroup(
    name = "a",
    visibility = ["//bar:__pkg__"],
)`,
			labels: []string{"//foo:__pkg__"},
			want: `filegroup(
    name = "a",
    visibility = [
        "//bar:__pkg__",
        "//foo:__pkg__",
    ],
)`,
		},
		{
			name: "public_kept",
			rule: `filegroup(
    name = "a",
    visibility = ["//visibility:public"],
)`,
			labels: []string{"//foo:__pkg__"},
			want: `filegroup(
    name = "a",
    visibility = ["//visibility:public"],
)`,
		},
		{
			name: "private_replaced",
			rule: `filegroup(
    name = "a",
    visibility = ["//visibility:private"],
)`,
			labels: []string{"//foo:__pkg__"},
			want: `filegroup(
    name = "a",
    visibility = ["//foo:__pkg__"],
)`,
		},
		{
			name:   "private_set_if_missing",
			rule:   `filegroup(name = "a")`,
			labels: []string{"//visibility:private"},
			want: `filegroup(
    name = "a",
    visibility = ["//visibility:private"],
)`,
		},
		{
			name: "private_not_added",
			rule: `filegroup(
    name = "a",
    visibility = ["//bar:__pkg__"],
)`,
			labels: []string{"//visibility:private"},
			want: `filegroup(
    name = "a",
    visibility = ["//bar:__pkg__"],
)`,
		},
		{
			name: "not_a_list",
			rule: `filegroup(
    name = "a",
    visibility = VISIBILITY,
)`,
			labels: []string{"//foo:__pkg__"},
			want: `filegroup(
    name = "a",
    visibility = VISIBILITY,
)`,
		},
		{
			name: "list_with_non_string",
			rule: `filegroup(
    name = "a",
    visibility = [
        "//bar:__pkg__",
        EXTRA,
    ],
)`,
			labels: []string{"//foo:__pkg__"},
			want: `filegroup(
    name = "a",
    visibility = [
        "//bar:__pkg__",
        EXTRA,
    ],
)`,
		},
		{
			name: "private_and_other_kept",
			rule: `filegroup(
    name = "a",
    visibility = [
        "//visibility:private",
        "//bar:__pkg__",
    ],
)`,
			labels: []string{"//foo:__pkg__"},
			want: `filegroup(
    name = "a",
    visibility = [
        "//bar:__pkg__",
        "//foo:__pkg__",
        "//visibility:private",
    ],
)`,
		},
		{
			name: "partial_multi_label_add",
			rule: `filegroup(
    name = "a",
    visibility = ["//bar:__pkg__"],
)`,
			labels: []string{"//bar:__pkg__", "//foo:__pkg__"},
			want: `filegroup(
    name = "a",
    visibility = [
        "//bar:__pkg__",
        "//foo:__pkg__",
    ],
)`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, err := build.ParseBuild("BUILD", []byte(tc.rule))
			if err != nil {
				t.Fatalf("build.ParseBuild() unexpected error: %v", err)
			}
			EnsureVisibility(f.Rules("")[0], tc.labels)
			if diff := cmp.Diff(tc.want+"\n", string(build.Format(f))); diff != "" {
				t.Errorf("EnsureVisibility() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// parseRule parses content, which must have at least one rule, and returns the
// file and its first rule.
func parseRule(t *testing.T, content string) (*build.File, *build.Rule) {
	t.Helper()
	f := parseFile(t, content)
	rules := f.Rules("")
	if len(rules) == 0 {
		t.Fatalf("no rule in %q", content)
	}
	return f, rules[0]
}

func parseFile(t *testing.T, content string) *build.File {
	t.Helper()
	f, err := build.ParseBuild("BUILD", []byte(content))
	if err != nil {
		t.Fatalf("build.ParseBuild() unexpected error: %v", err)
	}
	return f
}

func TestFindOrCreateRuleByName(t *testing.T) {
	tests := []struct {
		name    string
		content string
		kind    string
		rule    string
		want    string
		wantErr bool
	}{
		{
			name:    "empty_file",
			content: "",
			kind:    "filegroup",
			rule:    "b",
			want: `filegroup(name = "b")
`,
		},
		{
			name: "existing_rule",
			content: `filegroup(
    name = "b",
    srcs = ["b.txt"],
)
`,
			kind: "filegroup",
			rule: "b",
			want: `filegroup(
    name = "b",
    srcs = ["b.txt"],
)
`,
		},
		{
			name: "kind_conflict",
			content: `filegroup(name = "b")
`,
			kind:    "genrule",
			rule:    "b",
			wantErr: true,
		},
		{
			name: "inserted_in_order",
			content: `filegroup(name = "a")

filegroup(name = "c")
`,
			kind: "filegroup",
			rule: "b",
			want: `filegroup(name = "a")

filegroup(name = "b")

filegroup(name = "c")
`,
		},
		{
			name: "appended_to_ordered_file",
			content: `filegroup(name = "a")
`,
			kind: "filegroup",
			rule: "b",
			want: `filegroup(name = "a")

filegroup(name = "b")
`,
		},
		{
			name: "appended_to_unordered_file",
			content: `filegroup(name = "c")

filegroup(name = "a")
`,
			kind: "filegroup",
			rule: "b",
			want: `filegroup(name = "c")

filegroup(name = "a")

filegroup(name = "b")
`,
		},
		{
			name: "inserted_first_ignoring_unnamed_call",
			content: `package(default_visibility = ["//visibility:public"])

filegroup(name = "b")
`,
			kind: "filegroup",
			rule: "a",
			want: `package(default_visibility = ["//visibility:public"])

filegroup(name = "a")

filegroup(name = "b")
`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := parseFile(t, tc.content)
			rule, err := FindOrCreateRuleByName(f, tc.kind, tc.rule)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("FindOrCreateRuleByName() succeeded, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("FindOrCreateRuleByName() unexpected error: %v", err)
			}
			if rule.Kind() != tc.kind || rule.Name() != tc.rule {
				t.Errorf("FindOrCreateRuleByName() = %s %q, want %s %q", rule.Kind(), rule.Name(), tc.kind, tc.rule)
			}
			if diff := cmp.Diff(tc.want, string(build.Format(f))); diff != "" {
				t.Errorf("FindOrCreateRuleByName() file mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestEnsureLoad(t *testing.T) {
	tests := []struct {
		name    string
		content string
		module  string
		symbol  string
		want    string
	}{
		{
			name:    "empty_file",
			content: "",
			module:  "//b:defs.bzl",
			symbol:  "b_rule",
			want: `load("//b:defs.bzl", "b_rule")
`,
		},
		{
			name: "already_loaded",
			content: `load("//b:defs.bzl", "b_rule")
`,
			module: "//b:defs.bzl",
			symbol: "b_rule",
			want: `load("//b:defs.bzl", "b_rule")
`,
		},
		{
			name: "already_loaded_from_other_module",
			content: `load("//other:defs.bzl", "b_rule")
`,
			module: "//b:defs.bzl",
			symbol: "b_rule",
			want: `load("//other:defs.bzl", "b_rule")
`,
		},
		{
			name: "inserted_with_no_existing_loads",
			content: `filegroup(name = "a")
`,
			module: "//b:defs.bzl",
			symbol: "b_rule",
			want: `load("//b:defs.bzl", "b_rule")

filegroup(name = "a")
`,
		},
		{
			name: "added_to_load_of_module",
			content: `load("//b:defs.bzl", "b_rule")
`,
			module: "//b:defs.bzl",
			symbol: "c_rule",
			want: `load("//b:defs.bzl", "b_rule", "c_rule")
`,
		},
		{
			name: "inserted_in_order",
			content: `load("//a:defs.bzl", "a_rule")
load("//c:defs.bzl", "c_rule")

a_rule(name = "a")
`,
			module: "//b:defs.bzl",
			symbol: "b_rule",
			want: `load("//a:defs.bzl", "a_rule")
load("//b:defs.bzl", "b_rule")
load("//c:defs.bzl", "c_rule")

a_rule(name = "a")
`,
		},
		{
			name: "after_last_load_of_unordered_file",
			content: `load("//c:defs.bzl", "c_rule")
load("//a:defs.bzl", "a_rule")

a_rule(name = "a")
`,
			module: "//b:defs.bzl",
			symbol: "b_rule",
			want: `load("//c:defs.bzl", "c_rule")
load("//a:defs.bzl", "a_rule")
load("//b:defs.bzl", "b_rule")

a_rule(name = "a")
`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := parseFile(t, tc.content)
			EnsureLoad(f, tc.module, tc.symbol)
			// FormatWithoutRewriting avoids build.Format's sortLoadStatements
			// rewrite, which would mask EnsureLoad's insertion order.
			if diff := cmp.Diff(tc.want, string(build.FormatWithoutRewriting(f))); diff != "" {
				t.Errorf("EnsureLoad() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestRemoveLoad(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name: "symbol_removed",
			content: `load("//b:defs.bzl", "b_rule", "c_rule")
`,
			want: `load("//b:defs.bzl", "c_rule")
`,
		},
		{
			name: "empty_load_removed",
			content: `load("//a:defs.bzl", "a_rule")
load("//b:defs.bzl", "b_rule")
`,
			want: `load("//a:defs.bzl", "a_rule")
`,
		},
		{
			name: "other_module_kept",
			content: `load("//a:defs.bzl", "b_rule")
`,
			want: `load("//a:defs.bzl", "b_rule")
`,
		},
		{
			name: "missing_symbol_and_non_load_kept",
			content: `load("//b:defs.bzl", "c_rule")

filegroup(name = "a")
`,
			want: `load("//b:defs.bzl", "c_rule")

filegroup(name = "a")
`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := parseFile(t, tc.content)
			RemoveLoad(f, "//b:defs.bzl", "b_rule")
			if diff := cmp.Diff(tc.want, string(build.Format(f))); diff != "" {
				t.Errorf("RemoveLoad() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestRemoveRule(t *testing.T) {
	content := `filegroup(name = "a")

filegroup(name = "b")

genrule(name = "c")
`
	tests := []struct {
		name string
		kind string
		rule string
		want string
	}{
		{
			name: "removed",
			kind: "filegroup",
			rule: "b",
			want: `filegroup(name = "a")

genrule(name = "c")
`,
		},
		{
			name: "other_kind_kept",
			kind: "filegroup",
			rule: "c",
			want: content,
		},
		{
			name: "missing",
			kind: "filegroup",
			rule: "d",
			want: content,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := parseFile(t, content)
			RemoveRule(f, tc.kind, tc.rule)
			if diff := cmp.Diff(tc.want, string(build.Format(f))); diff != "" {
				t.Errorf("RemoveRule() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSetAttrPreservingComments(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name: "new_attribute",
			content: `filegroup(name = "a")
`,
			want: `filegroup(
    name = "a",
    testonly = "new",
)
`,
		},
		{
			name: "comment_kept",
			content: `filegroup(
    name = "a",
    testonly = "old",  # keep
)
`,
			want: `filegroup(
    name = "a",
    testonly = "new",  # keep
)
`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, rule := parseRule(t, tc.content)
			SetAttrPreservingComments(rule, "testonly", &build.StringExpr{Value: "new"})
			if diff := cmp.Diff(tc.want, string(build.Format(f))); diff != "" {
				t.Errorf("SetAttrPreservingComments() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestUpdateStringListAttr(t *testing.T) {
	tests := []struct {
		name    string
		content string
		values  []string
		want    string
	}{
		{
			name: "new_attribute_sorted_and_deduplicated",
			content: `filegroup(name = "a")
`,
			values: []string{"c", "b", "c"},
			want: `filegroup(
    name = "a",
    srcs = [
        "b",
        "c",
    ],
)
`,
		},
		{
			name: "stale_dropped_and_comments_kept",
			content: `filegroup(
    name = "a",
    srcs = [
        "stale",
        "c",  # keep
    ],
)
`,
			values: []string{"c", "b"},
			want: `filegroup(
    name = "a",
    srcs = [
        "b",
        "c",  # keep
    ],
)
`,
		},
		{
			name: "non_list_replaced",
			content: `filegroup(
    name = "a",
    srcs = glob(["*.txt"]),
)
`,
			values: []string{"b"},
			want: `filegroup(
    name = "a",
    srcs = ["b"],
)
`,
		},
		{
			name: "empty_values",
			content: `filegroup(
    name = "a",
    srcs = ["old"],
)
`,
			values: nil,
			want: `filegroup(
    name = "a",
    srcs = [],
)
`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, rule := parseRule(t, tc.content)
			UpdateStringListAttr(rule, "srcs", tc.values)
			if diff := cmp.Diff(tc.want, string(build.Format(f))); diff != "" {
				t.Errorf("UpdateStringListAttr() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestReadOrCreateBuildFile(t *testing.T) {
	symlinkSetup := func(file string, createTarget bool) func(t *testing.T, dir string) {
		return func(t *testing.T, dir string) {
			t.Helper()
			targetPath := filepath.Join(dir, "target")
			if createTarget {
				if err := os.WriteFile(targetPath, []byte(`filegroup(name = "a")`), 0o644); err != nil {
					t.Fatalf("failed to write target: %v", err)
				}
			}
			if err := os.Symlink(targetPath, filepath.Join(dir, file)); err != nil {
				t.Fatalf("failed to symlink %s: %v", file, err)
			}
		}
	}

	tests := []struct {
		name        string
		pkg         string
		files       map[string]string
		setup       func(t *testing.T, dir string)
		wantFile    string
		wantRules   int
		wantExisted bool
		wantErr     bool
	}{
		{
			name:        "no_build_file",
			wantFile:    "BUILD.bazel",
			wantRules:   0,
			wantExisted: false,
		},
		{
			name:        "build",
			files:       map[string]string{"BUILD": `filegroup(name = "a")`},
			wantFile:    "BUILD",
			wantRules:   1,
			wantExisted: true,
		},
		{
			name: "build_bazel_preferred",
			files: map[string]string{
				"BUILD":       `filegroup(name = "a")`,
				"BUILD.bazel": `filegroup(name = "a")` + "\n" + `filegroup(name = "b")`,
			},
			wantFile:    "BUILD.bazel",
			wantRules:   2,
			wantExisted: true,
		},
		{
			name:        "subpackage",
			pkg:         "foo/bar",
			files:       map[string]string{"foo/bar/BUILD": `filegroup(name = "a")`},
			wantFile:    "foo/bar/BUILD",
			wantRules:   1,
			wantExisted: true,
		},
		{
			name: "build_bazel_is_directory_rejected",
			setup: func(t *testing.T, dir string) {
				t.Helper()
				if err := os.Mkdir(filepath.Join(dir, "BUILD.bazel"), 0o755); err != nil {
					t.Fatalf("failed to mkdir BUILD.bazel: %v", err)
				}
			},
			wantErr: true,
		},
		{
			name: "symlinked_parent_dir_escaping_root_rejected",
			pkg:  "linked",
			setup: func(t *testing.T, dir string) {
				t.Helper()
				outside := t.TempDir()
				if err := os.WriteFile(filepath.Join(outside, "BUILD.bazel"), []byte(`filegroup(name = "a")`), 0o644); err != nil {
					t.Fatalf("failed to write outside BUILD.bazel: %v", err)
				}
				if err := os.Symlink(outside, filepath.Join(dir, "linked")); err != nil {
					t.Fatalf("failed to create symlink: %v", err)
				}
			},
			wantErr: true,
		},
		{name: "live_build_bazel_symlink_rejected", setup: symlinkSetup("BUILD.bazel", true), wantErr: true},
		{name: "dangling_build_bazel_symlink_rejected", setup: symlinkSetup("BUILD.bazel", false), wantErr: true},
		{name: "live_build_symlink_rejected", setup: symlinkSetup("BUILD", true), wantErr: true},
		{name: "dangling_build_symlink_rejected", setup: symlinkSetup("BUILD", false), wantErr: true},
		{
			name:    "parse_error",
			files:   map[string]string{"BUILD.bazel": "def broken("},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for rel, content := range tc.files {
				full := filepath.Join(dir, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatalf("failed to mkdir %q: %v", filepath.Dir(full), err)
				}
				if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
					t.Fatalf("failed to write %q: %v", rel, err)
				}
			}
			if tc.setup != nil {
				tc.setup(t, dir)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatalf("os.OpenRoot() unexpected error: %v", err)
			}
			defer root.Close()
			gotPath, f, existed, err := ReadOrCreateBuildFile(root, tc.pkg)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ReadOrCreateBuildFile(%q) succeeded, want error", tc.pkg)
				}
				return
			}
			if err != nil {
				t.Fatalf("ReadOrCreateBuildFile(%q) unexpected error: %v", tc.pkg, err)
			}
			if gotPath != tc.wantFile {
				t.Errorf("ReadOrCreateBuildFile() path = %q, want %q", gotPath, tc.wantFile)
			}
			if wantAbs := filepath.Join(dir, filepath.FromSlash(tc.wantFile)); f.Path != wantAbs {
				t.Errorf("ReadOrCreateBuildFile() f.Path = %q, want %q", f.Path, wantAbs)
			}
			if existed != tc.wantExisted {
				t.Errorf("ReadOrCreateBuildFile() existed = %v, want %v", existed, tc.wantExisted)
			}
			if got := len(f.Rules("")); got != tc.wantRules {
				t.Errorf("ReadOrCreateBuildFile() rule count = %d, want %d", got, tc.wantRules)
			}
			if !tc.wantExisted {
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(tc.wantFile))); !os.IsNotExist(err) {
					t.Errorf("ReadOrCreateBuildFile() created %q, want nothing written (err=%v)", tc.wantFile, err)
				}
			}
		})
	}
}

func TestStringListExpr(t *testing.T) {
	var got []string
	for _, elem := range StringListExpr([]string{"b", "a"}).List {
		got = append(got, elem.(*build.StringExpr).Value)
	}
	if diff := cmp.Diff([]string{"b", "a"}, got); diff != "" {
		t.Errorf("StringListExpr() mismatch (-want +got):\n%s", diff)
	}
}
