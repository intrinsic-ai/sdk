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

package view

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"intrinsic/tools/inctl/util/printer"

	"github.com/google/go-cmp/cmp"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	acpb "intrinsic/assets/catalog/proto/v1/asset_catalog_go_proto"
	rmpb "intrinsic/assets/catalog/proto/v1/release_metadata_go_proto"
	assettagpb "intrinsic/assets/proto/asset_tag_go_proto"
	atypepb "intrinsic/assets/proto/asset_type_go_proto"
	documentationpb "intrinsic/assets/proto/documentation_go_proto"
	idpb "intrinsic/assets/proto/id_go_proto"
	metadatapb "intrinsic/assets/proto/metadata_go_proto"
	vendorpb "intrinsic/assets/proto/vendor_go_proto"
	smpb "intrinsic/assets/services/proto/service_manifest_go_proto"
)

func sampleAsset() *acpb.Asset {
	return &acpb.Asset{
		Metadata: &metadatapb.Metadata{
			IdVersion: &idpb.IdVersion{
				Id: &idpb.Id{
					Package: "ai.intrinsic",
					Name:    "my_skill",
				},
				Version: "1.2.3",
			},
			DisplayName: "My Skill",
			AssetType:   atypepb.AssetType_ASSET_TYPE_SKILL,
			Vendor: &vendorpb.Vendor{
				DisplayName: "Intrinsic AI",
			},
			AssetTag:   assettagpb.AssetTag_ASSET_TAG_CAMERA,
			UpdateTime: timestamppb.New(time.Date(2026, 10, 7, 10, 0, 0, 0, time.UTC)),
			Documentation: &documentationpb.Documentation{
				Description: "A skill for object detection.",
			},
			ReleaseNotes: "- Initial release\n- Performance improvements",
			Provides: []*metadatapb.Interface{
				{Uri: "grpc://intrinsic_proto.services.Detector"},
			},
		},
		ReleaseMetadata: &rmpb.ReleaseMetadata{
			Default:    true,
			OrgPrivate: false,
		},
	}
}

func TestViewOfNil(t *testing.T) {
	v := Of(nil)
	if s := v.String(); s != "" {
		t.Errorf("String() = %q, want empty", s)
	}

	b, err := v.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON() err = %v", err)
	}
	if string(b) != "null" {
		t.Errorf("MarshalJSON() = %q, want %q", string(b), "null")
	}

	tab := v.Tabulated([]string{"id", "version"})
	if len(tab) != 2 || tab[0] != "" || tab[1] != "" {
		t.Errorf("Tabulated() = %v, want empty columns", tab)
	}
}

func TestViewMarshalJSON(t *testing.T) {
	asset := sampleAsset()
	v := Of(asset)

	got, err := v.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON() err = %v", err)
	}

	want, err := protojson.Marshal(asset)
	if err != nil {
		t.Fatalf("protojson.Marshal() err = %v", err)
	}

	if string(got) != string(want) {
		t.Errorf("MarshalJSON() diff (-want +got):\n%s", cmp.Diff(string(want), string(got)))
	}
}

func makeUnregisteredConfigAnyAndFDS(t *testing.T) (*anypb.Any, *descriptorpb.FileDescriptorSet) {
	t.Helper()
	fdp := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("inference_service_config.proto"),
		Package: proto.String("intrinsic_proto.ml.inference_service.v1"),
		Syntax:  proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("TestInferenceServiceConfig"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     proto.String("runtime_name"),
						Number:   proto.Int32(1),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						JsonName: proto.String("runtimeName"),
					},
				},
			},
		},
	}
	fds := &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{fdp}}
	fd, err := protodesc.NewFile(fdp, nil)
	if err != nil {
		t.Fatalf("protodesc.NewFile() failed: %v", err)
	}
	md := fd.Messages().ByName("TestInferenceServiceConfig")
	dynMsg := dynamicpb.NewMessage(md)
	dynMsg.Set(md.Fields().ByName("runtime_name"), protoreflect.ValueOfString("intrinsic_runtime"))
	anyMsg, err := anypb.New(dynMsg)
	if err != nil {
		t.Fatalf("anypb.New() failed: %v", err)
	}
	return anyMsg, fds
}

