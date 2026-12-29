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

// Package bazeltarget resolves Bazel labels into targets of the local Bazel
// workspace.
package bazeltarget

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bazelbuild/buildtools/labels"
)

// Target identifies a Bazel target in the main repository of a local Bazel
// workspace.
type Target struct {
	// WorkspaceRoot is the absolute path of the Bazel workspace root.
	WorkspaceRoot string
	// Package is the Bazel package path relative to WorkspaceRoot
	// (slash-separated, "" for the root package).
	Package string
	// Name is the Bazel target name.
	Name string
}

// PackageDir returns the absolute directory of the target's package.
func (t Target) PackageDir() string {
	if t.Package == "" {
		return t.WorkspaceRoot
	}
	return filepath.Join(t.WorkspaceRoot, filepath.FromSlash(t.Package))
}

// Label returns the absolute label of the target, e.g. "//foo/bar:baz". The
// shorthand "//foo/bar" is used if the target is named after its package.
func (t Target) Label() string {
	return labels.Label{Package: t.Package, Target: t.Name}.Format()
}

// RelativeLabel returns the label of the target as written in the BUILD file of
// the package of from: ":baz" if both are in the same package, and Label()
// otherwise.
func (t Target) RelativeLabel(from Target) string {
	return labels.Label{Package: t.Package, Target: t.Name}.FormatRelative(from.Package)
}

// PackageVisibility returns the visibility label that grants access to the
// target's package, e.g. "//foo/bar:__pkg__".
func (t Target) PackageVisibility() string {
	return "//" + t.Package + ":__pkg__"
}

// FindWorkspaceRoot walks upward from dir and returns the first directory
// containing MODULE.bazel, WORKSPACE.bazel, or WORKSPACE, or "" if none is
// found.
func FindWorkspaceRoot(dir string) string {
	if dir == "" {
		return ""
	}
	curr, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	for {
		for _, marker := range []string{"MODULE.bazel", "WORKSPACE.bazel", "WORKSPACE"} {
			if info, err := os.Stat(filepath.Join(curr, marker)); err == nil && info.Mode().IsRegular() {
				return curr
			}
		}
		parent := filepath.Dir(curr)
		if parent == curr {
			return ""
		}
		curr = parent
	}
}

const allowedLabelPunct = `!"#$%&'()*+,-.;<=>?@[]^_` + "`" + `{|}`

// isAllowedPackageRune reports whether r is allowed in a Bazel package name
// (https://bazel.build/concepts/labels#package-names), excluding space.
func isAllowedPackageRune(r rune) bool {
	return ('a' <= r && r <= 'z') ||
		('A' <= r && r <= 'Z') ||
		('0' <= r && r <= '9') ||
		r == '/' ||
		strings.ContainsRune(allowedLabelPunct, r)
}

// isAllowedTargetRune reports whether r is allowed in a Bazel target name
// (https://bazel.build/concepts/labels#target-names), excluding '/', '*',
// whitespace, control characters, and Unicode format characters.
func isAllowedTargetRune(r rune) bool {
	if r < 0x80 {
		return r != '*' && (r == '~' || (r != '/' && isAllowedPackageRune(r)))
	}
	return !unicode.IsSpace(r) && !unicode.IsControl(r) && !unicode.Is(unicode.Cf, r)
}

// isReservedTargetName reports whether name is reserved by Bazel. See:
//   - https://bazel.build/concepts/labels#target-names
//   - https://bazel.build/run/build#specifying-build-targets
//   - https://bazel.build/concepts/visibility
func isReservedTargetName(name string) bool {
	switch name {
	case ".", "..", "...", "all", "all-targets", "all-rules", "__pkg__", "__subpackages__":
		return true
	default:
		return false
	}
}

func validatePackagePath(pkg string) error {
	if pkg == "" {
		return nil
	}
	if strings.HasPrefix(pkg, "/") || strings.HasSuffix(pkg, "/") {
		return fmt.Errorf("invalid package path %q", pkg)
	}
	if strings.ContainsFunc(pkg, func(r rune) bool { return !isAllowedPackageRune(r) }) {
		return fmt.Errorf("invalid package path %q", pkg)
	}
	for _, seg := range strings.Split(pkg, "/") {
		if strings.Trim(seg, ".") == "" {
			return fmt.Errorf("invalid package path segment %q in %q", seg, pkg)
		}
	}
	return nil
}

func validateTargetName(name string) error {
	if name == "" {
		return errors.New("target name cannot be empty")
	}
	if !utf8.ValidString(name) {
		return fmt.Errorf("invalid target name %q", name)
	}
	if isReservedTargetName(name) {
		return fmt.Errorf("invalid target name %q", name)
	}
	if strings.ContainsFunc(name, func(r rune) bool { return !isAllowedTargetRune(r) }) {
		return fmt.Errorf("invalid target name %q", name)
	}
	return nil
}

func normalizeRelativePkg(rel string) (string, error) {
	for strings.HasPrefix(rel, "./") {
		rel = strings.TrimPrefix(rel, "./")
	}
	if rel == "" || rel == "." {
		return "", nil
	}
	if err := validatePackagePath(rel); err != nil {
		return "", err
	}
	return rel, nil
}

func isMainRepoAbsLabel(raw string) bool {
	return strings.HasPrefix(raw, "//") || strings.HasPrefix(raw, "@//") || strings.HasPrefix(raw, "@@//")
}

func evalSymlinksBestEffort(p string) (string, error) {
	var missing []string
	curr := p
	for {
		resolved, err := filepath.EvalSymlinks(curr)
		if err == nil {
			for i := len(missing) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, missing[i])
			}
			return resolved, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if info, lerr := os.Lstat(curr); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("dangling symlink %q", curr)
		} else if lerr != nil && !errors.Is(lerr, os.ErrNotExist) {
			return "", lerr
		}
		parent := filepath.Dir(curr)
		if parent == curr {
			return p, nil
		}
		missing = append(missing, filepath.Base(curr))
		curr = parent
	}
}

