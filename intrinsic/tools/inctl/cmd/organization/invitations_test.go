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

package organization

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"intrinsic/tools/inctl/cmd/root"
	"intrinsic/tools/inctl/util/accounts/accounts"
	"intrinsic/tools/inctl/util/orgutil"
	"intrinsic/tools/inctl/util/printer"
	"intrinsic/tools/inctl/util/viperutil"

	"github.com/google/go-cmp/cmp"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/known/emptypb"

	pb "intrinsic/kubernetes/accounts/service/api/accesscontrol/v1/accesscontrol_go_proto"
	invpb "intrinsic/kubernetes/accounts/service/api/invitations/v1/invitations_go_proto"

	lropb "cloud.google.com/go/longrunning/autogen/longrunningpb"
)

const (
	testOrg            = "exampleorg"
	testInvitationID   = "24d7ab1f-8c55-4903-9352-4ce421bef264"
	testInvitationName = "organizations/" + testOrg + "/invitations/" + testInvitationID
)

type fakeAccessControlClient struct {
	accounts.AccessControlV1Client

	listReqs   []*pb.ListOrganizationInvitationsRequest
	listResp   *pb.ListOrganizationInvitationsResponse
	cancelReqs []*pb.CancelOrganizationInvitationRequest
	resendReqs []*pb.ResendOrganizationInvitationRequest
}

func (f *fakeAccessControlClient) ListOrganizationInvitations(ctx context.Context, req *pb.ListOrganizationInvitationsRequest, opts ...grpc.CallOption) (*pb.ListOrganizationInvitationsResponse, error) {
	f.listReqs = append(f.listReqs, req)
	if f.listResp != nil {
		return f.listResp, nil
	}
	return &pb.ListOrganizationInvitationsResponse{}, nil
}

func (f *fakeAccessControlClient) CancelOrganizationInvitation(ctx context.Context, req *pb.CancelOrganizationInvitationRequest, opts ...grpc.CallOption) (*emptypb.Empty, error) {
	f.cancelReqs = append(f.cancelReqs, req)
	return &emptypb.Empty{}, nil
}

func (f *fakeAccessControlClient) ResendOrganizationInvitation(ctx context.Context, req *pb.ResendOrganizationInvitationRequest, opts ...grpc.CallOption) (*emptypb.Empty, error) {
	f.resendReqs = append(f.resendReqs, req)
	return &emptypb.Empty{}, nil
}

type fakeInvitationsClient struct {
	accounts.InvitationsV1Client

	applyReqs []*invpb.ApplyInvitationRequest
}

func (f *fakeInvitationsClient) ApplyInvitation(ctx context.Context, req *invpb.ApplyInvitationRequest, opts ...grpc.CallOption) (*lropb.Operation, error) {
	f.applyReqs = append(f.applyReqs, req)
	return &lropb.Operation{Name: "operations/apply-1", Done: true}, nil
}

func resetFlagSet(fs *pflag.FlagSet) {
	fs.VisitAll(func(f *pflag.Flag) {
		_ = f.Value.Set(f.DefValue)
		f.Changed = false
	})
}

func setUpInvitationsTest(t *testing.T, ac *fakeAccessControlClient, inv *fakeInvitationsClient) (cmdOut, protoBuf *bytes.Buffer) {
	t.Helper()

	t.Setenv("INTRINSIC_ORG", "")
	t.Setenv("INTRINSIC_ENV", "")

	oldAC := accounts.NewAccessControlV1Client
	oldInv := accounts.NewInvitationsV1Client
	oldVipr := vipr
	oldProtoOut := protoOut
	oldOutput := root.FlagOutput
	oldSilenceUsage := root.RootCmd.SilenceUsage
	oldSilenceErrors := root.RootCmd.SilenceErrors

	resetAll := func() {
		resetFlagSet(organizationCmd.PersistentFlags())
		resetFlagSet(getInvitationCmd.Flags())
		resetFlagSet(withdrawInvitation.Flags())
		resetFlagSet(resendInvitation.Flags())
		resetFlagSet(joinCmd.Flags())
		flagDebugRequests = false
		flagInvitationName = ""
		flagInvitationToken = ""
		flagJoinToken = ""
		root.FlagOutput = printer.TextOutputFormat
	}
	resetAll()

	vipr = viper.New()
	viperutil.BindFlags(vipr, organizationCmd.PersistentFlags(), viperutil.BindToListEnv(orgutil.KeyOrganization, orgutil.KeyEnvironment))

	if ac != nil {
		accounts.NewAccessControlV1Client = func(context.Context, *viper.Viper) (accounts.AccessControlV1Client, error) {
			return ac, nil
		}
	}
	if inv != nil {
		accounts.NewInvitationsV1Client = func(context.Context, *viper.Viper) (accounts.InvitationsV1Client, error) {
			return inv, nil
		}
	}

	// Note: Cobra's OutOrStderr() routes deprecation warnings to SetOut when non-nil
	// (and to os.Stderr in production when SetOut is nil).
	cmdOut = &bytes.Buffer{}
	protoBuf = &bytes.Buffer{}
	protoOut = protoBuf

	root.RootCmd.SetOut(cmdOut)
	root.RootCmd.SetErr(cmdOut)
	root.RootCmd.SilenceUsage = true
	root.RootCmd.SilenceErrors = true

	t.Cleanup(func() {
		resetAll()
		accounts.NewAccessControlV1Client = oldAC
		accounts.NewInvitationsV1Client = oldInv
		vipr = oldVipr
		protoOut = oldProtoOut
		root.FlagOutput = oldOutput
		root.RootCmd.SetArgs(nil)
		root.RootCmd.SetOut(nil)
		root.RootCmd.SetErr(nil)
		root.RootCmd.SilenceUsage = oldSilenceUsage
		root.RootCmd.SilenceErrors = oldSilenceErrors
	})

	return cmdOut, protoBuf
}

