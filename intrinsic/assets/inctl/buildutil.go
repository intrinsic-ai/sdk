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

// Package buildutil provides helpers for reading, editing and writing Bazel
// BUILD files.
package buildutil

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/bazelbuild/buildtools/build"
)

func resolveBuildFilePath(root *os.Root, pkg string) (string, error) {
	for _, name := range []string{"BUILD.bazel", "BUILD"} {
		candidate := path.Join(pkg, name)
		info, err := root.Lstat(candidate)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("BUILD file %q cannot be a symlink", candidate)
			}
			if !info.Mode().IsRegular() {
				return "", fmt.Errorf("BUILD file %q is not a regular file", candidate)
			}
			return candidate, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return path.Join(pkg, "BUILD.bazel"), nil
}

func makeLoadStmt(module string, symbols ...string) *build.LoadStmt {
	from := make([]*build.Ident, len(symbols))
	to := make([]*build.Ident, len(symbols))
	for i, s := range symbols {
		from[i] = &build.Ident{Name: s}
		to[i] = &build.Ident{Name: s}
	}
	return &build.LoadStmt{
		Module:       &build.StringExpr{Value: module},
		From:         from,
		To:           to,
		ForceCompact: true,
	}
}

// sortedInsertIndex returns the index at which key is inserted into keys to
// keep them in lexicographical order. If keys are not in lexicographical order,
// it returns len(keys).
func sortedInsertIndex(keys []string, key string) int {
	if !slices.IsSorted(keys) {
		return len(keys)
	}
	idx, _ := slices.BinarySearch(keys, key)
	return idx
}

// StringListExpr returns a list expression of string literals.
func StringListExpr(values []string) *build.ListExpr {
	exprs := make([]build.Expr, len(values))
	for i, v := range values {
		exprs[i] = &build.StringExpr{Value: v}
	}
	return &build.ListExpr{List: exprs}
}

// ReadOrCreateBuildFile parses the BUILD file of package pkg within root and
// returns its root-relative slash path, the parsed file, and whether the file
// already existed. BUILD.bazel takes precedence over BUILD. If neither exists,
// an empty file with the path of a new BUILD.bazel is returned; nothing is
// written to disk.
func ReadOrCreateBuildFile(root *os.Root, pkg string) (string, *build.File, bool, error) {
	buildRel, err := resolveBuildFilePath(root, pkg)
	if err != nil {
		return "", nil, false, err
	}
	fullPath := filepath.Join(root.Name(), filepath.FromSlash(buildRel))
	f, err := root.OpenFile(buildRel, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return buildRel, &build.File{
				Path: fullPath,
				Type: build.TypeBuild,
			}, false, nil
		}
		return "", nil, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", nil, false, err
	}
	if !info.Mode().IsRegular() {
		return "", nil, false, fmt.Errorf("BUILD file %q is not a regular file", buildRel)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return "", nil, false, err
	}
	bf, err := build.ParseBuild(fullPath, data)
	if err != nil {
		return "", nil, false, err
	}
	return buildRel, bf, true, nil
}

// EnsureLoad makes sure that f loads symbol. If f does not load symbol from any
// module yet, symbol is added to an existing load statement of module, or to a
// new load statement.
//
// If the existing load statements are ordered by module, the new one is
// inserted in that order. Otherwise it is placed after the last existing one.
func EnsureLoad(f *build.File, module string, symbol string) {
	for _, stmt := range f.Stmt {
		load, ok := stmt.(*build.LoadStmt)
		if !ok {
			continue
		}
		for _, to := range load.To {
			if to.Name == symbol {
				return
			}
		}
	}
	for _, stmt := range f.Stmt {
		load, ok := stmt.(*build.LoadStmt)
		if !ok {
			continue
		}
		if load.Module != nil && load.Module.Value == module {
			load.From = append(load.From, &build.Ident{Name: symbol})
			load.To = append(load.To, &build.Ident{Name: symbol})
			return
		}
	}
	newLoad := makeLoadStmt(module, symbol)
	var modules []string
	var stmtIdxs []int
	for i, stmt := range f.Stmt {
		if load, ok := stmt.(*build.LoadStmt); ok && load.Module != nil {
			modules = append(modules, load.Module.Value)
			stmtIdxs = append(stmtIdxs, i)
		}
	}
	insertIdx := 0
	if len(stmtIdxs) > 0 {
		insertIdx = stmtIdxs[len(stmtIdxs)-1] + 1
	}
	if i := sortedInsertIndex(modules, module); i < len(modules) {
		insertIdx = stmtIdxs[i]
	}
	f.Stmt = slices.Insert(f.Stmt, insertIdx, build.Expr(newLoad))
}

// RemoveLoad removes symbol from the load statements of module in f. Load
// statements that become empty are removed.
func RemoveLoad(f *build.File, module string, symbol string) {
	kept := make([]build.Expr, 0, len(f.Stmt))
	for _, stmt := range f.Stmt {
		load, ok := stmt.(*build.LoadStmt)
		if !ok || load.Module == nil || load.Module.Value != module {
			kept = append(kept, stmt)
			continue
		}
		var newFrom, newTo []*build.Ident
		for i := range load.To {
			if load.To[i].Name == symbol {
				continue
			}
			newFrom = append(newFrom, load.From[i])
			newTo = append(newTo, load.To[i])
		}
		if len(newTo) == 0 {
			continue
		}
		load.From = newFrom
		load.To = newTo
		kept = append(kept, load)
	}
	f.Stmt = kept
}

