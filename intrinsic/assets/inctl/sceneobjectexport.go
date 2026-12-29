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

// Package sceneobjectexport exports scene object models as SDF archives and
// extracts them to disk.
package sceneobjectexport

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"google.golang.org/protobuf/proto"

	exportpb "intrinsic/scene/proto/v1/export_go_proto"
	soegrpcpb "intrinsic/scene/proto/v1/scene_object_export_go_proto"
	sopb "intrinsic/scene/proto/v1/scene_object_go_proto"

	descriptorpb "google.golang.org/protobuf/types/descriptorpb"
)

// Exporter exports a scene object model into an SDF zip archive.
type Exporter interface {
	// ExportSDF returns the zip archive with the SDF and the geometry of model.
	// fds resolves the user data of model and may be nil.
	ExportSDF(ctx context.Context, model *sopb.SceneObject, fds *descriptorpb.FileDescriptorSet) ([]byte, error)
}

// grpcExporter exports scene objects with the scene object export service.
type grpcExporter struct {
	client soegrpcpb.SceneObjectExportClient
}

// NewGRPCExporter returns an Exporter backed by client.
func NewGRPCExporter(client soegrpcpb.SceneObjectExportClient) Exporter {
	return &grpcExporter{client: client}
}

// ExportSDF implements Exporter.
func (e *grpcExporter) ExportSDF(ctx context.Context, model *sopb.SceneObject, fds *descriptorpb.FileDescriptorSet) ([]byte, error) {
	req := &exportpb.ExportRequest{
		Input: &exportpb.ExportRequest_SceneObject{
			SceneObject: &exportpb.ExportRequest_SceneObjectPayload{
				Proto: model,
			},
		},
		Format:            exportpb.ExportRequest_EXPORT_FORMAT_SDF,
		IncludeGeometries: true,
		IncludeUserData:   true,
	}
	if fds != nil && !proto.Equal(fds, &descriptorpb.FileDescriptorSet{}) {
		req.Fds = fds
	}
	resp, err := e.client.Export(ctx, req)
	if err != nil {
		return nil, err
	}
	zipData, ok := resp.GetData().(*exportpb.ExportResponse_ZipArchive)
	if !ok || zipData == nil {
		return nil, fmt.Errorf("export response did not contain a zip archive (got %T)", resp.GetData())
	}
	return zipData.ZipArchive, nil
}

var (
	maxZipEntryBytes int64 = 512 << 20      // 512 MiB
	maxZipTotalBytes int64 = int64(2) << 30 // 2 GiB
	maxZipEntries          = 10000
)

// ExtractZip extracts the files in zipBytes into destDir, creating destDir and
// parent directories as needed. All entries are validated before creating files;
// unsafe paths, special file modes, duplicate entries, and archives exceeding
// size or entry-count limits are rejected. Existing files and symlinks are not
// overwritten; if destDir already existed and a later entry fails, earlier
// extracted files are left in place.
func ExtractZip(zipBytes []byte, destDir string) (retErr error) {
	if destDir == "" {
		return errors.New("destination directory cannot be empty")
	}
	destDir = filepath.Clean(destDir)
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return fmt.Errorf("failed to open zip archive: %w", err)
	}
	relPaths, err := validateZipEntries(zr.File, maxZipEntryBytes, maxZipTotalBytes, maxZipEntries)
	if err != nil {
		return err
	}
	info, statErr := os.Lstat(destDir)
	var existed bool
	switch {
	case statErr == nil:
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("destination directory %q cannot be a symlink", destDir)
		}
		if !info.IsDir() {
			return fmt.Errorf("destination %q is not a directory", destDir)
		}
		existed = true
	case errors.Is(statErr, os.ErrNotExist):
		existed = false
	default:
		return fmt.Errorf("failed to stat directory %q: %w", destDir, statErr)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return fmt.Errorf("failed to create directory %q: %w", destDir, err)
	}
	if !existed {
		defer func() {
			if retErr != nil {
				_ = os.RemoveAll(destDir)
			}
		}()
	}
	root, err := os.OpenRoot(destDir)
	if err != nil {
		return fmt.Errorf("failed to open directory %q: %w", destDir, err)
	}
	defer root.Close()

	var totalWritten int64
	for i, entry := range zr.File {
		relPath := relPaths[i]
		if entry.Mode().IsDir() {
			if relPath == "." {
				continue
			}
			if err := root.MkdirAll(relPath, 0o755); err != nil {
				return fmt.Errorf("failed to create directory for zip entry %q: %w", entry.Name, err)
			}
			continue
		}
		written, err := extractZipFile(root, entry, relPath, maxZipEntryBytes, maxZipTotalBytes-totalWritten)
		if err != nil {
			return err
		}
		totalWritten += written
	}
	return nil
}

