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

package sceneobject

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/descriptorpb"

	exportpb "intrinsic/scene/proto/v1/export_go_proto"
	soepb "intrinsic/scene/proto/v1/scene_object_export_go_proto"
	sopb "intrinsic/scene/proto/v1/scene_object_go_proto"
)

// fakeSceneObjectExportServer serves SceneObjectExport in-process and records
// incoming Export requests.
type fakeSceneObjectExportServer struct {
	soepb.UnimplementedSceneObjectExportServer

	resp *exportpb.ExportResponse
	err  error

	mu   sync.Mutex
	reqs []*exportpb.ExportRequest
}

func (s *fakeSceneObjectExportServer) Export(_ context.Context, req *exportpb.ExportRequest) (*exportpb.ExportResponse, error) {
	s.mu.Lock()
	s.reqs = append(s.reqs, req)
	s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	return s.resp, nil
}

func (s *fakeSceneObjectExportServer) exportRequests() []*exportpb.ExportRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reqs
}

func startFakeExportServer(t *testing.T, srv *fakeSceneObjectExportServer) {
	t.Helper()

	lis := bufconn.Listen(1 << 20)
	s := grpc.NewServer()
	soepb.RegisterSceneObjectExportServer(s, srv)
	go s.Serve(lis)
	t.Cleanup(s.Stop)

	origDial := dialCluster
	dialCluster = func(ctx context.Context) (context.Context, *grpc.ClientConn, error) {
		conn, err := grpc.NewClient("passthrough:///bufnet",
			grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
				return lis.DialContext(ctx)
			}),
			grpc.WithTransportCredentials(insecure.NewCredentials()),
		)
		return ctx, conn, err
	}
	t.Cleanup(func() { dialCluster = origDial })
}

func runExport(t *testing.T, args ...string) (string, error) {
	t.Helper()

	cmd := newExportCmd()
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true

	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(append([]string{}, args...))
	err := cmd.ExecuteContext(t.Context())
	return out.String(), err
}

func writeTempExportFile(t *testing.T, filename string, data []byte) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), filename)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("os.WriteFile(%q) failed: %v", path, err)
	}
	return path
}

func marshalSceneObject(t *testing.T, marshal func(proto.Message) ([]byte, error), sceneObj *sopb.SceneObject) []byte {
	t.Helper()

	raw, err := marshal(sceneObj)
	if err != nil {
		t.Fatalf("marshal(%v) failed: %v", sceneObj, err)
	}
	return raw
}

func TestExportSubcommandRegistered(t *testing.T) {
	cmd, _, err := SceneObjectCmd.Find([]string{"export"})
	if err != nil {
		t.Fatalf("SceneObjectCmd.Find(%q) returned unexpected error: %v", []string{"export"}, err)
	}
	if cmd == nil || cmd.Name() != "export" {
		t.Errorf("SceneObjectCmd.Find(%q) = %v, want command named %q", []string{"export"}, cmd, "export")
	}
}

func TestExportInputFormats(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		marshal  func(proto.Message) ([]byte, error)
	}{
		{name: "pbtxt", filename: "object.pbtxt", marshal: prototext.Marshal},
		{name: "textproto", filename: "object.textproto", marshal: prototext.Marshal},
		{name: "txtpb", filename: "object.txtpb", marshal: prototext.Marshal},
		{name: "uppercase_pbtxt", filename: "OBJECT.PBTXT", marshal: prototext.Marshal},
		{name: "binpb", filename: "object.binpb", marshal: proto.Marshal},
		{name: "pb", filename: "object.pb", marshal: proto.Marshal},
		{name: "uppercase_binpb", filename: "OBJECT.BINPB", marshal: proto.Marshal},
		{name: "json", filename: "object.json", marshal: protojson.Marshal},
		{name: "uppercase_json", filename: "OBJECT.JSON", marshal: protojson.Marshal},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sceneObj := &sopb.SceneObject{Name: "obj_" + tc.name}
			inPath := writeTempExportFile(t, tc.filename, marshalSceneObject(t, tc.marshal, sceneObj))
			outPath := filepath.Join(t.TempDir(), "out.zip")

			zipBytes := []byte("PK\x03\x04zip-data")
			fake := &fakeSceneObjectExportServer{
				resp: &exportpb.ExportResponse{
					Data: &exportpb.ExportResponse_ZipArchive{ZipArchive: zipBytes},
				},
			}
			startFakeExportServer(t, fake)

			stdout, err := runExport(t, "--input_file="+inPath, "--output_file="+outPath)
			if err != nil {
				t.Fatalf("runExport(%q) returned unexpected error: %v", inPath, err)
			}
			if stdout != "" {
				t.Errorf("runExport(%q) printed %q, want empty stdout", inPath, stdout)
			}

			wantReqs := []*exportpb.ExportRequest{{
				Input: &exportpb.ExportRequest_SceneObject{
					SceneObject: &exportpb.ExportRequest_SceneObjectPayload{Proto: sceneObj},
				},
				Format:            exportpb.ExportRequest_EXPORT_FORMAT_SDF,
				IncludeGeometries: true,
			}}
			if diff := cmp.Diff(wantReqs, fake.exportRequests(), protocmp.Transform()); diff != "" {
				t.Errorf("runExport(%q) sent unexpected Export requests (-want +got):\n%s", inPath, diff)
			}

			gotBytes, err := os.ReadFile(outPath)
			if err != nil {
				t.Fatalf("os.ReadFile(%q) failed: %v", outPath, err)
			}
			if diff := cmp.Diff(zipBytes, gotBytes); diff != "" {
				t.Errorf("os.ReadFile(%q) mismatch (-want +got):\n%s", outPath, diff)
			}
		})
	}
}

func TestExportSdfWithGeometriesAndUserData(t *testing.T) {
	sceneObj := &sopb.SceneObject{Name: "gripper"}
	inPath := writeTempExportFile(t, "gripper.pbtxt", marshalSceneObject(t, prototext.Marshal, sceneObj))
	fds := &descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{
			{
				Name:    proto.String("common.proto"),
				Package: proto.String("example.v1"),
			},
			{
				Name:    proto.String("user_data.proto"),
				Package: proto.String("example.v1"),
			},
		},
	}
	fdsBytes, err := proto.Marshal(fds)
	if err != nil {
		t.Fatalf("proto.Marshal(fds) failed: %v", err)
	}
	fdsPath := writeTempExportFile(t, "user_data.binpb", fdsBytes)
	outPath := filepath.Join(t.TempDir(), "gripper.zip")

	wantZip := []byte("PK\x03\x04gripper-archive")
	fake := &fakeSceneObjectExportServer{
		resp: &exportpb.ExportResponse{
			Data: &exportpb.ExportResponse_ZipArchive{ZipArchive: wantZip},
		},
	}
	startFakeExportServer(t, fake)

	args := []string{
		"--input_file=" + inPath,
		"--format=SDF",
		"--include_geometries=true",
		"--include_user_data=true",
		"--fds_file=" + fdsPath,
		"--output_file=" + outPath,
	}
	stdout, err := runExport(t, args...)
	if err != nil {
		t.Fatalf("runExport(%q) returned unexpected error: %v", args, err)
	}
	if stdout != "" {
		t.Errorf("runExport(%q) printed %q, want empty stdout", args, stdout)
	}

	wantReqs := []*exportpb.ExportRequest{{
		Input: &exportpb.ExportRequest_SceneObject{
			SceneObject: &exportpb.ExportRequest_SceneObjectPayload{Proto: sceneObj},
		},
		Format:            exportpb.ExportRequest_EXPORT_FORMAT_SDF,
		IncludeGeometries: true,
		IncludeUserData:   true,
		Fds:               fds,
	}}
	if diff := cmp.Diff(wantReqs, fake.exportRequests(), protocmp.Transform()); diff != "" {
		t.Errorf("runExport(%q) sent unexpected Export requests (-want +got):\n%s", args, diff)
	}

	gotBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) failed: %v", outPath, err)
	}
	if diff := cmp.Diff(wantZip, gotBytes); diff != "" {
		t.Errorf("os.ReadFile(%q) mismatch (-want +got):\n%s", outPath, diff)
	}
}

