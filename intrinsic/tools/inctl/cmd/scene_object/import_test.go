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
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/known/anypb"

	lropb "cloud.google.com/go/longrunning/autogen/longrunningpb"

	sopb "intrinsic/scene/proto/v1/scene_object_go_proto"
	soipb "intrinsic/scene/proto/v1/scene_object_import_go_proto"
)

// fakeSceneObjectImportServer serves SceneObjectImport in-process and records
// incoming ImportSceneObject requests.
type fakeSceneObjectImportServer struct {
	soipb.UnimplementedSceneObjectImportServer

	op  *lropb.Operation
	err error

	mu   sync.Mutex
	reqs []*soipb.ImportSceneObjectRequest
}

func (s *fakeSceneObjectImportServer) ImportSceneObject(_ context.Context, req *soipb.ImportSceneObjectRequest) (*lropb.Operation, error) {
	s.mu.Lock()
	s.reqs = append(s.reqs, req)
	s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	return s.op, nil
}

func (s *fakeSceneObjectImportServer) importRequests() []*soipb.ImportSceneObjectRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reqs
}

func startFakeServer(t *testing.T, srv *fakeSceneObjectImportServer) {
	t.Helper()

	lis := bufconn.Listen(1 << 20)
	s := grpc.NewServer()
	soipb.RegisterSceneObjectImportServer(s, srv)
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

func runImport(t *testing.T, args ...string) (string, error) {
	t.Helper()

	cmd := newImportCmd()
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true

	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(append([]string{}, args...))
	err := cmd.ExecuteContext(t.Context())
	return out.String(), err
}

func packDoneMessageOperation(t *testing.T, msg proto.Message) *lropb.Operation {
	t.Helper()

	packed, err := anypb.New(msg)
	if err != nil {
		t.Fatalf("anypb.New(%T) failed: %v", msg, err)
	}
	return &lropb.Operation{
		Name:   "operations/import-test",
		Done:   true,
		Result: &lropb.Operation_Response{Response: packed},
	}
}

func packDoneOperation(t *testing.T, so *sopb.SceneObject) *lropb.Operation {
	t.Helper()

	return packDoneMessageOperation(t, &soipb.ImportSceneObjectResponse{SceneObject: so})
}

func writeTempSceneFile(t *testing.T, filename string, data []byte) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), filename)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("os.WriteFile(%q) failed: %v", path, err)
	}
	return path
}

func TestImportInputExtensions(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		wantType soipb.SceneFileData_Type
	}{
		{name: "zip", filename: "bundle.zip", wantType: soipb.SceneFileData_ZIP_BUNDLE},
		{name: "obj", filename: "mesh.obj", wantType: soipb.SceneFileData_OBJ},
		{name: "stl", filename: "mesh.stl", wantType: soipb.SceneFileData_STL},
		{name: "gltf", filename: "mesh.gltf", wantType: soipb.SceneFileData_GLTF},
		{name: "glb", filename: "mesh.glb", wantType: soipb.SceneFileData_GLB},
		{name: "step", filename: "part.step", wantType: soipb.SceneFileData_STEP},
		{name: "stp", filename: "part.stp", wantType: soipb.SceneFileData_STEP},
		{name: "sdf", filename: "robot.sdf", wantType: soipb.SceneFileData_SDF},
		{name: "uppercase_step", filename: "PART.STEP", wantType: soipb.SceneFileData_STEP},
		{name: "mixed_case_gltf", filename: "Mesh.GlTf", wantType: soipb.SceneFileData_GLTF},
		{name: "usdz", filename: "scene.usdz", wantType: soipb.SceneFileData_USDZ},
		{name: "usda", filename: "scene.usda", wantType: soipb.SceneFileData_USDA},
		{name: "usdc", filename: "scene.usdc", wantType: soipb.SceneFileData_USDC},
		{name: "usd", filename: "scene.usd", wantType: soipb.SceneFileData_USD},
		{name: "parasolid_xt", filename: "part.x_t", wantType: soipb.SceneFileData_PARASOLID},
		{name: "parasolid_xb", filename: "part.x_b", wantType: soipb.SceneFileData_PARASOLID},
		{name: "uppercase_parasolid_xt", filename: "PART.X_T", wantType: soipb.SceneFileData_PARASOLID},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeSceneObjectImportServer{
				op: packDoneOperation(t, &sopb.SceneObject{Name: "imported"}),
			}
			startFakeServer(t, fake)

			payload := []byte("payload-" + tc.name)
			inPath := writeTempSceneFile(t, tc.filename, payload)

			if _, err := runImport(t, inPath); err != nil {
				t.Fatalf("runImport(%q) returned unexpected error: %v", inPath, err)
			}

			want := []*soipb.ImportSceneObjectRequest{{
				File: &soipb.SceneFileData{
					Data:     payload,
					FileType: tc.wantType,
				},
				Config: &soipb.ImportSceneObjectConfig{},
			}}
			if diff := cmp.Diff(want, fake.importRequests(), protocmp.Transform()); diff != "" {
				t.Errorf("runImport(%q) sent unexpected ImportSceneObject requests (-want +got):\n%s", inPath, diff)
			}
		})
	}
}