// makeAnyWithNestedAnyAndFDS returns an Any of a message type that is defined in the returned
// FileDescriptorSet and whose payload field holds nested.
func makeAnyWithNestedAnyAndFDS(t *testing.T, nested *anypb.Any) (*anypb.Any, *descriptorpb.FileDescriptorSet) {
	t.Helper()
	fdp := &descriptorpb.FileDescriptorProto{
		Name:       proto.String("outer_config.proto"),
		Package:    proto.String("intrinsic_proto.test"),
		Syntax:     proto.String("proto3"),
		Dependency: []string{"google/protobuf/any.proto"},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("OuterConfig"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     proto.String("payload"),
						Number:   proto.Int32(1),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".google.protobuf.Any"),
						JsonName: proto.String("payload"),
					},
				},
			},
		},
	}
	fds := &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{
		protodesc.ToFileDescriptorProto(anypb.File_google_protobuf_any_proto),
		fdp,
	}}
	fd, err := protodesc.NewFile(fdp, protoregistry.GlobalFiles)
	if err != nil {
		t.Fatalf("protodesc.NewFile() failed: %v", err)
	}
	md := fd.Messages().ByName("OuterConfig")
	dynMsg := dynamicpb.NewMessage(md)
	dynMsg.Set(md.Fields().ByName("payload"), protoreflect.ValueOfMessage(nested.ProtoReflect()))
	anyMsg, err := anypb.New(dynMsg)
	if err != nil {
		t.Fatalf("anypb.New() failed: %v", err)
	}
	return anyMsg, fds
}

func TestViewMarshalJSONWithCustomAny(t *testing.T) {
	cfgAny, fds := makeUnregisteredConfigAnyAndFDS(t)
	wellKnownAny, err := anypb.New(wrapperspb.String("hello"))
	if err != nil {
		t.Fatalf("anypb.New() failed: %v", err)
	}
	nestingAny, nestingFDS := makeAnyWithNestedAnyAndFDS(t, wellKnownAny)

	makeServiceAsset := func(cfg *anypb.Any, metaFDS *descriptorpb.FileDescriptorSet) *acpb.Asset {
		return &acpb.Asset{
			Metadata: &metadatapb.Metadata{
				AssetType:         atypepb.AssetType_ASSET_TYPE_SERVICE,
				FileDescriptorSet: metaFDS,
			},
			DeploymentData: &acpb.Asset_AssetDeploymentData{
				AssetSpecificDeploymentData: &acpb.Asset_AssetDeploymentData_ServiceSpecificDeploymentData{
					ServiceSpecificDeploymentData: &acpb.Asset_ServiceDeploymentData{
						Manifest: &smpb.ProcessedServiceManifest{
							Assets: &smpb.ProcessedServiceAssets{
								DefaultConfiguration: cfg,
							},
						},
					},
				},
			},
		}
	}

	tests := []struct {
		name         string
		asset        *acpb.Asset
		wantContains []string
	}{
		{
			name:  "resolves custom Any using metadata FileDescriptorSet",
			asset: makeServiceAsset(cfgAny, fds),
			wantContains: []string{
				`"@type":"type.googleapis.com/intrinsic_proto.ml.inference_service.v1.TestInferenceServiceConfig"`,
				`"runtimeName":"intrinsic_runtime"`,
			},
		},
		{
			// Falling back to GlobalTypes would instead expand the payload to "value":"hello".
			name:  "leaves Any unexpanded when type is absent from FileDescriptorSet",
			asset: makeServiceAsset(wellKnownAny, fds),
			wantContains: []string{
				`"@type":"type.googleapis.com/google.protobuf.StringValue"`,
				`"@value":"CgVoZWxsbw=="`,
			},
		},
		{
			name:  "leaves Any unexpanded when FileDescriptorSet is absent",
			asset: makeServiceAsset(wellKnownAny, nil),
			wantContains: []string{
				`"@type":"type.googleapis.com/google.protobuf.StringValue"`,
				`"@value":"CgVoZWxsbw=="`,
			},
		},
		{
			name:  "leaves unresolved Any nested in a resolved Any unexpanded",
			asset: makeServiceAsset(nestingAny, nestingFDS),
			wantContains: []string{
				`"@type":"type.googleapis.com/intrinsic_proto.test.OuterConfig"`,
				`"payload":{"@type":"type.googleapis.com/google.protobuf.StringValue","@value":"CgVoZWxsbw=="}`,
			},
		},
		{
			name:  "prints empty payload of unresolved Any",
			asset: makeServiceAsset(&anypb.Any{TypeUrl: "type.googleapis.com/unknown.Type"}, fds),
			wantContains: []string{
				`{"@type":"type.googleapis.com/unknown.Type","@value":""}`,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.Marshal(Of(tc.asset))
			if err != nil {
				t.Fatalf("json.Marshal(Of(asset)) failed: %v", err)
			}
			for _, substr := range tc.wantContains {
				if !strings.Contains(string(got), substr) {
					t.Errorf("json.Marshal(Of(asset)) = %s, want containing %q", string(got), substr)
				}
			}
		})
	}
}

