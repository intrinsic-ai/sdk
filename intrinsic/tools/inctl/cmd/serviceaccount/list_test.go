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
	"time"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/testing/protocmp"

	rmpb "intrinsic/kubernetes/accounts/service/api/resourcemanager/v1/resourcemanager_go_proto"

	tpb "google.golang.org/protobuf/types/known/timestamppb"
)

func TestList(t *testing.T) {
	day := func(d int) *tpb.Timestamp { return tpb.New(time.Date(2026, 11, d, 12, 0, 0, 0, time.UTC)) }
	fake := &fakeClient{
		listResps: []*rmpb.ListServiceAccountsResponse{
			{
				ServiceAccounts: []*rmpb.ServiceAccount{{Name: testSAName, Email: testEmail, DisplayName: "Line 1", CreateTime: day(1)}},
				NextPageToken:   "next",
			},
			{
				ServiceAccounts: []*rmpb.ServiceAccount{{
					Name:        "organizations/exampleorg/serviceAccounts/sa-cq0b3a7mfbpds9u4h0e0",
					DisplayName: "Line 2",
					CreateTime:  day(2),
					Keys: []*rmpb.ServiceAccountKey{
						{KeyId: "key-1", Algorithm: "ES384", CreateTime: day(2), LastUsedTime: day(15)},
						{KeyId: "key-2", Algorithm: "RS256", CreateTime: day(10)},
					},
				}},
			},
		},
	}
	cmd, out, _ := setUp(t, fake)

	if err := listCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("list failed: %v", err)
	}

	wantReqs := []*rmpb.ListServiceAccountsRequest{
		{Parent: "organizations/exampleorg"},
		{Parent: "organizations/exampleorg", PageToken: "next"},
	}
	if diff := cmp.Diff(wantReqs, fake.listReqs, protocmp.Transform()); diff != "" {
		t.Errorf("ListServiceAccounts requests diff (-want +got):\n%s", diff)
	}
	// One row per key, with the service account's columns only on its first
	// row.
	var rows [][]string
	for _, line := range strings.Split(out.String(), "\n") {
		if line != "" {
			rows = append(rows, strings.Fields(line))
		}
	}
	want := [][]string{
		{"ID", "Display", "name", "Email", "Created", "Key", "ID", "Key", "algorithm", "Key", "created", "Key", "last", "used"},
		{testSAID, "Line", "1", testEmail, "2026-11-01", "-", "-", "-", "-"},
		{"sa-cq0b3a7mfbpds9u4h0e0", "Line", "2", "2026-11-02", "key-1", "ES384", "2026-11-02", "2026-11-15"},
		{"key-2", "RS256", "2026-11-10", "never"},
	}
	if diff := cmp.Diff(want, rows); diff != "" {
		t.Errorf("list output diff (-want +got):\n%s\nfull output:\n%s", diff, out.String())
	}
}

func TestListDebugRequestsGoToStderr(t *testing.T) {
	fake := &fakeClient{
		listResps: []*rmpb.ListServiceAccountsResponse{{}},
	}
	cmd, out, errOut := setUp(t, fake)
	flagDebugRequests = true

	if err := listCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("list failed: %v", err)
	}

	if strings.Contains(out.String(), `"parent"`) {
		t.Errorf("list wrote debug output to stdout: %q", out.String())
	}
	if !strings.Contains(errOut.String(), `"parent"`) {
		t.Errorf("list stderr = %q, want the debug request", errOut.String())
	}
}