func runOrgCmd(args ...string) error {
	root.RootCmd.SetArgs(append([]string{"organization"}, args...))
	return root.RootCmd.ExecuteContext(context.Background())
}

func TestJoinCommandHiddenAndDeprecated(t *testing.T) {
	if !joinCmd.Hidden {
		t.Error("expected 'organization join' to be hidden")
	}
	if joinCmd.Deprecated == "" {
		t.Error("expected 'organization join' to be marked deprecated")
	}
	if strings.Contains(organizationCmd.UsageString(), "\n  join ") {
		t.Errorf("expected 'organization' usage not to list hidden 'join' command, got:\n%s", organizationCmd.UsageString())
	}

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "positional token", args: []string{"join", testInvitationID}},
		{name: "token flag", args: []string{"join", "--token=" + testInvitationID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeInv := &fakeInvitationsClient{}
			cmdOut, _ := setUpInvitationsTest(t, nil, fakeInv)

			if err := runOrgCmd(tc.args...); err != nil {
				t.Fatalf("runOrgCmd(%v) failed: %v", tc.args, err)
			}
			if !strings.Contains(cmdOut.String(), `Command "join" is deprecated`) {
				t.Errorf("expected deprecation warning for join command, got %q", cmdOut.String())
			}
			want := []*invpb.ApplyInvitationRequest{{Token: testInvitationID}}
			if diff := cmp.Diff(want, fakeInv.applyReqs, protocmp.Transform()); diff != "" {
				t.Errorf("ApplyInvitation requests diff (-want +got):\n%s", diff)
			}
		})
	}
}

func TestInvitationTokenFlagHiddenAndDeprecated(t *testing.T) {
	for _, cmd := range []*cobra.Command{getInvitationCmd, withdrawInvitation, resendInvitation} {
		t.Run(cmd.Name(), func(t *testing.T) {
			nameFlag := cmd.Flags().Lookup("name")
			if nameFlag == nil {
				t.Fatalf("command %q missing --name flag", cmd.Name())
			}
			if nameFlag.Hidden {
				t.Errorf("command %q --name flag should not be hidden", cmd.Name())
			}
			if nameFlag.Deprecated != "" {
				t.Errorf("command %q --name flag should not be deprecated", cmd.Name())
			}

			tokenFlag := cmd.Flags().Lookup("token")
			if tokenFlag == nil {
				t.Fatalf("command %q missing backwards-compatible --token flag", cmd.Name())
			}
			if !tokenFlag.Hidden {
				t.Errorf("command %q --token flag should be hidden", cmd.Name())
			}
			if tokenFlag.Deprecated == "" {
				t.Errorf("command %q --token flag should be marked deprecated", cmd.Name())
			}

			usage := cmd.UsageString()
			if !strings.Contains(usage, "--name") {
				t.Errorf("command %q usage should expose --name flag:\n%s", cmd.Name(), usage)
			}
			if strings.Contains(usage, "--token") {
				t.Errorf("command %q usage should not expose hidden --token flag:\n%s", cmd.Name(), usage)
			}
			if strings.Contains(cmd.Long, "--token") {
				t.Errorf("command %q long help should not mention --token:\n%s", cmd.Name(), cmd.Long)
			}
		})
	}
}