func TestExportSdfWithoutGeometriesToStdout(t *testing.T) {
	wantSdf := "<sdf version=\"1.9\"><model name=\"plain_box\"/></sdf>\n"
	sceneObj := &sopb.SceneObject{Name: "plain_box"}
	inPath := writeTempExportFile(t, "box.pbtxt", marshalSceneObject(t, prototext.Marshal, sceneObj))
	fake := &fakeSceneObjectExportServer{
		resp: &exportpb.ExportResponse{
			Data: &exportpb.ExportResponse_Sdf{Sdf: wantSdf},
		},
	}
	startFakeExportServer(t, fake)

	args := []string{
		"--input_file=" + inPath,
		"--format=sdf",
		"--include_geometries=false",
	}
	stdout, err := runExport(t, args...)
	if err != nil {
		t.Fatalf("runExport(%q) returned unexpected error: %v", args, err)
	}
	if stdout != wantSdf {
		t.Errorf("runExport(%q) stdout = %q, want %q", args, stdout, wantSdf)
	}

	wantReqs := []*exportpb.ExportRequest{{
		Input: &exportpb.ExportRequest_SceneObject{
			SceneObject: &exportpb.ExportRequest_SceneObjectPayload{Proto: sceneObj},
		},
		Format:            exportpb.ExportRequest_EXPORT_FORMAT_SDF,
		IncludeGeometries: false,
	}}
	if diff := cmp.Diff(wantReqs, fake.exportRequests(), protocmp.Transform()); diff != "" {
		t.Errorf("runExport(%q) sent unexpected Export requests (-want +got):\n%s", args, diff)
	}
}

func TestExportSdfWithoutGeometriesToFile(t *testing.T) {
	wantSdf := "<sdf version=\"1.9\"><model name=\"plain_box\"/></sdf>\n"
	sceneObj := &sopb.SceneObject{Name: "plain_box"}
	inPath := writeTempExportFile(t, "box.pbtxt", marshalSceneObject(t, prototext.Marshal, sceneObj))
	outPath := filepath.Join(t.TempDir(), "model.sdf")
	fake := &fakeSceneObjectExportServer{
		resp: &exportpb.ExportResponse{
			Data: &exportpb.ExportResponse_Sdf{Sdf: wantSdf},
		},
	}
	startFakeExportServer(t, fake)

	args := []string{
		"--input_file=" + inPath,
		"--format=sdf",
		"--include_geometries=false",
		"--output_file=" + outPath,
	}
	stdout, err := runExport(t, args...)
	if err != nil {
		t.Fatalf("runExport(%q) returned unexpected error: %v", args, err)
	}
	if stdout != "" {
		t.Errorf("runExport(%q) printed %q, want empty stdout", args, stdout)
	}

	wantReqs := []*exportpb.ExportRequest{{
		Input: &exportpb.ExportRequest_SceneObject{
			SceneObject: &exportpb.ExportRequest_SceneObjectPayload{Proto: sceneObj},
		},
		Format:            exportpb.ExportRequest_EXPORT_FORMAT_SDF,
		IncludeGeometries: false,
	}}
	if diff := cmp.Diff(wantReqs, fake.exportRequests(), protocmp.Transform()); diff != "" {
		t.Errorf("runExport(%q) sent unexpected Export requests (-want +got):\n%s", args, diff)
	}

	gotBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) failed: %v", outPath, err)
	}
	if string(gotBytes) != wantSdf {
		t.Errorf("os.ReadFile(%q) = %q, want %q", outPath, string(gotBytes), wantSdf)
	}
}

func writeTempZipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zw.Create(%q) failed: %v", name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("writing zip entry %q failed: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zw.Close() failed: %v", err)
	}
	return buf.Bytes()
}

func TestExportTextprotoArchiveToOutputDir(t *testing.T) {
	sceneObj := &sopb.SceneObject{Name: "gripper"}
	inPath := writeTempExportFile(t, "gripper.pbtxt", marshalSceneObject(t, prototext.Marshal, sceneObj))
	fds := &descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{
			{
				Name:    proto.String("common.proto"),
				Package: proto.String("example.v1"),
			},
			{
				Name:    proto.String("user_data.proto"),
				Package: proto.String("example.v1"),
			},
		},
	}
	fdsBytes, err := proto.Marshal(fds)
	if err != nil {
		t.Fatalf("proto.Marshal(fds) failed: %v", err)
	}
	fdsPath := writeTempExportFile(t, "user_data.binpb", fdsBytes)
	outDir := filepath.Join(t.TempDir(), "bundle")

	wantFiles := map[string][]byte{
		"scene_object.pbtxt":  []byte("name: \"gripper\"\n"),
		"geometries/deadbeef": []byte("mesh-bytes"),
	}
	fake := &fakeSceneObjectExportServer{
		resp: &exportpb.ExportResponse{
			Data: &exportpb.ExportResponse_ZipArchive{
				ZipArchive: writeTempZipBytes(t, wantFiles),
			},
		},
	}
	startFakeExportServer(t, fake)

	args := []string{
		"--input_file=" + inPath,
		"--format=TEXTPROTO",
		"--include_geometries=true",
		"--include_user_data=true",
		"--fds_file=" + fdsPath,
		"--output_dir=" + outDir,
	}
	stdout, err := runExport(t, args...)
	if err != nil {
		t.Fatalf("runExport(%q) returned unexpected error: %v", args, err)
	}
	if stdout != "" {
		t.Errorf("runExport(%q) printed %q, want empty stdout", args, stdout)
	}

	wantReqs := []*exportpb.ExportRequest{{
		Input: &exportpb.ExportRequest_SceneObject{
			SceneObject: &exportpb.ExportRequest_SceneObjectPayload{Proto: sceneObj},
		},
		Format:            exportpb.ExportRequest_EXPORT_FORMAT_TEXTPROTO,
		IncludeGeometries: true,
		IncludeUserData:   true,
		Fds:               fds,
	}}
	if diff := cmp.Diff(wantReqs, fake.exportRequests(), protocmp.Transform()); diff != "" {
		t.Errorf("runExport(%q) sent unexpected Export requests (-want +got):\n%s", args, diff)
	}

	for relPath, wantBytes := range wantFiles {
		fullPath := filepath.Join(outDir, filepath.FromSlash(relPath))
		gotBytes, err := os.ReadFile(fullPath)
		if err != nil {
			t.Errorf("os.ReadFile(%q) failed: %v", fullPath, err)
			continue
		}
		if diff := cmp.Diff(wantBytes, gotBytes); diff != "" {
			t.Errorf("extracted %q mismatch (-want +got):\n%s", relPath, diff)
		}
	}
	if _, err := os.Stat(filepath.Join(outDir, "file_descriptor_set.binpb")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("os.Stat(file_descriptor_set.binpb) = %v, want os.ErrNotExist", err)
	}
}

