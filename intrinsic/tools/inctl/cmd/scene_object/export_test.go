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
	"bytes"
	"context"
	"errors"
	"io"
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

	tests := []struct {
		name       string
		args       []string
		srv        *fakeSceneObjectExportServer
		wantCode   codes.Code
		wantSubstr string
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