func TestListInvitationsPrintsNameColumn(t *testing.T) {
	il := &invitationsList{
		is: []*pb.OrganizationInvitation{
			{
				Name:         "organizations/exampleorg/invitations/bbb",
				Email:        "b@example.com",
				Organization: "organizations/exampleorg",
				Roles:        []string{"roles/admin"},
				State:        "PENDING",
			},
			{
				Name:         "organizations/exampleorg/invitations/aaa",
				Email:        "a@example.com",
				Organization: "organizations/exampleorg",
				State:        "PENDING",
			},
		},
	}

	got := il.String()
	lines := strings.Split(got, "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d:\n%s", len(lines), got)
	}
	if !strings.Contains(lines[0], "Name") || strings.Contains(lines[0], "Token") {
		t.Errorf("header = %q, want 'Name' column and no 'Token' column", lines[0])
	}
	if !strings.Contains(lines[1], "a@example.com") || !strings.HasSuffix(strings.TrimSpace(lines[1]), "aaa") || strings.Contains(lines[1], "organizations/") {
		t.Errorf("row 1 = %q, want sorted a@example.com with bare invitation UUID", lines[1])
	}
	if !strings.Contains(lines[2], "b@example.com") || !strings.HasSuffix(strings.TrimSpace(lines[2]), "bbb") || strings.Contains(lines[2], "organizations/") {
		t.Errorf("row 2 = %q, want sorted b@example.com with bare invitation UUID", lines[2])
	}
}

func TestWithdrawInvitation(t *testing.T) {
	tests := []struct {
		name           string
		args           []string
		wantName       string
		wantErr        string
		wantDeprecated bool
	}{
		{
			name:     "uuid via --name with --org",
			args:     []string{"invitations", "withdraw", "--org=" + testOrg, "--name=" + testInvitationID},
			wantName: testInvitationName,
		},
		{
			name:     "invitations/ prefix via --name with --org",
			args:     []string{"invitations", "withdraw", "--org=" + testOrg, "--name=invitations/" + testInvitationID},
			wantName: testInvitationName,
		},
		{
			name:     "uuid positional with --org",
			args:     []string{"invitations", "withdraw", testInvitationID, "--org=" + testOrg},
			wantName: testInvitationName,
		},
		{
			name:           "backwards-compatible --token with --org",
			args:           []string{"invitations", "withdraw", "--org=" + testOrg, "--token=" + testInvitationID},
			wantName:       testInvitationName,
			wantDeprecated: true,
		},
		{
			name:    "missing name",
			args:    []string{"invitations", "withdraw", "--org=" + testOrg},
			wantErr: "invitation name is required",
		},
		{
			name:    "both --name and --token",
			args:    []string{"invitations", "withdraw", "--org=" + testOrg, "--name=" + testInvitationID, "--token=" + testInvitationID},
			wantErr: "cannot specify both --name and --token",
		},
		{
			name:    "both positional and --name",
			args:    []string{"invitations", "withdraw", testInvitationID, "--org=" + testOrg, "--name=" + testInvitationID},
			wantErr: "both as a positional argument and via flag",
		},
		{
			name:    "missing --org",
			args:    []string{"invitations", "withdraw", "--name=" + testInvitationID},
			wantErr: "--org flag is required",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fakeAC := &fakeAccessControlClient{}
			cmdOut, _ := setUpInvitationsTest(t, fakeAC, nil)

			err := runOrgCmd(tc.args...)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("runOrgCmd(%v) = %v, want error containing %q", tc.args, err, tc.wantErr)
				}
				if len(fakeAC.cancelReqs) != 0 {
					t.Errorf("expected no cancel requests on error, got %v", fakeAC.cancelReqs)
				}
				return
			}
			if err != nil {
				t.Fatalf("runOrgCmd(%v) failed: %v", tc.args, err)
			}

			want := []*pb.CancelOrganizationInvitationRequest{{Name: tc.wantName}}
			if diff := cmp.Diff(want, fakeAC.cancelReqs, protocmp.Transform()); diff != "" {
				t.Errorf("CancelOrganizationInvitation requests diff (-want +got):\n%s", diff)
			}
			if gotDeprecated := strings.Contains(cmdOut.String(), "Flag --token has been deprecated"); gotDeprecated != tc.wantDeprecated {
				t.Errorf("deprecation warning present = %t, want %t (output=%q)", gotDeprecated, tc.wantDeprecated, cmdOut.String())
			}
		})
	}
}

