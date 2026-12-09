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

package connect

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"intrinsic/testing/grpctest"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	tsgrpcpb "intrinsic/assets/instances/connect/testing/test_service_go_proto"
	tspb "intrinsic/assets/instances/connect/testing/test_service_go_proto"
	gcpb "intrinsic/assets/proto/v1/grpc_connection_go_proto"
)

type testService struct{}

func (s *testService) Test(ctx context.Context, req *tspb.TestRequest) (*tspb.TestResponse, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, fmt.Errorf("no metadata found in context")
	}

	response := &tspb.TestResponse{
		ContextMetadata: make(map[string]*tspb.TestResponse_MetadataValues),
	}
	for k, vs := range md {
		if strings.HasPrefix(k, ":") || k == "content-type" || k == "user-agent" {
			continue
		}
		response.GetContextMetadata()[k] = &tspb.TestResponse_MetadataValues{
			Values: vs,
		}
	}

	return response, nil
}

func newTestServer(t *testing.T) string {
	t.Helper()

	var s *testService
	grpcServer := grpc.NewServer()
	tsgrpcpb.RegisterTestServiceServer(grpcServer, s)
	grpcServer.RegisterService(&streamEchoServiceDesc, struct{}{})

	return grpctest.StartServerT(t, grpcServer)
}