func TestImportConfigFlags(t *testing.T) {
	tests := []struct {
		name       string
		flags      []string
		wantConfig *soipb.ImportSceneObjectConfig
	}{
		{
			name:       "default_no_optional_flags",
			flags:      nil,
			wantConfig: &soipb.ImportSceneObjectConfig{},
		},
		{
			name:  "name",
			flags: []string{"--name=custom_gripper"},
			wantConfig: &soipb.ImportSceneObjectConfig{
				SceneObjectName: proto.String("custom_gripper"),
			},
		},
		{
			name:  "scale_factor_millimeters",
			flags: []string{"--scale_factor=0.001"},
			wantConfig: &soipb.ImportSceneObjectConfig{
				LengthUnitConversion: &soipb.LengthUnitConversion{ScaleFactor: 0.001},
			},
		},
		{
			name:  "scale_factor_greater_than_one",
			flags: []string{"--scale_factor=2.5"},
			wantConfig: &soipb.ImportSceneObjectConfig{
				LengthUnitConversion: &soipb.LengthUnitConversion{ScaleFactor: 2.5},
			},
		},
		{
			name:  "resolution_coarse_lowercase",
			flags: []string{"--resolution=coarse"},
			wantConfig: &soipb.ImportSceneObjectConfig{
				GeometryImportResolution: &soipb.GeometryImportResolution{Resolution: soipb.GeometryImportResolution_COARSE},
			},
		},
		{
			name:  "resolution_fine_lowercase",
			flags: []string{"--resolution=fine"},
			wantConfig: &soipb.ImportSceneObjectConfig{
				GeometryImportResolution: &soipb.GeometryImportResolution{Resolution: soipb.GeometryImportResolution_FINE},
			},
		},
		{
			name:  "resolution_coarse_uppercase",
			flags: []string{"--resolution=COARSE"},
			wantConfig: &soipb.ImportSceneObjectConfig{
				GeometryImportResolution: &soipb.GeometryImportResolution{Resolution: soipb.GeometryImportResolution_COARSE},
			},
		},
		{
			name:  "resolution_fine_uppercase",
			flags: []string{"--resolution=FINE"},
			wantConfig: &soipb.ImportSceneObjectConfig{
				GeometryImportResolution: &soipb.GeometryImportResolution{Resolution: soipb.GeometryImportResolution_FINE},
			},
		},
		{
			name:  "link_structure_multiple_links_lowercase",
			flags: []string{"--link_structure=multiple_links"},
			wantConfig: &soipb.ImportSceneObjectConfig{
				LinkStructure: soipb.ImportSceneObjectConfig_LINK_STRUCTURE_MULTIPLE_LINKS.Enum(),
			},
		},
		{
			name:  "link_structure_single_link_lowercase",
			flags: []string{"--link_structure=single_link"},
			wantConfig: &soipb.ImportSceneObjectConfig{
				LinkStructure: soipb.ImportSceneObjectConfig_LINK_STRUCTURE_SINGLE_LINK.Enum(),
			},
		},
		{
			name:  "link_structure_multiple_links_uppercase",
			flags: []string{"--link_structure=MULTIPLE_LINKS"},
			wantConfig: &soipb.ImportSceneObjectConfig{
				LinkStructure: soipb.ImportSceneObjectConfig_LINK_STRUCTURE_MULTIPLE_LINKS.Enum(),
			},
		},
		{
			name:  "link_structure_single_link_uppercase",
			flags: []string{"--link_structure=SINGLE_LINK"},
			wantConfig: &soipb.ImportSceneObjectConfig{
				LinkStructure: soipb.ImportSceneObjectConfig_LINK_STRUCTURE_SINGLE_LINK.Enum(),
			},
		},
		{
			name:  "include_collision_false",
			flags: []string{"--include_collision=false"},
			wantConfig: &soipb.ImportSceneObjectConfig{
				GeometryOperations: &soipb.GeometryOperations{RemoveTypes: []string{"Intrinsic_Collision"}},
			},
		},
		{
			name:       "include_collision_explicit_true",
			flags:      []string{"--include_collision=true"},
			wantConfig: &soipb.ImportSceneObjectConfig{},
		},
		{
			name: "all_flags_combined",
			flags: []string{
				"--name=arm_tool",
				"--scale_factor=0.0254",
				"--resolution=fine",
				"--link_structure=single_link",
				"--include_collision=false",
			},
			wantConfig: &soipb.ImportSceneObjectConfig{
				SceneObjectName:          proto.String("arm_tool"),
				LengthUnitConversion:     &soipb.LengthUnitConversion{ScaleFactor: 0.0254},
				GeometryImportResolution: &soipb.GeometryImportResolution{Resolution: soipb.GeometryImportResolution_FINE},
				LinkStructure:            soipb.ImportSceneObjectConfig_LINK_STRUCTURE_SINGLE_LINK.Enum(),
				GeometryOperations:       &soipb.GeometryOperations{RemoveTypes: []string{"Intrinsic_Collision"}},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeSceneObjectImportServer{
				op: packDoneOperation(t, &sopb.SceneObject{Name: "imported"}),
			}
			startFakeServer(t, fake)

			inPath := writeTempSceneFile(t, "part.stl", []byte("solid part"))
			args := append(append([]string{}, tc.flags...), inPath)

			if _, err := runImport(t, args...); err != nil {
				t.Fatalf("runImport(%q) returned unexpected error: %v", args, err)
			}

			want := []*soipb.ImportSceneObjectRequest{{
				File: &soipb.SceneFileData{
					Data:     []byte("solid part"),
					FileType: soipb.SceneFileData_STL,
				},
				Config: tc.wantConfig,
			}}
			if diff := cmp.Diff(want, fake.importRequests(), protocmp.Transform()); diff != "" {
				t.Errorf("runImport(%q) sent unexpected ImportSceneObject requests (-want +got):\n%s", args, diff)
			}
		})
	}
}