func TestExportTextprotoArchiveToOutputFile(t *testing.T) {
	sceneObj := &sopb.SceneObject{Name: "gripper"}
	inPath := writeTempExportFile(t, "gripper.pbtxt", marshalSceneObject(t, prototext.Marshal, sceneObj))
	outPath := filepath.Join(t.TempDir(), "gripper_textproto.zip")
	wantZip := []byte("PK\x03\x04textproto-archive")
	fake := &fakeSceneObjectExportServer{
		resp: &exportpb.ExportResponse{
			Data: &exportpb.ExportResponse_ZipArchive{ZipArchive: wantZip},
		},
	}
	startFakeExportServer(t, fake)

	args := []string{
		"--input_file=" + inPath,
		"--format=textproto",
		"--include_geometries=true",
		"--output_file=" + outPath,
	}
	stdout, err := runExport(t, args...)
	if err != nil {
		t.Fatalf("runExport(%q) returned unexpected error: %v", args, err)
	}
	if stdout != "" {
		t.Errorf("runExport(%q) printed %q, want empty stdout", args, stdout)
	}

	wantReqs := []*exportpb.ExportRequest{{
		Input: &exportpb.ExportRequest_SceneObject{
			SceneObject: &exportpb.ExportRequest_SceneObjectPayload{Proto: sceneObj},
		},
		Format:            exportpb.ExportRequest_EXPORT_FORMAT_TEXTPROTO,
		IncludeGeometries: true,
	}}
	if diff := cmp.Diff(wantReqs, fake.exportRequests(), protocmp.Transform()); diff != "" {
		t.Errorf("runExport(%q) sent unexpected Export requests (-want +got):\n%s", args, diff)
	}

	gotBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) failed: %v", outPath, err)
	}
	if diff := cmp.Diff(wantZip, gotBytes); diff != "" {
		t.Errorf("os.ReadFile(%q) mismatch (-want +got):\n%s", outPath, diff)
	}
}

func TestExportTextprotoUserDataOnlyPlainToStdout(t *testing.T) {
	wantTextproto := "name: \"gripper\"\nuser_data { key: \"k\" }\n"
	sceneObj := &sopb.SceneObject{Name: "gripper"}
	inPath := writeTempExportFile(t, "gripper.pbtxt", marshalSceneObject(t, prototext.Marshal, sceneObj))
	fake := &fakeSceneObjectExportServer{
		resp: &exportpb.ExportResponse{
			Data: &exportpb.ExportResponse_Textproto{Textproto: wantTextproto},
		},
	}
	startFakeExportServer(t, fake)

	args := []string{
		"--input_file=" + inPath,
		"--format=textproto",
		"--include_geometries=false",
		"--include_user_data=true",
	}
	stdout, err := runExport(t, args...)
	if err != nil {
		t.Fatalf("runExport(%q) returned unexpected error: %v", args, err)
	}
	if stdout != wantTextproto {
		t.Errorf("runExport(%q) stdout = %q, want %q", args, stdout, wantTextproto)
	}

	wantReqs := []*exportpb.ExportRequest{{
		Input: &exportpb.ExportRequest_SceneObject{
			SceneObject: &exportpb.ExportRequest_SceneObjectPayload{Proto: sceneObj},
		},
		Format:            exportpb.ExportRequest_EXPORT_FORMAT_TEXTPROTO,
		IncludeGeometries: false,
		IncludeUserData:   true,
	}}
	if diff := cmp.Diff(wantReqs, fake.exportRequests(), protocmp.Transform()); diff != "" {
		t.Errorf("runExport(%q) sent unexpected Export requests (-want +got):\n%s", args, diff)
	}
}

func TestExportTextprotoPlainToStdout(t *testing.T) {
	wantTextproto := "name: \"plain_box\"\n"
	sceneObj := &sopb.SceneObject{Name: "plain_box"}
	inPath := writeTempExportFile(t, "box.pbtxt", marshalSceneObject(t, prototext.Marshal, sceneObj))
	fake := &fakeSceneObjectExportServer{
		resp: &exportpb.ExportResponse{
			Data: &exportpb.ExportResponse_Textproto{Textproto: wantTextproto},
		},
	}
	startFakeExportServer(t, fake)

	args := []string{
		"--input_file=" + inPath,
		"--format=textproto",
		"--include_geometries=false",
		"--include_user_data=false",
	}
	stdout, err := runExport(t, args...)
	if err != nil {
		t.Fatalf("runExport(%q) returned unexpected error: %v", args, err)
	}
	if stdout != wantTextproto {
		t.Errorf("runExport(%q) stdout = %q, want %q", args, stdout, wantTextproto)
	}

	wantReqs := []*exportpb.ExportRequest{{
		Input: &exportpb.ExportRequest_SceneObject{
			SceneObject: &exportpb.ExportRequest_SceneObjectPayload{Proto: sceneObj},
		},
		Format:            exportpb.ExportRequest_EXPORT_FORMAT_TEXTPROTO,
		IncludeGeometries: false,
		IncludeUserData:   false,
	}}
	if diff := cmp.Diff(wantReqs, fake.exportRequests(), protocmp.Transform()); diff != "" {
		t.Errorf("runExport(%q) sent unexpected Export requests (-want +got):\n%s", args, diff)
	}
}

