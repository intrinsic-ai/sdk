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

package bundle

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"intrinsic/assets/scene_objects/sceneobjectbundle"
	"intrinsic/assets/scene_objects/sceneobjectvalidate"
	"intrinsic/scene/gzfile/gzffile"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/testing/protocmp"

	dpb "intrinsic/assets/proto/documentation_go_proto"
	idpb "intrinsic/assets/proto/id_go_proto"
	vpb "intrinsic/assets/proto/vendor_go_proto"
	sompb "intrinsic/assets/scene_objects/proto/scene_object_manifest_go_proto"
)

func writeManifest(t *testing.T, manifest *sompb.SceneObjectManifest) string {
	t.Helper()
	b, err := prototext.MarshalOptions{Multiline: true}.Marshal(manifest)
	if err != nil {
		t.Fatalf("prototext.Marshal failed: %v", err)
	}
	path := filepath.Join(t.TempDir(), "manifest.textproto")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatalf("os.WriteFile(%q) failed: %v", path, err)
	}
	return path
}

func writeSceneObjectDir(t *testing.T, pbtxt string, geoFiles map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "scene_object.pbtxt"), []byte(pbtxt), 0o644); err != nil {
		t.Fatalf("os.WriteFile(scene_object.pbtxt) failed: %v", err)
	}
	if len(geoFiles) > 0 {
		geoDir := filepath.Join(dir, "geometries")
		if err := os.MkdirAll(geoDir, 0o755); err != nil {
			t.Fatalf("os.MkdirAll failed: %v", err)
		}
		for name, content := range geoFiles {
			if err := os.WriteFile(filepath.Join(geoDir, name), content, 0o644); err != nil {
				t.Fatalf("os.WriteFile(%q) failed: %v", name, err)
			}
		}
	}
	return dir
}

func sceneObjectWithGeoRef(name, geoRefFields string) string {
	return `name: "` + name + `"
entities {
  name: "base_link"
  link {
    geometry_component {
      named_geometries {
        key: "Intrinsic_Visual"
        value { named_geometries { key: "mesh" value { geometry { geo_ref { ` + geoRefFields + ` } } } } }
      }
    }
  }
}
`
}

func TestBundleCommand_ValidationErrors(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "missing_input_dir", args: []string{"--manifest=m.textproto"}, wantErr: "--input_dir is required"},
		{name: "missing_manifest", args: []string{"--input_dir=/tmp/dir"}, wantErr: "--manifest is required"},
		{name: "empty_manifest_flag", args: []string{"--input_dir=/tmp/dir", "--manifest="}, wantErr: "--manifest is required"},
		{name: "empty_output", args: []string{"--input_dir=/tmp/dir", "--manifest=m.textproto", "--output="}, wantErr: "--output must not be empty"},
		{name: "unexpected_positional_arg", args: []string{"--input_dir=/tmp/dir", "--manifest=m.textproto", "extra_arg"}, wantErr: "unknown command"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resetBundleCommand()
			BundleCmd.SilenceErrors = true
			BundleCmd.SilenceUsage = true
			BundleCmd.SetArgs(tc.args)
			err := BundleCmd.ExecuteContext(t.Context())
			if err == nil {
				t.Fatalf("BundleCmd.ExecuteContext(%v) = nil, want error containing %q", tc.args, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("BundleCmd.ExecuteContext(%v) error = %q, want substring %q", tc.args, err.Error(), tc.wantErr)
			}
		})
	}
}