func isWithinDir(base, p string) bool {
	rel, err := filepath.Rel(base, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func parseBazelLabel(raw string, curPkg string) (pkg string, target string, err error) {
	if raw == "" {
		return "", "", errors.New("Bazel label cannot be empty")
	}
	absRaw := raw
	if !isMainRepoAbsLabel(raw) {
		if strings.HasPrefix(raw, "@") {
			return "", "", fmt.Errorf("external repository label %q is not supported", raw)
		}
		if err := validatePackagePath(curPkg); err != nil {
			return "", "", fmt.Errorf("invalid current package %q: %w", curPkg, err)
		}
		if pkgPart, targetPart, hasColon := strings.Cut(raw, ":"); hasColon {
			if err := validateTargetName(targetPart); err != nil {
				return "", "", fmt.Errorf("invalid Bazel label %q: %w", raw, err)
			}
			relPkg, err := normalizeRelativePkg(pkgPart)
			if err != nil {
				return "", "", fmt.Errorf("invalid Bazel label %q: %w", raw, err)
			}
			return path.Join(curPkg, relPkg), targetPart, nil
		}
		relPkg, err := normalizeRelativePkg(raw)
		if err != nil {
			return "", "", fmt.Errorf("invalid Bazel label %q: %w", raw, err)
		}
		fullPkg := path.Join(curPkg, relPkg)
		if fullPkg == "" {
			return "", "", fmt.Errorf("invalid Bazel label %q: target name is required for root package (e.g. //:my_solution or :my_solution)", raw)
		}
		targetPart := path.Base(fullPkg)
		if err := validateTargetName(targetPart); err != nil {
			return "", "", fmt.Errorf("invalid Bazel label %q: %w", raw, err)
		}
		return fullPkg, targetPart, nil
	}

	withoutAt := strings.TrimPrefix(strings.TrimPrefix(absRaw, "@@"), "@")
	if withoutAt == "//" {
		return "", "", fmt.Errorf("invalid Bazel label %q: target name is required for root package (e.g. //:my_solution)", raw)
	}
	// labels.Parse falls back to path.Base(pkg) when the target after ":" is empty.
	if _, targetPart, hasColon := strings.Cut(withoutAt, ":"); hasColon && targetPart == "" {
		return "", "", fmt.Errorf("invalid Bazel label %q: target name cannot be empty", raw)
	}

	parsed := labels.Parse(absRaw)
	if parsed.Repository != "" {
		return "", "", fmt.Errorf("external repository label %q is not supported", raw)
	}
	if err := validatePackagePath(parsed.Package); err != nil {
		return "", "", fmt.Errorf("invalid Bazel label %q: %w", raw, err)
	}
	if err := validateTargetName(parsed.Target); err != nil {
		return "", "", fmt.Errorf("invalid Bazel label %q: %w", raw, err)
	}
	return parsed.Package, parsed.Target, nil
}

// Resolve resolves rawLabel into a Target of the Bazel workspace rooted at
// wsRoot, interpreting relative labels against cwd.
//
// rawLabel is either an absolute label of the main repository ("//pkg:name",
// "//pkg", "//:name", optionally prefixed with "@" or "@@"), or a label
// relative to cwd (":name", "sub/pkg:name", "sub/pkg", "."). Labels of external
// repositories and wildcard target patterns are rejected.
func Resolve(rawLabel string, cwd string, wsRoot string) (Target, error) {
	if wsRoot == "" {
		return Target{}, errors.New("Bazel workspace root is required")
	}
	absWs, err := filepath.Abs(wsRoot)
	if err != nil {
		return Target{}, fmt.Errorf("failed to resolve workspace root %q: %w", wsRoot, err)
	}
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		return Target{}, fmt.Errorf("failed to resolve working directory %q: %w", cwd, err)
	}

	absWs, err = evalSymlinksBestEffort(absWs)
	if err != nil {
		return Target{}, fmt.Errorf("failed to resolve workspace root %q: %w", wsRoot, err)
	}
	resolvedCwd, cwdErr := evalSymlinksBestEffort(absCwd)

	curPkg := ""
	inWorkspace := false
	if cwdErr == nil && isWithinDir(absWs, resolvedCwd) {
		inWorkspace = true
		if rel, err := filepath.Rel(absWs, resolvedCwd); err == nil && rel != "." {
			curPkg = filepath.ToSlash(rel)
		}
	}

	if !isMainRepoAbsLabel(rawLabel) && !strings.HasPrefix(rawLabel, "@") {
		if cwdErr != nil {
			return Target{}, fmt.Errorf("failed to resolve working directory %q: %w", cwd, cwdErr)
		}
		if !inWorkspace {
			return Target{}, fmt.Errorf("cannot resolve relative label %q: current directory %q is outside workspace %q; use an absolute //... label instead", rawLabel, resolvedCwd, absWs)
		}
	}

	pkg, name, err := parseBazelLabel(rawLabel, curPkg)
	if err != nil {
		return Target{}, err
	}
	target := Target{
		WorkspaceRoot: absWs,
		Package:       pkg,
		Name:          name,
	}
	resolvedPkgDir, err := evalSymlinksBestEffort(target.PackageDir())
	if err != nil {
		return Target{}, fmt.Errorf("failed to resolve package directory for %q: %w", rawLabel, err)
	}
	if !isWithinDir(absWs, resolvedPkgDir) {
		return Target{}, fmt.Errorf("resolved package directory %q for label %q escapes workspace %q", resolvedPkgDir, rawLabel, absWs)
	}
	return target, nil
}
