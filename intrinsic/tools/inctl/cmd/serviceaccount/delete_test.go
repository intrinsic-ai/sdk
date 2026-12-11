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
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/testing/protocmp"

	rmpb "intrinsic/kubernetes/accounts/service/api/resourcemanager/v1/resourcemanager_go_proto"

	statuspb "google.golang.org/genproto/googleapis/rpc/status"
)

func TestDelete(t *testing.T) {
	fake := &fakeClient{}
	cmd, out, _ := setUp(t, fake)
	flagID = testSAID
	flagYes = true

	if err := deleteCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("delete failed: %v", err)
	}

	want := []*rmpb.DeleteServiceAccountRequest{{Name: testSAName}}
	if diff := cmp.Diff(want, fake.deleteReqs, protocmp.Transform()); diff != "" {
		t.Errorf("DeleteServiceAccount requests diff (-want +got):\n%s", diff)
	}
	if !strings.Contains(out.String(), "Deleted service account "+testSAID) {
		t.Errorf("delete output = %q, want confirmation", out.String())
	}
}

func TestDeleteOperationFails(t *testing.T) {
	fake := &fakeClient{deleteOpErr: &statuspb.Status{Code: int32(codes.Internal), Message: "boom"}}
	cmd, _, _ := setUp(t, fake)
	flagID = testSAID
	flagYes = true

	if err := deleteCmd.RunE(cmd, nil); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("delete = %v, want error containing %q", err, "boom")
	}
}

func TestDeleteConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		input   string
		wantErr string
	}{
		{name: "yes", input: "yes\n"},
		{name: "YES without newline", input: "YES"},
		{name: "no", input: "no\n", wantErr: "aborted"},
		{name: "empty line", input: "\n", wantErr: "aborted"},
		{name: "ID instead of yes", input: testSAID + "\n", wantErr: "aborted"},
		{name: "no input", input: "", wantErr: "pass --yes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeClient{}
			cmd, out, errOut := setUp(t, fake)
			cmd.SetIn(strings.NewReader(tc.input))
			flagID = testSAID

			err := deleteCmd.RunE(cmd, nil)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("delete = %v, want success", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("delete = %v, want error containing %q", err, tc.wantErr)
			}
			if gotDeleted, wantDeleted := len(fake.deleteReqs) > 0, tc.wantErr == ""; gotDeleted != wantDeleted {
				t.Errorf("delete deleted: %t, want %t", gotDeleted, wantDeleted)
			}
			if strings.Contains(out.String(), testSAID+`"`) || !strings.Contains(errOut.String(), `"`+testSAID+`"`) {
				t.Errorf("delete prompt should go to stderr and name the service account; stdout = %q, stderr = %q", out.String(), errOut.String())
			}
		})
	}
}
