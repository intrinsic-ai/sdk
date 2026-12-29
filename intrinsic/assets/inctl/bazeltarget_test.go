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

package bazeltarget

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupWorkspace(t *testing.T) string {
	t.Helper()
	wsDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(wsDir, "MODULE.bazel"), []byte(""), 0o644); err != nil {
		t.Fatalf("failed to write MODULE.bazel: %v", err)
	}
	return wsDir
}

func TestResolve(t *testing.T) {
	wsDir := setupWorkspace(t)
	subDir := filepath.Join(wsDir, "solutions")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("failed to create subdir: %v", err)
	}

	tests := []struct {
		name     string
		rawLabel string
		cwd      string
		wsRoot   string
		wantPkg  string
		wantName string
		wantErr  bool
	}{
		{name: "absolute_shorthand", rawLabel: "//sub/pkg/pulled_solution", cwd: wsDir, wsRoot: wsDir, wantPkg: "sub/pkg/pulled_solution", wantName: "pulled_solution"},
		{name: "absolute_explicit_matching_pkg", rawLabel: "//solutions:solutions", cwd: wsDir, wsRoot: wsDir, wantPkg: "solutions", wantName: "solutions"},
		{name: "absolute_explicit_different_name", rawLabel: "//solutions:sol_a", cwd: wsDir, wsRoot: wsDir, wantPkg: "solutions", wantName: "sol_a"},
		{name: "absolute_root_package", rawLabel: "//:my_sol", cwd: subDir, wsRoot: wsDir, wantPkg: "", wantName: "my_sol"},
		{name: "main_repo_single_at", rawLabel: "@//solutions:sol_a", cwd: wsDir, wsRoot: wsDir, wantPkg: "solutions", wantName: "sol_a"},
		{name: "main_repo_double_at", rawLabel: "@@//solutions/cell_a", cwd: wsDir, wsRoot: wsDir, wantPkg: "solutions/cell_a", wantName: "cell_a"},
		{name: "relative_colon_from_root", rawLabel: ":my_sol", cwd: wsDir, wsRoot: wsDir, wantPkg: "", wantName: "my_sol"},
		{name: "relative_colon_from_subdir", rawLabel: ":sol_a", cwd: subDir, wsRoot: wsDir, wantPkg: "solutions", wantName: "sol_a"},
		{name: "relative_colon_matching_subdir", rawLabel: ":solutions", cwd: subDir, wsRoot: wsDir, wantPkg: "solutions", wantName: "solutions"},
		{name: "relative_subpkg_with_colon", rawLabel: "nested/pkg:sol_a", cwd: subDir, wsRoot: wsDir, wantPkg: "solutions/nested/pkg", wantName: "sol_a"},
		{name: "relative_dot_slash_with_colon", rawLabel: "./nested:sol_a", cwd: subDir, wsRoot: wsDir, wantPkg: "solutions/nested", wantName: "sol_a"},
		{name: "relative_dot_colon", rawLabel: ".:sol_a", cwd: subDir, wsRoot: wsDir, wantPkg: "solutions", wantName: "sol_a"},
		{name: "relative_bare_from_root", rawLabel: "my_sol", cwd: wsDir, wsRoot: wsDir, wantPkg: "my_sol", wantName: "my_sol"},
		{name: "relative_subpkg_shorthand", rawLabel: "./nested/my_sol", cwd: subDir, wsRoot: wsDir, wantPkg: "solutions/nested/my_sol", wantName: "my_sol"},
		{name: "relative_dot_from_subdir", rawLabel: ".", cwd: subDir, wsRoot: wsDir, wantPkg: "solutions", wantName: "solutions"},
		{name: "invalid_empty", rawLabel: "", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_root_without_target", rawLabel: "//", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_empty_target_after_colon", rawLabel: "//foo:", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_bare_colon", rawLabel: ":", cwd: subDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_multiple_colons", rawLabel: "//foo:bar:baz", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_external_repo", rawLabel: "@other//foo:bar", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_external_canonical_repo", rawLabel: "@@other//foo:bar", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_recursive_wildcard", rawLabel: "//foo/...", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_all_wildcard", rawLabel: "//foo:all", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_star_wildcard", rawLabel: "//foo:*", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_all_targets_wildcard", rawLabel: "//foo:all-targets", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_slash_in_target", rawLabel: "//foo:bar/baz", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_slash_in_relative_target", rawLabel: ":bar/baz", cwd: subDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_dotdot_in_abs_pkg", rawLabel: "//foo/../bar:baz", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_dotdot_in_rel_pkg", rawLabel: "../bar:baz", cwd: subDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_empty_pkg_segment", rawLabel: "//foo//bar:baz", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_trailing_slash", rawLabel: "//foo/bar/", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_dot_in_abs_pkg", rawLabel: "//foo/./bar:baz", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_triple_at", rawLabel: "@@@//foo:bar", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_space_in_pkg", rawLabel: "//foo bar:baz", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_tab_in_pkg", rawLabel: "//foo\tbar:baz", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_backslash_in_pkg", rawLabel: `//foo\bar:baz`, cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_newline_in_target", rawLabel: "//foo:bar\nbaz", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_c1_control_in_pkg", rawLabel: "//foo\u0085bar:baz", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_c1_control_in_target", rawLabel: "//foo:bar\u009f", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_bidi_format_in_pkg", rawLabel: "//foo\u200bbar:baz", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_bidi_override_in_target", rawLabel: "//foo:bar\u202e", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_bom_in_pkg", rawLabel: "//foo\ufeff:bar", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_all_rules_wildcard", rawLabel: "//foo:all-rules", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_pkg_visibility_target", rawLabel: "//foo:__pkg__", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_subpackages_visibility_target", rawLabel: "//foo:__subpackages__", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_partial_star_suffix", rawLabel: "//foo:bar*", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_partial_star_prefix", rawLabel: "//foo:*bar", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_recursive_middle", rawLabel: "//foo/.../bar:baz", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_root_empty_target", rawLabel: "//:", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_at_root_without_target", rawLabel: "@//", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_double_at_root_without_target", rawLabel: "@@//", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_at_root_empty_target", rawLabel: "@//:", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_double_at_root_empty_target", rawLabel: "@@//:", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_dot_target", rawLabel: "//foo:.", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_dotdot_target", rawLabel: "//foo:..", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_ellipsis_target", rawLabel: "//foo:...", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_abs_filesystem_path", rawLabel: "/abs/path", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_dot_at_root", rawLabel: ".", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_colon_in_cwd", rawLabel: ".", cwd: filepath.Join(wsDir, "my:dir"), wsRoot: wsDir, wantErr: true},
		{name: "invalid_non_ascii_pkg", rawLabel: "//pkg_é:sol", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_all_dot_segment", rawLabel: "//foo/....:sol", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "invalid_utf8_target", rawLabel: "//foo:\xff", cwd: wsDir, wsRoot: wsDir, wantErr: true},
		{name: "empty_workspace_root", rawLabel: "//my_sol", cwd: wsDir, wsRoot: "", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Resolve(tc.rawLabel, tc.cwd, tc.wsRoot)
			if tc.wantErr {
				if err == nil {
					t.Errorf("Resolve(%q, %q, %q) = %+v, want error", tc.rawLabel, tc.cwd, tc.wsRoot, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Resolve(%q, %q, %q) unexpected error: %v", tc.rawLabel, tc.cwd, tc.wsRoot, err)
			}
			if got.WorkspaceRoot != tc.wsRoot || got.Package != tc.wantPkg || got.Name != tc.wantName {
				t.Errorf("Resolve(%q) = %+v, want {WorkspaceRoot:%q Package:%q Name:%q}", tc.rawLabel, got, tc.wsRoot, tc.wantPkg, tc.wantName)
			}
		})
	}
}

func TestResolveRelativeLabelOutsideWorkspace(t *testing.T) {
	wsDir := setupWorkspace(t)
	outsideDir := t.TempDir()
	got, err := Resolve("//solutions:sol_a", outsideDir, wsDir)
	if err != nil {
		t.Fatalf("Resolve absolute label from outside workspace unexpected error: %v", err)
	}
	if got.WorkspaceRoot != wsDir || got.Package != "solutions" || got.Name != "sol_a" {
		t.Errorf("got %+v, want ws=%q pkg=solutions name=sol_a", got, wsDir)
	}
	if _, err := Resolve(":sol_a", outsideDir, wsDir); err == nil {
		t.Errorf("expected error for relative label when cwd is outside workspace")
	} else if !strings.Contains(err.Error(), "//") {
		t.Errorf("error = %q, want hint to use an absolute // label", err.Error())
	}
}

func TestResolveSymlinkedPaths(t *testing.T) {
	realWs := setupWorkspace(t)
	realSub := filepath.Join(realWs, "solutions")
	if err := os.MkdirAll(realSub, 0o755); err != nil {
		t.Fatalf("failed to create subdir: %v", err)
	}
	linkParent := t.TempDir()
	wsLink := filepath.Join(linkParent, "ws_link")
	if err := os.Symlink(realWs, wsLink); err != nil {
		t.Fatalf("failed to symlink workspace: %v", err)
	}
	got, err := Resolve(":sol_a", realSub, wsLink)
	if err != nil {
		t.Fatalf("Resolve with symlinked wsRoot unexpected error: %v", err)
	}
	if got.WorkspaceRoot != realWs || got.Package != "solutions" || got.Name != "sol_a" {
		t.Errorf("got %+v, want ws=%q pkg=solutions name=sol_a", got, realWs)
	}
	gotSub, err := Resolve(":sol_b", filepath.Join(wsLink, "solutions"), realWs)
	if err != nil {
		t.Fatalf("Resolve with symlinked cwd unexpected error: %v", err)
	}
	if gotSub.WorkspaceRoot != realWs || gotSub.Package != "solutions" || gotSub.Name != "sol_b" {
		t.Errorf("got %+v, want ws=%q pkg=solutions name=sol_b", gotSub, realWs)
	}

	// A symlink inside wsRoot pointing outside must fail both for relative cwd
	// and when referenced as the target package directory.
	outside := t.TempDir()
	escapeLink := filepath.Join(realWs, "escape")
	if err := os.Symlink(outside, escapeLink); err != nil {
		t.Fatalf("failed to create escape symlink: %v", err)
	}
	if _, err := Resolve(":sol_a", escapeLink, realWs); err == nil {
		t.Errorf("expected error for relative label from symlink escaping workspace")
	}
	if _, err := Resolve("//escape:sol_a", realWs, realWs); err == nil {
		t.Errorf("expected error for absolute label resolving through symlink escaping workspace")
	}
	if _, err := Resolve("escape:sol_a", realWs, realWs); err == nil {
		t.Errorf("expected error for relative package label resolving through symlink escaping workspace")
	}

	// Nonexistent leaf under a symlinked workspace still resolves cleanly.
	missingLeaf := filepath.Join(wsLink, "nonexistent", "leaf")
	gotMissing, err := Resolve(":sol_c", missingLeaf, realWs)
	if err != nil {
		t.Fatalf("Resolve with nonexistent leaf under symlinked ws unexpected error: %v", err)
	}
	if gotMissing.WorkspaceRoot != realWs || gotMissing.Package != "nonexistent/leaf" || gotMissing.Name != "sol_c" {
		t.Errorf("got %+v, want ws=%q pkg=nonexistent/leaf name=sol_c", gotMissing, realWs)
	}

	// Sibling directory sharing the workspace prefix must not be treated as inside the workspace.
	sibling := realWs + "2"
	if err := os.MkdirAll(sibling, 0o755); err != nil {
		t.Fatalf("failed to create sibling dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sibling) })
	if _, err := Resolve(":sol_a", sibling, realWs); err == nil {
		t.Errorf("expected error for relative label from sibling prefix directory %q", sibling)
	}

	// A symlink loop must fail closed instead of being treated as a missing suffix.
	loopA := filepath.Join(realWs, "loop_a")
	loopB := filepath.Join(realWs, "loop_b")
	if err := os.Symlink(loopB, loopA); err != nil {
		t.Fatalf("failed to create loop_a: %v", err)
	}
	if err := os.Symlink(loopA, loopB); err != nil {
		t.Fatalf("failed to create loop_b: %v", err)
	}
	if _, err := Resolve(":sol_a", filepath.Join(loopA, "missing"), realWs); err == nil {
		t.Errorf("expected error for relative label under symlink loop")
	}
	if _, err := Resolve(":sol_a", filepath.Join(wsLink, "loop_a", "missing"), realWs); err == nil {
		t.Errorf("expected error for relative label under symlinked ws symlink loop")
	}
	if _, err := Resolve("//loop_a/missing:sol_a", realWs, realWs); err == nil {
		t.Errorf("expected error for target package under symlink loop")
	}
	if gotAbs, err := Resolve("//solutions:sol_a", filepath.Join(loopA, "missing"), realWs); err != nil {
		t.Errorf("absolute label from broken cwd unexpected error: %v", err)
	} else if gotAbs.Package != "solutions" || gotAbs.Name != "sol_a" {
		t.Errorf("got %+v, want solutions:sol_a", gotAbs)
	}

	// A dangling symlink pointing outside must fail closed.
	dangling := filepath.Join(realWs, "dangling")
	if err := os.Symlink(filepath.Join(outside, "missing"), dangling); err != nil {
		t.Fatalf("failed to create dangling symlink: %v", err)
	}
	if _, err := Resolve(":sol_a", dangling, realWs); err == nil {
		t.Errorf("expected error for relative label from dangling symlink")
	}
	if _, err := Resolve("//dangling:sol_a", realWs, realWs); err == nil {
		t.Errorf("expected error for absolute label through dangling symlink")
	}
}

func TestFindWorkspaceRoot(t *testing.T) {
	for _, marker := range []string{"MODULE.bazel", "WORKSPACE.bazel", "WORKSPACE"} {
		t.Run(marker, func(t *testing.T) {
			wsDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(wsDir, marker), []byte(""), 0o644); err != nil {
				t.Fatalf("failed to write %s: %v", marker, err)
			}
			if got := FindWorkspaceRoot(wsDir); got != wsDir {
				t.Errorf("FindWorkspaceRoot(wsDir) = %q, want %q", got, wsDir)
			}
			subDir := filepath.Join(wsDir, "a", "b")
			if err := os.MkdirAll(subDir, 0o755); err != nil {
				t.Fatalf("failed to create subdir: %v", err)
			}
			if got := FindWorkspaceRoot(subDir); got != wsDir {
				t.Errorf("FindWorkspaceRoot(%q) = %q, want %q", subDir, got, wsDir)
			}
		})
	}
	if got := FindWorkspaceRoot(t.TempDir()); got != "" {
		t.Errorf("FindWorkspaceRoot(outside) = %q, want empty", got)
	}
	if got := FindWorkspaceRoot(""); got != "" {
		t.Errorf("FindWorkspaceRoot(\"\") = %q, want empty", got)
	}

	// Relative paths walk upward after Abs conversion.
	wsDir := setupWorkspace(t)
	subDir := filepath.Join(wsDir, "a", "b")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("failed to create subdir: %v", err)
	}
	t.Chdir(subDir)
	if got := FindWorkspaceRoot("."); got != wsDir {
		t.Errorf("FindWorkspaceRoot(\".\") = %q, want %q", got, wsDir)
	}
	t.Chdir(wsDir)
	if got := FindWorkspaceRoot(filepath.Join("a", "b")); got != wsDir {
		t.Errorf("FindWorkspaceRoot(\"a/b\") = %q, want %q", got, wsDir)
	}

	// Directories named after marker files are ignored.
	fakeWs := t.TempDir()
	for _, marker := range []string{"MODULE.bazel", "WORKSPACE.bazel", "WORKSPACE"} {
		if err := os.Mkdir(filepath.Join(fakeWs, marker), 0o755); err != nil {
			t.Fatalf("failed to mkdir %s: %v", marker, err)
		}
	}
	if got := FindWorkspaceRoot(fakeWs); got != "" {
		t.Errorf("FindWorkspaceRoot(marker dirs) = %q, want empty", got)
	}
}

func TestLabel(t *testing.T) {
	tests := []struct {
		name   string
		target Target
		want   string
	}{
		{
			name:   "named_after_package",
			target: Target{Package: "foo/bar", Name: "bar"},
			want:   "//foo/bar",
		},
		{
			name:   "different_name",
			target: Target{Package: "foo/bar", Name: "baz"},
			want:   "//foo/bar:baz",
		},
		{
			name:   "root_package",
			target: Target{Package: "", Name: "baz"},
			want:   "//:baz",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.target.Label(); got != tc.want {
				t.Errorf("Label() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRelativeLabel(t *testing.T) {
	from := Target{Package: "foo/bar", Name: "bar"}
	tests := []struct {
		name   string
		target Target
		want   string
	}{
		{
			name:   "same_package",
			target: Target{Package: "foo/bar", Name: "baz"},
			want:   ":baz",
		},
		{
			name:   "same_target",
			target: from,
			want:   ":bar",
		},
		{
			name:   "other_package",
			target: Target{Package: "foo/baz", Name: "baz"},
			want:   "//foo/baz",
		},
		{
			name:   "root_from_subpkg",
			target: Target{Package: "", Name: "root_t"},
			want:   "//:root_t",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.target.RelativeLabel(from); got != tc.want {
				t.Errorf("RelativeLabel() = %q, want %q", got, tc.want)
			}
		})
	}

	root := Target{Package: "", Name: "sol"}
	if got := (Target{Package: "", Name: "other"}).RelativeLabel(root); got != ":other" {
		t.Errorf("RelativeLabel(same root) = %q, want :other", got)
	}
	if got := (Target{Package: "foo/bar", Name: "baz"}).RelativeLabel(root); got != "//foo/bar:baz" {
		t.Errorf("RelativeLabel(from root) = %q, want //foo/bar:baz", got)
	}
}
