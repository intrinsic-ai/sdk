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

package catalogfds

import (
	"context"
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/testing/protocmp"

	idpb "intrinsic/assets/proto/id_go_proto"
	iagrpcpb "intrinsic/assets/proto/installed_assets_go_proto"
	iapb "intrinsic/assets/proto/installed_assets_go_proto"
	metadatapb "intrinsic/assets/proto/metadata_go_proto"
	viewpb "intrinsic/assets/proto/view_go_proto"

	descriptorpb "google.golang.org/protobuf/types/descriptorpb"
)

type fakeInstalledAssetsClient struct {
	iagrpcpb.InstalledAssetsClient
	resp   *iapb.BatchGetInstalledAssetsResponse
	err    error
	gotReq *iapb.BatchGetInstalledAssetsRequest
}

func (c *fakeInstalledAssetsClient) BatchGetInstalledAssets(_ context.Context, in *iapb.BatchGetInstalledAssetsRequest, _ ...grpc.CallOption) (*iapb.BatchGetInstalledAssetsResponse, error) {
	c.gotReq = in
	return c.resp, c.err
}

func TestInstalledAssetsProviderFileDescriptorSets(t *testing.T) {
	calcID := &idpb.Id{Package: "ai.intrinsic", Name: "calculator_service"}
	sayID := &idpb.Id{Package: "ai.intrinsic", Name: "say"}
	calcFDS := &descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{{Name: new("calc.proto")}},
	}
	rpcErr := errors.New("rpc failed")

	tests := []struct {
		name      string
		ids       []*idpb.Id
		resp      *iapb.BatchGetInstalledAssetsResponse
		rpcErr    error
		want      map[string]*descriptorpb.FileDescriptorSet
		wantErr   error
		wantNoRPC bool
	}{
		{
			name: "id_proto_and_fallback_name",
			ids:  []*idpb.Id{calcID, sayID},
			resp: &iapb.BatchGetInstalledAssetsResponse{
				InstalledAssets: []*iapb.InstalledAsset{
					{
						Name: "fallback-name",
						Metadata: &metadatapb.Metadata{
							IdVersion:         &idpb.IdVersion{Id: calcID},
							FileDescriptorSet: calcFDS,
						},
					},
					{
						Name: "ai.intrinsic.say",
					},
				},
			},
			want: map[string]*descriptorpb.FileDescriptorSet{
				"ai.intrinsic.calculator_service": calcFDS,
				"ai.intrinsic.say":                nil,
			},
		},
		{
			name:    "rpc_error",
			ids:     []*idpb.Id{sayID},
			rpcErr:  rpcErr,
			wantErr: rpcErr,
		},
		{
			name:      "empty_ids_skips_rpc",
			ids:       nil,
			want:      map[string]*descriptorpb.FileDescriptorSet{},
			wantNoRPC: true,
		},
		{
			name: "skips_nil_invalid_and_fallback_clobber",
			ids:  []*idpb.Id{calcID},
			resp: &iapb.BatchGetInstalledAssetsResponse{
				InstalledAssets: []*iapb.InstalledAsset{
					nil,
					{
						Name: "bad-fallback",
						Metadata: &metadatapb.Metadata{
							IdVersion: &idpb.IdVersion{Id: &idpb.Id{Package: "bad package", Name: "x"}},
						},
					},
					{
						Name: "not a valid id",
					},
					{
						Name: "ai.intrinsic.calculator_service",
						Metadata: &metadatapb.Metadata{
							IdVersion:         &idpb.IdVersion{Id: calcID},
							FileDescriptorSet: calcFDS,
						},
					},
					{
						Name: "ai.intrinsic.calculator_service",
					},
				},
			},
			want: map[string]*descriptorpb.FileDescriptorSet{
				"ai.intrinsic.calculator_service": calcFDS,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeInstalledAssetsClient{resp: tc.resp, err: tc.rpcErr}
			got, err := NewInstalledAssetsProvider(client).FileDescriptorSets(t.Context(), tc.ids)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("FileDescriptorSets() error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("FileDescriptorSets() unexpected error: %v", err)
			}
			if tc.wantNoRPC {
				if client.gotReq != nil {
					t.Errorf("expected no RPC for empty ids, got %v", client.gotReq)
				}
			} else {
				if client.gotReq.GetView() != viewpb.AssetViewType_ASSET_VIEW_TYPE_ALL_METADATA {
					t.Errorf("request view = %v, want %v", client.gotReq.GetView(), viewpb.AssetViewType_ASSET_VIEW_TYPE_ALL_METADATA)
				}
				if diff := cmp.Diff(tc.ids, client.gotReq.GetIds(), protocmp.Transform()); diff != "" {
					t.Errorf("request ids mismatch (-want +got):\n%s", diff)
				}
			}
			if got == nil {
				t.Fatalf("FileDescriptorSets() returned nil map, want non-nil")
			}
			if diff := cmp.Diff(tc.want, got, protocmp.Transform()); diff != "" {
				t.Errorf("FileDescriptorSets() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
