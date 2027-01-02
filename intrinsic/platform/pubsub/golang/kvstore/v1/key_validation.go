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
	"fmt"
	"strings"
	"unicode/utf8"

	"intrinsic/platform/pubsub/golang/internal/kvstorev1"
)

const (
	localStorePrefix           = kvstorev1.LocalStorePrefix
	replicationStorePrefix     = kvstorev1.ReplicationStorePrefix
	globalReplicationNamespace = kvstorev1.GlobalReplicationNamespace
	inTopicPrefix              = "in"
	interIPCPubSubPrefix       = "interipc_ps"

	forbiddenKeyChars     = "*$?#[]"
	forbiddenKeyExprChars = "?#[]"
)

func containsInvalidUTF8OrControlChar(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return true
		}
	}
	return false
}

func validateSegmentNavigationAndAdminPrefix(segment, label string) error {
	if segment == "." || segment == ".." {
		return fmt.Errorf("%s must not contain '.' or '..' segments: %w", label, ErrInvalidArgument)
	}
	if strings.HasPrefix(segment, "@") {
		return fmt.Errorf("%s must not contain segments starting with '@': %w", label, ErrInvalidArgument)
	}
	return nil
}

func firstSegment(path string) string {
	if idx := strings.IndexByte(path, '/'); idx >= 0 {
		return path[:idx]
	}
	return path
}

func hasReservedOrStorePrefix(input, storePrefix string) bool {
	first := firstSegment(input)
	if first == localStorePrefix || first == replicationStorePrefix {
		return true
	}
	if storePrefix != "" && (input == storePrefix || (len(input) > len(storePrefix) && strings.HasPrefix(input, storePrefix) && input[len(storePrefix)] == '/')) {
		return true
	}
	return false
}

func validatePathStructure(path, label string) error {
	if path == "" {
		return fmt.Errorf("%s must not be empty: %w", label, ErrInvalidArgument)
	}
	if containsInvalidUTF8OrControlChar(path) {
		return fmt.Errorf("%s must be valid UTF-8 without NUL or control characters: %w", label, ErrInvalidArgument)
	}
	if strings.HasPrefix(path, "/") {
		return fmt.Errorf("%s must not start with '/': %w", label, ErrInvalidArgument)
	}
	if strings.HasSuffix(path, "/") {
		return fmt.Errorf("%s must not end with '/': %w", label, ErrInvalidArgument)
	}
	if strings.Contains(path, "//") {
		return fmt.Errorf("%s must not contain empty segments: %w", label, ErrInvalidArgument)
	}
	for remaining := path; ; {
		segment, rest, hasSlash := strings.Cut(remaining, "/")
		if err := validateSegmentNavigationAndAdminPrefix(segment, label); err != nil {
			return err
		}
		if !hasSlash {
			break
		}
		remaining = rest
	}
	return nil
}

func validateConcreteSegmentChars(value, label string) error {
	if strings.ContainsAny(value, forbiddenKeyChars) {
		return fmt.Errorf("%s %q contains forbidden or wildcard characters (*, $, ?, #, [, ]): %w", label, value, ErrInvalidArgument)
	}
	return nil
}

func validateKeyExprSegment(segment, keyExpr string) error {
	if segment == "*" || segment == "**" {
		return nil
	}
	if segment == "$*" {
		return fmt.Errorf("key expression %q contains non-canonical standalone '$*' (use '*' instead): %w", keyExpr, ErrInvalidArgument)
	}
	if strings.Contains(segment, "$*$*") {
		return fmt.Errorf("key expression %q contains non-canonical adjacent '$*$*' in segment %q (use a single '$*'): %w", keyExpr, segment, ErrInvalidArgument)
	}
	for i := 0; i < len(segment); i++ {
		switch segment[i] {
		case '$':
			if i+1 >= len(segment) || segment[i+1] != '*' {
				return fmt.Errorf("key expression %q contains invalid '$' outside '$*': %w", keyExpr, ErrInvalidArgument)
			}
			i++
		case '*':
			return fmt.Errorf("key expression %q contains invalid '*' inside segment %q (use '*', '**', or '$*'): %w", keyExpr, segment, ErrInvalidArgument)
		}
	}
	return nil
}

func validateKey(key, storePrefix string) error {
	if err := validatePathStructure(key, "key"); err != nil {
		return err
	}
	if err := validateConcreteSegmentChars(key, "key"); err != nil {
		return err
	}
	if hasReservedOrStorePrefix(key, storePrefix) {
		return fmt.Errorf("key %q must not include a KVStore prefix (keys in kvstore/v1 are unprefixed): %w", key, ErrInvalidArgument)
	}
	return nil
}