func TestImportCLIValidationErrors(t *testing.T) {
	validStl := writeTempSceneFile(t, "valid.stl", []byte("solid part"))
	daeFile := writeTempSceneFile(t, "robot.dae", []byte("<COLLADA/>"))
	noExtFile := writeTempSceneFile(t, "robot", []byte("data"))
	missingFile := filepath.Join(t.TempDir(), "missing.stl")
	outDir := t.TempDir()

	tests := []struct {
		name       string
		args       []string
		wantSubstr string
	}{
		{
			name:       "zero_positional_args",
			args:       []string{},
			wantSubstr: "accepts 1 arg(s), received 0",
		},
		{
			name:       "too_many_positional_args",
			args:       []string{validStl, validStl},
			wantSubstr: "accepts 1 arg(s), received 2",
		},
		{
			name:       "unknown_flag",
			args:       []string{"--unknown_flag", validStl},
			wantSubstr: "unknown flag: --unknown_flag",
		},
		{
			name:       "unsupported_input_extension",
			args:       []string{daeFile},
			wantSubstr: `".dae"`,
		},
		{
			name:       "missing_input_extension",
			args:       []string{noExtFile},
			wantSubstr: `unsupported scene file extension ""`,
		},
		{
			name:       "missing_input_file",
			args:       []string{missingFile},
			wantSubstr: "missing.stl",
		},
		{
			name:       "scale_factor_zero",
			args:       []string{"--scale_factor=0", validStl},
			wantSubstr: "--scale_factor",
		},
		{
			name:       "scale_factor_negative",
			args:       []string{"--scale_factor=-0.5", validStl},
			wantSubstr: "--scale_factor",
		},
		{
			name:       "scale_factor_pos_inf",
			args:       []string{"--scale_factor=+Inf", validStl},
			wantSubstr: "--scale_factor",
		},
		{
			name:       "scale_factor_neg_inf",
			args:       []string{"--scale_factor=-Inf", validStl},
			wantSubstr: "--scale_factor",
		},
		{
			name:       "scale_factor_nan",
			args:       []string{"--scale_factor=NaN", validStl},
			wantSubstr: "--scale_factor",
		},
		{
			name:       "scale_factor_not_a_number",
			args:       []string{"--scale_factor=not_a_number", validStl},
			wantSubstr: `invalid argument "not_a_number" for "--scale_factor"`,
		},
		{
			name:       "invalid_resolution",
			args:       []string{"--resolution=ultra", validStl},
			wantSubstr: `"ultra"`,
		},
		{
			name:       "invalid_link_structure",
			args:       []string{"--link_structure=tree", validStl},
			wantSubstr: `"tree"`,
		},
		{
			name:       "unsupported_output_file_json",
			args:       []string{"--output_file=" + filepath.Join(outDir, "out.json"), validStl},
			wantSubstr: `".json"`,
		},
		{
			name:       "unsupported_output_file_yaml",
			args:       []string{"--output_file=" + filepath.Join(outDir, "out.yaml"), validStl},
			wantSubstr: `".yaml"`,
		},
		{
			name:       "missing_output_file_extension",
			args:       []string{"--output_file=" + filepath.Join(outDir, "out"), validStl},
			wantSubstr: "unsupported --output_file extension",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeSceneObjectImportServer{
				op: packDoneOperation(t, &sopb.SceneObject{Name: "imported"}),
			}
			startFakeServer(t, fake)

			stdout, err := runImport(t, tc.args...)
			if err == nil || !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Errorf("runImport(%q) error = %v, want error containing %q", tc.args, err, tc.wantSubstr)
			}
			if stdout != "" {
				t.Errorf("runImport(%q) printed %q, want empty stdout", tc.args, stdout)
			}
			if gotReqs := fake.importRequests(); len(gotReqs) != 0 {
				t.Errorf("runImport(%q) sent %d RPC(s), want 0", tc.args, len(gotReqs))
			}
		})
	}
}

