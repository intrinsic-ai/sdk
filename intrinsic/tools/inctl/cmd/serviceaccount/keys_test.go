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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"intrinsic/tools/inctl/cmd/serviceaccount/credential"
	"intrinsic/tools/inctl/util/orgutil"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/testing/protocmp"

	rmpb "intrinsic/kubernetes/accounts/service/api/resourcemanager/v1/resourcemanager_go_proto"

	tpb "google.golang.org/protobuf/types/known/timestamppb"
)

func TestDeleteKeyByID(t *testing.T) {
	fake := &fakeClient{}
	cmd, out, _ := setUp(t, fake)
	flagID = testSAID
	flagKeyID = "key-1"
	flagYes = true

	if err := deleteKeyCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("delete-key failed: %v", err)
	}

	want := []*rmpb.DeleteServiceAccountKeyRequest{{Name: testSAName + "/keys/key-1"}}
	if diff := cmp.Diff(want, fake.deleteKeyReqs, protocmp.Transform()); diff != "" {
		t.Errorf("DeleteServiceAccountKey requests diff (-want +got):\n%s", diff)
	}
	if !strings.Contains(out.String(), "Deleted key key-1 of service account "+testSAID) {
		t.Errorf("delete-key output = %q, want confirmation", out.String())
	}
}

// newTestPublicKey returns a new PEM-encoded public key.
func newTestPublicKey(t *testing.T) string {
	t.Helper()
	key, err := credential.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pubPEM, err := credential.EncodePublicKey(key.Public())
	if err != nil {
		t.Fatal(err)
	}
	return pubPEM
}

// writeMetadata writes a metadata file and returns its path.
func writeMetadata(t *testing.T, accountsDomain, publicKeyPEM string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "serviceaccount.json")
	if err := credential.WriteMetadata(path, credential.NewMetadata(accountsDomain, testSAID, publicKeyPEM)); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDeleteKeyByMetadata(t *testing.T) {
	pub := newTestPublicKey(t)
	otherPub := newTestPublicKey(t)
	fake := &fakeClient{
		listResps: []*rmpb.ListServiceAccountsResponse{
			{
				ServiceAccounts: []*rmpb.ServiceAccount{{Name: "organizations/exampleorg/serviceAccounts/sa-cq0b3a7mfbpds9u4h0e0"}},
				NextPageToken:   "next",
			},
			{
				ServiceAccounts: []*rmpb.ServiceAccount{{
					Name: testSAName,
					Keys: []*rmpb.ServiceAccountKey{
						{KeyId: "key-1", PublicKey: otherPub},
						{KeyId: "key-bad", PublicKey: "not a key"},
						// The key matches although the PEM is formatted differently.
						{KeyId: "key-2", PublicKey: "\n" + pub, CreateTime: tpb.New(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))},
					},
				}},
			},
		},
	}
	cmd, _, errOut := setUp(t, fake)
	flagMetadata = writeMetadata(t, "accounts-dev.intrinsic.ai", pub)
	cmd.SetIn(strings.NewReader("yes\n"))

	if err := deleteKeyCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("delete-key failed: %v", err)
	}

	wantList := []*rmpb.ListServiceAccountsRequest{
		{Parent: "organizations/exampleorg"},
		{Parent: "organizations/exampleorg", PageToken: "next"},
	}
	if diff := cmp.Diff(wantList, fake.listReqs, protocmp.Transform()); diff != "" {
		t.Errorf("ListServiceAccounts requests diff (-want +got):\n%s", diff)
	}
	want := []*rmpb.DeleteServiceAccountKeyRequest{{Name: testSAName + "/keys/key-2"}}
	if diff := cmp.Diff(want, fake.deleteKeyReqs, protocmp.Transform()); diff != "" {
		t.Errorf("DeleteServiceAccountKey requests diff (-want +got):\n%s", diff)
	}
	// The prompt shows which key was found.
	if !strings.Contains(errOut.String(), `"key-2" (created 2026-11-02)`) {
		t.Errorf("delete-key prompt = %q, want it to contain the key ID and creation date", errOut.String())
	}
}

