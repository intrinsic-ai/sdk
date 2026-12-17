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
)

func TestServiceManifestTemplate_ResourceRequirements(t *testing.T) {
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
		name       string
		flags      resourceLimitFlags
		wantLimits map[string]string
	}{
		{
			name:  "none",
			flags: resourceLimitFlags{},
		},
		{
			name:  "requires_etherlab_only",
			flags: resourceLimitFlags{requiresEtherlab: true},
			wantLimits: map[string]string{
				"etherlab.intrinsic.ai/ethercat-main-device": "1",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data := manifestTemplateData{
				PartialManifest:   partialManifest,
				Image:             "real_image.tar",
				ImageSim:          "sim_image.tar",
				RequiresRTPC:      true,
				ResourceLimits:    buildResourceLimits(tc.flags),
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
			resReqs := realSpec.GetImage().GetSettings().GetResourceRequirements()
			if len(tc.wantLimits) == 0 && resReqs != nil {
				t.Fatalf("real_spec resource_requirements = %v, want nil", resReqs)
			}
			limits := resReqs.GetLimits()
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