func TestExportTextprotoPlainToFile(t *testing.T) {
	wantTextproto := "name: \"plain_box\"\n"
	sceneObj := &sopb.SceneObject{Name: "plain_box"}
	inPath := writeTempExportFile(t, "box.pbtxt", marshalSceneObject(t, prototext.Marshal, sceneObj))
	outPath := filepath.Join(t.TempDir(), "scene_object.pbtxt")
	fake := &fakeSceneObjectExportServer{
		resp: &exportpb.ExportResponse{
			Data: &exportpb.ExportResponse_Textproto{Textproto: wantTextproto},
		},
	}
	startFakeExportServer(t, fake)

	args := []string{
		"--input_file=" + inPath,
		"--format=textproto",
		"--include_geometries=false",
		"--include_user_data=false",
		"--output_file=" + outPath,
	}
	stdout, err := runExport(t, args...)
	if err != nil {
		t.Fatalf("runExport(%q) returned unexpected error: %v", args, err)
	}
	if stdout != "" {
		t.Errorf("runExport(%q) printed %q, want empty stdout", args, stdout)
	}

	wantReqs := []*exportpb.ExportRequest{{
		Input: &exportpb.ExportRequest_SceneObject{
			SceneObject: &exportpb.ExportRequest_SceneObjectPayload{Proto: sceneObj},
		},
		Format:            exportpb.ExportRequest_EXPORT_FORMAT_TEXTPROTO,
		IncludeGeometries: false,
		IncludeUserData:   false,
	}}
	if diff := cmp.Diff(wantReqs, fake.exportRequests(), protocmp.Transform()); diff != "" {
		t.Errorf("runExport(%q) sent unexpected Export requests (-want +got):\n%s", args, diff)
	}

	gotBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) failed: %v", outPath, err)
	}
	if string(gotBytes) != wantTextproto {
		t.Errorf("os.ReadFile(%q) = %q, want %q", outPath, string(gotBytes), wantTextproto)
	}
}

func TestExportGlb(t *testing.T) {
	sceneObj := &sopb.SceneObject{Name: "arm"}
	inPath := writeTempExportFile(t, "arm.binpb", marshalSceneObject(t, proto.Marshal, sceneObj))
	wantGlb := []byte("glTF\x02\x00\x00\x00\x0c\x00\x00\x00")

	tests := []struct {
		name      string
		extraArgs []string
	}{
		{name: "lowercase_glb", extraArgs: []string{"--format=glb"}},
		{name: "uppercase_glb", extraArgs: []string{"--format=GLB"}},
		{
			name: "ignores_sdf_only_flags",
			extraArgs: []string{
				"--format=glb",
				"--include_geometries=false",
				"--include_user_data=true",
				"--fds_file=" + filepath.Join(t.TempDir(), "ignored.binpb"),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeSceneObjectExportServer{
				resp: &exportpb.ExportResponse{
					Data: &exportpb.ExportResponse_Glb{Glb: wantGlb},
				},
			}
			startFakeExportServer(t, fake)

			outPath := filepath.Join(t.TempDir(), "arm.glb")
			args := append([]string{"--input_file=" + inPath, "--output_file=" + outPath}, tc.extraArgs...)

			stdout, err := runExport(t, args...)
			if err != nil {
				t.Fatalf("runExport(%q) returned unexpected error: %v", args, err)
			}
			if stdout != "" {
				t.Errorf("runExport(%q) printed %q, want empty stdout", args, stdout)
			}

			wantReqs := []*exportpb.ExportRequest{{
				Input: &exportpb.ExportRequest_SceneObject{
					SceneObject: &exportpb.ExportRequest_SceneObjectPayload{Proto: sceneObj},
				},
				Format: exportpb.ExportRequest_EXPORT_FORMAT_GLB,
			}}
			if diff := cmp.Diff(wantReqs, fake.exportRequests(), protocmp.Transform()); diff != "" {
				t.Errorf("runExport(%q) sent unexpected Export requests (-want +got):\n%s", args, diff)
			}

			gotBytes, err := os.ReadFile(outPath)
			if err != nil {
				t.Fatalf("os.ReadFile(%q) failed: %v", outPath, err)
			}
			if diff := cmp.Diff(wantGlb, gotBytes); diff != "" {
				t.Errorf("os.ReadFile(%q) mismatch (-want +got):\n%s", outPath, diff)
			}
		})
	}
}

func TestExportCLIValidationErrors(t *testing.T) {
	validInput := writeTempExportFile(t, "valid.pbtxt", []byte(`name: "valid"`))
	yamlInput := writeTempExportFile(t, "bad.yaml", []byte("name: bad"))
	noExtInput := writeTempExportFile(t, "noext", []byte(`name: "bad"`))
	badPbtxt := writeTempExportFile(t, "broken.pbtxt", []byte("not_a_field: 123"))
	badBinpb := writeTempExportFile(t, "broken.binpb", []byte{0xff, 0xff, 0xff})
	badJSON := writeTempExportFile(t, "broken.json", []byte("{invalid"))
	badFds := writeTempExportFile(t, "broken_fds.binpb", []byte{0xff, 0xff, 0xff})
	missingInput := filepath.Join(t.TempDir(), "missing.pbtxt")
	missingFds := filepath.Join(t.TempDir(), "missing_fds.binpb")
	outPath := filepath.Join(t.TempDir(), "out.zip")

	tests := []struct {
		name       string
		args       []string
		wantSubstr string
	}{
		{
			name:       "missing_input_file_flag",
			args:       []string{"--output_file=" + outPath},
			wantSubstr: `required flag(s) "input_file" not set`,
		},
		{
			name:       "empty_input_file_flag",
			args:       []string{"--input_file=", "--output_file=" + outPath},
			wantSubstr: "--input_file is required",
		},
		{
			name:       "unexpected_positional_arg",
			args:       []string{"--input_file=" + validInput, "--output_file=" + outPath, "extra"},
			wantSubstr: "unknown command",
		},
		{
			name:       "unknown_flag",
			args:       []string{"--unknown_flag", "--input_file=" + validInput, "--output_file=" + outPath},
			wantSubstr: "unknown flag: --unknown_flag",
		},
		{
			name:       "invalid_format",
			args:       []string{"--input_file=" + validInput, "--format=pbtxt", "--output_file=" + outPath},
			wantSubstr: `invalid --format "pbtxt"`,
		},
		{
			name:       "empty_format",
			args:       []string{"--input_file=" + validInput, "--format=", "--output_file=" + outPath},
			wantSubstr: `invalid --format ""`,
		},
		{
			name:       "sdf_with_geometries_missing_output_file",
			args:       []string{"--input_file=" + validInput},
			wantSubstr: "--output_file is required",
		},
		{
			name:       "glb_missing_output_file",
			args:       []string{"--input_file=" + validInput, "--format=glb"},
			wantSubstr: "--output_file is required",
		},
		{
			name:       "glb_include_geometries_false_missing_output_file",
			args:       []string{"--input_file=" + validInput, "--format=glb", "--include_geometries=false"},
			wantSubstr: "--output_file is required",
		},
		{
			name:       "textproto_archive_missing_output_flags",
			args:       []string{"--input_file=" + validInput, "--format=textproto"},
			wantSubstr: "--output_file or --output_dir is required when --format=textproto and --include_geometries=true",
		},
		{
			name:       "textproto_user_data_only_with_output_dir",
			args:       []string{"--input_file=" + validInput, "--format=textproto", "--include_geometries=false", "--include_user_data=true", "--output_dir=" + t.TempDir()},
			wantSubstr: "--output_dir is only supported with --format=textproto when --include_geometries=true",
		},
		{
			name:       "output_file_and_output_dir_mutually_exclusive",
			args:       []string{"--input_file=" + validInput, "--format=textproto", "--output_file=" + outPath, "--output_dir=" + t.TempDir()},
			wantSubstr: "--output_file and --output_dir are mutually exclusive",
		},
		{
			name:       "textproto_plain_with_output_dir",
			args:       []string{"--input_file=" + validInput, "--format=textproto", "--include_geometries=false", "--include_user_data=false", "--output_dir=" + t.TempDir()},
			wantSubstr: "--output_dir is only supported with --format=textproto",
		},
		{
			name:       "sdf_with_output_dir",
			args:       []string{"--input_file=" + validInput, "--format=sdf", "--output_dir=" + t.TempDir()},
			wantSubstr: "--output_dir is only supported with --format=textproto",
		},
		{
			name:       "glb_with_output_dir",
			args:       []string{"--input_file=" + validInput, "--format=glb", "--output_dir=" + t.TempDir()},
			wantSubstr: "--output_dir is only supported with --format=textproto",
		},
		{
			name:       "unsupported_input_extension",
			args:       []string{"--input_file=" + yamlInput, "--output_file=" + outPath},
			wantSubstr: `".yaml"`,
		},
		{
			name:       "missing_input_extension",
			args:       []string{"--input_file=" + noExtInput, "--output_file=" + outPath},
			wantSubstr: `unsupported --input_file extension ""`,
		},
		{
			name:       "unreadable_missing_input_file",
			args:       []string{"--input_file=" + missingInput, "--output_file=" + outPath},
			wantSubstr: "missing.pbtxt",
		},
		{
			name:       "malformed_pbtxt_input",
			args:       []string{"--input_file=" + badPbtxt, "--output_file=" + outPath},
			wantSubstr: "parsing scene object",
		},
		{
			name:       "malformed_binpb_input",
			args:       []string{"--input_file=" + badBinpb, "--output_file=" + outPath},
			wantSubstr: "parsing scene object",
		},
		{
			name:       "malformed_json_input",
			args:       []string{"--input_file=" + badJSON, "--output_file=" + outPath},
			wantSubstr: "parsing scene object",
		},
		{
			name:       "missing_fds_file",
			args:       []string{"--input_file=" + validInput, "--include_user_data=true", "--fds_file=" + missingFds, "--output_file=" + outPath},
			wantSubstr: "missing_fds.binpb",
		},
		{
			name:       "malformed_fds_file",
			args:       []string{"--input_file=" + validInput, "--include_user_data=true", "--fds_file=" + badFds, "--output_file=" + outPath},
			wantSubstr: "parsing file descriptor set",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeSceneObjectExportServer{
				resp: &exportpb.ExportResponse{
					Data: &exportpb.ExportResponse_ZipArchive{ZipArchive: []byte("zip")},
				},
			}
			startFakeExportServer(t, fake)

			stdout, err := runExport(t, tc.args...)
			if err == nil || !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Errorf("runExport(%q) error = %v, want error containing %q", tc.args, err, tc.wantSubstr)
			}
			if stdout != "" {
				t.Errorf("runExport(%q) printed %q, want empty stdout", tc.args, stdout)
			}
			if gotReqs := fake.exportRequests(); len(gotReqs) != 0 {
				t.Errorf("runExport(%q) sent %d RPC(s), want 0", tc.args, len(gotReqs))
			}
		})
	}
}