func TestImportPrintsTextProtoToStdout(t *testing.T) {
	want := &sopb.SceneObject{Name: "stdout_gripper"}
	startFakeServer(t, &fakeSceneObjectImportServer{
		op: packDoneOperation(t, want),
	})
	inPath := writeTempSceneFile(t, "gripper.sdf", []byte("<sdf version='1.9'/>"))

	stdout, err := runImport(t, inPath)
	if err != nil {
		t.Fatalf("runImport(%q) returned unexpected error: %v", inPath, err)
	}

	got := &sopb.SceneObject{}
	if err := prototext.Unmarshal([]byte(stdout), got); err != nil {
		t.Fatalf("prototext.Unmarshal(%q) failed: %v", stdout, err)
	}
	if diff := cmp.Diff(want, got, protocmp.Transform()); diff != "" {
		t.Errorf("runImport(%q) stdout mismatch (-want +got):\n%s", inPath, diff)
	}
}

func TestImportWritesOutputFile(t *testing.T) {
	tests := []struct {
		name      string
		filename  string
		unmarshal func([]byte, proto.Message) error
	}{
		{name: "pbtxt", filename: "scene_object.pbtxt", unmarshal: prototext.Unmarshal},
		{name: "textproto", filename: "scene_object.textproto", unmarshal: prototext.Unmarshal},
		{name: "txtpb", filename: "scene_object.txtpb", unmarshal: prototext.Unmarshal},
		{name: "uppercase_pbtxt", filename: "SCENE_OBJECT.PBTXT", unmarshal: prototext.Unmarshal},
		{name: "binpb", filename: "scene_object.binpb", unmarshal: proto.Unmarshal},
		{name: "pb", filename: "scene_object.pb", unmarshal: proto.Unmarshal},
		{name: "uppercase_binpb", filename: "SCENE_OBJECT.BINPB", unmarshal: proto.Unmarshal},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			want := &sopb.SceneObject{Name: "saved_" + tc.name}
			startFakeServer(t, &fakeSceneObjectImportServer{
				op: packDoneOperation(t, want),
			})
			inPath := writeTempSceneFile(t, "part.step", []byte("ISO-10303-21;"))
			outPath := filepath.Join(t.TempDir(), tc.filename)

			stdout, err := runImport(t, "--output_file="+outPath, inPath)
			if err != nil {
				t.Fatalf("runImport(--output_file=%q) returned unexpected error: %v", outPath, err)
			}
			if stdout != "" {
				t.Errorf("runImport(--output_file=%q) printed %q, want empty stdout", outPath, stdout)
			}

			raw, err := os.ReadFile(outPath)
			if err != nil {
				t.Fatalf("os.ReadFile(%q) failed: %v", outPath, err)
			}
			got := &sopb.SceneObject{}
			if err := tc.unmarshal(raw, got); err != nil {
				t.Fatalf("unmarshal(%q) failed: %v", outPath, err)
			}
			if diff := cmp.Diff(want, got, protocmp.Transform()); diff != "" {
				t.Errorf("runImport(--output_file=%q) file content mismatch (-want +got):\n%s", outPath, diff)
			}
		})
	}
}

