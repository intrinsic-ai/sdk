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

package main

import (
	"bytes"
	"testing"

	"google.golang.org/protobuf/encoding/prototext"

	smpb "intrinsic/assets/services/proto/service_manifest_go_proto"
	svpb "intrinsic/assets/services/proto/service_volume_go_proto"
)

func TestServiceManifestTemplate_RunningEthercatOss(t *testing.T) {
	// No leading newline. In an earlier iteration of this code, this
	// would cause the template to squish the first line of
	// `partialManifest` to merge with the previous line in the template.
	// If that line was a comment, we'd end up with an invalid proto!
	partialManifest := `metadata {
  id {
    package: "ai.intrinsic"
    name: "test_module"
  }
  vendor {
    display_name: "Intrinsic"
  }
  documentation {
    description: "Test"
  }
  display_name: "Test"
}
`

	tests := []struct {
		desc               string
		runningEthercatOss bool
		wantCharDev        bool
	}{
		{
			desc:               "running ethercat oss includes etherlab volume with CharDevice type",
			runningEthercatOss: true,
			wantCharDev:        true,
		},
		{
			desc:               "not running ethercat oss excludes etherlab volume",
			runningEthercatOss: false,
			wantCharDev:        false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.desc, func(t *testing.T) {
			data := struct {
				PartialManifest           string
				Image                     string
				ImageSim                  string
				ProvidesServiceInspection bool
				RequiresEtherlab          bool
				RequiresRTPC              bool
				RunningEthercatOss        bool
				ServiceProtoPrefixes      []string
				IntrinsicIconPath         string
			}{
				PartialManifest:    partialManifest,
				Image:              "real_image.tar",
				ImageSim:           "sim_image.tar",
				RunningEthercatOss: tc.runningEthercatOss,
				IntrinsicIconPath:  "/tmp/intrinsic_icon",
			}

			var b bytes.Buffer
			if err := serviceManifestTemplate.Execute(&b, &data); err != nil {
				t.Fatalf("serviceManifestTemplate.Execute failed: %v", err)
			}

			if err := validateFull(b.Bytes()); err != nil {
				t.Fatalf("validateFull failed: %v\nManifest:\n%s", err, b.String())
			}

			sm := &smpb.ServiceManifest{}
			if err := prototext.Unmarshal(b.Bytes(), sm); err != nil {
				t.Fatalf("prototext.Unmarshal failed: %v", err)
			}

			volumes := sm.GetServiceDef().GetRealSpec().GetSettings().GetVolumes()
			var foundEtherlab bool
			for _, v := range volumes {
				if v.GetName() == "etherlab" {
					foundEtherlab = true
					if gotPath := v.GetHostPath().GetPath(); gotPath != "/dev/EtherCAT0" {
						t.Errorf("etherlab host_path path = %q, want /dev/EtherCAT0", gotPath)
					}
					if gotType := v.GetHostPath().GetType(); gotType != svpb.HostPathVolumeSourceType_HOST_PATH_VOLUME_SOURCE_TYPE_CHAR_DEVICE {
						t.Errorf("etherlab host_path type = %v, want %v", gotType, svpb.HostPathVolumeSourceType_HOST_PATH_VOLUME_SOURCE_TYPE_CHAR_DEVICE)
					}
				}
			}

			if foundEtherlab != tc.wantCharDev {
				t.Errorf("found etherlab volume = %v, want %v", foundEtherlab, tc.wantCharDev)
			}
		})
	}
}

func TestServiceManifestTemplate_ResourceRequirements(t *testing.T) {
	partialManifest := `metadata {
  id {
    package: "ai.intrinsic"
    name: "test_module"
  }
  vendor {
    display_name: "Intrinsic"
  }
  documentation {
    description: "Test"
  }
  display_name: "Test"
}
`
	tests := []struct {
		name             string
		requiresEtherlab bool
		requiresAtemsys  bool
		wantLimits       map[string]string
	}{
		{
			name:             "requires_etherlab_only",
			requiresEtherlab: true,
			wantLimits: map[string]string{
				"etherlab.intrinsic.ai/ethercat-main-device": "1",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data := struct {
				PartialManifest           string
				Image                     string
				ImageSim                  string
				ProvidesServiceInspection bool
				RequiresEtherlab          bool
				RequiresRTPC              bool
				RunningEthercatOss        bool
				ServiceProtoPrefixes      []string
				IntrinsicIconPath         string
			}{
				PartialManifest:   partialManifest,
				Image:             "real_image.tar",
				ImageSim:          "sim_image.tar",
				RequiresEtherlab:  tc.requiresEtherlab,
				RequiresRTPC:      true,
				IntrinsicIconPath: "/tmp/intrinsic_icon",
			}

			var b bytes.Buffer
			if err := serviceManifestTemplate.Execute(&b, &data); err != nil {
				t.Fatalf("serviceManifestTemplate.Execute failed: %v", err)
			}
			if err := validateFull(b.Bytes()); err != nil {
				t.Fatalf("validateFull failed: %v\nManifest:\n%s", err, b.String())
			}

			sm := &smpb.ServiceManifest{}
			if err := prototext.Unmarshal(b.Bytes(), sm); err != nil {
				t.Fatalf("prototext.Unmarshal failed: %v", err)
			}

			realSpec := sm.GetServiceDef().GetRealSpec()
			limits := realSpec.GetImage().GetSettings().GetResourceRequirements().GetLimits()
			if len(limits) != len(tc.wantLimits) {
				t.Fatalf("real_spec resource_requirements.limits = %v, want %v", limits, tc.wantLimits)
			}
			for k, wantVal := range tc.wantLimits {
				if got := limits[k]; got != wantVal {
					t.Errorf("real_spec resource_requirements.limits[%q] = %q, want %q", k, got, wantVal)
				}
			}
			if realSpec.GetImage().GetSettings().GetSecurityContext().GetPrivileged() {
				t.Errorf("real_spec privileged = true, want false")
			}
			for _, v := range realSpec.GetSettings().GetVolumes() {
				if v.GetName() == "etherlab" {
					t.Errorf("unexpected etherlab host_path volume %v", v)
				}
			}
			if simReqs := sm.GetServiceDef().GetSimSpec().GetImage().GetSettings().GetResourceRequirements(); simReqs != nil {
				t.Errorf("sim_spec resource_requirements = %v, want nil", simReqs)
			}
		})
	}
}

func TestValidateEtherCATFlags(t *testing.T) {
	tests := []struct {
		name           string
		runningOss     bool
		etherlabPlugin bool
		wantErr        bool
	}{
		{name: "none"},
		{name: "running_ethercat_oss_only", runningOss: true},
		{name: "requires_etherlab_only", etherlabPlugin: true},
		{name: "oss_and_etherlab", runningOss: true, etherlabPlugin: true, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateEtherCATFlags(tc.runningOss, tc.etherlabPlugin)
			if (err != nil) != tc.wantErr {
				t.Errorf("validateEtherCATFlags(%v, %v) err = %v, wantErr=%v", tc.runningOss, tc.etherlabPlugin, err, tc.wantErr)
			}
		})
	}
}