func TestExportResponseAndWriteErrors(t *testing.T) {
	inPath := writeTempExportFile(t, "object.pbtxt", []byte(`name: "obj"`))
	unwritableOut := filepath.Join(t.TempDir(), "missing_dir", "out")
	blockingFile := writeTempExportFile(t, "not_a_dir", []byte("file"))
	zipSlipOutDir := filepath.Join(t.TempDir(), "bundle_zip_slip")
	emptyZipOutDir := filepath.Join(t.TempDir(), "bundle_empty_zip")
	unexpectedSdfOutDir := filepath.Join(t.TempDir(), "bundle_sdf")
	existingOutDir := t.TempDir()
	keepPath := filepath.Join(existingOutDir, "keep.txt")
	if err := os.WriteFile(keepPath, []byte("keep"), 0o644); err != nil {
		t.Fatalf("os.WriteFile(%q) failed: %v", keepPath, err)
	}

	tests := []struct {
		name          string
		args          []string
		srv           *fakeSceneObjectExportServer
		absentDir     string
		preservedFile string
		wantCode      codes.Code
		wantSubstr    string
	}{
		{
			name: "rpc_unavailable",
			args: []string{"--input_file=" + inPath, "--include_geometries=false"},
			srv: &fakeSceneObjectExportServer{
				err: status.Error(codes.Unavailable, "export service unavailable"),
			},
			wantCode:   codes.Unavailable,
			wantSubstr: "export service unavailable",
		},
		{
			name: "rpc_invalid_argument",
			args: []string{"--input_file=" + inPath, "--include_geometries=false"},
			srv: &fakeSceneObjectExportServer{
				err: status.Error(codes.InvalidArgument, "duplicate entity name"),
			},
			wantCode:   codes.InvalidArgument,
			wantSubstr: "duplicate entity name",
		},
		{
			name: "empty_response_data",
			args: []string{"--input_file=" + inPath, "--include_geometries=false"},
			srv: &fakeSceneObjectExportServer{
				resp: &exportpb.ExportResponse{},
			},
			wantCode:   codes.Unknown,
			wantSubstr: "did not contain export data",
		},
		{
			name: "unexpected_zip_archive_without_output_file",
			args: []string{"--input_file=" + inPath, "--include_geometries=false"},
			srv: &fakeSceneObjectExportServer{
				resp: &exportpb.ExportResponse{
					Data: &exportpb.ExportResponse_ZipArchive{ZipArchive: []byte("zip")},
				},
			},
			wantCode:   codes.Unknown,
			wantSubstr: "--output_file is required to write binary export output",
		},
		{
			name: "unexpected_glb_without_output_file",
			args: []string{"--input_file=" + inPath, "--include_geometries=false"},
			srv: &fakeSceneObjectExportServer{
				resp: &exportpb.ExportResponse{
					Data: &exportpb.ExportResponse_Glb{Glb: []byte("glb")},
				},
			},
			wantCode:   codes.Unknown,
			wantSubstr: "--output_file is required to write binary export output",
		},
		{
			name: "unwritable_binary_output_file",
			args: []string{"--input_file=" + inPath, "--output_file=" + unwritableOut + ".zip"},
			srv: &fakeSceneObjectExportServer{
				resp: &exportpb.ExportResponse{
					Data: &exportpb.ExportResponse_ZipArchive{ZipArchive: []byte("zip")},
				},
			},
			wantCode:   codes.Unknown,
			wantSubstr: "writing export output",
		},
		{
			name: "unwritable_sdf_output_file",
			args: []string{"--input_file=" + inPath, "--include_geometries=false", "--output_file=" + unwritableOut + ".sdf"},
			srv: &fakeSceneObjectExportServer{
				resp: &exportpb.ExportResponse{
					Data: &exportpb.ExportResponse_Sdf{Sdf: "<sdf/>"},
				},
			},
			wantCode:   codes.Unknown,
			wantSubstr: "writing export output",
		},
		{
			name: "textproto_zip_slip_rejected",
			args: []string{"--input_file=" + inPath, "--format=textproto", "--output_dir=" + zipSlipOutDir},
			srv: &fakeSceneObjectExportServer{
				resp: &exportpb.ExportResponse{
					Data: &exportpb.ExportResponse_ZipArchive{
						ZipArchive: writeTempZipBytes(t, map[string][]byte{"../escape": []byte("bad")}),
					},
				},
			},
			absentDir:  zipSlipOutDir,
			wantCode:   codes.Unknown,
			wantSubstr: "not a valid relative path",
		},
		{
			name: "textproto_preserves_preexisting_output_dir_on_failure",
			args: []string{"--input_file=" + inPath, "--format=textproto", "--output_dir=" + existingOutDir},
			srv: &fakeSceneObjectExportServer{
				resp: &exportpb.ExportResponse{
					Data: &exportpb.ExportResponse_ZipArchive{
						ZipArchive: writeTempZipBytes(t, map[string][]byte{"../escape": []byte("bad")}),
					},
				},
			},
			preservedFile: keepPath,
			wantCode:      codes.Unknown,
			wantSubstr:    "not a valid relative path",
		},
		{
			name: "textproto_empty_zip_archive",
			args: []string{"--input_file=" + inPath, "--format=textproto", "--output_dir=" + emptyZipOutDir},
			srv: &fakeSceneObjectExportServer{
				resp: &exportpb.ExportResponse{
					Data: &exportpb.ExportResponse_ZipArchive{},
				},
			},
			absentDir:  emptyZipOutDir,
			wantCode:   codes.Unknown,
			wantSubstr: "empty textproto archive",
		},
		{
			name: "textproto_mkdir_failure_under_file",
			args: []string{"--input_file=" + inPath, "--format=textproto", "--output_dir=" + filepath.Join(blockingFile, "bundle")},
			srv: &fakeSceneObjectExportServer{
				resp: &exportpb.ExportResponse{
					Data: &exportpb.ExportResponse_ZipArchive{
						ZipArchive: writeTempZipBytes(t, map[string][]byte{"scene_object.pbtxt": []byte("name: \"x\"")}),
					},
				},
			},
			wantCode:   codes.Unknown,
			wantSubstr: "creating output directory",
		},
		{
			name: "unexpected_sdf_response_with_output_dir",
			args: []string{"--input_file=" + inPath, "--format=textproto", "--output_dir=" + unexpectedSdfOutDir},
			srv: &fakeSceneObjectExportServer{
				resp: &exportpb.ExportResponse{
					Data: &exportpb.ExportResponse_Sdf{Sdf: "<sdf/>"},
				},
			},
			absentDir:  unexpectedSdfOutDir,
			wantCode:   codes.Unknown,
			wantSubstr: "did not contain a zip archive for --output_dir",
		},
		{
			name: "unwritable_textproto_output_file",
			args: []string{"--input_file=" + inPath, "--format=textproto", "--include_geometries=false", "--output_file=" + unwritableOut + ".pbtxt"},
			srv: &fakeSceneObjectExportServer{
				resp: &exportpb.ExportResponse{
					Data: &exportpb.ExportResponse_Textproto{Textproto: "name: \"obj\"\n"},
				},
			},
			wantCode:   codes.Unknown,
			wantSubstr: "writing export output",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			startFakeExportServer(t, tc.srv)

			stdout, err := runExport(t, tc.args...)
			if err == nil || !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Errorf("runExport(%q) error = %v, want error containing %q", tc.args, err, tc.wantSubstr)
			}
			if gotCode := status.Code(err); gotCode != tc.wantCode {
				t.Errorf("runExport(%q) status.Code(err) = %v, want %v (err: %v)", tc.args, gotCode, tc.wantCode, err)
			}
			if stdout != "" {
				t.Errorf("runExport(%q) printed %q, want empty stdout", tc.args, stdout)
			}
			if tc.absentDir != "" {
				if _, statErr := os.Stat(tc.absentDir); !errors.Is(statErr, os.ErrNotExist) {
					t.Errorf("runExport(%q) left directory %q on disk (stat err: %v)", tc.args, tc.absentDir, statErr)
				}
			}
			if tc.preservedFile != "" {
				gotKeep, readErr := os.ReadFile(tc.preservedFile)
				if readErr != nil || string(gotKeep) != "keep" {
					t.Errorf("runExport(%q) preserved file %q = (%q, %v), want (%q, nil)", tc.args, tc.preservedFile, gotKeep, readErr, "keep")
				}
			}
			if gotReqs := tc.srv.exportRequests(); len(gotReqs) != 1 {
				t.Errorf("runExport(%q) sent %d RPC(s), want 1", tc.args, len(gotReqs))
			}
		})
	}
}