func TestImportGRPCResponseErrors(t *testing.T) {
	tests := []struct {
		name       string
		srv        *fakeSceneObjectImportServer
		wantCode   codes.Code
		wantSubstr string
	}{
		{
			name: "import_rpc_error",
			srv: &fakeSceneObjectImportServer{
				err: status.Error(codes.Unavailable, "import service unavailable"),
			},
			wantCode:   codes.Unavailable,
			wantSubstr: "import service unavailable",
		},
		{
			name: "lro_operation_error",
			srv: &fakeSceneObjectImportServer{
				op: &lropb.Operation{
					Name:   "operations/import-err",
					Done:   true,
					Result: &lropb.Operation_Error{Error: status.New(codes.InvalidArgument, "corrupt CAD payload").Proto()},
				},
			},
			wantCode:   codes.InvalidArgument,
			wantSubstr: "corrupt CAD payload",
		},
		{
			name: "malformed_operation_response_any",
			srv: &fakeSceneObjectImportServer{
				op: packDoneMessageOperation(t, &lropb.Operation{Name: "unexpected_type"}),
			},
			wantCode:   codes.Unknown,
			wantSubstr: "unpacking import response",
		},
		{
			name: "empty_import_response_missing_scene_object",
			srv: &fakeSceneObjectImportServer{
				op: packDoneMessageOperation(t, &soipb.ImportSceneObjectResponse{}),
			},
			wantCode:   codes.Unknown,
			wantSubstr: "did not contain a scene object",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			startFakeServer(t, tc.srv)
			inPath := writeTempSceneFile(t, "part.stl", []byte("solid part"))

			stdout, err := runImport(t, inPath)
			if err == nil || !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Errorf("runImport(%q) error = %v, want error containing %q", inPath, err, tc.wantSubstr)
			}
			if gotCode := status.Code(err); gotCode != tc.wantCode {
				t.Errorf("runImport(%q) status.Code(err) = %v, want %v (err: %v)", inPath, gotCode, tc.wantCode, err)
			}
			if stdout != "" {
				t.Errorf("runImport(%q) printed %q, want empty stdout", inPath, stdout)
			}
		})
	}
}