func TestBundleCommand_RuntimeErrors(t *testing.T) {
	validDir := writeSceneObjectDir(t, `name: "ok" entities { name: "root" link {} }`, nil)
	validManifest := writeManifest(t, &sompb.SceneObjectManifest{
		Metadata: &sompb.SceneObjectMetadata{
			Id:          &idpb.Id{Package: "ai.intrinsic", Name: "ok"},
			Vendor:      &vpb.Vendor{DisplayName: "Intrinsic"},
			DisplayName: "OK",
		},
	})
	invalidManifest := writeManifest(t, &sompb.SceneObjectManifest{
		Metadata: &sompb.SceneObjectMetadata{
			Id:     &idpb.Id{Package: "ai.intrinsic", Name: "missing_display"},
			Vendor: &vpb.Vendor{DisplayName: "Intrinsic"},
		},
	})

	missingGeoDir := writeSceneObjectDir(t, sceneObjectWithGeoRef("missing_geo", `exact_geometry_ref: "12ab"`), nil)
	if err := os.MkdirAll(filepath.Join(missingGeoDir, "geometries"), 0o755); err != nil {
		t.Fatalf("os.MkdirAll failed: %v", err)
	}

	missingInputDir := filepath.Join(t.TempDir(), "missing")
	missingManifest := filepath.Join(t.TempDir(), "missing.textproto")
	unwritableOut := filepath.Join(t.TempDir(), "no_such_dir", "out.tar")

	tests := []struct {
		name          string
		inputDir      string
		manifest      string
		output        string
		wantErrIs     error
		wantErrSubstr string
	}{
		{name: "nonexistent_input_dir", inputDir: missingInputDir, manifest: validManifest, wantErrIs: os.ErrNotExist, wantErrSubstr: missingInputDir},
		{name: "missing_scene_object_pbtxt", inputDir: t.TempDir(), manifest: validManifest, wantErrIs: os.ErrNotExist, wantErrSubstr: "scene_object.pbtxt"},
		{name: "missing_manifest_file", inputDir: validDir, manifest: missingManifest, wantErrSubstr: missingManifest},
		{name: "missing_geometry_file", inputDir: missingGeoDir, manifest: validManifest, wantErrIs: os.ErrNotExist, wantErrSubstr: "12ab"},
		{name: "invalid_manifest_metadata", inputDir: validDir, manifest: invalidManifest, wantErrSubstr: "invalid SceneObjectManifest"},
		{name: "unwritable_output_path", inputDir: validDir, manifest: validManifest, output: unwritableOut, wantErrSubstr: unwritableOut},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out := tc.output
			if out == "" {
				out = filepath.Join(t.TempDir(), "out.tar")
			}
			resetBundleCommand()
			BundleCmd.SilenceErrors = true
			BundleCmd.SilenceUsage = true
			BundleCmd.SetArgs([]string{"--input_dir=" + tc.inputDir, "--manifest=" + tc.manifest, "--output=" + out})
			err := BundleCmd.ExecuteContext(t.Context())
			if err == nil {
				t.Fatalf("BundleCmd.ExecuteContext() = nil, want error")
			}
			if tc.wantErrIs != nil && !errors.Is(err, tc.wantErrIs) {
				t.Errorf("error = %v, want errors.Is(_, %v)", err, tc.wantErrIs)
			}
			if !strings.Contains(err.Error(), tc.wantErrSubstr) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantErrSubstr)
			}
		})
	}
}