type failingWriter struct {
	err error
}

func (w failingWriter) Write(_ []byte) (int, error) {
	return 0, w.err
}

func TestExportDialClusterError(t *testing.T) {
	origDial := dialCluster
	dialCluster = func(context.Context) (context.Context, *grpc.ClientConn, error) {
		return nil, nil, status.Error(codes.Unavailable, "cluster unreachable")
	}
	t.Cleanup(func() { dialCluster = origDial })

	inPath := writeTempExportFile(t, "object.pbtxt", []byte(`name: "obj"`))
	args := []string{"--input_file=" + inPath, "--include_geometries=false"}

	stdout, err := runExport(t, args...)
	if err == nil || !strings.Contains(err.Error(), "cluster unreachable") {
		t.Errorf("runExport(%q) error = %v, want error containing %q", args, err, "cluster unreachable")
	}
	if gotCode := status.Code(err); gotCode != codes.Unavailable {
		t.Errorf("runExport(%q) status.Code(err) = %v, want %v (err: %v)", args, gotCode, codes.Unavailable, err)
	}
	if stdout != "" {
		t.Errorf("runExport(%q) printed %q, want empty stdout", args, stdout)
	}
}

func TestExportStdoutWriteError(t *testing.T) {
	fake := &fakeSceneObjectExportServer{
		resp: &exportpb.ExportResponse{
			Data: &exportpb.ExportResponse_Sdf{Sdf: "<sdf/>"},
		},
	}
	startFakeExportServer(t, fake)

	inPath := writeTempExportFile(t, "object.pbtxt", []byte(`name: "obj"`))
	args := []string{"--input_file=" + inPath, "--include_geometries=false"}

	cmd := newExportCmd()
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetOut(failingWriter{err: errors.New("broken pipe")})
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)

	err := cmd.ExecuteContext(t.Context())
	if err == nil || !strings.Contains(err.Error(), "writing SDF to stdout") {
		t.Errorf("cmd.ExecuteContext(%q) error = %v, want error containing %q", args, err, "writing SDF to stdout")
	}
	if gotCode := status.Code(err); gotCode != codes.Unknown {
		t.Errorf("cmd.ExecuteContext(%q) status.Code(err) = %v, want %v (err: %v)", args, gotCode, codes.Unknown, err)
	}
}

type zipEntrySpec struct {
	name    string
	content []byte
	mode    os.FileMode
	method  uint16
}

