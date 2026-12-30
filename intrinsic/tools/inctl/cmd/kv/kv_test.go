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

package kv

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"intrinsic/assets/cmdutils"
	"intrinsic/tools/inctl/util/printer"

	"github.com/google/go-cmp/cmp"
	"github.com/spf13/cobra"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/testing/protocmp"
	descriptorpb "google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/wrapperspb"
	"gopkg.in/yaml.v3"

	kvpb "intrinsic/platform/pubsub/kvstore_grpc/kvstore_go_proto"
	kvv1pb "intrinsic/platform/pubsub/kvstore_grpc/v1/kvstore_grpc_onprem_go_proto"
)

type fakeV1KVStore struct {
	kvv1pb.UnimplementedKVStoreServer

	mu          sync.Mutex
	keys        []string
	listErr     error
	getResp     map[string]*kvv1pb.GetResponse
	getErr      error
	gateOnce    sync.Once
	gateRelease chan struct{}
	inFlight    atomic.Int32
	peakFlight  atomic.Int32
	listCalled  bool
	getCalled   bool
	lastListReq *kvv1pb.ListRequest
	lastGetReq  *kvv1pb.GetRequest
}

func (f *fakeV1KVStore) List(_ context.Context, req *kvv1pb.ListRequest) (*kvv1pb.ListResponse, error) {
	f.mu.Lock()
	f.listCalled = true
	f.lastListReq = req
	listErr := f.listErr
	keys := f.keys
	f.mu.Unlock()
	if listErr != nil {
		return nil, listErr
	}
	return &kvv1pb.ListResponse{Keys: keys}, nil
}

func (f *fakeV1KVStore) Get(ctx context.Context, req *kvv1pb.GetRequest) (*kvv1pb.GetResponse, error) {
	cur := f.inFlight.Add(1)
	for {
		peak := f.peakFlight.Load()
		if cur <= peak || f.peakFlight.CompareAndSwap(peak, cur) {
			break
		}
	}
	defer f.inFlight.Add(-1)

	if f.gateRelease != nil {
		if cur >= 2 {
			f.gateOnce.Do(func() { close(f.gateRelease) })
		}
		select {
		case <-f.gateRelease:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	f.mu.Lock()
	f.getCalled = true
	f.lastGetReq = req
	getErr := f.getErr
	resp, ok := f.getResp[req.GetKey()]
	f.mu.Unlock()

	if getErr != nil {
		return nil, getErr
	}
	if !ok {
		return nil, status.Errorf(codes.NotFound, "key %q not found", req.GetKey())
	}
	return resp, nil
}

type fakeLegacyKVStore struct {
	kvpb.UnimplementedKVStoreServer

	mu         sync.Mutex
	keys       []string
	listErr    error
	values     map[string]*anypb.Any
	getErr     error
	listCalled bool
	getCalled  bool
}

func (f *fakeLegacyKVStore) List(_ context.Context, _ *kvpb.ListRequest) (*kvpb.ListResponse, error) {
	f.mu.Lock()
	f.listCalled = true
	listErr := f.listErr
	keys := f.keys
	f.mu.Unlock()
	if listErr != nil {
		return nil, listErr
	}
	return &kvpb.ListResponse{Keys: keys}, nil
}

func (f *fakeLegacyKVStore) Get(_ context.Context, req *kvpb.GetRequest) (*kvpb.GetResponse, error) {
	f.mu.Lock()
	f.getCalled = true
	getErr := f.getErr
	val, ok := f.values[req.GetKey()]
	f.mu.Unlock()
	if getErr != nil {
		return nil, getErr
	}
	if !ok {
		return nil, status.Errorf(codes.NotFound, "key %q not found", req.GetKey())
	}
	return &kvpb.GetResponse{Value: val}, nil
}

func startFakeServer(t *testing.T, v1Srv kvv1pb.KVStoreServer, legacySrv kvpb.KVStoreServer) {
	t.Helper()

	lis := bufconn.Listen(1 << 20)
	s := grpc.NewServer()
	if v1Srv != nil {
		kvv1pb.RegisterKVStoreServer(s, v1Srv)
	}
	if legacySrv != nil {
		kvpb.RegisterKVStoreServer(s, legacySrv)
	}
	go s.Serve(lis)
	t.Cleanup(s.Stop)

	origDial := dialCluster
	dialCluster = func(ctx context.Context, _ *cmdutils.CmdFlags) (context.Context, *grpc.ClientConn, error) {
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

func runKVWithStderr(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	var outputFmt string
	parent := &cobra.Command{Use: "inctl", SilenceUsage: true, SilenceErrors: true}
	parent.PersistentFlags().StringVarP(&outputFmt, printer.KeyOutput, "o", printer.TextOutputFormat, "Output format")
	cmd := NewCommand()
	parent.AddCommand(cmd)
	var out bytes.Buffer
	var errOut bytes.Buffer
	parent.SetOut(&out)
	parent.SetErr(&errOut)
	parent.SetArgs(append([]string{"kv"}, args...))
	err := parent.ExecuteContext(t.Context())
	return out.String(), errOut.String(), err
}

func runKV(t *testing.T, args ...string) (string, error) {
	t.Helper()
	out, _, err := runKVWithStderr(t, args...)
	return out, err
}

func int64Ptr(v int64) *int64 {
	return &v
}

func mustPackString(t *testing.T, s string) *anypb.Any {
	t.Helper()
	a, err := anypb.New(wrapperspb.String(s))
	if err != nil {
		t.Fatalf("anypb.New failed: %v", err)
	}
	return a
}

func TestKVCommandFlags(t *testing.T) {
	cmd := NewCommand()
	for _, flagName := range []string{"address", "cluster", "solution", "org", "namespace", "custom_prefix", "timeout"} {
		if cmd.PersistentFlags().Lookup(flagName) == nil {
			t.Errorf("expected persistent flag --%s on kv command", flagName)
		}
	}
}

func TestListV1(t *testing.T) {
	v1Srv := &fakeV1KVStore{keys: []string{"z_key", "a_key", "m_key"}}
	legacySrv := &fakeLegacyKVStore{keys: []string{"legacy_only"}}
	startFakeServer(t, v1Srv, legacySrv)

	got, err := runKV(t, "list")
	if err != nil {
		t.Fatalf("kv list returned error: %v", err)
	}
	if !v1Srv.listCalled {
		t.Errorf("expected v1 List to be called")
	}
	if legacySrv.listCalled {
		t.Errorf("did not expect legacy List to be called when v1 succeeds")
	}
	wantReq := &kvv1pb.ListRequest{
		Namespace: &kvv1pb.Namespace{
			Namespace: &kvv1pb.Namespace_KnownNamespace{
				KnownNamespace: kvv1pb.KnownNamespace_KNOWN_NAMESPACE_DEFAULT,
			},
		},
	}
	if diff := cmp.Diff(wantReq, v1Srv.lastListReq, protocmp.Transform()); diff != "" {
		t.Errorf("v1 ListRequest mismatch (-want +got):\n%s", diff)
	}
	want := "a_key\nm_key\nz_key\n"
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("kv list output mismatch (-want +got):\n%s", diff)
	}
}

func TestListV1WithKeyExpr(t *testing.T) {
	v1Srv := &fakeV1KVStore{keys: []string{"sensors/b", "sensors/a"}}
	legacySrv := &fakeLegacyKVStore{keys: []string{"legacy_only"}}
	startFakeServer(t, v1Srv, legacySrv)

	got, err := runKV(t, "list", "--key_expr=sensors/*")
	if err != nil {
		t.Fatalf("kv list --key_expr returned error: %v", err)
	}
	if !v1Srv.listCalled {
		t.Errorf("expected v1 List to be called")
	}
	if legacySrv.listCalled {
		t.Errorf("did not expect legacy List to be called when v1 succeeds")
	}
	wantReq := &kvv1pb.ListRequest{
		Namespace: &kvv1pb.Namespace{
			Namespace: &kvv1pb.Namespace_KnownNamespace{
				KnownNamespace: kvv1pb.KnownNamespace_KNOWN_NAMESPACE_DEFAULT,
			},
		},
		KeyExpr: "sensors/*",
	}
	if diff := cmp.Diff(wantReq, v1Srv.lastListReq, protocmp.Transform()); diff != "" {
		t.Errorf("v1 ListRequest mismatch (-want +got):\n%s", diff)
	}
	want := "sensors/a\nsensors/b\n"
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("kv list output mismatch (-want +got):\n%s", diff)
	}
}

func TestListKeyExprDisablesLegacyFallback(t *testing.T) {
	legacySrv := &fakeLegacyKVStore{keys: []string{"kv_store/alpha"}}
	// Only register legacy service so v1 returns codes.Unimplemented.
	startFakeServer(t, nil, legacySrv)

	_, err := runKV(t, "list", "--key_expr=sensors/*")
	if got := status.Code(err); got != codes.Unimplemented {
		t.Errorf("kv list --key_expr returned code %v, want %v (err: %v)", got, codes.Unimplemented, err)
	}
	if err == nil || !strings.Contains(err.Error(), "without --key_expr") {
		t.Errorf("runKV(list --key_expr) err = %v, want substring %q", err, "without --key_expr")
	}
	if legacySrv.listCalled {
		t.Errorf("did not expect legacy List to be called when --key_expr is set")
	}
}

func TestNamespaceAndCustomPrefixFlags(t *testing.T) {
	tests := []struct {
		name      string
		flag      string
		wantLabel string
		wantNS    *kvv1pb.Namespace
	}{
		{
			name:      "local",
			flag:      "--namespace=local",
			wantLabel: "local",
			wantNS: &kvv1pb.Namespace{
				Namespace: &kvv1pb.Namespace_KnownNamespace{
					KnownNamespace: kvv1pb.KnownNamespace_KNOWN_NAMESPACE_DEFAULT,
				},
			},
		},
		{
			name:      "workcell_replicated",
			flag:      "--namespace=workcell_replicated",
			wantLabel: "workcell_replicated",
			wantNS: &kvv1pb.Namespace{
				Namespace: &kvv1pb.Namespace_KnownNamespace{
					KnownNamespace: kvv1pb.KnownNamespace_KNOWN_NAMESPACE_WORKCELL_REPLICATED,
				},
			},
		},
		{
			name:      "global_replicated",
			flag:      "--namespace=global_replicated",
			wantLabel: "global_replicated",
			wantNS: &kvv1pb.Namespace{
				Namespace: &kvv1pb.Namespace_KnownNamespace{
					KnownNamespace: kvv1pb.KnownNamespace_KNOWN_NAMESPACE_GLOBAL_REPLICATED,
				},
			},
		},
		{
			name:      "interipc",
			flag:      "--namespace=interipc",
			wantLabel: "interipc",
			wantNS: &kvv1pb.Namespace{
				Namespace: &kvv1pb.Namespace_KnownNamespace{
					KnownNamespace: kvv1pb.KnownNamespace_KNOWN_NAMESPACE_INTERIPC_KV,
				},
			},
		},
		{
			name:      "custom_prefix",
			flag:      "--custom_prefix=capture_results",
			wantLabel: "custom_capture_results",
			wantNS: &kvv1pb.Namespace{
				Namespace: &kvv1pb.Namespace_CustomPrefix{
					CustomPrefix: "capture_results",
				},
			},
		},
		{
			name:      "custom_prefix_mixed_alnum_slash_dash",
			flag:      "--custom_prefix=A0/b-c_9",
			wantLabel: "custom_A0/b-c_9",
			wantNS: &kvv1pb.Namespace{
				Namespace: &kvv1pb.Namespace_CustomPrefix{
					CustomPrefix: "A0/b-c_9",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			anyVal := mustPackString(t, "val")
			v1Srv := &fakeV1KVStore{
				keys: []string{"k1"},
				getResp: map[string]*kvv1pb.GetResponse{
					"k1": {
						Value: &kvv1pb.GetResponse_AnyValue{AnyValue: anyVal},
					},
				},
			}
			startFakeServer(t, v1Srv, nil)

			if _, err := runKV(t, "list", tc.flag); err != nil {
				t.Fatalf("kv list %s returned error: %v", tc.flag, err)
			}
			if diff := cmp.Diff(tc.wantNS, v1Srv.lastListReq.GetNamespace(), protocmp.Transform()); diff != "" {
				t.Errorf("ListRequest namespace mismatch (-want +got):\n%s", diff)
			}

			outDir := t.TempDir()
			stdout, err := runKV(t, "get", "k1", tc.flag, "--output_dir="+outDir)
			if err != nil {
				t.Fatalf("kv get %s returned error: %v", tc.flag, err)
			}
			if diff := cmp.Diff(tc.wantNS, v1Srv.lastGetReq.GetNamespace(), protocmp.Transform()); diff != "" {
				t.Errorf("GetRequest namespace mismatch (-want +got):\n%s", diff)
			}
			var gotOut []getOutput
			if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
				t.Fatalf("yaml.Unmarshal(%q) failed: %v", stdout, err)
			}
			wantPath := filepath.Join(outDir, outputFilename(tc.wantLabel, "k1", true))
			if len(gotOut) != 1 || gotOut[0].OutputPath != wantPath {
				t.Errorf("OutputPath = %+v, want %q", gotOut, wantPath)
			}
		})
	}
}

func TestNamespaceValidationErrors(t *testing.T) {
	v1Srv := &fakeV1KVStore{}
	startFakeServer(t, v1Srv, nil)

	if _, err := runKV(t, "list", "--namespace=unknown_ns"); err == nil {
		t.Errorf("expected error for invalid --namespace")
	}
	if _, err := runKV(t, "list", "--namespace=local", "--custom_prefix=capture_results"); err == nil {
		t.Errorf("expected error when both --namespace and --custom_prefix are set")
	}
	if _, err := runKV(t, "get", "k", "--namespace=global_replicated", "--custom_prefix=foo", "--output_dir="+t.TempDir()); err == nil {
		t.Errorf("expected error when both --namespace and --custom_prefix are set on get")
	}
}

func TestListFallbackToLegacy(t *testing.T) {
	for _, args := range [][]string{
		{"list"},
		{"list", "--namespace=local"},
	} {
		legacySrv := &fakeLegacyKVStore{keys: []string{"kv_store/beta", "kv_store/alpha"}}
		// Only register legacy service so v1 returns codes.Unimplemented.
		startFakeServer(t, nil, legacySrv)

		got, err := runKV(t, args...)
		if err != nil {
			t.Fatalf("kv %v fallback returned error: %v", args, err)
		}
		if !legacySrv.listCalled {
			t.Errorf("expected legacy List to be called on fallback for %v", args)
		}
		want := "alpha\nbeta\n"
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("kv %v output mismatch (-want +got):\n%s", args, diff)
		}
	}
}

func TestNonLocalNamespaceDisablesLegacyFallback(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "list_global_replicated", args: []string{"list", "--namespace=global_replicated"}},
		{name: "list_custom_prefix", args: []string{"list", "--custom_prefix=capture_results"}},
		{name: "get_interipc", args: []string{"get", "k", "--namespace=interipc", "--output_dir=out_dir"}},
		{name: "get_custom_prefix", args: []string{"get", "k", "--custom_prefix=capture_results", "--output_dir=out_dir"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			legacySrv := &fakeLegacyKVStore{
				keys:   []string{"kv_store/local_key"},
				values: map[string]*anypb.Any{"k": mustPackString(t, "local_val")},
			}
			// Only register legacy service so v1 returns codes.Unimplemented.
			startFakeServer(t, nil, legacySrv)

			_, err := runKV(t, tc.args...)
			if got := status.Code(err); got != codes.Unimplemented {
				t.Errorf("kv %v returned code %v, want %v (err: %v)", tc.args, got, codes.Unimplemented, err)
			}
			if legacySrv.listCalled || legacySrv.getCalled {
				t.Errorf("did not expect legacy KVStore to be called for %v", tc.args)
			}
		})
	}
}