func TestBundleCommand_DefaultOutputPath(t *testing.T) {
	inputDir := writeSceneObjectDir(t, `name: "default_out" entities { name: "base" link {} }`, nil)
	manifestPath := writeManifest(t, &sompb.SceneObjectManifest{
		Metadata: &sompb.SceneObjectMetadata{
			Id:          &idpb.Id{Package: "ai.intrinsic", Name: "default_out"},
			Vendor:      &vpb.Vendor{DisplayName: "Intrinsic"},
			DisplayName: "Default Out",
		},
	})
	workDir := t.TempDir()
	t.Chdir(workDir)

	resetBundleCommand()
	BundleCmd.SetArgs([]string{"--input_dir=" + inputDir, "--manifest=" + manifestPath})
	if err := BundleCmd.ExecuteContext(t.Context()); err != nil {
		t.Fatalf("BundleCmd.ExecuteContext failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workDir, "scene_object.bundle.tar")); err != nil {
		t.Fatalf("expected default output scene_object.bundle.tar: %v", err)
	}
}

func TestBundleCommand_CreatesValidBundle(t *testing.T) {
	pbtxt := sceneObjectWithGeoRef("box", `exact_geometry_ref: "00000000000012ab" renderable_ref: "00000000000034cd"`)
	wantGeo := map[string][]byte{
		"00000000000012ab": []byte("exact-geometry-bytes"),
		"00000000000034cd": []byte("glb-renderable-bytes"),
	}
	inputDir := writeSceneObjectDir(t, pbtxt, wantGeo)
	wantMeta := &sompb.SceneObjectMetadata{
		Id:            &idpb.Id{Package: "ai.intrinsic", Name: "box"},
		Vendor:        &vpb.Vendor{DisplayName: "Intrinsic"},
		DisplayName:   "Box",
		Documentation: &dpb.Documentation{Description: "Box scene object"},
	}
	manifestPath := writeManifest(t, &sompb.SceneObjectManifest{Metadata: wantMeta})
	outPath := filepath.Join(t.TempDir(), "box.bundle.tar")

	resetBundleCommand()
	BundleCmd.SetArgs([]string{"--input_dir=" + inputDir, "--manifest=" + manifestPath, "--output=" + outPath})
	if err := BundleCmd.ExecuteContext(t.Context()); err != nil {
		t.Fatalf("BundleCmd.ExecuteContext failed: %v", err)
	}

	rawBundle, err := sceneobjectbundle.ReadFile(t.Context(), outPath, sceneobjectbundle.WithReadSceneObjectFiles(true))
	if err != nil {
		t.Fatalf("sceneobjectbundle.ReadFile failed: %v", err)
	}
	if diff := cmp.Diff(wantMeta, rawBundle.Manifest.GetMetadata(), protocmp.Transform()); diff != "" {
		t.Errorf("metadata diff (-want +got):\n%s", diff)
	}

	assets := rawBundle.Manifest.GetAssets()
	if assets == nil {
		t.Fatalf("rawBundle.Manifest.GetAssets() = nil, want non-nil")
	}
	if assets.FileDescriptorSetFilename != nil {
		t.Errorf("FileDescriptorSetFilename = %q, want nil when no descriptor sets are passed", assets.GetFileDescriptorSetFilename())
	}
	if got := assets.GetRootSceneObjectName(); got != "" {
		t.Errorf("RootSceneObjectName = %q, want empty", got)
	}

	gzfNames := assets.GetGzfGeometryFilenames()
	if len(gzfNames) != 1 {
		t.Fatalf("GzfGeometryFilenames = %v, want 1 entry", gzfNames)
	}
	if diff := cmp.Diff(gzfNames, slices.Sorted(maps.Keys(rawBundle.Files))); diff != "" {
		t.Errorf("rawBundle.Files keys diff (-want +got):\n%s", diff)
	}
	gzfBytes, ok := rawBundle.Files[gzfNames[0]]
	if !ok {
		t.Fatalf("bundle missing GZF file %q", gzfNames[0])
	}
	gzfOnDisk := filepath.Join(t.TempDir(), gzfNames[0])
	if err := os.WriteFile(gzfOnDisk, gzfBytes, 0o644); err != nil {
		t.Fatalf("os.WriteFile failed: %v", err)
	}
	if err := sceneobjectvalidate.SceneObjectManifest(
		t.Context(),
		rawBundle.Manifest,
		sceneobjectvalidate.WithGZFPaths(map[string]string{gzfNames[0]: gzfOnDisk}),
	); err != nil {
		t.Errorf("sceneobjectvalidate.SceneObjectManifest failed: %v", err)
	}

	extractDir := t.TempDir()
	gotSO, err := gzffile.ExtractSceneObject(gzfOnDisk, extractDir)
	if err != nil {
		t.Fatalf("gzffile.ExtractSceneObject failed: %v", err)
	}
	if gotSO.GetName() != "box" {
		t.Errorf("SceneObject.Name = %q, want %q", gotSO.GetName(), "box")
	}
	if len(gotSO.GetEntities()) != 1 {
		t.Fatalf("SceneObject.Entities count = %d, want 1", len(gotSO.GetEntities()))
	}
	gotGeoRef := gotSO.GetEntities()[0].
		GetLink().GetGeometryComponent().GetNamedGeometries()["Intrinsic_Visual"].
		GetNamedGeometries()["mesh"].GetGeometry().GetGeoRef()
	if got := gotGeoRef.GetExactGeometryRef(); got != "00000000000012ab" {
		t.Errorf("ExactGeometryRef = %q, want %q", got, "00000000000012ab")
	}
	if got := gotGeoRef.GetRenderableRef(); got != "00000000000034cd" {
		t.Errorf("RenderableRef = %q, want %q", got, "00000000000034cd")
	}
	for name, wantBytes := range wantGeo {
		gotBytes, err := os.ReadFile(filepath.Join(extractDir, name))
		if err != nil {
			t.Fatalf("os.ReadFile(%q) failed: %v", name, err)
		}
		if diff := cmp.Diff(wantBytes, gotBytes); diff != "" {
			t.Errorf("geometry %q diff (-want +got):\n%s", name, diff)
		}
	}
}
