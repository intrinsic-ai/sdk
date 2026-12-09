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

package sceneobjectdirectory

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/dynamicpb"

	soepb "intrinsic/scene/proto/v1/entity_go_proto"
	sopb "intrinsic/scene/proto/v1/scene_object_go_proto"

	descriptorpb "google.golang.org/protobuf/types/descriptorpb"
	anypb "google.golang.org/protobuf/types/known/anypb"
)

func makeCustomTagFDS() *descriptorpb.FileDescriptorSet {
	return &descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{
			{
				Name:    proto.String("example/custom_tag.proto"),
				Package: proto.String("example"),
				Syntax:  proto.String("proto3"),
				MessageType: []*descriptorpb.DescriptorProto{
					{
						Name: proto.String("CustomTag"),
						Field: []*descriptorpb.FieldDescriptorProto{
							{
								Name:     proto.String("label"),
								Number:   proto.Int32(1),
								Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
								Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
								JsonName: proto.String("label"),
							},
							{
								Name:     proto.String("count"),
								Number:   proto.Int32(2),
								Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
								Type:     descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(),
								JsonName: proto.String("count"),
							},
						},
					},
				},
			},
		},
	}
}

func mustMakeCustomTagAny(t *testing.T, files *protoregistry.Files, label string, count int32) *anypb.Any {
	t.Helper()
	desc, err := files.FindDescriptorByName("example.CustomTag")
	if err != nil {
		t.Fatalf("FindDescriptorByName(%q) failed: %v", "example.CustomTag", err)
	}
	md := desc.(protoreflect.MessageDescriptor)
	msg := dynamicpb.NewMessage(md)
	msg.Set(md.Fields().ByName("label"), protoreflect.ValueOfString(label))
	msg.Set(md.Fields().ByName("count"), protoreflect.ValueOfInt32(count))
	anyVal, err := anypb.New(msg)
	if err != nil {
		t.Fatalf("anypb.New(CustomTag) failed: %v", err)
	}
	return anyVal
}

func mustMarshalPbtxt(t *testing.T, msg proto.Message, resolver interface {
	protoregistry.MessageTypeResolver
	protoregistry.ExtensionTypeResolver
}) string {
	t.Helper()
	b, err := prototext.MarshalOptions{Resolver: resolver}.Marshal(msg)
	if err != nil {
		t.Fatalf("prototext.Marshal() failed: %v", err)
	}
	return string(b)
}

func mapFS(files map[string]string) fstest.MapFS {
	fsys := make(fstest.MapFS, len(files))
	for name, data := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(data)}
	}
	return fsys
}

func osRootFS(t *testing.T, files map[string]string) fs.FS {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("os.MkdirAll(%q) failed: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatalf("os.WriteFile(%q) failed: %v", path, err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatalf("os.OpenRoot(%q) failed: %v", dir, err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Errorf("root.Close() failed: %v", err)
		}
	})
	return root.FS()
}

func readAllFiles(t *testing.T, fsys fs.FS) map[string]string {
	t.Helper()
	if fsys == nil {
		return nil
	}
	files := make(map[string]string)
	err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		files[path] = string(data)
		return nil
	})
	if err != nil {
		t.Fatalf("fs.WalkDir() failed: %v", err)
	}
	return files
}