func validateZipEntries(entries []*zip.File, maxEntryBytes, maxTotalBytes int64, maxEntries int) ([]string, error) {
	if len(entries) > maxEntries {
		return nil, fmt.Errorf("zip archive contains %d entries, exceeding limit of %d", len(entries), maxEntries)
	}
	relPaths := make([]string, len(entries))
	seen := make(map[string]bool, len(entries))
	seenDirs := make(map[string]bool)
	seenFiles := make(map[string]bool)
	var declaredTotal uint64
	for i, entry := range entries {
		mode := entry.Mode()
		isDir := mode.IsDir()
		if mode.Type() != 0 && mode.Type() != os.ModeDir {
			return nil, fmt.Errorf("zip entry %q has disallowed file mode %v", entry.Name, mode)
		}
		trimmed := strings.TrimPrefix(strings.TrimSuffix(entry.Name, "/"), "./")
		if strings.ContainsAny(entry.Name, "\x00\\") || !fs.ValidPath(trimmed) || (trimmed == "." && !isDir) {
			return nil, fmt.Errorf("invalid zip entry path %q", entry.Name)
		}
		if trimmed != "." {
			norm := strings.ToLower(trimmed)
			if seen[norm] {
				return nil, fmt.Errorf("duplicate zip entry path %q", entry.Name)
			}
			if !isDir && seenDirs[norm] {
				return nil, fmt.Errorf("zip entry %q collides with directory path", entry.Name)
			}
			for anc := path.Dir(norm); anc != "."; anc = path.Dir(anc) {
				if seenFiles[anc] {
					return nil, fmt.Errorf("zip entry %q collides with file path %q", entry.Name, anc)
				}
				seenDirs[anc] = true
			}
			if isDir {
				seenDirs[norm] = true
			} else {
				seenFiles[norm] = true
			}
			seen[norm] = true
		}
		relPaths[i] = filepath.FromSlash(trimmed)
		if isDir {
			continue
		}
		limit := min(uint64(maxEntryBytes), uint64(maxTotalBytes)-declaredTotal)
		if entry.UncompressedSize64 > limit {
			return nil, fmt.Errorf("zip entry %q uncompressed size %d exceeds allowed limit %d bytes", entry.Name, entry.UncompressedSize64, limit)
		}
		declaredTotal += entry.UncompressedSize64
	}
	return relPaths, nil
}

func extractZipFile(root *os.Root, entry *zip.File, relPath string, maxEntryBytes, remainingBytes int64) (written int64, retErr error) {
	if err := root.MkdirAll(filepath.Dir(relPath), 0o755); err != nil {
		return 0, fmt.Errorf("failed to create directory for zip entry %q: %w", entry.Name, err)
	}
	rc, err := entry.Open()
	if err != nil {
		return 0, fmt.Errorf("failed to open zip entry %q: %w", entry.Name, err)
	}
	defer rc.Close()

	out, err := root.OpenFile(relPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, fmt.Errorf("failed to create staged file for zip entry %q: %w", entry.Name, err)
	}
	defer func() {
		if retErr != nil {
			_ = root.Remove(relPath)
		}
	}()

	allowed := min(maxEntryBytes, remainingBytes)
	written, err = io.Copy(out, io.LimitReader(rc, allowed+1))
	if err != nil {
		_ = out.Close()
		return 0, fmt.Errorf("failed to write staged file for zip entry %q: %w", entry.Name, err)
	}
	if written > allowed {
		_ = out.Close()
		return 0, fmt.Errorf("zip entry %q exceeded allowed unpacked size limit of %d bytes", entry.Name, allowed)
	}
	if err := out.Close(); err != nil {
		return 0, fmt.Errorf("failed to close staged file for zip entry %q: %w", entry.Name, err)
	}
	return written, nil
}