func buildTestZipBytes(t *testing.T, entries []zipEntrySpec) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, entry := range entries {
		hdr := &zip.FileHeader{Name: entry.name, Method: entry.method}
		if hdr.Method == 0 {
			hdr.Method = zip.Store
		}
		if entry.mode != 0 {
			hdr.SetMode(entry.mode)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("zw.CreateHeader(%q) failed: %v", entry.name, err)
		}
		if len(entry.content) > 0 {
			if _, err := w.Write(entry.content); err != nil {
				t.Fatalf("writing zip entry %q failed: %v", entry.name, err)
			}
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zw.Close() failed: %v", err)
	}
	return buf.Bytes()
}

func openTempZipRoot(t *testing.T) (string, *os.Root) {
	t.Helper()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatalf("os.OpenRoot(%q) failed: %v", dir, err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return dir, root
}

func TestExtractZip_RoundTrip(t *testing.T) {
	t.Parallel()
	wantFiles := map[string][]byte{
		"scene_object.pbtxt":    []byte("name: \"box\"\n"),
		"geometries/deadbeef":   []byte("exact-mesh-bytes"),
		"geometries/a/cafebabe": []byte("nested-bytes"),
	}
	zipBytes := buildTestZipBytes(t, []zipEntrySpec{
		{name: "./", mode: os.ModeDir | 0o755},
		{name: "geometries/", mode: os.ModeDir | 0o755},
		{name: "scene_object.pbtxt", content: wantFiles["scene_object.pbtxt"], method: zip.Deflate},
		{name: "geometries/deadbeef", content: wantFiles["geometries/deadbeef"], method: zip.Deflate},
		{name: "geometries/a/cafebabe", content: wantFiles["geometries/a/cafebabe"]},
	})
	_, root := openTempZipRoot(t)

	if err := extractZip(bytes.NewReader(zipBytes), int64(len(zipBytes)), root, defaultMaxZipEntryBytes, defaultMaxZipTotalBytes); err != nil {
		t.Fatalf("extractZip failed: %v", err)
	}
	for relPath, wantContent := range wantFiles {
		gotContent, err := fs.ReadFile(root.FS(), relPath)
		if err != nil {
			t.Errorf("fs.ReadFile(%q) failed: %v", relPath, err)
			continue
		}
		if !bytes.Equal(wantContent, gotContent) {
			t.Errorf("extracted %q content = %q, want %q", relPath, gotContent, wantContent)
		}
	}
}

func buildUnsupportedMethodZipBytes(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	patched := bytes.Clone(buildTestZipBytes(t, []zipEntrySpec{{name: name, content: content}}))
	localIdx := bytes.Index(patched, []byte{0x50, 0x4b, 0x03, 0x04})
	centralIdx := bytes.Index(patched, []byte{0x50, 0x4b, 0x01, 0x02})
	if localIdx < 0 || centralIdx < 0 {
		t.Fatalf("failed to locate zip headers in test archive")
	}
	binary.LittleEndian.PutUint16(patched[localIdx+8:localIdx+10], 99)
	binary.LittleEndian.PutUint16(patched[centralIdx+10:centralIdx+12], 99)
	return patched
}

func TestExtractZip_RejectsCorruptAndInvalidEntries(t *testing.T) {
	t.Parallel()
	destDir, root := openTempZipRoot(t)
	corrupt := []byte("not-a-zip")
	if err := extractZip(bytes.NewReader(corrupt), int64(len(corrupt)), root, defaultMaxZipEntryBytes, defaultMaxZipTotalBytes); !errors.Is(err, zip.ErrFormat) {
		t.Errorf("extractZip(corrupt) error = %v, want %v", err, zip.ErrFormat)
	}
	if entries, err := os.ReadDir(destDir); err != nil || len(entries) != 0 {
		t.Errorf("extractZip(corrupt) ReadDir = (%d, %v), want (0, nil)", len(entries), err)
	}

	tests := []struct {
		name     string
		zipBytes []byte
		wantErr  string
	}{
		{
			name:     "parent_traversal",
			zipBytes: buildTestZipBytes(t, []zipEntrySpec{{name: "ok.txt", content: []byte("ok")}, {name: "../evil", content: []byte("bad")}}),
			wantErr:  "not a valid relative path",
		},
		{
			name:     "nested_traversal",
			zipBytes: buildTestZipBytes(t, []zipEntrySpec{{name: "sub/../../evil", content: []byte("bad")}}),
			wantErr:  "not a valid relative path",
		},
		{
			name:     "backslash_path",
			zipBytes: buildTestZipBytes(t, []zipEntrySpec{{name: `sub\..\evil`, content: []byte("bad")}}),
			wantErr:  "not a valid relative path",
		},
		{
			name:     "absolute_path",
			zipBytes: buildTestZipBytes(t, []zipEntrySpec{{name: "/etc/passwd", content: []byte("bad")}}),
			wantErr:  "not a valid relative path",
		},
		{
			name:     "nul_byte_in_name",
			zipBytes: buildTestZipBytes(t, []zipEntrySpec{{name: "sub/a\x00b", content: []byte("bad")}}),
			wantErr:  "not a valid relative path",
		},
		{
			name:     "dot_file_entry",
			zipBytes: buildTestZipBytes(t, []zipEntrySpec{{name: ".", content: []byte("bad")}}),
			wantErr:  "not a valid relative path",
		},
		{
			name:     "symlink_entry",
			zipBytes: buildTestZipBytes(t, []zipEntrySpec{{name: "ok.txt", content: []byte("ok")}, {name: "sub/link", content: []byte("/etc/passwd"), mode: os.ModeSymlink | 0o777}}),
			wantErr:  "disallowed file mode L",
		},
		{
			name:     "named_pipe_entry",
			zipBytes: buildTestZipBytes(t, []zipEntrySpec{{name: "sub/fifo", mode: os.ModeNamedPipe | 0o644}}),
			wantErr:  "disallowed file mode p",
		},
		{
			name:     "unsupported_compression_method",
			zipBytes: buildUnsupportedMethodZipBytes(t, "unsupported.txt", []byte("payload")),
			wantErr:  `opening zip entry "unsupported.txt": ` + zip.ErrAlgorithm.Error(),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tcDir, tcRoot := openTempZipRoot(t)
			err := extractZip(bytes.NewReader(tc.zipBytes), int64(len(tc.zipBytes)), tcRoot, defaultMaxZipEntryBytes, defaultMaxZipTotalBytes)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("extractZip(%s) error = %v, want substring %q", tc.name, err, tc.wantErr)
			}
			if entries, readErr := os.ReadDir(tcDir); readErr != nil || len(entries) != 0 {
				t.Errorf("extractZip(%s) wrote %d entries (err=%v), want 0", tc.name, len(entries), readErr)
			}
		})
	}
}

