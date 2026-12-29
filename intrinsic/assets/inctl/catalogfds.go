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

// Package catalogfds fetches file descriptor sets for catalog assets.
package catalogfds

import (
	"context"
	"fmt"

	"intrinsic/assets/idutils"

	idpb "intrinsic/assets/proto/id_go_proto"
	iagrpcpb "intrinsic/assets/proto/installed_assets_go_proto"
	iapb "intrinsic/assets/proto/installed_assets_go_proto"
	viewpb "intrinsic/assets/proto/view_go_proto"

	descriptorpb "google.golang.org/protobuf/types/descriptorpb"
)

// Provider provides the file descriptor sets of catalog assets.
type Provider interface {
	// FileDescriptorSets returns the file descriptor sets of the catalog assets
	// ids, by asset ID ("pkg.name"). Assets without a file descriptor set have
	// a nil entry; assets that the provider does not know have no entry.
	FileDescriptorSets(ctx context.Context, ids []*idpb.Id) (map[string]*descriptorpb.FileDescriptorSet, error)
}

// installedAssetsProvider provides the file descriptor sets of the catalog
// assets that are installed in a solution.
type installedAssetsProvider struct {
	client iagrpcpb.InstalledAssetsClient
}

// NewInstalledAssetsProvider returns a Provider backed by client.
func NewInstalledAssetsProvider(client iagrpcpb.InstalledAssetsClient) Provider {
	return &installedAssetsProvider{client: client}
}

// FileDescriptorSets implements Provider.
func (p *installedAssetsProvider) FileDescriptorSets(ctx context.Context, ids []*idpb.Id) (map[string]*descriptorpb.FileDescriptorSet, error) {
	if len(ids) == 0 {
		return map[string]*descriptorpb.FileDescriptorSet{}, nil
	}
	resp, err := p.client.BatchGetInstalledAssets(ctx, &iapb.BatchGetInstalledAssetsRequest{
		Ids:  ids,
		View: viewpb.AssetViewType_ASSET_VIEW_TYPE_ALL_METADATA,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to batch get installed assets: %w", err)
	}

	fdsByID := make(map[string]*descriptorpb.FileDescriptorSet, len(resp.GetInstalledAssets()))
	fromIDProto := make(map[string]bool, len(resp.GetInstalledAssets()))
	for _, ia := range resp.GetInstalledAssets() {
		if ia == nil {
			continue
		}
		if idProto := ia.GetMetadata().GetIdVersion().GetId(); idProto != nil {
			parsed, err := idutils.IDFromProto(idProto)
			if err != nil {
				continue
			}
			fdsByID[parsed] = ia.GetMetadata().GetFileDescriptorSet()
			fromIDProto[parsed] = true
			continue
		}
		iaID := ia.GetName()
		if err := idutils.ValidateID(iaID); err != nil {
			continue
		}
		if fromIDProto[iaID] {
			continue
		}
		fdsByID[iaID] = ia.GetMetadata().GetFileDescriptorSet()
	}
	return fdsByID, nil
}
