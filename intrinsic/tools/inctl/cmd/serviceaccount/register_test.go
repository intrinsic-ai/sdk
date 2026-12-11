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
	"path/filepath"
	"strings"
	"testing"

	"intrinsic/tools/inctl/cmd/serviceaccount/credential"
	"intrinsic/tools/inctl/util/orgutil"

	"github.com/google/go-cmp/cmp"
	"github.com/spf13/viper"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/testing/protocmp"

	rmpb "intrinsic/kubernetes/accounts/service/api/resourcemanager/v1/resourcemanager_go_proto"
)

// writeTestMetadata writes a metadata file for testSAID and sets --metadata to
// it. It returns the public key.
func writeTestMetadata(t *testing.T, accountsDomain string) string {
	t.Helper()
	key, err := credential.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pubPEM, err := credential.EncodePublicKey(key.Public())
	if err != nil {
		t.Fatal(err)
	}
	flagMetadata = filepath.Join(t.TempDir(), "serviceaccount.json")
	if err := credential.WriteMetadata(flagMetadata, credential.NewMetadata(accountsDomain, testSAID, pubPEM)); err != nil {
		t.Fatal(err)
	}
	return pubPEM
}

func TestRegister(t *testing.T) {
	fake := &fakeClient{}
	cmd, out, errOut := setUp(t, fake)
	pubPEM := writeTestMetadata(t, "accounts-dev.intrinsic.ai")
	flagDisplayName = "Line 1"

	if err := registerCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("register failed: %v", err)
	}

	wantCreate := []*rmpb.CreateServiceAccountRequest{{
		Parent:           "organizations/exampleorg",
		ServiceAccountId: testSAID,
		ServiceAccount: &rmpb.ServiceAccount{
			DisplayName: "Line 1",
		},
	}}
	if diff := cmp.Diff(wantCreate, fake.createReqs, protocmp.Transform()); diff != "" {
		t.Errorf("CreateServiceAccount requests diff (-want +got):\n%s", diff)
	}
	wantKey := []*rmpb.CreateServiceAccountKeyRequest{{
		Parent: testSAName,
		Key:    &rmpb.ServiceAccountKey{PublicKey: pubPEM},
	}}
	if diff := cmp.Diff(wantKey, fake.createKeyReqs, protocmp.Transform()); diff != "" {
		t.Errorf("CreateServiceAccountKey requests diff (-want +got):\n%s", diff)
	}
	for _, want := range []string{
		"Created service account " + testSAID,
		"in organization exampleorg with key key-1",
		"has no access yet",
		"inctl organization role-bindings grant --org=exampleorg --role=clusterUser --email=" + testEmail,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("register output = %q, want it to contain %q", out.String(), want)
		}
	}
	if strings.Contains(errOut.String(), "--display-name") {
		t.Errorf("register stderr = %q, want no note about --display-name for a new service account", errOut.String())
	}
}

func TestRegisterWithoutDisplayName(t *testing.T) {
	fake := &fakeClient{}
	cmd, _, _ := setUp(t, fake)
	writeTestMetadata(t, "accounts-dev.intrinsic.ai")

	if err := registerCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("register failed: %v", err)
	}

	// The server defaults the display name to the ID.
	if got := fake.createReqs[0].GetServiceAccount().GetDisplayName(); got != "" {
		t.Errorf("CreateServiceAccount display name = %q, want empty", got)
	}
}

func TestRegisterUsesOrgFlag(t *testing.T) {
	fake := &fakeClient{}
	cmd, out, _ := setUp(t, fake)
	vipr.Set(orgutil.KeyOrganization, "otherorg")
	writeTestMetadata(t, "accounts-dev.intrinsic.ai")

	if err := registerCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("register failed: %v", err)
	}

	if got := fake.createReqs[0].GetParent(); got != "organizations/otherorg" {
		t.Errorf("CreateServiceAccount parent = %q, want organizations/otherorg", got)
	}
	if got := fake.createKeyReqs[0].GetParent(); got != "organizations/otherorg/serviceAccounts/"+testSAID {
		t.Errorf("CreateServiceAccountKey parent = %q, want the service account in otherorg", got)
	}
	if !strings.Contains(out.String(), "--org=otherorg") {
		t.Errorf("register output = %q, want the grant command for otherorg", out.String())
	}
}

func TestRegisterRequiresOrg(t *testing.T) {
	fake := &fakeClient{}
	cmd, _, _ := setUp(t, fake)
	vipr = viper.New()
	writeTestMetadata(t, "accounts-dev.intrinsic.ai")

	if err := registerCmd.RunE(cmd, nil); err == nil || !strings.Contains(err.Error(), "--org") {
		t.Errorf("register without --org = %v, want error about --org", err)
	}
	if len(fake.createReqs) != 0 {
		t.Errorf("register called CreateServiceAccount: %v", fake.createReqs)
	}
}

// existingSAEmail is the email that the fake server returns for the existing
// service account. It differs from testEmail to check that register uses the
// email from the server rather than deriving it from the ID.
const existingSAEmail = "existing@serviceaccounts.example.com"

// existingSA returns list responses that contain the existing service account
// testSAName, after another service account.
func existingSA() []*rmpb.ListServiceAccountsResponse {
	return []*rmpb.ListServiceAccountsResponse{
		{
			ServiceAccounts: []*rmpb.ServiceAccount{{Name: "organizations/exampleorg/serviceAccounts/sa-cq0b3a7mfbpds9u4h0e0"}},
			NextPageToken:   "next",
		},
		{ServiceAccounts: []*rmpb.ServiceAccount{{Name: testSAName, Email: existingSAEmail}}},
	}
}