func TestRead(t *testing.T) {
	basicSO := &sopb.SceneObject{
		Name: "test_cube",
		Entities: []*soepb.Entity{
			{
				Name:       "base_link",
				EntityType: &soepb.Entity_Link{Link: &soepb.Link{}},
			},
			{
				Name:       "tool_frame",
				ParentName: "base_link",
				EntityType: &soepb.Entity_Frame{Frame: &soepb.Frame{IsAttachmentFrame: true}},
			},
		},
	}
	basicPbtxt := mustMarshalPbtxt(t, basicSO, nil)
	customTagFDS := makeCustomTagFDS()
	customTagFiles, err := protodesc.NewFiles(customTagFDS)
	if err != nil {
		t.Fatalf("protodesc.NewFiles failed: %v", err)
	}
	customTagResolver := dynamicpb.NewTypes(customTagFiles)
	taggedSO := &sopb.SceneObject{
		Name: "tagged_object",
		UserData: map[string]*anypb.Any{
			"meta": mustMakeCustomTagAny(t, customTagFiles, "fragile", 3),
		},
	}
	taggedPbtxt := mustMarshalPbtxt(t, taggedSO, customTagResolver)
	if !strings.Contains(taggedPbtxt, "[type.googleapis.com/example.CustomTag]") {
		t.Fatalf("taggedPbtxt = %q, want expanded [type.googleapis.com/example.CustomTag]", taggedPbtxt)
	}

	tests := []struct {
		name            string
		files           map[string]string
		fds             *descriptorpb.FileDescriptorSet
		wantSceneObject *sopb.SceneObject
		wantGeometries  map[string]string
	}{
		{
			name:            "primitive_only_without_geometries_dir",
			files:           map[string]string{sceneObjectPbtxtFilename: basicPbtxt},
			wantSceneObject: basicSO,
		},
		{
			name: "with_geometries_sub_fs",
			files: map[string]string{
				sceneObjectPbtxtFilename:               basicPbtxt,
				sceneObjectGeometriesDir + "/deadbeef": "mesh-bytes",
				sceneObjectGeometriesDir + "/12ab":     "other-mesh",
			},
			wantSceneObject: basicSO,
			wantGeometries: map[string]string{
				"deadbeef": "mesh-bytes",
				"12ab":     "other-mesh",
			},
		},
		{
			name: "empty_pbtxt_and_stray_fds_ignored",
			files: map[string]string{
				sceneObjectPbtxtFilename:    "",
				"file_descriptor_set.binpb": "corrupt-stray-fds",
			},
			fds:             &descriptorpb.FileDescriptorSet{},
			wantSceneObject: &sopb.SceneObject{},
		},
		{
			name:            "caller_file_descriptor_set_user_data",
			files:           map[string]string{sceneObjectPbtxtFilename: taggedPbtxt},
			fds:             customTagFDS,
			wantSceneObject: taggedSO,
		},
	}

	for _, backend := range []struct {
		name  string
		build func(t *testing.T, files map[string]string) fs.FS
	}{
		{name: "mapfs", build: func(_ *testing.T, files map[string]string) fs.FS { return mapFS(files) }},
		{name: "os_root", build: osRootFS},
	} {
		t.Run(backend.name, func(t *testing.T) {
			for _, tc := range tests {
				t.Run(tc.name, func(t *testing.T) {
					got, err := Read(backend.build(t, tc.files), tc.fds)
					if err != nil {
						t.Fatalf("Read(%s) failed: %v", tc.name, err)
					}
					if got == nil {
						t.Fatalf("Read(%s) = nil, want non-nil", tc.name)
					}

					if diff := cmp.Diff(tc.wantSceneObject, got.SceneObject, protocmp.Transform(protocmp.MessageTypeResolver(customTagResolver))); diff != "" {
						t.Errorf("Read(%s).SceneObject diff (-want +got):\n%s", tc.name, diff)
					}
					if diff := cmp.Diff(tc.wantGeometries, readAllFiles(t, got.Geometries)); diff != "" {
						t.Errorf("Read(%s).Geometries diff (-want +got):\n%s", tc.name, diff)
					}
				})
			}
		})
	}
}

type statErrFS struct {
	fs.FS
	errPath string
	err     error
}

func (f statErrFS) Stat(name string) (fs.FileInfo, error) {
	if name == f.errPath {
		return nil, f.err
	}
	return fs.Stat(f.FS, name)
}

