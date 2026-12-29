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

package sceneobjectexport

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/testing/protocmp"

	exportpb "intrinsic/scene/proto/v1/export_go_proto"
	soegrpcpb "intrinsic/scene/proto/v1/scene_object_export_go_proto"
	sopb "intrinsic/scene/proto/v1/scene_object_go_proto"

	descriptorpb "google.golang.org/protobuf/types/descriptorpb"
)

type fakeSceneObjectExportClient struct {
	soegrpcpb.SceneObjectExportClient
	resp   *exportpb.ExportResponse
	err    error
	gotReq *exportpb.ExportRequest
}

func (c *fakeSceneObjectExportClient) Export(_ context.Context, in *exportpb.ExportRequest, _ ...grpc.CallOption) (*exportpb.ExportResponse, error) {
	c.gotReq = in
	return c.resp, c.err
}

func makeZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("failed to create zip entry %q: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("failed to write zip entry %q: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("failed to close zip writer: %v", err)
	}
	return buf.Bytes()
}

func TestGRPCExporterExportSDF(t *testing.T) {
	model := &sopb.SceneObject{Name: "my_scene_object"}
	nonEmptyFDS := &descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{{Name: new("obj.proto")}},
	}
	wantZip := []byte("zip-bytes")
	zipResp := &exportpb.ExportResponse{
		Data: &exportpb.ExportResponse_ZipArchive{ZipArchive: wantZip},
	}
	rpcErr := errors.New("export failed")

	tests := []struct {
		name      string
		fds       *descriptorpb.FileDescriptorSet
		resp      *exportpb.ExportResponse
		rpcErr    error
		wantFDS   *descriptorpb.FileDescriptorSet
		wantErr   bool
		wantErrIs error
	}{
		{name: "nil_fds", fds: nil, resp: zipResp, wantFDS: nil},
		{name: "empty_fds", fds: &descriptorpb.FileDescriptorSet{}, resp: zipResp, wantFDS: nil},
		{name: "non_empty_fds", fds: nonEmptyFDS, resp: zipResp, wantFDS: nonEmptyFDS},
		{name: "rpc_error", rpcErr: rpcErr, wantErr: true, wantErrIs: rpcErr},
		{name: "nil_response", resp: nil, wantErr: true},
		{name: "empty_response", resp: &exportpb.ExportResponse{}, wantErr: true},
		{name: "sdf_text_variant", resp: &exportpb.ExportResponse{Data: &exportpb.ExportResponse_Sdf{Sdf: "<sdf/>"}}, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeSceneObjectExportClient{resp: tc.resp, err: tc.rpcErr}
			got, err := NewGRPCExporter(client).ExportSDF(t.Context(), model, tc.fds)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ExportSDF() succeeded, want error")
				}
				if tc.wantErrIs != nil && !errors.Is(err, tc.wantErrIs) {
					t.Fatalf("ExportSDF() error = %v, want %v", err, tc.wantErrIs)
				}
				return
			}
			if err != nil {
				t.Fatalf("ExportSDF() unexpected error: %v", err)
			}
			if diff := cmp.Diff(wantZip, got); diff != "" {
				t.Errorf("ExportSDF() bytes mismatch (-want +got):\n%s", diff)
			}
			wantReq := &exportpb.ExportRequest{
				Input: &exportpb.ExportRequest_SceneObject{
					SceneObject: &exportpb.ExportRequest_SceneObjectPayload{Proto: model},
				},
				Format:            exportpb.ExportRequest_EXPORT_FORMAT_SDF,
				IncludeGeometries: true,
				IncludeUserData:   true,
				Fds:               tc.wantFDS,
			}
			if diff := cmp.Diff(wantReq, client.gotReq, protocmp.Transform()); diff != "" {
				t.Errorf("ExportRequest mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

type testZipEntry struct {
	name    string
	content string
	mode    fs.FileMode
}

func makeZipWithHeaders(t *testing.T, entries []testZipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		hdr := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			hdr.SetMode(e.mode)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("failed to create zip header %q: %v", e.name, err)
		}
		if _, err := w.Write([]byte(e.content)); err != nil {
			t.Fatalf("failed to write zip entry %q: %v", e.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("failed to close zip writer: %v", err)
	}
	return buf.Bytes()
}

func TestExtractZip(t *testing.T) {
	tests := []struct {
		name      string
		data      []byte
		wantFiles map[string]string
		wantErr   bool
	}{
		{
			name: "valid_archive",
			data: makeZip(t, map[string]string{
				"model.sdf":       "<sdf/>",
				"meshes/part.glb": "mesh-bytes",
				"meshes/":         "",
			}),
			wantFiles: map[string]string{
				"model.sdf":       "<sdf/>",
				"meshes/part.glb": "mesh-bytes",
			},
		},
		{name: "zip_slip", data: makeZip(t, map[string]string{"../escape.txt": "bad"}), wantErr: true},
		{name: "nested_zip_slip", data: makeZip(t, map[string]string{"a/../../escape.txt": "bad"}), wantErr: true},
		{name: "abs_path", data: makeZip(t, map[string]string{"/tmp/escape.txt": "bad"}), wantErr: true},
		{name: "clean_traversal", data: makeZip(t, map[string]string{"meshes/../model.sdf": "bad"}), wantErr: true},
		{name: "backslash", data: makeZip(t, map[string]string{`meshes\part.glb`: "bad"}), wantErr: true},
		{name: "nul_byte", data: makeZip(t, map[string]string{"bad\x00name": "bad"}), wantErr: true},
		{name: "dot_entry", data: makeZip(t, map[string]string{".": "bad"}), wantErr: true},
		{name: "symlink_entry", data: makeZipWithHeaders(t, []testZipEntry{{name: "link", content: "/etc/passwd", mode: fs.ModeSymlink | 0o777}}), wantErr: true},
		{name: "duplicate_exact", data: makeZipWithHeaders(t, []testZipEntry{{name: "model.sdf", content: "a"}, {name: "model.sdf", content: "b"}}), wantErr: true},
		{name: "duplicate_case_folded", data: makeZipWithHeaders(t, []testZipEntry{{name: "model.sdf", content: "a"}, {name: "MODEL.SDF", content: "b"}}), wantErr: true},
		{name: "collision_file_then_descendant", data: makeZipWithHeaders(t, []testZipEntry{{name: "meshes", content: "x"}, {name: "meshes/part.glb", content: "y"}}), wantErr: true},
		{name: "collision_descendant_then_file", data: makeZipWithHeaders(t, []testZipEntry{{name: "meshes/part.glb", content: "y"}, {name: "meshes", content: "x"}}), wantErr: true},
		{name: "collision_model_sdf_dir", data: makeZipWithHeaders(t, []testZipEntry{{name: "model.sdf", content: "x"}, {name: "model.sdf/child", content: "y"}}), wantErr: true},
		{name: "invalid_zip", data: []byte("not-a-zip"), wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "out")
			err := ExtractZip(tc.data, out)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ExtractZip(%s) succeeded, want error", tc.name)
				}
				if _, statErr := os.Lstat(out); !os.IsNotExist(statErr) {
					t.Errorf("ExtractZip(%s) left destDir %q on error (err=%v)", tc.name, out, statErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ExtractZip(%s) unexpected error: %v", tc.name, err)
			}
			for rel, want := range tc.wantFiles {
				got, readErr := os.ReadFile(filepath.Join(out, filepath.FromSlash(rel)))
				if readErr != nil {
					t.Fatalf("failed to read %q: %v", rel, readErr)
				}
				if string(got) != want {
					t.Errorf("%q = %q, want %q", rel, string(got), want)
				}
			}
		})
	}
}