func TestExtractZip_FailsWhenDirectoryPathIsRegularFile(t *testing.T) {
	t.Parallel()
	destDir, root := openTempZipRoot(t)
	blockingPath := filepath.Join(destDir, "geometries")
	if err := os.WriteFile(blockingPath, []byte("existing-file"), 0o644); err != nil {
		t.Fatalf("os.WriteFile(%q) failed: %v", blockingPath, err)
	}
	zipBytes := buildTestZipBytes(t, []zipEntrySpec{{name: "geometries/", mode: os.ModeDir | 0o755}})

	err := extractZip(bytes.NewReader(zipBytes), int64(len(zipBytes)), root, defaultMaxZipEntryBytes, defaultMaxZipTotalBytes)
	if err == nil || !strings.Contains(err.Error(), "creating directory for zip entry") {
		t.Errorf("extractZip(dir_over_file) error = %v, want substring %q", err, "creating directory for zip entry")
	}
	gotContent, readErr := os.ReadFile(blockingPath)
	if readErr != nil || string(gotContent) != "existing-file" {
		t.Errorf("pre-existing file %q = (%q, %v), want (%q, nil)", blockingPath, gotContent, readErr, "existing-file")
	}
}

func TestExtractZip_RejectsPreexistingSymlinkInRoot(t *testing.T) {
	t.Parallel()
	outsideDir := t.TempDir()
	destDir, root := openTempZipRoot(t)
	if err := os.Symlink(outsideDir, filepath.Join(destDir, "sub")); err != nil {
		t.Fatalf("os.Symlink failed: %v", err)
	}
	zipBytes := buildTestZipBytes(t, []zipEntrySpec{{name: "sub/escape", content: []byte("payload")}})

	err := extractZip(bytes.NewReader(zipBytes), int64(len(zipBytes)), root, defaultMaxZipEntryBytes, defaultMaxZipTotalBytes)
	if err == nil || !strings.Contains(err.Error(), "escapes from parent") {
		t.Errorf("extractZip(symlinked subdir) error = %v, want substring %q", err, "escapes from parent")
	}
	if _, statErr := os.Stat(filepath.Join(outsideDir, "escape")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("extractZip escaped through symlink into %q", outsideDir)
	}
}

func TestExtractZip_FailsWhenFilePathIsDirectory(t *testing.T) {
	t.Parallel()
	destDir, root := openTempZipRoot(t)
	blockingDir := filepath.Join(destDir, "scene_object.pbtxt")
	if err := os.MkdirAll(blockingDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) failed: %v", blockingDir, err)
	}
	markerPath := filepath.Join(blockingDir, "keep.txt")
	if err := os.WriteFile(markerPath, []byte("keep"), 0o644); err != nil {
		t.Fatalf("os.WriteFile(%q) failed: %v", markerPath, err)
	}
	zipBytes := buildTestZipBytes(t, []zipEntrySpec{{name: "scene_object.pbtxt", content: []byte("name: \"box\"\n")}})

	err := extractZip(bytes.NewReader(zipBytes), int64(len(zipBytes)), root, defaultMaxZipEntryBytes, defaultMaxZipTotalBytes)
	if err == nil || !strings.Contains(err.Error(), "creating file for zip entry") {
		t.Errorf("extractZip(file_over_dir) error = %v, want substring %q", err, "creating file for zip entry")
	}
	info, statErr := os.Stat(blockingDir)
	if statErr != nil || !info.IsDir() {
		t.Errorf("pre-existing directory %q stat = (%v, %v), want directory", blockingDir, info, statErr)
	}
	gotMarker, readErr := os.ReadFile(markerPath)
	if readErr != nil || string(gotMarker) != "keep" {
		t.Errorf("pre-existing marker %q = (%q, %v), want (%q, nil)", markerPath, gotMarker, readErr, "keep")
	}
}

func TestExtractZip_SizeLimitsAndPartialCleanup(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		entryLimit int64
		totalLimit int64
		zipBytes   []byte
		absent     string
		wantErr    string
	}{
		{
			name:       "entry_exceeds_limit",
			entryLimit: 16,
			totalLimit: 64,
			zipBytes:   buildTestZipBytes(t, []zipEntrySpec{{name: "sub/big", content: bytes.Repeat([]byte("a"), 17)}}),
			absent:     "sub/big",
			wantErr:    "exceeds allowed limit 16 bytes",
		},
		{
			name:       "total_exceeds_limit",
			entryLimit: 16,
			totalLimit: 20,
			zipBytes: buildTestZipBytes(t, []zipEntrySpec{
				{name: "sub/first", content: bytes.Repeat([]byte("a"), 12)},
				{name: "sub/second", content: bytes.Repeat([]byte("b"), 12)},
			}),
			absent:  "sub/first",
			wantErr: "exceeds allowed limit 8 bytes",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			destDir, root := openTempZipRoot(t)
			err := extractZip(bytes.NewReader(tc.zipBytes), int64(len(tc.zipBytes)), root, tc.entryLimit, tc.totalLimit)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("extractZip(%s) error = %v, want substring %q", tc.name, err, tc.wantErr)
			}
			if _, statErr := os.Stat(filepath.Join(destDir, filepath.FromSlash(tc.absent))); !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("extractZip(%s) left file %q on disk (stat err: %v)", tc.name, tc.absent, statErr)
			}
		})
	}

	// Spoofed UncompressedSize64 triggers zip.ErrFormat during copy and removes the partial file.
	raw := buildTestZipBytes(t, []zipEntrySpec{{name: "sub/bomb", content: bytes.Repeat([]byte("z"), 32), method: zip.Deflate}})
	patched := bytes.Clone(raw)
	localIdx := bytes.Index(patched, []byte{0x50, 0x4b, 0x03, 0x04})
	centralIdx := bytes.Index(patched, []byte{0x50, 0x4b, 0x01, 0x02})
	binary.LittleEndian.PutUint32(patched[localIdx+22:localIdx+26], 1)
	binary.LittleEndian.PutUint32(patched[centralIdx+24:centralIdx+28], 1)
	bombDir, bombRoot := openTempZipRoot(t)
	if err := extractZip(bytes.NewReader(patched), int64(len(patched)), bombRoot, 16, 64); !errors.Is(err, zip.ErrFormat) {
		t.Errorf("extractZip(spoofed) error = %v, want %v", err, zip.ErrFormat)
	}
	if _, statErr := os.Stat(filepath.Join(bombDir, "sub", "bomb")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("extractZip(spoofed) left partial file on disk (stat err: %v)", statErr)
	}

	// Stream exceeding remaining limit cleans up the partial file on disk.
	streamZip := buildTestZipBytes(t, []zipEntrySpec{{name: "sub/data", content: bytes.Repeat([]byte("x"), 20)}})
	zr, err := zip.NewReader(bytes.NewReader(streamZip), int64(len(streamZip)))
	if err != nil {
		t.Fatalf("zip.NewReader failed: %v", err)
	}
	streamDir, streamRoot := openTempZipRoot(t)
	if _, err := extractZipFile(streamRoot, zr.File[0], filepath.FromSlash("sub/data"), 64, 10); err == nil || !strings.Contains(err.Error(), "exceeded allowed unpacked size limit of 10 bytes") {
		t.Errorf("extractZipFile error = %v, want size limit error", err)
	}
	if _, statErr := os.Stat(filepath.Join(streamDir, "sub", "data")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("extractZipFile left partial file on disk (stat err: %v)", statErr)
	}
}
