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
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	rmpb "intrinsic/kubernetes/accounts/service/api/resourcemanager/v1/resourcemanager_go_proto"
)

func TestRename(t *testing.T) {
	fake := &fakeClient{}
	cmd, _, _ := setUp(t, fake)
	flagID = testSAID
	flagDisplayName = "Line 2"

	if err := renameCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("rename failed: %v", err)
	}

	want := []*rmpb.UpdateServiceAccountRequest{{
		ServiceAccount: &rmpb.ServiceAccount{Name: testSAName, DisplayName: "Line 2"},
		UpdateMask:     &fieldmaskpb.FieldMask{Paths: []string{"display_name"}},
	}}
	if diff := cmp.Diff(want, fake.updateReqs, protocmp.Transform()); diff != "" {
		t.Errorf("UpdateServiceAccount requests diff (-want +got):\n%s", diff)
	}
}