func TestConnect(t *testing.T) {
	serverAddr := newTestServer(t)

	tests := []struct {
		desc         string
		conn         *gcpb.GrpcConnection
		dialOpts     []grpc.DialOption
		wantMetadata map[string][]string
		wantError    error
	}{
		{
			desc: "success with metadata",
			conn: &gcpb.GrpcConnection{
				Address: serverAddr,
				Metadata: []*gcpb.GrpcConnection_Metadata{
					{Key: "test_key", Value: "test_value1"},
					{Key: "test_key", Value: "test_value2"},
				},
			},
			wantMetadata: map[string][]string{
				"test_key": {"test_value1", "test_value2"},
			},
		},
		{
			desc: "success with dial options",
			conn: &gcpb.GrpcConnection{
				Address: serverAddr,
			},
			dialOpts: []grpc.DialOption{
				grpc.WithUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
					ctx = metadata.AppendToOutgoingContext(ctx, "opt_key", "opt_value")
					return invoker(ctx, method, req, reply, cc, opts...)
				}),
			},
			wantMetadata: map[string][]string{
				"opt_key": {"opt_value"},
			},
		},
		{
			desc: "success with metadata and caller unary and chained unary interceptors",
			conn: &gcpb.GrpcConnection{
				Address: serverAddr,
				Metadata: []*gcpb.GrpcConnection_Metadata{
					{Key: "test_key", Value: "test_value1"},
				},
			},
			dialOpts: []grpc.DialOption{
				grpc.WithUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
					ctx = metadata.AppendToOutgoingContext(ctx, "opt_key", "opt_value", "test_key", "overwritten_by_connect")
					return invoker(ctx, method, req, reply, cc, opts...)
				}),
				grpc.WithChainUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
					ctx = metadata.AppendToOutgoingContext(ctx, "chain_opt_key", "chain_opt_value", "test_key", "chain_overwritten_by_connect")
					return invoker(ctx, method, req, reply, cc, opts...)
				}),
			},
			wantMetadata: map[string][]string{
				"test_key":      {"test_value1"},
				"opt_key":       {"opt_value"},
				"chain_opt_key": {"chain_opt_value"},
			},
		},
		{
			desc: "success without metadata",
			conn: &gcpb.GrpcConnection{
				Address: serverAddr,
			},
		},
		{
			desc:      "nil connection",
			conn:      nil,
			wantError: errNilConnection,
		},
	}

	for _, tc := range tests {
		t.Run(tc.desc, func(t *testing.T) {
			conn, err := Connect(t.Context(), tc.conn, tc.dialOpts...)
			if diff := cmp.Diff(tc.wantError, err, cmpopts.EquateErrors()); diff != "" {
				t.Fatalf("Connect() error mismatch (-want +got):\n%s", diff)
			}
			if tc.wantError != nil {
				return
			}
			defer conn.Close()

			client := tsgrpcpb.NewTestServiceClient(conn)
			wantMetadata := tc.wantMetadata
			if wantMetadata == nil {
				wantMetadata = make(map[string][]string)
			}

			resp, err := client.Test(t.Context(), &tspb.TestRequest{})
			if err != nil {
				t.Fatalf("Test() error = %v", err)
			}
			if diff := cmp.Diff(wantMetadata, metadataMapFromResponse(resp), cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("Test() context metadata mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

var streamEchoServiceDesc = grpc.ServiceDesc{
	ServiceName: "intrinsic.assets.testing.StreamEcho",
	HandlerType: (*any)(nil),
	Streams: []grpc.StreamDesc{
		{
			StreamName: "Echo",
			Handler: func(_ any, stream grpc.ServerStream) error {
				req := &tspb.TestRequest{}
				if err := stream.RecvMsg(req); err != nil {
					return err
				}
				var svc testService
				resp, err := svc.Test(stream.Context(), req)
				if err != nil {
					return err
				}
				return stream.SendMsg(resp)
			},
			ServerStreams: true,
			ClientStreams: true,
		},
	},
	Metadata: "stream_echo.proto",
}

func metadataMapFromResponse(resp *tspb.TestResponse) map[string][]string {
	got := make(map[string][]string)
	for k, v := range resp.GetContextMetadata() {
		got[k] = v.GetValues()
	}
	return got
}

func callEchoStream(ctx context.Context, t *testing.T, conn *grpc.ClientConn) map[string][]string {
	t.Helper()
	stream, err := conn.NewStream(
		ctx,
		&streamEchoServiceDesc.Streams[0],
		"/intrinsic.assets.testing.StreamEcho/Echo",
	)
	if err != nil {
		t.Fatalf("NewStream() error = %v", err)
	}
	if err := stream.SendMsg(&tspb.TestRequest{}); err != nil {
		t.Fatalf("SendMsg() error = %v", err)
	}
	if err := stream.CloseSend(); err != nil {
		t.Fatalf("CloseSend() error = %v", err)
	}
	streamResp := &tspb.TestResponse{}
	if err := stream.RecvMsg(streamResp); err != nil {
		t.Fatalf("RecvMsg() error = %v", err)
	}
	return metadataMapFromResponse(streamResp)
}

func TestConnectMetadataBehavior(t *testing.T) {
	serverAddr := newTestServer(t)

	t.Run("in_place_mutation_of_grpc_connection_does_not_alter_headers", func(t *testing.T) {
		connProto := &gcpb.GrpcConnection{
			Address: serverAddr,
			Metadata: []*gcpb.GrpcConnection_Metadata{
				{Key: "x-resource-instance-name", Value: "camera_1"},
				{Key: "multi_key", Value: "v1"},
				{Key: "multi_key", Value: "v2"},
			},
		}
		conn, err := Connect(t.Context(), connProto)
		if err != nil {
			t.Fatalf("Connect() error = %v", err)
		}
		defer conn.Close()

		connProto.Metadata[0].Value = "mutated_camera"
		connProto.Metadata = append(connProto.Metadata, &gcpb.GrpcConnection_Metadata{
			Key:   "extra_key",
			Value: "extra_value",
		})

		client := tsgrpcpb.NewTestServiceClient(conn)
		resp, err := client.Test(t.Context(), &tspb.TestRequest{})
		if err != nil {
			t.Fatalf("Test() error = %v", err)
		}
		wantHeaders := map[string][]string{
			"x-resource-instance-name": {"camera_1"},
			"multi_key":                {"v1", "v2"},
		}
		if diff := cmp.Diff(wantHeaders, metadataMapFromResponse(resp)); diff != "" {
			t.Errorf("Test() metadata mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("unary_rpc_merges_unrelated_metadata_and_overwrites_colliding_keys", func(t *testing.T) {
		conn, err := Connect(t.Context(), &gcpb.GrpcConnection{
			Address: serverAddr,
			Metadata: []*gcpb.GrpcConnection_Metadata{
				{Key: "x-resource-instance-name", Value: "camera_1"},
				{Key: "multi_key", Value: "v1"},
				{Key: "multi_key", Value: "v2"},
			},
		})
		if err != nil {
			t.Fatalf("Connect() error = %v", err)
		}
		defer conn.Close()

		collidingCtx := metadata.AppendToOutgoingContext(
			t.Context(),
			"x-resource-instance-name", "stale_instance",
			"caller-key", "caller-value",
		)
		client := tsgrpcpb.NewTestServiceClient(conn)
		resp, err := client.Test(collidingCtx, &tspb.TestRequest{})
		if err != nil {
			t.Fatalf("Test(collidingCtx) error = %v", err)
		}
		wantMergedHeaders := map[string][]string{
			"x-resource-instance-name": {"camera_1"},
			"multi_key":                {"v1", "v2"},
			"caller-key":               {"caller-value"},
		}
		if diff := cmp.Diff(wantMergedHeaders, metadataMapFromResponse(resp)); diff != "" {
			t.Errorf("Test(collidingCtx) metadata mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("streaming_rpc_with_fresh_context_injects_metadata", func(t *testing.T) {
		conn, err := Connect(t.Context(), &gcpb.GrpcConnection{
			Address: serverAddr,
			Metadata: []*gcpb.GrpcConnection_Metadata{
				{Key: "x-resource-instance-name", Value: "camera_1"},
				{Key: "multi_key", Value: "v1"},
				{Key: "multi_key", Value: "v2"},
			},
		})
		if err != nil {
			t.Fatalf("Connect() error = %v", err)
		}
		defer conn.Close()

		wantHeaders := map[string][]string{
			"x-resource-instance-name": {"camera_1"},
			"multi_key":                {"v1", "v2"},
		}
		if diff := cmp.Diff(wantHeaders, callEchoStream(t.Context(), t, conn)); diff != "" {
			t.Errorf("Echo(fresh context) metadata mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("streaming_rpc_with_empty_metadata", func(t *testing.T) {
		emptyConn, err := Connect(t.Context(), &gcpb.GrpcConnection{Address: serverAddr})
		if err != nil {
			t.Fatalf("Connect(empty metadata) error = %v", err)
		}
		defer emptyConn.Close()

		if diff := cmp.Diff(map[string][]string{}, callEchoStream(t.Context(), t, emptyConn), cmpopts.EquateEmpty()); diff != "" {
			t.Errorf("Echo(empty metadata) mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("streaming_rpc_merges_metadata_and_chains_caller_stream_interceptors", func(t *testing.T) {
		conn, err := Connect(
			t.Context(),
			&gcpb.GrpcConnection{
				Address: serverAddr,
				Metadata: []*gcpb.GrpcConnection_Metadata{
					{Key: "x-resource-instance-name", Value: "camera_1"},
					{Key: "multi_key", Value: "v1"},
					{Key: "multi_key", Value: "v2"},
				},
			},
			grpc.WithStreamInterceptor(func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
				ctx = metadata.AppendToOutgoingContext(ctx, "stream-opt-key", "stream-opt-val", "x-resource-instance-name", "overwritten_by_connect")
				return streamer(ctx, desc, cc, method, opts...)
			}),
			grpc.WithChainStreamInterceptor(func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
				ctx = metadata.AppendToOutgoingContext(ctx, "chain-stream-opt-key", "chain-stream-opt-val", "x-resource-instance-name", "chain_overwritten_by_connect")
				return streamer(ctx, desc, cc, method, opts...)
			}),
		)
		if err != nil {
			t.Fatalf("Connect() error = %v", err)
		}
		defer conn.Close()

		streamCtx := metadata.AppendToOutgoingContext(
			t.Context(),
			"x-resource-instance-name", "stale_stream_instance",
			"stream-caller-key", "stream-caller-val",
		)
		wantStreamHeaders := map[string][]string{
			"x-resource-instance-name": {"camera_1"},
			"multi_key":                {"v1", "v2"},
			"stream-caller-key":        {"stream-caller-val"},
			"stream-opt-key":           {"stream-opt-val"},
			"chain-stream-opt-key":     {"chain-stream-opt-val"},
		}
		if diff := cmp.Diff(wantStreamHeaders, callEchoStream(streamCtx, t, conn)); diff != "" {
			t.Errorf("Echo() (stream) metadata mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestFormatHeaderForLog(t *testing.T) {
	tests := []struct {
		key   string
		value string
		want  string
	}{
		{
			key:   "x-resource-instance-name",
			value: "camera_1",
			want:  `"x-resource-instance-name"="camera_1"`,
		},
		{
			key:   "  X-Resource-Instance-Name ",
			value: "camera_1",
			want:  `"  X-Resource-Instance-Name "="camera_1"`,
		},
		{
			key:   "authorization",
			value: "Bearer secret",
			want:  `"authorization"=<redacted>`,
		},
		{
			key:   "x-custom-auth",
			value: "custom-secret",
			want:  `"x-custom-auth"=<redacted>`,
		},
	}

	for _, tc := range tests {
		if got := formatHeaderForLog(tc.key, tc.value); got != tc.want {
			t.Errorf("formatHeaderForLog(%q, %q) = %q, want %q", tc.key, tc.value, got, tc.want)
		}
	}
}