func TestResendInvitation(t *testing.T) {
	tests := []struct {
		name           string
		args           []string
		wantName       string
		wantErr        string
		wantDeprecated bool
	}{
		{
			name:     "uuid via --name with --org",
			args:     []string{"invitations", "resend", "--org=" + testOrg, "--name=" + testInvitationID},
			wantName: testInvitationName,
		},
		{
			name:     "invitations/ prefix via --name with --org",
			args:     []string{"invitations", "resend", "--org=" + testOrg, "--name=invitations/" + testInvitationID},
			wantName: testInvitationName,
		},
		{
			name:     "uuid positional with --org",
			args:     []string{"invitations", "resend", testInvitationID, "--org=" + testOrg},
			wantName: testInvitationName,
		},
		{
			name:           "backwards-compatible --token with --org",
			args:           []string{"invitations", "resend", "--org=" + testOrg, "--token=" + testInvitationID},
			wantName:       testInvitationName,
			wantDeprecated: true,
		},
		{
			name:    "missing --org",
			args:    []string{"invitations", "resend", "--name=" + testInvitationID},
			wantErr: "--org flag is required",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fakeAC := &fakeAccessControlClient{}
			cmdOut, _ := setUpInvitationsTest(t, fakeAC, nil)

			err := runOrgCmd(tc.args...)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("runOrgCmd(%v) = %v, want error containing %q", tc.args, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("runOrgCmd(%v) failed: %v", tc.args, err)
			}

			want := []*pb.ResendOrganizationInvitationRequest{{Name: tc.wantName}}
			if diff := cmp.Diff(want, fakeAC.resendReqs, protocmp.Transform()); diff != "" {
				t.Errorf("ResendOrganizationInvitation requests diff (-want +got):\n%s", diff)
			}
			if gotDeprecated := strings.Contains(cmdOut.String(), "Flag --token has been deprecated"); gotDeprecated != tc.wantDeprecated {
				t.Errorf("deprecation warning present = %t, want %t (output=%q)", gotDeprecated, tc.wantDeprecated, cmdOut.String())
			}
		})
	}
}

func TestGetInvitation(t *testing.T) {
	invProto := &pb.OrganizationInvitation{
		Name:         testInvitationName,
		Email:        "user@example.com",
		Organization: "organizations/" + testOrg,
		Roles:        []string{"roles/admin"},
		State:        "PENDING",
	}

	tests := []struct {
		name           string
		args           []string
		wantErr        string
		wantDeprecated bool
	}{
		{
			name: "uuid positional with --org",
			args: []string{"invitations", "get", testInvitationID, "--org=" + testOrg},
		},
		{
			name: "uuid via --name with --org",
			args: []string{"invitations", "get", "--name=" + testInvitationID, "--org=" + testOrg},
		},
		{
			name: "invitations/ prefix via --name with --org",
			args: []string{"invitations", "get", "--name=invitations/" + testInvitationID, "--org=" + testOrg},
		},
		{
			name:           "backwards-compatible --token with --org",
			args:           []string{"invitations", "get", "--token=" + testInvitationID, "--org=" + testOrg},
			wantDeprecated: true,
		},
		{
			name:    "not found",
			args:    []string{"invitations", "get", "missing", "--org=" + testOrg},
			wantErr: "not found",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fakeAC := &fakeAccessControlClient{
				listResp: &pb.ListOrganizationInvitationsResponse{
					Invitations: []*pb.OrganizationInvitation{invProto},
				},
			}
			cmdOut, protoBuf := setUpInvitationsTest(t, fakeAC, nil)

			err := runOrgCmd(tc.args...)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("runOrgCmd(%v) = %v, want error containing %q", tc.args, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("runOrgCmd(%v) failed: %v", tc.args, err)
			}

			wantList := []*pb.ListOrganizationInvitationsRequest{{Parent: "organizations/" + testOrg}}
			if diff := cmp.Diff(wantList, fakeAC.listReqs, protocmp.Transform()); diff != "" {
				t.Errorf("ListOrganizationInvitations requests diff (-want +got):\n%s", diff)
			}
			if !strings.Contains(protoBuf.String(), testInvitationName) || !strings.Contains(protoBuf.String(), "user@example.com") {
				t.Errorf("proto output = %q, want invitation %q", protoBuf.String(), testInvitationName)
			}
			if gotDeprecated := strings.Contains(cmdOut.String(), "Flag --token has been deprecated"); gotDeprecated != tc.wantDeprecated {
				t.Errorf("deprecation warning present = %t, want %t (output=%q)", gotDeprecated, tc.wantDeprecated, cmdOut.String())
			}
		})
	}
}