func TestViewTabulated(t *testing.T) {
	asset := sampleAsset()
	v := Of(asset)

	columns := []string{
		"id",
		"version",
		"display_name",
		"name",
		"default",
		"org_private",
		"update_time",
		"unknown_col",
	}

	got := v.Tabulated(columns)
	want := []string{
		"ai.intrinsic.my_skill",
		"1.2.3",
		"My Skill",
		"My Skill",
		"true",
		"false",
		"2026-10-07T10:00:00Z",
		"",
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Tabulated() diff (-want +got):\n%s", diff)
	}
}

func TestHeaderName(t *testing.T) {
	tests := []struct {
		col  string
		want string
	}{
		{"id", "ID"},
		{"version", "VERSION"},
		{"default", "DEFAULT"},
		{"org_private", "ORG PRIVATE"},
		{"update_time", "UPDATE TIME"},
		{"display_name", "DISPLAY NAME"},
		{"display-name", "DISPLAY NAME"},
		{"custom_field", "CUSTOM FIELD"},
	}

	for _, tc := range tests {
		t.Run(tc.col, func(t *testing.T) {
			if got := headerName(tc.col); got != tc.want {
				t.Errorf("headerName(%q) = %q, want %q", tc.col, got, tc.want)
			}
		})
	}
}

func TestStringMinimalAsset(t *testing.T) {
	asset := &acpb.Asset{
		Metadata: &metadatapb.Metadata{
			IdVersion: &idpb.IdVersion{
				Id: &idpb.Id{
					Package: "ai.intrinsic",
					Name:    "simple_asset",
				},
				Version: "0.0.1",
			},
		},
	}

	v := Of(asset)
	got := v.String()

	want := `ID:           ai.intrinsic.simple_asset
Version:      0.0.1`

	if got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestStringFullAsset(t *testing.T) {
	asset := sampleAsset()
	v := Of(asset)
	got := v.String()

	mustContain := []string{
		"ID:           ai.intrinsic.my_skill",
		"Version:      1.2.3",
		"Display Name: My Skill",
		"Type:         Skill",
		"Vendor:       Intrinsic AI",
		"Asset Tag:    Camera",
		"Update Time:  2026-10-07T10:00:00Z",
		"Description:  A skill for object detection.",
		"Release Notes:\n  - Initial release\n  - Performance improvements",
		"Provides:\n  - grpc://intrinsic_proto.services.Detector",
		"Release:\n  Default:     true\n  Org Private: false",
	}

	for _, substr := range mustContain {
		if !strings.Contains(got, substr) {
			t.Errorf("String() missing expected substring %q\nFull output:\n%s", substr, got)
		}
	}
}

func TestTableConfigOutput(t *testing.T) {
	asset := sampleAsset()
	var buf bytes.Buffer

	cmd := &cobra.Command{}
	cmd.SetOut(&buf)
	prtr, err := printer.NewPrinterOfType(printer.OutputTypeTAB, cmd, TableConfig("id", "version", "display_name"))
	if err != nil {
		t.Fatalf("failed to create printer: %v", err)
	}

	prtr.Print(Of(asset))
	printer.Flush(prtr)

	out := buf.String()
	// Must contain headers
	if !strings.Contains(out, "ID") || !strings.Contains(out, "VERSION") || !strings.Contains(out, "DISPLAY NAME") {
		t.Errorf("output missing headers, got:\n%s", out)
	}
	// Must contain row values
	if !strings.Contains(out, "ai.intrinsic.my_skill") || !strings.Contains(out, "1.2.3") || !strings.Contains(out, "My Skill") {
		t.Errorf("output missing row data, got:\n%s", out)
	}
}