func validateKeyExpr(keyExpr, storePrefix string) error {
	if err := validatePathStructure(keyExpr, "key expression"); err != nil {
		return err
	}
	if strings.ContainsAny(keyExpr, forbiddenKeyExprChars) {
		return fmt.Errorf("key expression %q contains forbidden characters (?, #, [, ]): %w", keyExpr, ErrInvalidArgument)
	}
	if hasReservedOrStorePrefix(keyExpr, storePrefix) {
		return fmt.Errorf("key expression %q must not include a KVStore prefix (key expressions in kvstore/v1 are unprefixed): %w", keyExpr, ErrInvalidArgument)
	}
	var prevSeg string
	for remaining := keyExpr; ; {
		seg, rest, hasSlash := strings.Cut(remaining, "/")
		if err := validateKeyExprSegment(seg, keyExpr); err != nil {
			return err
		}
		if prevSeg == "**" && seg == "**" {
			return fmt.Errorf("key expression %q contains non-canonical '**/**' (use \"**\" instead): %w", keyExpr, ErrInvalidArgument)
		}
		if prevSeg == "**" && seg == "*" {
			return fmt.Errorf("key expression %q contains non-canonical '**/*' (use \"*/**\" instead): %w", keyExpr, ErrInvalidArgument)
		}
		if !hasSlash {
			break
		}
		prevSeg = seg
		remaining = rest
	}
	return nil
}

func validateWorkcellName(workcellName string) error {
	if workcellName == "" {
		return fmt.Errorf("workcell name must not be empty: %w", ErrInvalidArgument)
	}
	if containsInvalidUTF8OrControlChar(workcellName) {
		return fmt.Errorf("workcell name must be valid UTF-8 without NUL or control characters: %w", ErrInvalidArgument)
	}
	if strings.Contains(workcellName, "/") {
		return fmt.Errorf("workcell name %q must be a single path segment: %w", workcellName, ErrInvalidArgument)
	}
	if err := validateSegmentNavigationAndAdminPrefix(workcellName, "workcell name"); err != nil {
		return err
	}
	if err := validateConcreteSegmentChars(workcellName, "workcell name"); err != nil {
		return err
	}
	if workcellName == globalReplicationNamespace {
		return fmt.Errorf("workcell name 'global' is reserved; use GlobalReplicated() instead: %w", ErrInvalidArgument)
	}
	return nil
}

func validateCustomPrefix(prefix string) error {
	if err := validatePathStructure(prefix, "custom prefix"); err != nil {
		return err
	}
	if err := validateConcreteSegmentChars(prefix, "custom prefix"); err != nil {
		return err
	}
	first := firstSegment(prefix)
	if first == localStorePrefix || first == replicationStorePrefix {
		return fmt.Errorf("built-in store prefix %q is not allowed in Custom(); use Local(), WorkcellReplicated(), GlobalReplicated(), or FromStoreName() instead: %w", prefix, ErrInvalidArgument)
	}
	if first == inTopicPrefix || first == interIPCPubSubPrefix {
		return fmt.Errorf("reserved pubsub topic prefix %q is not allowed as a custom KVStore prefix; choose a distinct KVStore prefix: %w", prefix, ErrInvalidArgument)
	}
	return nil
}

func resolveStoreNamePrefix(storeName string) (string, error) {
	if storeName == "" || storeName == localStorePrefix {
		return localStorePrefix, nil
	}
	if storeName == replicationStorePrefix {
		return "", fmt.Errorf("bare 'kv_store_repl' is not a valid store name; specify 'kv_store_repl/<workcell>' or 'kv_store_repl/global': %w", ErrInvalidArgument)
	}
	if err := validatePathStructure(storeName, "store name"); err != nil {
		return "", err
	}
	first := firstSegment(storeName)
	if first == localStorePrefix {
		return "", fmt.Errorf("local store name %q must not contain sub-paths: %w", storeName, ErrInvalidArgument)
	}
	if first == replicationStorePrefix {
		ns := storeName[len(replicationStorePrefix)+1:]
		if ns == globalReplicationNamespace {
			return replicationStorePrefix + "/" + globalReplicationNamespace, nil
		}
		if err := validateWorkcellName(ns); err != nil {
			return "", fmt.Errorf("invalid replicated store name %q: %w", storeName, err)
		}
		return storeName, nil
	}
	if err := validateCustomPrefix(storeName); err != nil {
		return "", err
	}
	return storeName, nil
}