func TestDeleteKeyByMetadataNotFound(t *testing.T) {
	pub := newTestPublicKey(t)
	otherPub := newTestPublicKey(t)
	for _, tc := range []struct {
		name    string
		sas     []*rmpb.ServiceAccount
		wantErr string
	}{
		{
			name:    "key not found",
			sas:     []*rmpb.ServiceAccount{{Name: testSAName, Keys: []*rmpb.ServiceAccountKey{{KeyId: "key-1", PublicKey: otherPub}}}},
			wantErr: "is not a key of service account " + testSAID,
		},
		{
			name:    "service account not found",
			sas:     []*rmpb.ServiceAccount{{Name: "organizations/exampleorg/serviceAccounts/sa-cq0b3a7mfbpds9u4h0e0"}},
			wantErr: "service account " + testSAID + " not found",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeClient{listResps: []*rmpb.ListServiceAccountsResponse{{ServiceAccounts: tc.sas}}}
			cmd, _, _ := setUp(t, fake)
			flagMetadata = writeMetadata(t, "accounts-dev.intrinsic.ai", pub)
			flagYes = true

			err := deleteKeyCmd.RunE(cmd, nil)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("delete-key = %v, want error containing %q", err, tc.wantErr)
			}
			if len(fake.deleteKeyReqs) != 0 {
				t.Errorf("delete-key called DeleteServiceAccountKey")
			}
		})
	}
}

func TestDeleteKeyPromptShowsServiceAccount(t *testing.T) {
	fake := &fakeClient{}
	cmd, _, errOut := setUp(t, fake)
	flagID = testSAID
	flagKeyID = "key-1"
	cmd.SetIn(strings.NewReader("yes\n"))

	if err := deleteKeyCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("delete-key failed: %v", err)
	}
	if !strings.Contains(errOut.String(), testSAID) {
		t.Errorf("delete-key prompt = %q, want it to contain the service account ID", errOut.String())
	}
}

func TestDeleteKeyErrors(t *testing.T) {
	pub := newTestPublicKey(t)
	valid := writeMetadata(t, "accounts-dev.intrinsic.ai", pub)
	otherEnv := writeMetadata(t, "accounts.intrinsic.ai", pub)
	invalid := filepath.Join(t.TempDir(), "invalid.json")
	if err := os.WriteFile(invalid, []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	// A credential file isn't accepted as a metadata file.
	credPath := filepath.Join(t.TempDir(), "credential.json")
	if err := credential.Write(credPath, credential.New("accounts-dev.intrinsic.ai", testSAID, "")); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name                    string
		id, keyID, metadataPath string
		noOrg                   bool
		wantErr                 string
	}{
		{name: "nothing", wantErr: "required"},
		{name: "id without key-id", id: testSAID, wantErr: "required"},
		{name: "key-id without id", keyID: "key-1", wantErr: "required"},
		{name: "key-id with slash", id: testSAID, keyID: "key-1/foo", wantErr: "invalid --key-id"},
		{name: "metadata and id", id: testSAID, metadataPath: valid, wantErr: "can't be combined"},
		{name: "metadata and key-id", keyID: "key-1", metadataPath: valid, wantErr: "can't be combined"},
		{name: "metadata without org", metadataPath: valid, noOrg: true, wantErr: "--org"},
		{name: "metadata of another environment", metadataPath: otherEnv, wantErr: "use --env"},
		{name: "invalid metadata", metadataPath: invalid, wantErr: "--org, --id and --key-id"},
		{name: "credential file", metadataPath: credPath, wantErr: "intrinsic_service_account_metadata"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeClient{}
			cmd, _, _ := setUp(t, fake)
			if tc.noOrg {
				vipr.Set(orgutil.KeyOrganization, "")
			}
			flagID = tc.id
			flagKeyID = tc.keyID
			flagMetadata = tc.metadataPath
			flagYes = true

			err := deleteKeyCmd.RunE(cmd, nil)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("delete-key = %v, want error containing %q", err, tc.wantErr)
			}
			if len(fake.listReqs) != 0 || len(fake.deleteKeyReqs) != 0 {
				t.Errorf("delete-key called the server")
			}
		})
	}
}