func TestExtractZipLimits(t *testing.T) {
	origEntry, origTotal, origCount := maxZipEntryBytes, maxZipTotalBytes, maxZipEntries
	t.Cleanup(func() {
		maxZipEntryBytes, maxZipTotalBytes, maxZipEntries = origEntry, origTotal, origCount
	})

	spoofed := bytes.Clone(makeZipWithHeaders(t, []testZipEntry{{name: "bomb.txt", content: strings.Repeat("a", 20)}}))
	localSig := []byte{0x50, 0x4b, 0x03, 0x04}
	cdSig := []byte{0x50, 0x4b, 0x01, 0x02}
	if idx := bytes.Index(spoofed, localSig); idx >= 0 {
		binary.LittleEndian.PutUint32(spoofed[idx+22:idx+26], 2)
	}
	if idx := bytes.Index(spoofed, cdSig); idx >= 0 {
		binary.LittleEndian.PutUint32(spoofed[idx+24:idx+28], 2)
	}

	tests := []struct {
		name     string
		maxEntry int64
		maxTotal int64
		maxCount int
		data     []byte
	}{
		{name: "entry_limit", maxEntry: 5, maxTotal: 100, maxCount: 10, data: makeZip(t, map[string]string{"big.txt": strings.Repeat("a", 6)})},
		{name: "total_limit", maxEntry: 10, maxTotal: 12, maxCount: 10, data: makeZip(t, map[string]string{"a.txt": "1234567", "b.txt": "1234567"})},
		{name: "count_limit", maxEntry: 100, maxTotal: 100, maxCount: 1, data: makeZip(t, map[string]string{"a.txt": "1", "b.txt": "2"})},
		{name: "spoofed_uncompressed_size", maxEntry: 5, maxTotal: 100, maxCount: 10, data: spoofed},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			maxZipEntryBytes, maxZipTotalBytes, maxZipEntries = tc.maxEntry, tc.maxTotal, tc.maxCount
			out := filepath.Join(t.TempDir(), "out")
			if err := ExtractZip(tc.data, out); err == nil {
				t.Errorf("ExtractZip(%s) succeeded, want limit error", tc.name)
			}
			if _, err := os.Lstat(out); !os.IsNotExist(err) {
				t.Errorf("ExtractZip(%s) left destDir %q (err=%v)", tc.name, out, err)
			}
		})
	}

	// Direct check of extractZipFile's io.LimitReader guard.
	valid := makeZip(t, map[string]string{"big.txt": strings.Repeat("a", 10)})
	zr, err := zip.NewReader(bytes.NewReader(valid), int64(len(valid)))
	if err != nil {
		t.Fatalf("zip.NewReader() unexpected error: %v", err)
	}
	limitDir := t.TempDir()
	root, err := os.OpenRoot(limitDir)
	if err != nil {
		t.Fatalf("os.OpenRoot() unexpected error: %v", err)
	}
	defer root.Close()
	if _, err := extractZipFile(root, zr.File[0], "big.txt", 5, 100); err == nil || !strings.Contains(err.Error(), "exceeded allowed unpacked size limit") {
		t.Errorf("extractZipFile() error = %v, want unpacked size limit error", err)
	}
	if _, err := os.Lstat(filepath.Join(limitDir, "big.txt")); !os.IsNotExist(err) {
		t.Errorf("extractZipFile() left partial big.txt (err=%v)", err)
	}
}