func TestRead_Errors(t *testing.T) {
	customTagFDS := makeCustomTagFDS()
	customFDSBytes, err := proto.Marshal(customTagFDS)
	if err != nil {
		t.Fatalf("proto.Marshal(makeCustomTagFDS) failed: %v", err)
	}
	customTagFiles, err := protodesc.NewFiles(customTagFDS)
	if err != nil {
		t.Fatalf("protodesc.NewFiles failed: %v", err)
	}
	customTagResolver := dynamicpb.NewTypes(customTagFiles)
	otherFDS := &descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{
			{
				Name:    proto.String("example/other.proto"),
				Package: proto.String("example"),
				Syntax:  proto.String("proto3"),
				MessageType: []*descriptorpb.DescriptorProto{
					{Name: proto.String("Other")},
				},
			},
		},
	}
	brokenFDS := &descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{
			{
				Name:       proto.String("example/broken.proto"),
				Package:    proto.String("example"),
				Syntax:     proto.String("proto3"),
				Dependency: []string{"example/missing.proto"},
				MessageType: []*descriptorpb.DescriptorProto{
					{Name: proto.String("Broken")},
				},
			},
		},
	}
	customAnyPbtxt := mustMarshalPbtxt(t, &sopb.SceneObject{
		UserData: map[string]*anypb.Any{
			"m": mustMakeCustomTagAny(t, customTagFiles, "x", 0),
		},
	}, customTagResolver)
	if !strings.Contains(customAnyPbtxt, "[type.googleapis.com/example.CustomTag]") {
		t.Fatalf("customAnyPbtxt = %q, want expanded [type.googleapis.com/example.CustomTag]", customAnyPbtxt)
	}
	minimalPbtxt := mustMarshalPbtxt(t, &sopb.SceneObject{Name: "x"}, nil)

	tests := []struct {
		name      string
		fsys      fs.FS
		fds       *descriptorpb.FileDescriptorSet
		wantErr   string
		wantErrIs error
	}{
		{
			name:    "nil_fsys",
			fsys:    nil,
			wantErr: "scene object filesystem must not be nil",
		},
		{
			name:      "missing_scene_object_pbtxt",
			fsys:      fstest.MapFS{},
			wantErr:   sceneObjectPbtxtFilename,
			wantErrIs: fs.ErrNotExist,
		},
		{
			name:    "malformed_scene_object_pbtxt",
			fsys:    mapFS(map[string]string{sceneObjectPbtxtFilename: "not_a_field: 123\n"}),
			wantErr: "not_a_field",
		},
		{
			name:    "custom_any_without_fds",
			fsys:    mapFS(map[string]string{sceneObjectPbtxtFilename: customAnyPbtxt}),
			wantErr: "example.CustomTag",
		},
		{
			name:    "custom_any_with_incomplete_fds",
			fsys:    mapFS(map[string]string{sceneObjectPbtxtFilename: customAnyPbtxt}),
			fds:     otherFDS,
			wantErr: "example.CustomTag",
		},
		{
			name: "stray_fds_file_ignored_when_fds_nil",
			fsys: mapFS(map[string]string{
				sceneObjectPbtxtFilename:    customAnyPbtxt,
				"file_descriptor_set.binpb": string(customFDSBytes),
			}),
			wantErr: "example.CustomTag",
		},
		{
			name:    "invalid_fds_missing_dependency",
			fsys:    mapFS(map[string]string{sceneObjectPbtxtFilename: minimalPbtxt}),
			fds:     brokenFDS,
			wantErr: "example/missing.proto",
		},
		{
			name: "geometries_is_file",
			fsys: mapFS(map[string]string{
				sceneObjectPbtxtFilename: minimalPbtxt,
				sceneObjectGeometriesDir: "not-a-dir",
			}),
			wantErr: "is not a directory",
		},
		{
			name: "geometries_stat_permission_error",
			fsys: statErrFS{
				FS:      mapFS(map[string]string{sceneObjectPbtxtFilename: minimalPbtxt}),
				errPath: sceneObjectGeometriesDir,
				err:     fs.ErrPermission,
			},
			wantErr:   "statting \"geometries\"",
			wantErrIs: fs.ErrPermission,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Read(tc.fsys, tc.fds)
			if err == nil {
				t.Fatalf("Read(%s) = %v, want error containing %q", tc.name, got, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("Read(%s) error = %q, want substring %q", tc.name, err.Error(), tc.wantErr)
			}
			if tc.wantErrIs != nil && !errors.Is(err, tc.wantErrIs) {
				t.Errorf("Read(%s) error = %v, want errors.Is(_, %v)", tc.name, err, tc.wantErrIs)
			}
		})
	}
}
