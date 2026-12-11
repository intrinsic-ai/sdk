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

package serviceaccount

import (
	"bytes"
	"context"
	"testing"

	"intrinsic/tools/inctl/util/accounts/accounts"
	"intrinsic/tools/inctl/util/orgutil"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/emptypb"

	rmpb "intrinsic/kubernetes/accounts/service/api/resourcemanager/v1/resourcemanager_go_proto"

	lropb "cloud.google.com/go/longrunning/autogen/longrunningpb"
	statuspb "google.golang.org/genproto/googleapis/rpc/status"
)

const (
	testOrg    = "exampleorg"
	testSAID   = "sa-9m4e2mr0ui3e8a215n4g"
	testSAName = "organizations/exampleorg/serviceAccounts/" + testSAID
	testEmail  = testSAID + "@serviceaccounts.intrinsic.equipment"
)

// fakeClient is a fake ResourceManagerService client. Methods that aren't
// overridden panic.
type fakeClient struct {
	accounts.ResourceManagerV1Client

	createReqs    []*rmpb.CreateServiceAccountRequest
	createErr     error
	createKeyReqs []*rmpb.CreateServiceAccountKeyRequest
	createKeyErr  error
	listReqs      []*rmpb.ListServiceAccountsRequest
	listResps     []*rmpb.ListServiceAccountsResponse
	deleteReqs    []*rmpb.DeleteServiceAccountRequest
	deleteOpErr   *statuspb.Status
	updateReqs    []*rmpb.UpdateServiceAccountRequest
	deleteKeyReqs []*rmpb.DeleteServiceAccountKeyRequest
}

func (f *fakeClient) DeleteServiceAccountKey(ctx context.Context, req *rmpb.DeleteServiceAccountKeyRequest, opts ...grpc.CallOption) (*emptypb.Empty, error) {
	f.deleteKeyReqs = append(f.deleteKeyReqs, req)
	return &emptypb.Empty{}, nil
}

func (f *fakeClient) DeleteServiceAccount(ctx context.Context, req *rmpb.DeleteServiceAccountRequest, opts ...grpc.CallOption) (*lropb.Operation, error) {
	f.deleteReqs = append(f.deleteReqs, req)
	op := &lropb.Operation{Name: "operations/delete", Done: true}
	if f.deleteOpErr != nil {
		op.Result = &lropb.Operation_Error{Error: f.deleteOpErr}
	}
	return op, nil
}

func (f *fakeClient) UpdateServiceAccount(ctx context.Context, req *rmpb.UpdateServiceAccountRequest, opts ...grpc.CallOption) (*rmpb.ServiceAccount, error) {
	f.updateReqs = append(f.updateReqs, req)
	return req.GetServiceAccount(), nil
}

func (f *fakeClient) CreateServiceAccount(ctx context.Context, req *rmpb.CreateServiceAccountRequest, opts ...grpc.CallOption) (*rmpb.ServiceAccount, error) {
	f.createReqs = append(f.createReqs, req)
	if f.createErr != nil {
		return nil, f.createErr
	}
	id := req.GetServiceAccountId()
	return &rmpb.ServiceAccount{
		Name:        req.GetParent() + "/serviceAccounts/" + id,
		Email:       id + "@serviceaccounts.intrinsic.equipment",
		DisplayName: req.GetServiceAccount().GetDisplayName(),
	}, nil
}

func (f *fakeClient) CreateServiceAccountKey(ctx context.Context, req *rmpb.CreateServiceAccountKeyRequest, opts ...grpc.CallOption) (*rmpb.ServiceAccountKey, error) {
	f.createKeyReqs = append(f.createKeyReqs, req)
	if f.createKeyErr != nil {
		return nil, f.createKeyErr
	}
	return &rmpb.ServiceAccountKey{
		Name:      req.GetParent() + "/keys/key-1",
		KeyId:     "key-1",
		PublicKey: req.GetKey().GetPublicKey(),
	}, nil
}

func (f *fakeClient) ListServiceAccounts(ctx context.Context, req *rmpb.ListServiceAccountsRequest, opts ...grpc.CallOption) (*rmpb.ListServiceAccountsResponse, error) {
	f.listReqs = append(f.listReqs, req)
	resp := f.listResps[0]
	f.listResps = f.listResps[1:]
	return resp, nil
}

// setUp installs a fake client and resets the flags. It returns a command
// whose stdout and stderr go to the returned buffers.
func setUp(t *testing.T, fake *fakeClient) (cmd *cobra.Command, stdout, stderr *bytes.Buffer) {
	t.Helper()
	oldNewClient := accounts.NewResourceManagerV1Client
	oldDomain := accounts.AccountsDomain
	oldVipr := vipr
	t.Cleanup(func() {
		accounts.NewResourceManagerV1Client = oldNewClient
		accounts.AccountsDomain = oldDomain
		vipr = oldVipr
	})
	accounts.NewResourceManagerV1Client = func(context.Context, *viper.Viper) (accounts.ResourceManagerV1Client, error) {
		return fake, nil
	}
	accounts.AccountsDomain = func(*viper.Viper) (string, error) {
		return "accounts-dev.intrinsic.ai", nil
	}
	vipr = viper.New()
	vipr.Set(orgutil.KeyOrganization, testOrg)
	flagDebugRequests = false
	flagDisplayName = ""
	flagCredential = ""
	flagMetadata = ""
	flagPublicKey = ""
	flagID = ""
	flagKeyID = ""
	flagYes = false

	cmd = &cobra.Command{}
	cmd.SetContext(context.Background())
	stdout = &bytes.Buffer{}
	stderr = &bytes.Buffer{}
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	return cmd, stdout, stderr
}

func TestServiceAccountName(t *testing.T) {
	tests := []struct {
		id      string
		want    string
		wantErr bool
	}{
		{id: testSAID, want: testSAName},
		{id: testEmail, wantErr: true},
		{id: testSAName, want: testSAName},
		{id: "organizations/otherorg/serviceAccounts/" + testSAID, wantErr: true},
		{id: testSAName + "/keys/k1", wantErr: true},
		{id: "organizations/exampleorg/serviceAccounts/", wantErr: true},
		{id: testSAID + "@example.com", wantErr: true},
		{id: "user@example.com", wantErr: true},
		{id: "sa-123", wantErr: true},
		{id: testSAID + "/keys/k", wantErr: true},
		{id: "", wantErr: true},
	}
	for _, tc := range tests {
		got, err := serviceAccountName(testOrg, tc.id)
		if tc.wantErr {
			if err == nil {
				t.Errorf("serviceAccountName(%q) = %q, want error", tc.id, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("serviceAccountName(%q) = %q, %v, want %q", tc.id, got, err, tc.want)
		}
	}
}