func TestRegisterExistingServiceAccountAddsKey(t *testing.T) {
	fake := &fakeClient{createErr: status.Error(codes.AlreadyExists, "exists"), listResps: existingSA()}
	cmd, out, errOut := setUp(t, fake)
	pubPEM := writeTestMetadata(t, "accounts-dev.intrinsic.ai")
	flagDisplayName = "Line 1"

	if err := registerCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("register failed: %v", err)
	}

	wantKey := []*rmpb.CreateServiceAccountKeyRequest{{
		Parent: testSAName,
		Key:    &rmpb.ServiceAccountKey{PublicKey: pubPEM},
	}}
	if diff := cmp.Diff(wantKey, fake.createKeyReqs, protocmp.Transform()); diff != "" {
		t.Errorf("CreateServiceAccountKey requests diff (-want +got):\n%s", diff)
	}
	for _, want := range []string{
		"Added key key-1 to the existing service account " + testSAID + " (" + existingSAEmail + ")",
		"--email=" + existingSAEmail,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("register output = %q, want it to contain %q", out.String(), want)
		}
	}
	// --display-name only applies to new service accounts, so say that it was
	// ignored.
	if !strings.Contains(errOut.String(), "inctl service-account rename") {
		t.Errorf("register stderr = %q, want a note pointing to rename", errOut.String())
	}
}

func TestRegisterAgain(t *testing.T) {
	fake := &fakeClient{
		createErr:    status.Error(codes.AlreadyExists, "exists"),
		createKeyErr: status.Error(codes.AlreadyExists, "already has this key"),
		listResps:    existingSA(),
	}
	cmd, out, _ := setUp(t, fake)
	writeTestMetadata(t, "accounts-dev.intrinsic.ai")

	if err := registerCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("register failed: %v", err)
	}

	for _, want := range []string{
		"The key is already registered to service account " + testSAID,
		"--email=" + existingSAEmail,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("register output = %q, want it to contain %q", out.String(), want)
		}
	}
}

func TestRegisterExistingServiceAccountInAnotherOrg(t *testing.T) {
	fake := &fakeClient{
		createErr: status.Error(codes.AlreadyExists, "exists"),
		listResps: []*rmpb.ListServiceAccountsResponse{{}},
	}
	cmd, _, _ := setUp(t, fake)
	writeTestMetadata(t, "accounts-dev.intrinsic.ai")

	err := registerCmd.RunE(cmd, nil)
	if err == nil || !strings.Contains(err.Error(), "create-key' again") {
		t.Errorf("register = %v, want error suggesting to run create-key again", err)
	}
	if len(fake.createKeyReqs) != 0 {
		t.Errorf("register called CreateServiceAccountKey: %v", fake.createKeyReqs)
	}
}

func TestRegisterExistingServiceAccountKeyFails(t *testing.T) {
	fake := &fakeClient{
		createErr:    status.Error(codes.AlreadyExists, "exists"),
		createKeyErr: status.Error(codes.ResourceExhausted, "too many keys"),
		listResps:    existingSA(),
	}
	cmd, _, _ := setUp(t, fake)
	writeTestMetadata(t, "accounts-dev.intrinsic.ai")

	err := registerCmd.RunE(cmd, nil)
	if err == nil || !strings.Contains(err.Error(), "too many keys") {
		t.Errorf("register = %v, want the CreateServiceAccountKey error", err)
	}
}

func TestRegisterNewServiceAccountKeyFails(t *testing.T) {
	fake := &fakeClient{createKeyErr: status.Error(codes.Unavailable, "unavailable")}
	cmd, _, _ := setUp(t, fake)
	writeTestMetadata(t, "accounts-dev.intrinsic.ai")

	err := registerCmd.RunE(cmd, nil)
	if err == nil || !strings.Contains(err.Error(), "Run register again") {
		t.Errorf("register = %v, want error suggesting to run register again", err)
	}
}

func TestRegisterFails(t *testing.T) {
	fake := &fakeClient{createErr: status.Error(codes.PermissionDenied, "denied")}
	cmd, _, _ := setUp(t, fake)
	writeTestMetadata(t, "accounts-dev.intrinsic.ai")

	if err := registerCmd.RunE(cmd, nil); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Errorf("register = %v, want the PermissionDenied error", err)
	}
	if len(fake.createKeyReqs) != 0 {
		t.Errorf("register called CreateServiceAccountKey after CreateServiceAccount failed: %v", fake.createKeyReqs)
	}
}

func TestRegisterOtherEnvironment(t *testing.T) {
	fake := &fakeClient{}
	cmd, _, _ := setUp(t, fake)
	writeTestMetadata(t, "accounts.intrinsic.ai")

	if err := registerCmd.RunE(cmd, nil); err == nil || !strings.Contains(err.Error(), "--env") {
		t.Errorf("register = %v, want error about --env", err)
	}
	if len(fake.createReqs) != 0 {
		t.Errorf("register called CreateServiceAccount: %v", fake.createReqs)
	}
}

func TestRegisterRejectsCredentialFile(t *testing.T) {
	fake := &fakeClient{}
	cmd, _, _ := setUp(t, fake)
	flagCredential = filepath.Join(t.TempDir(), "credential.json")
	if err := credential.Write(flagCredential, credential.New("accounts-dev.intrinsic.ai", testSAID, "")); err != nil {
		t.Fatal(err)
	}
	flagMetadata = flagCredential

	if err := registerCmd.RunE(cmd, nil); err == nil || !strings.Contains(err.Error(), "intrinsic_service_account_metadata") {
		t.Errorf("register(credential file) = %v, want error about the type", err)
	}
}