// RemoveRule removes the top-level rules of the given kind that are named name
// from f.
func RemoveRule(f *build.File, kind string, name string) {
	f.Stmt = slices.DeleteFunc(f.Stmt, func(stmt build.Expr) bool {
		call, ok := stmt.(*build.CallExpr)
		if !ok {
			return false
		}
		r := f.Rule(call)
		return r.Kind() == kind && r.Name() == name
	})
}

// FindOrCreateRuleByName returns the rule named name in f, or adds a new rule
// of the given kind that only has its name set if there is none. It returns an
// error if a rule named name exists but is of a different kind.
//
// If the named rules of f are in lexicographical order, a new rule is inserted
// in that order. Otherwise it is appended to f.
func FindOrCreateRuleByName(f *build.File, kind string, name string) (*build.Rule, error) {
	var names []string
	var stmtIdxs []int
	for i, stmt := range f.Stmt {
		call, ok := stmt.(*build.CallExpr)
		if !ok {
			continue
		}
		r := f.Rule(call)
		if r.Name() == "" {
			continue
		}
		if r.Name() == name {
			if r.Kind() != kind {
				return nil, fmt.Errorf("target %q already exists in %s with kind %q (expected %q)", name, f.Path, r.Kind(), kind)
			}
			return r, nil
		}
		names = append(names, r.Name())
		stmtIdxs = append(stmtIdxs, i)
	}
	call := &build.CallExpr{
		X: &build.Ident{Name: kind},
	}
	rule := f.Rule(call)
	rule.SetAttr("name", &build.StringExpr{Value: name})
	insertIdx := len(f.Stmt)
	if i := sortedInsertIndex(names, name); i < len(names) {
		insertIdx = stmtIdxs[i]
	}
	f.Stmt = slices.Insert(f.Stmt, insertIdx, build.Expr(call))
	return rule, nil
}

// SetAttrPreservingComments sets the attribute attrName of rule to newRHS,
// keeping the comments attached to the value it replaces.
func SetAttrPreservingComments(rule *build.Rule, attrName string, newRHS build.Expr) {
	if defn := rule.AttrDefn(attrName); defn != nil {
		if defn.RHS != nil {
			*newRHS.Comment() = *defn.RHS.Comment()
		}
		defn.RHS = newRHS
		return
	}
	rule.SetAttr(attrName, newRHS)
}

// UpdateStringListAttr sets the string list attribute attrName of rule to the
// sorted, deduplicated newValues. Existing entries that are not in newValues
// are dropped; the ones that are kept retain their comments.
func UpdateStringListAttr(rule *build.Rule, attrName string, newValues []string) {
	existingExprs := map[string]*build.StringExpr{}
	combined := slices.Clone(newValues)
	slices.Sort(combined)
	combined = slices.Compact(combined)

	oldList, hasOldList := rule.Attr(attrName).(*build.ListExpr)
	if hasOldList {
		for _, elem := range oldList.List {
			if strExpr, ok := elem.(*build.StringExpr); ok {
				existingExprs[strExpr.Value] = strExpr
			}
		}
	}

	exprs := make([]build.Expr, len(combined))
	for i, v := range combined {
		if existing, ok := existingExprs[v]; ok {
			exprs[i] = existing
		} else {
			exprs[i] = &build.StringExpr{Value: v}
		}
	}

	if hasOldList {
		oldList.List = exprs
		return
	}
	SetAttrPreservingComments(rule, attrName, &build.ListExpr{List: exprs})
}

// EnsureVisibility makes sure that rule is visible to each of the visibility
// labels.
//
// A rule without a visibility attribute gets one with labels. Otherwise the
// labels that are missing are added to it, unless the rule is public. A rule
// that is private is no longer private then. The label "//visibility:private"
// is never added, as every rule is visible to its own package. A visibility
// attribute that is not a list of strings is left untouched.
func EnsureVisibility(rule *build.Rule, labels []string) {
	if len(labels) == 0 {
		return
	}
	attr := rule.Attr("visibility")
	if attr == nil {
		SetAttrPreservingComments(rule, "visibility", StringListExpr(labels))
		return
	}
	list, ok := attr.(*build.ListExpr)
	if !ok {
		return
	}
	var existing []string
	for _, elem := range list.List {
		str, ok := elem.(*build.StringExpr)
		if !ok {
			return
		}
		existing = append(existing, str.Value)
	}
	if slices.Contains(existing, "//visibility:public") {
		return
	}
	var missing []build.Expr
	for _, label := range labels {
		if label != "//visibility:private" && !slices.Contains(existing, label) {
			missing = append(missing, &build.StringExpr{Value: label})
		}
	}
	if len(missing) == 0 {
		return
	}
	if len(existing) == 1 && existing[0] == "//visibility:private" {
		list.List = nil
	}
	list.List = append(list.List, missing...)
}