func TestListV1NonUnimplementedErrorDoesNotFallback(t *testing.T) {
	v1Srv := &fakeV1KVStore{listErr: status.Error(codes.PermissionDenied, "denied")}
	legacySrv := &fakeLegacyKVStore{keys: []string{"should_not_return"}}
	startFakeServer(t, v1Srv, legacySrv)

	_, err := runKV(t, "list")
	if got := status.Code(err); got != codes.PermissionDenied {
		t.Errorf("kv list returned code %v, want %v (err: %v)", got, codes.PermissionDenied, err)
	}
	if legacySrv.listCalled {
		t.Errorf("did not expect legacy List to be called on non-Unimplemented error")
	}
}

func TestGetV1AnyValue(t *testing.T) {
	anyVal := mustPackString(t, "hello world")
	rawBytes, err := proto.Marshal(anyVal)
	if err != nil {
		t.Fatalf("proto.Marshal failed: %v", err)
	}

	v1Srv := &fakeV1KVStore{
		getResp: map[string]*kvv1pb.GetResponse{
			"greeting": {
				ValueSizeBytes: int64(len(rawBytes)),
				Value:          &kvv1pb.GetResponse_AnyValue{AnyValue: anyVal},
			},
		},
	}
	legacySrv := &fakeLegacyKVStore{}
	startFakeServer(t, v1Srv, legacySrv)

	t.Run("to_output_dir_rendered_as_textproto", func(t *testing.T) {
		outDir := t.TempDir()
		stdout, err := runKV(t, "get", "greeting", "--output_dir="+outDir)
		if err != nil {
			t.Fatalf("kv get returned error: %v", err)
		}
		if !v1Srv.getCalled {
			t.Errorf("expected v1 Get to be called")
		}
		if legacySrv.getCalled {
			t.Errorf("did not expect legacy Get to be called when v1 succeeds")
		}
		if v1Srv.lastGetReq.PayloadSizeThresholdBytes == nil || *v1Srv.lastGetReq.PayloadSizeThresholdBytes != defaultMaxPayloadSizeBytes {
			t.Errorf("PayloadSizeThresholdBytes = %v, want %d", v1Srv.lastGetReq.PayloadSizeThresholdBytes, defaultMaxPayloadSizeBytes)
		}

		wantPath := filepath.Join(outDir, outputFilename("local", "greeting", true))
		info, err := os.Stat(wantPath)
		if err != nil {
			t.Fatalf("os.Stat(%q) failed: %v", wantPath, err)
		}
		if gotPerm := info.Mode().Perm(); gotPerm != 0o644 {
			t.Errorf("output file permissions = %04o, want 0644", gotPerm)
		}
		gotBytes, err := os.ReadFile(wantPath)
		if err != nil {
			t.Fatalf("failed to read output file %q: %v", wantPath, err)
		}
		gotAny := &anypb.Any{}
		if err := prototext.Unmarshal(gotBytes, gotAny); err != nil {
			t.Fatalf("failed to unmarshal textproto output (%q): %v", string(gotBytes), err)
		}
		if diff := cmp.Diff(anyVal, gotAny, protocmp.Transform()); diff != "" {
			t.Errorf("rendered Any mismatch (-want +got):\n%s", diff)
		}
		if !strings.Contains(string(gotBytes), "hello world") {
			t.Errorf("expected rendered textproto to contain payload text, got:\n%s", string(gotBytes))
		}

		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("failed to unmarshal stdout YAML (%q): %v", stdout, err)
		}
		wantOut := []getOutput{{
			Key:              "greeting",
			Type:             anyVal.GetTypeUrl(),
			Size:             int64Ptr(int64(len(rawBytes))),
			OutputPath:       wantPath,
			OutputFileFormat: outputFormatTextproto,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("to_stdout_rendered_as_textproto", func(t *testing.T) {
		stdout, err := runKV(t, "get", "greeting")
		if err != nil {
			t.Fatalf("kv get returned error: %v", err)
		}

		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("failed to unmarshal stdout YAML (%q): %v", stdout, err)
		}
		if len(gotOut) != 1 {
			t.Fatalf("len(gotOut) = %d, want 1", len(gotOut))
		}
		entry := gotOut[0]
		if entry.Key != "greeting" || entry.Type != anyVal.GetTypeUrl() || entry.Size == nil || *entry.Size != int64(len(rawBytes)) {
			t.Errorf("unexpected metadata: %+v", entry)
		}
		if entry.OutputPath != "" || entry.OutputFileFormat != "" || entry.ValueRaw != nil {
			t.Errorf("unexpected fields populated in stdout textproto mode: %+v", entry)
		}
		if entry.ValueProto == nil {
			t.Fatalf("expected value_proto to be populated, stdout:\n%s", stdout)
		}
		gotAny := &anypb.Any{}
		if err := prototext.Unmarshal([]byte(*entry.ValueProto), gotAny); err != nil {
			t.Fatalf("failed to unmarshal value_proto (%q): %v", *entry.ValueProto, err)
		}
		if diff := cmp.Diff(anyVal, gotAny, protocmp.Transform()); diff != "" {
			t.Errorf("value_proto Any mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("rendering_disabled_to_output_dir", func(t *testing.T) {
		outDir := t.TempDir()
		stdout, err := runKV(t, "get", "greeting", "--output_dir="+outDir, "--enable_textproto_rendering=false")
		if err != nil {
			t.Fatalf("kv get returned error: %v", err)
		}

		wantPath := filepath.Join(outDir, outputFilename("local", "greeting", false))
		gotBytes, err := os.ReadFile(wantPath)
		if err != nil {
			t.Fatalf("failed to read output file %q: %v", wantPath, err)
		}
		if diff := cmp.Diff(rawBytes, gotBytes); diff != "" {
			t.Errorf("output file bytes mismatch (-want +got):\n%s", diff)
		}

		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("failed to unmarshal stdout YAML (%q): %v", stdout, err)
		}
		wantOut := []getOutput{{
			Key:              "greeting",
			Type:             anyVal.GetTypeUrl(),
			Size:             int64Ptr(int64(len(rawBytes))),
			OutputPath:       wantPath,
			OutputFileFormat: outputFormatBinary,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("rendering_disabled_to_stdout", func(t *testing.T) {
		stdout, err := runKV(t, "get", "greeting", "--enable_textproto_rendering=false")
		if err != nil {
			t.Fatalf("kv get returned error: %v", err)
		}

		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("failed to unmarshal stdout YAML (%q): %v", stdout, err)
		}
		wantRaw := base64.StdEncoding.EncodeToString(rawBytes)
		wantOut := []getOutput{{
			Key:      "greeting",
			Type:     anyVal.GetTypeUrl(),
			Size:     int64Ptr(int64(len(rawBytes))),
			ValueRaw: &wantRaw,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestGetV1BytesValue(t *testing.T) {
	rawBytes := []byte{0x01, 0x02, 0x03, 0xff}
	v1Srv := &fakeV1KVStore{
		getResp: map[string]*kvv1pb.GetResponse{
			"blob": {
				ValueSizeBytes: int64(len(rawBytes)),
				Value:          &kvv1pb.GetResponse_BytesValue{BytesValue: rawBytes},
			},
			"empty": {
				ValueSizeBytes: 0,
				Value:          &kvv1pb.GetResponse_BytesValue{BytesValue: []byte{}},
			},
		},
	}
	startFakeServer(t, v1Srv, nil)

	t.Run("to_output_dir", func(t *testing.T) {
		outDir := t.TempDir()
		stdout, err := runKV(t, "get", "blob", "--output_dir="+outDir)
		if err != nil {
			t.Fatalf("kv get returned error: %v", err)
		}

		wantPath := filepath.Join(outDir, outputFilename("local", "blob", false))
		gotBytes, err := os.ReadFile(wantPath)
		if err != nil {
			t.Fatalf("failed to read output file %q: %v", wantPath, err)
		}
		if diff := cmp.Diff(rawBytes, gotBytes); diff != "" {
			t.Errorf("output file bytes mismatch (-want +got):\n%s", diff)
		}

		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("failed to unmarshal stdout YAML (%q): %v", stdout, err)
		}
		wantOut := []getOutput{{
			Key:              "blob",
			Type:             "",
			Size:             int64Ptr(int64(len(rawBytes))),
			OutputPath:       wantPath,
			OutputFileFormat: outputFormatBinary,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("to_stdout", func(t *testing.T) {
		stdout, err := runKV(t, "get", "blob")
		if err != nil {
			t.Fatalf("kv get returned error: %v", err)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("failed to unmarshal stdout YAML (%q): %v", stdout, err)
		}
		wantRaw := base64.StdEncoding.EncodeToString(rawBytes)
		wantOut := []getOutput{{
			Key:      "blob",
			Size:     int64Ptr(int64(len(rawBytes))),
			ValueRaw: &wantRaw,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("empty_bytes_to_stdout", func(t *testing.T) {
		stdout, err := runKV(t, "get", "empty")
		if err != nil {
			t.Fatalf("kv get returned error: %v", err)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("failed to unmarshal stdout YAML (%q): %v", stdout, err)
		}
		wantRaw := ""
		wantOut := []getOutput{{
			Key:      "empty",
			Size:     int64Ptr(0),
			ValueRaw: &wantRaw,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestGetFallbackToLegacy(t *testing.T) {
	anyVal := mustPackString(t, "legacy value")
	rawBytes, err := proto.Marshal(anyVal)
	if err != nil {
		t.Fatalf("proto.Marshal failed: %v", err)
	}

	legacySrv := &fakeLegacyKVStore{
		values: map[string]*anypb.Any{
			"old_key": anyVal,
		},
	}
	// Only register legacy service so v1 returns codes.Unimplemented.
	startFakeServer(t, nil, legacySrv)

	outDir := t.TempDir()
	stdout, stderr, err := runKVWithStderr(t, "get", "old_key", "--output_dir="+outDir)
	if err != nil {
		t.Fatalf("kv get fallback returned error: %v", err)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty when --max_payload_size_bytes is omitted", stderr)
	}
	if !legacySrv.getCalled {
		t.Errorf("expected legacy Get to be called on fallback")
	}

	wantPath := filepath.Join(outDir, outputFilename("local", "old_key", true))
	gotBytes, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("failed to read output file %q: %v", wantPath, err)
	}
	gotAny := &anypb.Any{}
	if err := prototext.Unmarshal(gotBytes, gotAny); err != nil {
		t.Fatalf("failed to unmarshal textproto output (%q): %v", string(gotBytes), err)
	}
	if diff := cmp.Diff(anyVal, gotAny, protocmp.Transform()); diff != "" {
		t.Errorf("output file Any mismatch (-want +got):\n%s", diff)
	}

	var gotOut []getOutput
	if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
		t.Fatalf("failed to unmarshal stdout YAML (%q): %v", stdout, err)
	}
	wantOut := []getOutput{{
		Key:              "old_key",
		Type:             anyVal.GetTypeUrl(),
		Size:             int64Ptr(int64(len(rawBytes))),
		OutputPath:       wantPath,
		OutputFileFormat: outputFormatTextproto,
	}}
	if diff := cmp.Diff(wantOut, gotOut); diff != "" {
		t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
	}
}

func TestGetNotFound(t *testing.T) {
	v1Srv := &fakeV1KVStore{getResp: map[string]*kvv1pb.GetResponse{}}
	startFakeServer(t, v1Srv, nil)

	outDir := filepath.Join(t.TempDir(), "should_not_create")
	stdout, err := runKV(t, "get", "missing", "--output_dir="+outDir)
	if got := status.Code(err); got != codes.NotFound {
		t.Errorf("kv get missing key returned code %v, want %v (err: %v)", got, codes.NotFound, err)
	}
	if err == nil || !strings.Contains(err.Error(), "inctl kv list --key_expr='**/$*missing$*'") {
		t.Errorf("runKV(get missing) err = %v, want substring %q", err, "inctl kv list --key_expr='**/$*missing$*'")
	}
	if _, statErr := os.Stat(outDir); !os.IsNotExist(statErr) {
		t.Errorf("expected output dir %q not to be created when all keys fail", outDir)
	}
	var gotOut []getOutput
	if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
		t.Fatalf("failed to unmarshal stdout YAML (%q): %v", stdout, err)
	}
	if len(gotOut) != 1 || gotOut[0].Key != "missing" || !strings.Contains(gotOut[0].Error, "not found") {
		t.Errorf("got YAML output %+v, want 1 entry with key=missing and error", gotOut)
	}
}

func TestGetRequiredFlags(t *testing.T) {
	anyVal := mustPackString(t, "meta only")
	wantBytes, err := proto.Marshal(anyVal)
	if err != nil {
		t.Fatalf("proto.Marshal failed: %v", err)
	}
	v1Srv := &fakeV1KVStore{
		getResp: map[string]*kvv1pb.GetResponse{
			"foo": {
				ValueSizeBytes: int64(len(wantBytes)),
				Value:          &kvv1pb.GetResponse_AnyValue{AnyValue: &anypb.Any{TypeUrl: anyVal.GetTypeUrl()}},
			},
		},
	}
	startFakeServer(t, v1Srv, nil)

	if _, err := runKV(t, "get", "--output_dir="+t.TempDir()); err == nil {
		t.Errorf("expected error when positional <key> is missing")
	}
	if _, err := runKV(t, "get", "", "--output_dir="+t.TempDir()); err == nil || !strings.Contains(err.Error(), "key must not be empty") {
		t.Errorf("runKV(get empty key) err = %v, want substring %q", err, "key must not be empty")
	}
	if _, err := runKV(t, "get", "foo", "--output_dir="); err == nil || !strings.Contains(err.Error(), "--output_dir must not be empty") {
		t.Errorf("runKV(get empty --output_dir) err = %v, want substring %q", err, "--output_dir must not be empty")
	}
	if _, err := runKV(t, "get", "foo", "--enable_textproto_rendering=false", "--descriptor_set=/tmp/some.fds"); err == nil {
		t.Errorf("expected error when --descriptor_set is set with --enable_textproto_rendering=false")
	}

	// Passing --max_payload_size_bytes=0 without --output_dir uses metadata-only mode.
	stdout, stderr, err := runKVWithStderr(t, "get", "foo", "--max_payload_size_bytes=0")
	if err != nil {
		t.Fatalf("runKV(get foo --max_payload_size_bytes=0) returned error: %v", err)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty in metadata-only mode", stderr)
	}
	if v1Srv.lastGetReq.PayloadSizeThresholdBytes == nil || *v1Srv.lastGetReq.PayloadSizeThresholdBytes != 0 {
		t.Errorf("PayloadSizeThresholdBytes = %v, want 0", v1Srv.lastGetReq.PayloadSizeThresholdBytes)
	}
	var gotOut []getOutput
	if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
		t.Fatalf("yaml.Unmarshal failed: %v", err)
	}
	wantOut := []getOutput{{
		Key:            "foo",
		Type:           anyVal.GetTypeUrl(),
		Size:           int64Ptr(int64(len(wantBytes))),
		PayloadOmitted: true,
	}}
	if diff := cmp.Diff(wantOut, gotOut); diff != "" {
		t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
	}
}

func TestGetV1ZeroSizeFallbackAndEmptyValue(t *testing.T) {
	anyVal := mustPackString(t, "fallback size")
	wantAnyBytes, err := proto.Marshal(anyVal)
	if err != nil {
		t.Fatalf("proto.Marshal failed: %v", err)
	}
	rawBytes := []byte{0xaa, 0xbb, 0xcc}

	v1Srv := &fakeV1KVStore{
		getResp: map[string]*kvv1pb.GetResponse{
			"any_zero_size": {
				ValueSizeBytes: 0,
				Value:          &kvv1pb.GetResponse_AnyValue{AnyValue: anyVal},
			},
			"bytes_zero_size": {
				ValueSizeBytes: 0,
				Value:          &kvv1pb.GetResponse_BytesValue{BytesValue: rawBytes},
			},
			"empty_resp": {},
		},
	}
	startFakeServer(t, v1Srv, nil)

	t.Run("any_size_fallback", func(t *testing.T) {
		outDir := t.TempDir()
		stdout, err := runKV(t, "get", "any_zero_size", "--output_dir="+outDir)
		if err != nil {
			t.Fatalf("kv get returned error: %v", err)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("failed to unmarshal stdout YAML (%q): %v", stdout, err)
		}
		wantOut := []getOutput{{
			Key:              "any_zero_size",
			Type:             anyVal.GetTypeUrl(),
			Size:             int64Ptr(int64(len(wantAnyBytes))),
			OutputPath:       filepath.Join(outDir, outputFilename("local", "any_zero_size", true)),
			OutputFileFormat: outputFormatTextproto,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("bytes_size_fallback", func(t *testing.T) {
		outDir := t.TempDir()
		stdout, err := runKV(t, "get", "bytes_zero_size", "--output_dir="+outDir)
		if err != nil {
			t.Fatalf("kv get returned error: %v", err)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("failed to unmarshal stdout YAML (%q): %v", stdout, err)
		}
		wantOut := []getOutput{{
			Key:              "bytes_zero_size",
			Size:             int64Ptr(int64(len(rawBytes))),
			OutputPath:       filepath.Join(outDir, outputFilename("local", "bytes_zero_size", false)),
			OutputFileFormat: outputFormatBinary,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("unset_value_errors", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "unset_dir")
		_, err := runKV(t, "get", "empty_resp", "--output_dir="+outDir)
		if err == nil || !strings.Contains(err.Error(), "contained no value") {
			t.Errorf("runKV(get empty_resp) err = %v, want substring %q", err, "contained no value")
		}
		if _, statErr := os.Stat(outDir); !os.IsNotExist(statErr) {
			t.Errorf("expected output dir %q not to be created on error", outDir)
		}
	})
}

func TestGetV1MaxPayloadSizeBytes(t *testing.T) {
	t.Run("within_threshold", func(t *testing.T) {
		anyVal := mustPackString(t, "small")
		rawBytes, err := proto.Marshal(anyVal)
		if err != nil {
			t.Fatalf("proto.Marshal failed: %v", err)
		}
		v1Srv := &fakeV1KVStore{
			getResp: map[string]*kvv1pb.GetResponse{
				"k": {
					ValueSizeBytes:            int64(len(rawBytes)),
					ValueSizeExceedsThreshold: false,
					Value:                     &kvv1pb.GetResponse_AnyValue{AnyValue: anyVal},
				},
			},
		}
		startFakeServer(t, v1Srv, nil)

		outDir := t.TempDir()
		stdout, err := runKV(t, "get", "k", "--output_dir="+outDir, "--max_payload_size_bytes=1024")
		if err != nil {
			t.Fatalf("kv get returned error: %v", err)
		}
		if v1Srv.lastGetReq.PayloadSizeThresholdBytes == nil || *v1Srv.lastGetReq.PayloadSizeThresholdBytes != 1024 {
			t.Errorf("PayloadSizeThresholdBytes = %v, want 1024", v1Srv.lastGetReq.PayloadSizeThresholdBytes)
		}
		wantPath := filepath.Join(outDir, outputFilename("local", "k", true))
		gotBytes, err := os.ReadFile(wantPath)
		if err != nil {
			t.Fatalf("failed to read output file: %v", err)
		}
		gotAny := &anypb.Any{}
		if err := prototext.Unmarshal(gotBytes, gotAny); err != nil {
			t.Fatalf("failed to unmarshal textproto output (%q): %v", string(gotBytes), err)
		}
		if diff := cmp.Diff(anyVal, gotAny, protocmp.Transform()); diff != "" {
			t.Errorf("output file mismatch (-want +got):\n%s", diff)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("yaml.Unmarshal failed: %v", err)
		}
		wantOut := []getOutput{{
			Key:              "k",
			Type:             anyVal.GetTypeUrl(),
			Size:             int64Ptr(int64(len(rawBytes))),
			OutputPath:       wantPath,
			OutputFileFormat: outputFormatTextproto,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("exceeds_threshold_any", func(t *testing.T) {
		v1Srv := &fakeV1KVStore{
			getResp: map[string]*kvv1pb.GetResponse{
				"big": {
					ValueSizeBytes:            500,
					ValueSizeExceedsThreshold: true,
					Value: &kvv1pb.GetResponse_AnyValue{
						AnyValue: &anypb.Any{TypeUrl: "type.googleapis.com/google.protobuf.StringValue"},
					},
				},
			},
		}
		startFakeServer(t, v1Srv, nil)

		outDir := filepath.Join(t.TempDir(), "omitted_dir")
		stdout, stderr, err := runKVWithStderr(t, "get", "big", "--output_dir="+outDir, "--max_payload_size_bytes=100")
		if err != nil {
			t.Fatalf("kv get returned error: %v", err)
		}
		wantHint := `Payload for key "big" (500 bytes) exceeded --max_payload_size_bytes=100 and was omitted; rerun with --max_payload_size_bytes=500 to download.`
		if !strings.Contains(stderr, wantHint) {
			t.Errorf("stderr = %q, want substring %q", stderr, wantHint)
		}
		if v1Srv.lastGetReq.PayloadSizeThresholdBytes == nil || *v1Srv.lastGetReq.PayloadSizeThresholdBytes != 100 {
			t.Errorf("PayloadSizeThresholdBytes = %v, want 100", v1Srv.lastGetReq.PayloadSizeThresholdBytes)
		}
		if _, statErr := os.Stat(outDir); !os.IsNotExist(statErr) {
			t.Errorf("expected output dir %q not to be created when payload is omitted", outDir)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("yaml.Unmarshal failed: %v", err)
		}
		wantOut := []getOutput{{
			Key:            "big",
			Type:           "type.googleapis.com/google.protobuf.StringValue",
			Size:           int64Ptr(500),
			PayloadOmitted: true,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("zero_threshold_metadata_only", func(t *testing.T) {
		v1Srv := &fakeV1KVStore{
			getResp: map[string]*kvv1pb.GetResponse{
				"empty_bytes": {
					ValueSizeBytes:            0,
					ValueSizeExceedsThreshold: false,
					Value:                     &kvv1pb.GetResponse_BytesValue{BytesValue: nil},
				},
			},
		}
		startFakeServer(t, v1Srv, nil)

		// --output_dir is optional when --max_payload_size_bytes=0 (metadata-only mode).
		stdout, stderr, err := runKVWithStderr(t, "get", "empty_bytes", "--max_payload_size_bytes=0")
		if err != nil {
			t.Fatalf("kv get returned error: %v", err)
		}
		if stderr != "" {
			t.Errorf("stderr = %q, want empty when --max_payload_size_bytes=0", stderr)
		}
		if v1Srv.lastGetReq.PayloadSizeThresholdBytes == nil || *v1Srv.lastGetReq.PayloadSizeThresholdBytes != 0 {
			t.Errorf("PayloadSizeThresholdBytes = %v, want 0", v1Srv.lastGetReq.PayloadSizeThresholdBytes)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("yaml.Unmarshal failed: %v", err)
		}
		wantOut := []getOutput{{
			Key:            "empty_bytes",
			Size:           int64Ptr(0),
			PayloadOmitted: true,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("zero_threshold_skips_output_dir_validation", func(t *testing.T) {
		v1Srv := &fakeV1KVStore{
			getResp: map[string]*kvv1pb.GetResponse{
				"k": {
					ValueSizeBytes: 12,
					Value:          &kvv1pb.GetResponse_BytesValue{BytesValue: nil},
				},
			},
		}
		startFakeServer(t, v1Srv, nil)

		filePath := filepath.Join(t.TempDir(), "not_a_dir")
		if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
			t.Fatalf("os.WriteFile failed: %v", err)
		}
		stdout, err := runKV(t, "get", "k", "--output_dir="+filePath, "--max_payload_size_bytes=0")
		if err != nil {
			t.Fatalf("kv get metadata-only with non-dir --output_dir returned error: %v", err)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("yaml.Unmarshal failed: %v", err)
		}
		wantOut := []getOutput{{
			Key:            "k",
			Size:           int64Ptr(12),
			PayloadOmitted: true,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("exceeds_threshold_unknown_size", func(t *testing.T) {
		v1Srv := &fakeV1KVStore{
			getResp: map[string]*kvv1pb.GetResponse{
				"big_unknown": {
					ValueSizeBytes:            0,
					ValueSizeExceedsThreshold: true,
					Value:                     &kvv1pb.GetResponse_BytesValue{BytesValue: nil},
				},
			},
		}
		startFakeServer(t, v1Srv, nil)

		outDir := filepath.Join(t.TempDir(), "omitted_unknown_dir")
		_, stderr, err := runKVWithStderr(t, "get", "big_unknown", "--output_dir="+outDir, "--max_payload_size_bytes=100")
		if err != nil {
			t.Fatalf("kv get returned error: %v", err)
		}
		wantHint := `Payload for key "big_unknown" exceeded --max_payload_size_bytes=100 and was omitted; rerun with a larger --max_payload_size_bytes to download.`
		if !strings.Contains(stderr, wantHint) {
			t.Errorf("stderr = %q, want substring %q", stderr, wantHint)
		}
	})

	t.Run("negative_threshold_rejected", func(t *testing.T) {
		startFakeServer(t, &fakeV1KVStore{}, nil)
		if _, err := runKV(t, "get", "k", "--output_dir="+t.TempDir(), "--max_payload_size_bytes=-1"); err == nil {
			t.Errorf("expected error for negative --max_payload_size_bytes")
		}
	})
}

func TestGetLegacyFallbackEnforcesMaxPayloadSizeBytesClientSide(t *testing.T) {
	anyVal := mustPackString(t, "legacy payload")
	rawBytes, err := proto.Marshal(anyVal)
	if err != nil {
		t.Fatalf("proto.Marshal failed: %v", err)
	}
	legacySrv := &fakeLegacyKVStore{
		values: map[string]*anypb.Any{"old_key": anyVal},
	}
	startFakeServer(t, nil, legacySrv)

	t.Run("exceeds_threshold_omits_payload", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "legacy_omitted")
		stdout, stderr, err := runKVWithStderr(t, "get", "old_key", "--output_dir="+outDir, "--max_payload_size_bytes=1")
		if err != nil {
			t.Fatalf("kv get returned error: %v", err)
		}
		if !strings.Contains(stderr, "max_payload_size_bytes") {
			t.Errorf("stderr = %q, want warning mentioning max_payload_size_bytes", stderr)
		}
		if _, statErr := os.Stat(outDir); !os.IsNotExist(statErr) {
			t.Errorf("expected output dir %q not to be created when payload exceeds threshold", outDir)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("yaml.Unmarshal failed: %v", err)
		}
		wantOut := []getOutput{{
			Key:            "old_key",
			Type:           anyVal.GetTypeUrl(),
			Size:           int64Ptr(int64(len(rawBytes))),
			PayloadOmitted: true,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("equal_to_threshold_writes_payload", func(t *testing.T) {
		outDir := t.TempDir()
		stdout, stderr, err := runKVWithStderr(t, "get", "old_key", "--output_dir="+outDir, fmt.Sprintf("--max_payload_size_bytes=%d", len(rawBytes)))
		if err != nil {
			t.Fatalf("kv get at exact threshold on legacy returned error: %v", err)
		}
		if !strings.Contains(stderr, "max_payload_size_bytes") {
			t.Errorf("stderr = %q, want warning mentioning max_payload_size_bytes", stderr)
		}
		wantPath := filepath.Join(outDir, outputFilename("local", "old_key", true))
		gotBytes, err := os.ReadFile(wantPath)
		if err != nil {
			t.Fatalf("failed to read %q: %v", wantPath, err)
		}
		gotAny := &anypb.Any{}
		if err := prototext.Unmarshal(gotBytes, gotAny); err != nil {
			t.Fatalf("failed to unmarshal textproto output (%q): %v", string(gotBytes), err)
		}
		if diff := cmp.Diff(anyVal, gotAny, protocmp.Transform()); diff != "" {
			t.Errorf("output file mismatch (-want +got):\n%s", diff)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("yaml.Unmarshal failed: %v", err)
		}
		wantOut := []getOutput{{
			Key:              "old_key",
			Type:             anyVal.GetTypeUrl(),
			Size:             int64Ptr(int64(len(rawBytes))),
			OutputPath:       wantPath,
			OutputFileFormat: outputFormatTextproto,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("metadata_only_without_output_dir_warns_once_for_multi_key", func(t *testing.T) {
		stdout, stderr, err := runKVWithStderr(t, "get", "old_key", "old_key", "--max_payload_size_bytes=0")
		if err != nil {
			t.Fatalf("kv get metadata-only on legacy returned error: %v", err)
		}
		if got := strings.Count(stderr, "Warning:"); got != 1 {
			t.Errorf("Warning count in stderr = %d (%q), want 1", got, stderr)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("yaml.Unmarshal failed: %v", err)
		}
		wantEntry := getOutput{
			Key:            "old_key",
			Type:           anyVal.GetTypeUrl(),
			Size:           int64Ptr(int64(len(rawBytes))),
			PayloadOmitted: true,
		}
		wantOut := []getOutput{wantEntry, wantEntry}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestListOutputFormats(t *testing.T) {
	t.Run("json_non_empty", func(t *testing.T) {
		startFakeServer(t, &fakeV1KVStore{keys: []string{"z", "a"}}, nil)
		got, err := runKV(t, "list", "-o", "json")
		if err != nil {
			t.Fatalf("kv list -o json returned error: %v", err)
		}
		var parsed listJSONOutput
		if err := json.Unmarshal([]byte(got), &parsed); err != nil {
			t.Fatalf("json.Unmarshal(%q) failed: %v", got, err)
		}
		if diff := cmp.Diff(listJSONOutput{Keys: []string{"a", "z"}}, parsed); diff != "" {
			t.Errorf("JSON output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("json_empty_array", func(t *testing.T) {
		startFakeServer(t, &fakeV1KVStore{keys: nil}, nil)
		got, err := runKV(t, "list", "--output=json")
		if err != nil {
			t.Fatalf("kv list --output=json returned error: %v", err)
		}
		if diff := cmp.Diff("{\"keys\":[]}\n", got); diff != "" {
			t.Errorf("empty JSON output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("ndjson", func(t *testing.T) {
		startFakeServer(t, &fakeV1KVStore{keys: []string{"b", "a"}}, nil)
		got, err := runKV(t, "list", "-o", "ndjson")
		if err != nil {
			t.Fatalf("kv list -o ndjson returned error: %v", err)
		}
		lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
		if len(lines) != 2 {
			t.Fatalf("len(lines) = %d (%q), want 2", len(lines), got)
		}
		var gotEntries []listKeyEntry
		for _, line := range lines {
			var entry listKeyEntry
			if err := json.Unmarshal([]byte(line), &entry); err != nil {
				t.Fatalf("json.Unmarshal(%q) failed: %v", line, err)
			}
			gotEntries = append(gotEntries, entry)
		}
		want := []listKeyEntry{{Key: "a"}, {Key: "b"}}
		if diff := cmp.Diff(want, gotEntries); diff != "" {
			t.Errorf("NDJSON entries mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestGetOutputFormats(t *testing.T) {
	anyVal := mustPackString(t, "json test")
	wantBytes, err := proto.Marshal(anyVal)
	if err != nil {
		t.Fatalf("proto.Marshal failed: %v", err)
	}
	v1Srv := &fakeV1KVStore{
		getResp: map[string]*kvv1pb.GetResponse{
			"k": {
				ValueSizeBytes: int64(len(wantBytes)),
				Value:          &kvv1pb.GetResponse_AnyValue{AnyValue: anyVal},
			},
		},
	}
	startFakeServer(t, v1Srv, nil)

	t.Run("json_with_dir", func(t *testing.T) {
		outDir := t.TempDir()
		got, err := runKV(t, "get", "k", "--output_dir="+outDir, "-o", "json")
		if err != nil {
			t.Fatalf("kv get -o json returned error: %v", err)
		}
		var parsed getJSONOutput
		if err := json.Unmarshal([]byte(got), &parsed); err != nil {
			t.Fatalf("json.Unmarshal(%q) failed: %v", got, err)
		}
		want := getJSONOutput{
			Entries: []getOutput{{
				Key:              "k",
				Type:             anyVal.GetTypeUrl(),
				Size:             int64Ptr(int64(len(wantBytes))),
				OutputPath:       filepath.Join(outDir, outputFilename("local", "k", true)),
				OutputFileFormat: outputFormatTextproto,
			}},
		}
		if diff := cmp.Diff(want, parsed); diff != "" {
			t.Errorf("JSON output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("ndjson_metadata_only", func(t *testing.T) {
		got, err := runKV(t, "get", "k", "--max_payload_size_bytes=0", "-o", "ndjson")
		if err != nil {
			t.Fatalf("kv get -o ndjson returned error: %v", err)
		}
		var parsed getOutput
		if err := json.Unmarshal([]byte(strings.TrimSpace(got)), &parsed); err != nil {
			t.Fatalf("json.Unmarshal(%q) failed: %v", got, err)
		}
		want := getOutput{
			Key:            "k",
			Type:           anyVal.GetTypeUrl(),
			Size:           int64Ptr(int64(len(wantBytes))),
			PayloadOmitted: true,
		}
		if diff := cmp.Diff(want, parsed); diff != "" {
			t.Errorf("NDJSON output mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestGetVariadicBestEffortAndAutoCreateDir(t *testing.T) {
	val1 := mustPackString(t, "one")
	bytes1, err := proto.Marshal(val1)
	if err != nil {
		t.Fatalf("proto.Marshal failed: %v", err)
	}
	val2 := []byte{0xde, 0xad, 0xbe, 0xef}

	v1Srv := &fakeV1KVStore{
		getResp: map[string]*kvv1pb.GetResponse{
			"a/b_c": {
				ValueSizeBytes: int64(len(bytes1)),
				Value:          &kvv1pb.GetResponse_AnyValue{AnyValue: val1},
			},
			"a_b/c": {
				ValueSizeBytes: int64(len(val2)),
				Value:          &kvv1pb.GetResponse_BytesValue{BytesValue: val2},
			},
		},
	}
	startFakeServer(t, v1Srv, nil)

	// Nested output dir does not exist yet and should be auto-created.
	outDir := filepath.Join(t.TempDir(), "nested", "dump")
	stdout, err := runKV(t, "get", "a/b_c", "missing_key", "a_b/c", "--namespace=global_replicated", "--output_dir="+outDir, "-o", "json")
	if got := status.Code(err); got != codes.NotFound {
		t.Errorf("status.Code(err) = %v, want %v (err: %v)", got, codes.NotFound, err)
	}

	var parsed getJSONOutput
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		t.Fatalf("json.Unmarshal(%q) failed: %v", stdout, err)
	}
	if len(parsed.Entries) != 3 {
		t.Fatalf("len(Entries) = %d, want 3", len(parsed.Entries))
	}
	if parsed.Entries[0].OutputPath == parsed.Entries[2].OutputPath {
		t.Errorf("Entries[0].OutputPath = Entries[2].OutputPath = %q, want distinct collision-free filenames", parsed.Entries[0].OutputPath)
	}
	if parsed.Entries[0].OutputFileFormat != outputFormatTextproto || !strings.HasSuffix(parsed.Entries[0].OutputPath, ".txtpb") {
		t.Errorf("Entries[0] = %+v, want textproto format with .txtpb suffix", parsed.Entries[0])
	}
	if parsed.Entries[2].OutputFileFormat != outputFormatBinary || !strings.HasSuffix(parsed.Entries[2].OutputPath, ".bin") {
		t.Errorf("Entries[2] = %+v, want binary format with .bin suffix", parsed.Entries[2])
	}
	if parsed.Entries[1].Key != "missing_key" || parsed.Entries[1].Size != nil || !strings.Contains(parsed.Entries[1].Error, "not found") {
		t.Errorf("unexpected missing entry: %+v", parsed.Entries[1])
	}

	gotBytes1, err := os.ReadFile(parsed.Entries[0].OutputPath)
	if err != nil {
		t.Fatalf("failed to read %q: %v", parsed.Entries[0].OutputPath, err)
	}
	gotAny1 := &anypb.Any{}
	if err := prototext.Unmarshal(gotBytes1, gotAny1); err != nil {
		t.Fatalf("failed to unmarshal textproto output (%q): %v", string(gotBytes1), err)
	}
	if diff := cmp.Diff(val1, gotAny1, protocmp.Transform()); diff != "" {
		t.Errorf("a/b_c file Any mismatch (-want +got):\n%s", diff)
	}
	gotBytes2, err := os.ReadFile(parsed.Entries[2].OutputPath)
	if err != nil {
		t.Fatalf("failed to read %q: %v", parsed.Entries[2].OutputPath, err)
	}
	if diff := cmp.Diff(val2, gotBytes2); diff != "" {
		t.Errorf("a_b/c file bytes mismatch (-want +got):\n%s", diff)
	}
}

func TestOutputFilenameProperties(t *testing.T) {
	f1 := outputFilename("global_replicated", "a/b_c", false)
	f2 := outputFilename("global_replicated", "a_b/c", false)
	if f1 == f2 {
		t.Errorf("outputFilename(global_replicated, a/b_c) = outputFilename(global_replicated, a_b/c) = %q, want distinct filenames", f1)
	}
	fKnown := outputFilename("global_replicated", "k", false)
	fCustom := outputFilename("custom_global_replicated", "k", false)
	if fKnown == fCustom {
		t.Errorf("outputFilename(global_replicated, k) = outputFilename(custom_global_replicated, k) = %q, want distinct filenames", fKnown)
	}
	fTxt := outputFilename("global_replicated", "k", true)
	if !strings.HasSuffix(fTxt, ".txtpb") {
		t.Errorf("outputFilename(rendered=true) = %q, want .txtpb suffix", fTxt)
	}
	if !strings.HasSuffix(fKnown, ".bin") {
		t.Errorf("outputFilename(rendered=false) = %q, want .bin suffix", fKnown)
	}
	longKey := strings.Repeat("segment/", 50) + "leaf"
	fLong := outputFilename("workcell_replicated", longKey, true)
	if len(fLong) > 255 {
		t.Errorf("len(outputFilename) = %d, want <= 255 (%q)", len(fLong), fLong)
	}
	if strings.Contains(fLong, "/") || strings.HasPrefix(fLong, ".") {
		t.Errorf("outputFilename %q must be a safe flat non-dotfile name", fLong)
	}
	if got := sanitizeSlug("///...", 20); got != "key" {
		t.Errorf("sanitizeSlug(\"///...\", 20) = %q, want \"key\"", got)
	}
}

func TestTimeoutFlag(t *testing.T) {
	t.Run("default_deadline_applied", func(t *testing.T) {
		v1Srv := &fakeV1KVStore{keys: []string{"k"}}
		startFakeServer(t, v1Srv, nil)
		baseDial := dialCluster
		var hadDeadline bool
		var remaining time.Duration
		dialCluster = func(ctx context.Context, flags *cmdutils.CmdFlags) (context.Context, *grpc.ClientConn, error) {
			deadline, ok := ctx.Deadline()
			hadDeadline = ok
			if ok {
				remaining = time.Until(deadline)
			}
			return baseDial(ctx, flags)
		}
		if _, err := runKV(t, "list"); err != nil {
			t.Fatalf("kv list returned error: %v", err)
		}
		if !hadDeadline {
			t.Errorf("expected default RPC deadline to be set on context")
		}
		if remaining <= 0 || remaining > defaultRPCTimeout+time.Second {
			t.Errorf("remaining deadline = %s, want in (0, %s]", remaining, defaultRPCTimeout)
		}
	})

	t.Run("non_positive_timeout_rejected", func(t *testing.T) {
		v1Srv := &fakeV1KVStore{}
		startFakeServer(t, v1Srv, nil)
		for _, args := range [][]string{
			{"list", "--timeout=0s"},
			{"list", "--timeout=-5s"},
			{"get", "k", "--max_payload_size_bytes=0", "--timeout=0s"},
		} {
			if _, err := runKV(t, args...); err == nil || !strings.Contains(err.Error(), "--timeout must be positive") {
				t.Errorf("runKV(%v) err = %v, want substring %q", args, err, "--timeout must be positive")
			}
		}
		if v1Srv.listCalled || v1Srv.getCalled {
			t.Errorf("expected no RPC calls when --timeout is invalid")
		}
	})
}

func TestClientSideInputValidation(t *testing.T) {
	v1Srv := &fakeV1KVStore{}
	startFakeServer(t, v1Srv, nil)

	for _, badPrefix := range []string{"/leading", "_leading", "-leading", "trailing/", "a//b", "bad*prefix", "bad?prefix", "bad space"} {
		if _, err := runKV(t, "list", "--custom_prefix="+badPrefix); err == nil {
			t.Errorf("expected error for invalid --custom_prefix=%q", badPrefix)
		}
	}

	outDir := t.TempDir()
	for _, badKey := range []string{"sensors/*", "bad?key", "bad#key", "bad$key", "ctrl\x00char", "ctrl\x1fchar", "del\x7fchar"} {
		if _, err := runKV(t, "get", badKey, "--output_dir="+outDir); err == nil {
			t.Errorf("expected error for invalid key %q", badKey)
		}
	}

	filePath := filepath.Join(outDir, "existing_file")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatalf("os.WriteFile failed: %v", err)
	}
	if _, err := runKV(t, "get", "k", "--output_dir="+filePath); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("runKV(get --output_dir=%q) err = %v, want substring %q", filePath, err, "not a directory")
	}

	nestedUnderFile := filepath.Join(filePath, "child")
	if _, err := runKV(t, "get", "k", "--output_dir="+nestedUnderFile); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("runKV(get --output_dir=%q) err = %v, want substring %q", nestedUnderFile, err, "not a directory")
	}

	if v1Srv.listCalled || v1Srv.getCalled {
		t.Errorf("expected client-side validation to reject bad inputs before making any RPC")
	}
}

func TestGetConcurrentBatchBoundedAndOrdered(t *testing.T) {
	const numKeys = 16
	respMap := make(map[string]*kvv1pb.GetResponse, numKeys)
	args := []string{"get"}
	wantOrder := make([]string, 0, numKeys+2)
	for i := range numKeys {
		key := fmt.Sprintf("sensors/cam_%02d", i)
		payload := []byte(fmt.Sprintf("payload-%02d", i))
		respMap[key] = &kvv1pb.GetResponse{
			ValueSizeBytes: int64(len(payload)),
			Value:          &kvv1pb.GetResponse_BytesValue{BytesValue: payload},
		}
		args = append(args, key)
		wantOrder = append(wantOrder, key)
	}
	// Include a duplicate key and a missing key to verify race-free writes and best-effort errors.
	args = append(args, "sensors/cam_00", "sensors/missing")
	wantOrder = append(wantOrder, "sensors/cam_00", "sensors/missing")

	v1Srv := &fakeV1KVStore{
		getResp:     respMap,
		gateRelease: make(chan struct{}),
	}
	startFakeServer(t, v1Srv, nil)

	outDir := t.TempDir()
	args = append(args, "--output_dir="+outDir, "-o", "json")
	stdout, err := runKV(t, args...)
	if got := status.Code(err); got != codes.NotFound {
		t.Errorf("status.Code(err) = %v, want %v (err: %v)", got, codes.NotFound, err)
	}

	peak := v1Srv.peakFlight.Load()
	if peak < 2 {
		t.Errorf("peak in-flight Get RPCs = %d, want >= 2 (concurrent execution)", peak)
	}
	if peak > maxConcurrentGetRPCs {
		t.Errorf("peak in-flight Get RPCs = %d, want <= %d", peak, maxConcurrentGetRPCs)
	}

	var parsed getJSONOutput
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		t.Fatalf("json.Unmarshal(%q) failed: %v", stdout, err)
	}
	if len(parsed.Entries) != len(wantOrder) {
		t.Fatalf("len(Entries) = %d, want %d", len(parsed.Entries), len(wantOrder))
	}
	for i, wantKey := range wantOrder {
		if parsed.Entries[i].Key != wantKey {
			t.Errorf("Entries[%d].Key = %q, want %q", i, parsed.Entries[i].Key, wantKey)
		}
	}
	if gotBytes, err := os.ReadFile(parsed.Entries[0].OutputPath); err != nil || string(gotBytes) != "payload-00" {
		t.Errorf("duplicate key file = %q (err=%v), want %q", string(gotBytes), err, "payload-00")
	}
	last := parsed.Entries[len(parsed.Entries)-1]
	if last.Error == "" || !strings.Contains(last.Error, "not found") {
		t.Errorf("missing key entry = %+v, want not-found error", last)
	}
}

func TestHelpExamplesAndLongDescriptions(t *testing.T) {
	cmd := NewCommand()
	for _, c := range append([]*cobra.Command{cmd}, cmd.Commands()...) {
		if strings.TrimSpace(c.Long) == "" {
			t.Errorf("command %q is missing Long description", c.Name())
		}
		if strings.TrimSpace(c.Example) == "" {
			t.Errorf("command %q is missing Example recipes", c.Name())
		}
	}
}

func TestGetNotFoundRecoveryHints(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantHint string
	}{
		{
			name:     "explicit_local_namespace_omitted_from_hint",
			args:     []string{"get", "sensors/cam0", "--namespace=local"},
			wantHint: "run: inctl kv list --key_expr='**/$*cam0$*' (or check --namespace / --custom_prefix)",
		},
		{
			name:     "nested_key_global_replicated_namespace",
			args:     []string{"get", "sensors/cam0", "--namespace=global_replicated"},
			wantHint: "inctl kv list --namespace=global_replicated --key_expr='**/$*cam0$*'",
		},
		{
			name:     "nested_key_custom_prefix",
			args:     []string{"get", "sensors/cam0", "--custom_prefix=cap_data"},
			wantHint: "inctl kv list --custom_prefix=cap_data --key_expr='**/$*cam0$*' (or check --namespace / --custom_prefix)",
		},
		{
			name:     "trailing_slash_trimmed_to_leaf",
			args:     []string{"get", "sensors/cam0/"},
			wantHint: "inctl kv list --key_expr='**/$*cam0$*'",
		},
		{
			name:     "slash_only_falls_back_to_plain_list",
			args:     []string{"get", "/"},
			wantHint: "run: inctl kv list (or check --namespace / --custom_prefix)",
		},
		{
			name:     "key_with_bracket_falls_back_to_plain_list",
			args:     []string{"get", "sensors/cam[0]"},
			wantHint: "run: inctl kv list (or check --namespace / --custom_prefix)",
		},
		{
			name:     "key_with_space_falls_back_to_plain_list",
			args:     []string{"get", "sensors/my cam", "--namespace=interipc"},
			wantHint: "run: inctl kv list --namespace=interipc (or check --namespace / --custom_prefix)",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v1Srv := &fakeV1KVStore{getResp: map[string]*kvv1pb.GetResponse{}}
			startFakeServer(t, v1Srv, nil)

			_, err := runKV(t, tc.args...)
			if got := status.Code(err); got != codes.NotFound {
				t.Errorf("status.Code(err) = %v, want %v (err: %v)", got, codes.NotFound, err)
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantHint) {
				t.Errorf("runKV(%v) err = %v, want substring %q", tc.args, err, tc.wantHint)
			}
		})
	}

	t.Run("legacy_not_found", func(t *testing.T) {
		legacySrv := &fakeLegacyKVStore{values: map[string]*anypb.Any{}}
		startFakeServer(t, nil, legacySrv)

		_, err := runKV(t, "get", "missing_legacy")
		if got := status.Code(err); got != codes.NotFound {
			t.Errorf("status.Code(err) = %v, want %v (err: %v)", got, codes.NotFound, err)
		}
		if err == nil || !strings.Contains(err.Error(), "run: inctl kv list") {
			t.Errorf("runKV(get missing_legacy) err = %v, want substring %q", err, "run: inctl kv list")
		}
	})
}

func TestDeadlineExceededRecoveryHints(t *testing.T) {
	tests := []struct {
		name      string
		v1Srv     *fakeV1KVStore
		legacySrv *fakeLegacyKVStore
		args      []string
		wantHints []string
	}{
		{
			name:      "v1_list",
			v1Srv:     &fakeV1KVStore{listErr: status.Error(codes.DeadlineExceeded, "deadline exceeded")},
			args:      []string{"list"},
			wantHints: []string{"--timeout", "--key_expr"},
		},
		{
			name:      "legacy_list",
			legacySrv: &fakeLegacyKVStore{listErr: status.Error(codes.DeadlineExceeded, "deadline exceeded")},
			args:      []string{"list"},
			wantHints: []string{"--timeout"},
		},
		{
			name:      "v1_get",
			v1Srv:     &fakeV1KVStore{getErr: status.Error(codes.DeadlineExceeded, "deadline exceeded")},
			args:      []string{"get", "sensors/cam0"},
			wantHints: []string{"--timeout"},
		},
		{
			name:      "legacy_get",
			legacySrv: &fakeLegacyKVStore{getErr: status.Error(codes.DeadlineExceeded, "deadline exceeded")},
			args:      []string{"get", "sensors/cam0"},
			wantHints: []string{"--timeout"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var v1 kvv1pb.KVStoreServer
			if tc.v1Srv != nil {
				v1 = tc.v1Srv
			}
			var legacy kvpb.KVStoreServer
			if tc.legacySrv != nil {
				legacy = tc.legacySrv
			}
			startFakeServer(t, v1, legacy)

			_, err := runKV(t, tc.args...)
			if got := status.Code(err); got != codes.DeadlineExceeded {
				t.Errorf("status.Code(err) = %v, want %v (err: %v)", got, codes.DeadlineExceeded, err)
			}
			for _, hint := range tc.wantHints {
				if err == nil || !strings.Contains(err.Error(), hint) {
					t.Errorf("runKV(%v) err = %v, want substring %q", tc.args, err, hint)
				}
			}
		})
	}
}

func writeDescriptorSetFile(t *testing.T, dir, name string, files ...*descriptorpb.FileDescriptorProto) string {
	t.Helper()
	fds := &descriptorpb.FileDescriptorSet{File: files}
	b, err := proto.Marshal(fds)
	if err != nil {
		t.Fatalf("failed to marshal FileDescriptorSet: %v", err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatalf("failed to write descriptor set %q: %v", path, err)
	}
	return path
}

func makeCustomMessageFile(fileName, pkg, msgName, fieldName string, fieldType descriptorpb.FieldDescriptorProto_Type, typeName string, deps ...string) *descriptorpb.FileDescriptorProto {
	f := &descriptorpb.FieldDescriptorProto{
		Name:     proto.String(fieldName),
		Number:   proto.Int32(1),
		Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
		Type:     fieldType.Enum(),
		JsonName: proto.String(fieldName),
	}
	if typeName != "" {
		f.TypeName = proto.String(typeName)
	}
	return &descriptorpb.FileDescriptorProto{
		Name:       proto.String(fileName),
		Package:    proto.String(pkg),
		Syntax:     proto.String("proto3"),
		Dependency: deps,
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name:  proto.String(msgName),
				Field: []*descriptorpb.FieldDescriptorProto{f},
			},
		},
	}
}

func TestGetBundledWellKnownTypes(t *testing.T) {
	structVal, err := structpb.NewStruct(map[string]any{"k": "v"})
	if err != nil {
		t.Fatalf("structpb.NewStruct failed: %v", err)
	}
	msgs := []struct {
		key string
		msg proto.Message
	}{
		{"string", wrapperspb.String("abc")},
		{"timestamp", timestamppb.New(time.Unix(1700000000, 0).UTC())},
		{"duration", durationpb.New(5 * time.Second)},
		{"empty", &emptypb.Empty{}},
		{"field_mask", &fieldmaskpb.FieldMask{Paths: []string{"a.b", "c"}}},
		{"struct", structVal},
	}

	getResp := map[string]*kvv1pb.GetResponse{}
	for _, tc := range msgs {
		anyVal, err := anypb.New(tc.msg)
		if err != nil {
			t.Fatalf("anypb.New(%s) failed: %v", tc.key, err)
		}
		rawBytes, err := proto.Marshal(anyVal)
		if err != nil {
			t.Fatalf("proto.Marshal(%s) failed: %v", tc.key, err)
		}
		getResp[tc.key] = &kvv1pb.GetResponse{
			ValueSizeBytes: int64(len(rawBytes)),
			Value:          &kvv1pb.GetResponse_AnyValue{AnyValue: anyVal},
		}
	}

	// Also pack an Intrinsic proto that IS linked into the binary to verify
	// that the dedicated registry does not resolve arbitrary global types.
	intrinsicAny, err := anypb.New(&kvv1pb.ListRequest{})
	if err != nil {
		t.Fatalf("anypb.New(ListRequest) failed: %v", err)
	}
	intrinsicRaw, err := proto.Marshal(intrinsicAny)
	if err != nil {
		t.Fatalf("proto.Marshal(ListRequest) failed: %v", err)
	}
	getResp["intrinsic_linked"] = &kvv1pb.GetResponse{
		ValueSizeBytes: int64(len(intrinsicRaw)),
		Value:          &kvv1pb.GetResponse_AnyValue{AnyValue: intrinsicAny},
	}

	startFakeServer(t, &fakeV1KVStore{getResp: getResp}, nil)

	for _, tc := range msgs {
		t.Run(tc.key, func(t *testing.T) {
			stdout, err := runKV(t, "get", tc.key)
			if err != nil {
				t.Fatalf("kv get %s failed: %v", tc.key, err)
			}
			var gotOut []getOutput
			if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
				t.Fatalf("yaml.Unmarshal failed: %v", err)
			}
			if len(gotOut) != 1 || gotOut[0].ValueProto == nil {
				t.Fatalf("expected value_proto for well-known type %s, stdout:\n%s", tc.key, stdout)
			}
			if gotOut[0].ValueRaw != nil {
				t.Errorf("did not expect value_raw for well-known type %s", tc.key)
			}
		})
	}

	t.Run("non_well_known_linked_proto_not_resolved", func(t *testing.T) {
		stdout, err := runKV(t, "get", "intrinsic_linked")
		if err != nil {
			t.Fatalf("kv get intrinsic_linked failed: %v", err)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("yaml.Unmarshal failed: %v", err)
		}
		if len(gotOut) != 1 {
			t.Fatalf("len(gotOut) = %d, want 1", len(gotOut))
		}
		if gotOut[0].ValueProto != nil {
			t.Errorf("did not expect linked non-well-known proto to be rendered without --descriptor_set, got value_proto:\n%s", *gotOut[0].ValueProto)
		}
		wantRaw := base64.StdEncoding.EncodeToString(intrinsicRaw)
		if gotOut[0].ValueRaw == nil || *gotOut[0].ValueRaw != wantRaw {
			t.Errorf("expected value_raw=%q, got %v", wantRaw, gotOut[0].ValueRaw)
		}
	})
}

func TestGetUnknownAnyTypeTreatedAsBinary(t *testing.T) {
	unknownAny := &anypb.Any{
		TypeUrl: "type.googleapis.com/example.UnknownMsg",
		Value:   []byte{0x0a, 0x03, 'f', 'o', 'o'},
	}
	rawBytes, err := proto.Marshal(unknownAny)
	if err != nil {
		t.Fatalf("proto.Marshal failed: %v", err)
	}
	v1Srv := &fakeV1KVStore{
		getResp: map[string]*kvv1pb.GetResponse{
			"unknown": {
				ValueSizeBytes: int64(len(rawBytes)),
				Value:          &kvv1pb.GetResponse_AnyValue{AnyValue: unknownAny},
			},
		},
	}
	startFakeServer(t, v1Srv, nil)

	t.Run("to_stdout", func(t *testing.T) {
		stdout, err := runKV(t, "get", "unknown")
		if err != nil {
			t.Fatalf("kv get failed: %v", err)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("yaml.Unmarshal failed: %v", err)
		}
		wantRaw := base64.StdEncoding.EncodeToString(rawBytes)
		wantOut := []getOutput{{
			Key:      "unknown",
			Type:     unknownAny.GetTypeUrl(),
			Size:     int64Ptr(int64(len(rawBytes))),
			ValueRaw: &wantRaw,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("to_output_dir", func(t *testing.T) {
		outDir := t.TempDir()
		stdout, err := runKV(t, "get", "unknown", "--output_dir="+outDir)
		if err != nil {
			t.Fatalf("kv get failed: %v", err)
		}
		wantPath := filepath.Join(outDir, outputFilename("local", "unknown", false))
		gotBytes, err := os.ReadFile(wantPath)
		if err != nil {
			t.Fatalf("os.ReadFile failed: %v", err)
		}
		if diff := cmp.Diff(rawBytes, gotBytes); diff != "" {
			t.Errorf("output file mismatch (-want +got):\n%s", diff)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("yaml.Unmarshal failed: %v", err)
		}
		wantOut := []getOutput{{
			Key:              "unknown",
			Type:             unknownAny.GetTypeUrl(),
			Size:             int64Ptr(int64(len(rawBytes))),
			OutputPath:       wantPath,
			OutputFileFormat: outputFormatBinary,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestGetCustomDescriptorSet(t *testing.T) {
	// Custom message importing a well-known proto (google/protobuf/timestamp.proto)
	// without including timestamp.proto in the descriptor set file.
	customFile := makeCustomMessageFile(
		"example/custom.proto",
		"example",
		"CustomEvent",
		"created_at",
		descriptorpb.FieldDescriptorProto_TYPE_MESSAGE,
		".google.protobuf.Timestamp",
		"google/protobuf/timestamp.proto",
	)
	fdsPath := writeDescriptorSetFile(t, t.TempDir(), "custom.fds", customFile)

	// Build a dynamicpb instance to marshal as the Any payload.
	files, err := protodesc.NewFiles(&descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{
			protodesc.ToFileDescriptorProto(timestamppb.File_google_protobuf_timestamp_proto),
			customFile,
		},
	})
	if err != nil {
		t.Fatalf("protodesc.NewFiles failed: %v", err)
	}
	desc, err := files.FindDescriptorByName("example.CustomEvent")
	if err != nil {
		t.Fatalf("FindDescriptorByName failed: %v", err)
	}
	msgDesc := desc.(protoreflect.MessageDescriptor)
	tsDesc := msgDesc.Fields().ByName("created_at").Message()
	tsMsg := dynamicpb.NewMessage(tsDesc)
	tsMsg.Set(tsDesc.Fields().ByName("seconds"), protoreflect.ValueOfInt64(12345))
	eventMsg := dynamicpb.NewMessage(msgDesc)
	eventMsg.Set(msgDesc.Fields().ByName("created_at"), protoreflect.ValueOfMessage(tsMsg))

	payloadBytes, err := proto.Marshal(eventMsg)
	if err != nil {
		t.Fatalf("proto.Marshal failed: %v", err)
	}
	anyVal := &anypb.Any{
		TypeUrl: "type.googleapis.com/example.CustomEvent",
		Value:   payloadBytes,
	}
	rawAnyBytes, err := proto.Marshal(anyVal)
	if err != nil {
		t.Fatalf("proto.Marshal(any) failed: %v", err)
	}

	v1Srv := &fakeV1KVStore{
		getResp: map[string]*kvv1pb.GetResponse{
			"event": {
				ValueSizeBytes: int64(len(rawAnyBytes)),
				Value:          &kvv1pb.GetResponse_AnyValue{AnyValue: anyVal},
			},
		},
	}
	startFakeServer(t, v1Srv, nil)

	resolver, err := newTypeResolver([]string{fdsPath})
	if err != nil {
		t.Fatalf("newTypeResolver failed: %v", err)
	}

	t.Run("to_stdout_with_descriptor_set", func(t *testing.T) {
		stdout, err := runKV(t, "get", "event", "--descriptor_set="+fdsPath)
		if err != nil {
			t.Fatalf("kv get failed: %v", err)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("yaml.Unmarshal failed: %v", err)
		}
		if len(gotOut) != 1 || gotOut[0].ValueProto == nil {
			t.Fatalf("expected value_proto to be populated, stdout:\n%s", stdout)
		}
		if !strings.Contains(*gotOut[0].ValueProto, "[type.googleapis.com/example.CustomEvent]") {
			t.Errorf("expected expanded Any textproto, got:\n%s", *gotOut[0].ValueProto)
		}
		gotAny := &anypb.Any{}
		if err := (prototext.UnmarshalOptions{Resolver: resolver}).Unmarshal([]byte(*gotOut[0].ValueProto), gotAny); err != nil {
			t.Fatalf("prototext.Unmarshal failed on %q: %v", *gotOut[0].ValueProto, err)
		}
		if diff := cmp.Diff(anyVal, gotAny, protocmp.Transform()); diff != "" {
			t.Errorf("round-tripped Any mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("to_output_dir_with_descriptor_set", func(t *testing.T) {
		outDir := t.TempDir()
		stdout, err := runKV(t, "get", "event", "--descriptor_set="+fdsPath, "--output_dir="+outDir)
		if err != nil {
			t.Fatalf("kv get failed: %v", err)
		}
		wantPath := filepath.Join(outDir, outputFilename("local", "event", true))
		gotFile, err := os.ReadFile(wantPath)
		if err != nil {
			t.Fatalf("os.ReadFile failed: %v", err)
		}
		if !strings.Contains(string(gotFile), "[type.googleapis.com/example.CustomEvent]") {
			t.Errorf("expected expanded Any textproto in file, got:\n%s", string(gotFile))
		}
		gotAny := &anypb.Any{}
		if err := (prototext.UnmarshalOptions{Resolver: resolver}).Unmarshal(gotFile, gotAny); err != nil {
			t.Fatalf("prototext.Unmarshal failed on %q: %v", string(gotFile), err)
		}
		if diff := cmp.Diff(anyVal, gotAny, protocmp.Transform()); diff != "" {
			t.Errorf("round-tripped Any mismatch (-want +got):\n%s", diff)
		}
		var gotOut []getOutput
		if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
			t.Fatalf("yaml.Unmarshal failed: %v", err)
		}
		wantOut := []getOutput{{
			Key:              "event",
			Type:             anyVal.GetTypeUrl(),
			Size:             int64Ptr(int64(len(rawAnyBytes))),
			OutputPath:       wantPath,
			OutputFileFormat: outputFormatTextproto,
		}}
		if diff := cmp.Diff(wantOut, gotOut); diff != "" {
			t.Errorf("YAML output mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestGetMultipleDescriptorSets(t *testing.T) {
	dir := t.TempDir()
	sharedFile := makeCustomMessageFile(
		"example/shared.proto",
		"example",
		"Shared",
		"label",
		descriptorpb.FieldDescriptorProto_TYPE_STRING,
		"",
	)
	outerFile := makeCustomMessageFile(
		"example/outer.proto",
		"example",
		"Outer",
		"inner",
		descriptorpb.FieldDescriptorProto_TYPE_MESSAGE,
		".example.Shared",
		"example/shared.proto",
	)
	// Both descriptor sets include shared.proto (testing deduplication), and
	// fds1 also includes google/protobuf/wrappers.proto (testing overlap with
	// bundled well-known protos).
	fds1 := writeDescriptorSetFile(t, dir, "fds1.fds",
		sharedFile,
		protodesc.ToFileDescriptorProto(wrapperspb.File_google_protobuf_wrappers_proto),
	)
	fds2 := writeDescriptorSetFile(t, dir, "fds2.fds", sharedFile, outerFile)

	files, err := protodesc.NewFiles(&descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{sharedFile, outerFile},
	})
	if err != nil {
		t.Fatalf("protodesc.NewFiles failed: %v", err)
	}
	outerDesc := func() protoreflect.MessageDescriptor {
		d, err := files.FindDescriptorByName("example.Outer")
		if err != nil {
			t.Fatalf("FindDescriptorByName failed: %v", err)
		}
		return d.(protoreflect.MessageDescriptor)
	}()
	innerDesc := outerDesc.Fields().ByName("inner").Message()
	innerMsg := dynamicpb.NewMessage(innerDesc)
	innerMsg.Set(innerDesc.Fields().ByName("label"), protoreflect.ValueOfString("nested-ok"))
	outerMsg := dynamicpb.NewMessage(outerDesc)
	outerMsg.Set(outerDesc.Fields().ByName("inner"), protoreflect.ValueOfMessage(innerMsg))

	payloadBytes, err := proto.Marshal(outerMsg)
	if err != nil {
		t.Fatalf("proto.Marshal failed: %v", err)
	}
	anyVal := &anypb.Any{
		TypeUrl: "type.googleapis.com/example.Outer",
		Value:   payloadBytes,
	}
	rawAnyBytes, err := proto.Marshal(anyVal)
	if err != nil {
		t.Fatalf("proto.Marshal(any) failed: %v", err)
	}

	v1Srv := &fakeV1KVStore{
		getResp: map[string]*kvv1pb.GetResponse{
			"outer": {
				ValueSizeBytes: int64(len(rawAnyBytes)),
				Value:          &kvv1pb.GetResponse_AnyValue{AnyValue: anyVal},
			},
		},
	}
	startFakeServer(t, v1Srv, nil)

	stdout, err := runKV(t, "get", "outer", "--descriptor_set="+fds1, "--descriptor_set="+fds2)
	if err != nil {
		t.Fatalf("kv get failed: %v", err)
	}
	var gotOut []getOutput
	if err := yaml.Unmarshal([]byte(stdout), &gotOut); err != nil {
		t.Fatalf("yaml.Unmarshal failed: %v", err)
	}
	if len(gotOut) != 1 || gotOut[0].ValueProto == nil || !strings.Contains(*gotOut[0].ValueProto, "[type.googleapis.com/example.Outer]") {
		t.Fatalf("expected expanded Any textproto for example.Outer, got:\n%s", stdout)
	}
	resolver, err := newTypeResolver([]string{fds1, fds2})
	if err != nil {
		t.Fatalf("newTypeResolver failed: %v", err)
	}
	gotAny := &anypb.Any{}
	if err := (prototext.UnmarshalOptions{Resolver: resolver}).Unmarshal([]byte(*gotOut[0].ValueProto), gotAny); err != nil {
		t.Fatalf("prototext.Unmarshal failed on %q: %v", *gotOut[0].ValueProto, err)
	}
	if diff := cmp.Diff(anyVal, gotAny, protocmp.Transform()); diff != "" {
		t.Errorf("round-tripped Any mismatch (-want +got):\n%s", diff)
	}
}

func TestGetDescriptorSetErrors(t *testing.T) {
	dir := t.TempDir()
	startFakeServer(t, &fakeV1KVStore{}, nil)

	t.Run("nonexistent_file", func(t *testing.T) {
		if _, err := runKV(t, "get", "k", "--descriptor_set="+filepath.Join(dir, "missing.fds")); err == nil {
			t.Errorf("expected error for missing descriptor set file")
		}
	})

	t.Run("invalid_binary_file", func(t *testing.T) {
		badPath := filepath.Join(dir, "bad.fds")
		if err := os.WriteFile(badPath, []byte("not a valid protobuf"), 0o644); err != nil {
			t.Fatalf("os.WriteFile failed: %v", err)
		}
		if _, err := runKV(t, "get", "k", "--descriptor_set="+badPath); err == nil {
			t.Errorf("expected error for corrupt descriptor set file")
		}
	})

	t.Run("missing_import", func(t *testing.T) {
		incomplete := makeCustomMessageFile(
			"example/incomplete.proto",
			"example",
			"Incomplete",
			"dep",
			descriptorpb.FieldDescriptorProto_TYPE_MESSAGE,
			".example.Missing",
			"example/missing.proto",
		)
		fdsPath := writeDescriptorSetFile(t, dir, "incomplete.fds", incomplete)
		if _, err := runKV(t, "get", "k", "--descriptor_set="+fdsPath); err == nil {
			t.Errorf("expected error for descriptor set with missing import")
		}
	})

	t.Run("conflicting_definitions", func(t *testing.T) {
		v1 := makeCustomMessageFile("example/conflict.proto", "example", "Msg", "a", descriptorpb.FieldDescriptorProto_TYPE_STRING, "")
		v2 := makeCustomMessageFile("example/conflict.proto", "example", "Msg", "b", descriptorpb.FieldDescriptorProto_TYPE_INT32, "")
		fds1 := writeDescriptorSetFile(t, dir, "conflict1.fds", v1)
		fds2 := writeDescriptorSetFile(t, dir, "conflict2.fds", v2)
		if _, err := runKV(t, "get", "k", "--descriptor_set="+fds1, "--descriptor_set="+fds2); err == nil {
			t.Errorf("expected error for conflicting descriptor sets")
		}
	})
}