func corruptSecondEntry(t *testing.T) []byte {
	t.Helper()
	archive := makeZipWithHeaders(t, []testZipEntry{
		{name: "first.txt", content: "ok"},
		{name: "second.txt", content: "bad"},
	})
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatalf("zip.NewReader() unexpected error: %v", err)
	}
	off, err := zr.File[1].DataOffset()
	if err != nil {
		t.Fatalf("DataOffset() unexpected error: %v", err)
	}
	corrupt := bytes.Clone(archive)
	corrupt[off] ^= 0xff
	return corrupt
}

func TestExtractZipPreexistingDestDir(t *testing.T) {
	validArchive := makeZip(t, map[string]string{"model.sdf": "<sdf/>"})
	corruptArchive := corruptSecondEntry(t)

	tests := []struct {
		name        string
		archive     []byte
		setup       func(t *testing.T) (destDir string, check func(t *testing.T))
		wantErrText string
	}{
		{
			name:    "preserves_sentinel_on_failure",
			archive: corruptArchive,
			setup: func(t *testing.T) (string, func(t *testing.T)) {
				t.Helper()
				existing := t.TempDir()
				sentinel := filepath.Join(existing, "keep.txt")
				if err := os.WriteFile(sentinel, []byte("keep"), 0o644); err != nil {
					t.Fatalf("failed to write sentinel: %v", err)
				}
				return existing, func(t *testing.T) {
					t.Helper()
					got, err := os.ReadFile(sentinel)
					if err != nil || string(got) != "keep" {
						t.Errorf("sentinel after failed extract = %q (err=%v), want 'keep'", string(got), err)
					}
				}
			},
		},
		{
			name:    "rejects_symlink_dest_dir",
			archive: validArchive,
			setup: func(t *testing.T) (string, func(t *testing.T)) {
				t.Helper()
				targetDir := t.TempDir()
				linkPath := filepath.Join(t.TempDir(), "link_out")
				if err := os.Symlink(targetDir, linkPath); err != nil {
					t.Fatalf("failed to symlink destDir: %v", err)
				}
				return linkPath, func(t *testing.T) {
					t.Helper()
					if entries, err := os.ReadDir(targetDir); err != nil || len(entries) != 0 {
						t.Errorf("symlink target entries = %v (err=%v), want empty", entries, err)
					}
				}
			},
			wantErrText: "symlink",
		},
		{
			name:    "rejects_empty_dest_dir",
			archive: validArchive,
			setup: func(t *testing.T) (string, func(t *testing.T)) {
				t.Helper()
				return "", func(t *testing.T) {}
			},
			wantErrText: "empty",
		},
		{
			name:    "rejects_symlink_dest_dir_trailing_slash",
			archive: validArchive,
			setup: func(t *testing.T) (string, func(t *testing.T)) {
				t.Helper()
				targetDir := t.TempDir()
				linkPath := filepath.Join(t.TempDir(), "link_out")
				if err := os.Symlink(targetDir, linkPath); err != nil {
					t.Fatalf("failed to symlink destDir: %v", err)
				}
				return linkPath + string(filepath.Separator), func(t *testing.T) {
					t.Helper()
					if entries, err := os.ReadDir(targetDir); err != nil || len(entries) != 0 {
						t.Errorf("symlink target entries = %v (err=%v), want empty", entries, err)
					}
				}
			},
			wantErrText: "symlink",
		},
		{
			name:    "rejects_overwriting_existing_file",
			archive: validArchive,
			setup: func(t *testing.T) (string, func(t *testing.T)) {
				t.Helper()
				existing := t.TempDir()
				modelPath := filepath.Join(existing, "model.sdf")
				if err := os.WriteFile(modelPath, []byte("keep"), 0o644); err != nil {
					t.Fatalf("failed to write model.sdf: %v", err)
				}
				return existing, func(t *testing.T) {
					t.Helper()
					got, err := os.ReadFile(modelPath)
					if err != nil || string(got) != "keep" {
						t.Errorf("model.sdf = %q (err=%v), want 'keep'", string(got), err)
					}
				}
			},
		},
		{
			name:    "rejects_in_root_symlink",
			archive: validArchive,
			setup: func(t *testing.T) (string, func(t *testing.T)) {
				t.Helper()
				existing := t.TempDir()
				keepPath := filepath.Join(existing, "keep.txt")
				if err := os.WriteFile(keepPath, []byte("keep"), 0o644); err != nil {
					t.Fatalf("failed to write keep.txt: %v", err)
				}
				if err := os.Symlink("keep.txt", filepath.Join(existing, "model.sdf")); err != nil {
					t.Fatalf("failed to symlink model.sdf: %v", err)
				}
				return existing, func(t *testing.T) {
					t.Helper()
					got, err := os.ReadFile(keepPath)
					if err != nil || string(got) != "keep" {
						t.Errorf("keep.txt = %q (err=%v), want 'keep'", string(got), err)
					}
				}
			},
		},
		{
			name:    "rejects_regular_file_dest_dir",
			archive: validArchive,
			setup: func(t *testing.T) (string, func(t *testing.T)) {
				t.Helper()
				filePath := filepath.Join(t.TempDir(), "file_out")
				if err := os.WriteFile(filePath, []byte("keep"), 0o644); err != nil {
					t.Fatalf("failed to write file_out: %v", err)
				}
				return filePath, func(t *testing.T) {
					t.Helper()
					got, err := os.ReadFile(filePath)
					if err != nil || string(got) != "keep" {
						t.Errorf("file_out = %q (err=%v), want 'keep'", string(got), err)
					}
				}
			},
			wantErrText: "not a directory",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			destDir, check := tc.setup(t)
			err := ExtractZip(tc.archive, destDir)
			if err == nil {
				t.Fatalf("ExtractZip(%s) succeeded, want error", tc.name)
			}
			if tc.wantErrText != "" && !strings.Contains(err.Error(), tc.wantErrText) {
				t.Errorf("ExtractZip(%s) error = %v, want substring %q", tc.name, err, tc.wantErrText)
			}
			check(t)
		})
	}
}

func TestExtractZipCleansUpOnExtractionError(t *testing.T) {
	out := filepath.Join(t.TempDir(), "partial")
	if err := ExtractZip(corruptSecondEntry(t), out); err == nil {
		t.Fatalf("ExtractZip(corrupt) succeeded, want error")
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Errorf("ExtractZip(corrupt) left created dir %q (err=%v)", out, err)
	}
}
