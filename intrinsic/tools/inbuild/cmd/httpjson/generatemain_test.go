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

package generatemain

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	descriptorpb "google.golang.org/protobuf/types/descriptorpb"
	anypb "google.golang.org/protobuf/types/known/anypb"

	fieldmetadatapb "intrinsic/assets/proto/field_metadata_go_proto"
	dependencypb "intrinsic/assets/proto/v1/dependency_go_proto"
	rdpb "intrinsic/assets/proto/v1/resolved_dependency_go_proto"
	"intrinsic/httpjson/any"
	httpcfgpb "intrinsic/httpjson/proto/v1/intrinsic_http_image_config_go_proto"
	"intrinsic/util/proto/descriptor"
	"intrinsic/util/testing/testio"
)

const (
	openapiPath = "ai_intrinsic_sdks/intrinsic/tools/inbuild/cmd/httpjson/test_data/openapi.yaml"
)

// writeTestConfigDescriptorSet returns the paths of a test config descriptor
// set (foo.bar.BazConfig and its dependencies) and of the matching direct
// descriptor set that lists only foo/bar/baz_config.proto.
func writeTestConfigDescriptorSet(t *testing.T, requires []string) (string, string) {
	t.Helper()

	fds, err := descriptor.MergeFileDescriptorSets([]*descriptorpb.FileDescriptorSet{
		descriptor.FileDescriptorSetFrom(&rdpb.ResolvedDependency{}),
		descriptor.FileDescriptorSetFrom(&fieldmetadatapb.FieldMetadata{}),
		descriptor.FileDescriptorSetFrom(&httpcfgpb.IntrinsicHttpImageConfig{}),
	})
	if err != nil {
		t.Fatalf("descriptor.MergeFileDescriptorSets failed: %v", err)
	}
	depFileName := (&rdpb.ResolvedDependency{}).ProtoReflect().Descriptor().ParentFile().Path()
	metaFileName := (&fieldmetadatapb.FieldMetadata{}).ProtoReflect().Descriptor().ParentFile().Path()
	httpCfgFileName := (&httpcfgpb.IntrinsicHttpImageConfig{}).ProtoReflect().Descriptor().ParentFile().Path()

	depOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(depOpts, fieldmetadatapb.E_FieldMetadata, &fieldmetadatapb.FieldMetadata{
		Dependency: &dependencypb.Dependency{
			Requires: requires,
		},
	})

	configFileProto := &descriptorpb.FileDescriptorProto{
		Syntax:     proto.String("proto3"),
		Name:       proto.String("foo/bar/baz_config.proto"),
		Package:    proto.String("foo.bar"),
		Dependency: []string{depFileName, metaFileName, httpCfgFileName},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("BazConfig"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     proto.String("intrinsic_runtime"),
						Number:   proto.Int32(1),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".intrinsic_proto.assets.v1.ResolvedDependency"),
						Options:  depOpts,
					},
					{
						Name:     proto.String("unannotated_runtime"),
						Number:   proto.Int32(2),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".intrinsic_proto.assets.v1.ResolvedDependency"),
					},
					{
						Name:     proto.String("repeated_runtime"),
						Number:   proto.Int32(3),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".intrinsic_proto.assets.v1.ResolvedDependency"),
						Options:  depOpts,
					},
					{
						Name:   proto.String("name"),
						Number: proto.Int32(4),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
					},
					{
						Name:     proto.String("http_image_config"),
						Number:   proto.Int32(5),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".intrinsic_proto.httpjson.v1.IntrinsicHttpImageConfig"),
					},
					{
						Name:     proto.String("repeated_http_configs"),
						Number:   proto.Int32(6),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".intrinsic_proto.httpjson.v1.IntrinsicHttpImageConfig"),
					},
				},
			},
		},
	}
	fds.File = append(fds.File, configFileProto)

	raw, err := proto.Marshal(fds)
	if err != nil {
		t.Fatalf("proto.Marshal(fds) failed: %v", err)
	}
	path := filepath.Join(t.TempDir(), "config_descriptor_set.pb")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatalf("os.WriteFile(%q) failed: %v", path, err)
	}
	return path, writeTestDirectDescriptorSet(t, configFileProto.GetName())
}

// writeTestDirectDescriptorSet writes a FileDescriptorSet listing fileNames,
// standing in for config_proto's direct descriptor set.
func writeTestDirectDescriptorSet(t *testing.T, fileNames ...string) string {
	t.Helper()

	fds := &descriptorpb.FileDescriptorSet{}
	for _, name := range fileNames {
		fds.File = append(fds.File, &descriptorpb.FileDescriptorProto{Name: proto.String(name)})
	}
	raw, err := proto.Marshal(fds)
	if err != nil {
		t.Fatalf("proto.Marshal(direct fds) failed: %v", err)
	}
	path := filepath.Join(t.TempDir(), "config_direct_descriptor_set.pb")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatalf("os.WriteFile(%q) failed: %v", path, err)
	}
	return path
}

func writeTestServiceDescriptorSet(t *testing.T) string {
	t.Helper()

	fds, err := descriptor.MergeFileDescriptorSets([]*descriptorpb.FileDescriptorSet{
		descriptor.FileDescriptorSetFrom(&anypb.Any{}),
		descriptor.FileDescriptorSetFrom(&annotations.HttpRule{}),
		descriptor.FileDescriptorSetFrom(&descriptorpb.FileDescriptorProto{}),
		{File: []*descriptorpb.FileDescriptorProto{protodesc.ToFileDescriptorProto(annotations.File_google_api_annotations_proto)}},
	})
	if err != nil {
		t.Fatalf("descriptor.MergeFileDescriptorSets failed: %v", err)
	}

	httpOpts := &descriptorpb.MethodOptions{}
	proto.SetExtension(httpOpts, annotations.E_Http, &annotations.HttpRule{
		Pattern: &annotations.HttpRule_Get{Get: "/v1/test"},
	})

	serviceFileProto := &descriptorpb.FileDescriptorProto{
		Syntax:  proto.String("proto3"),
		Name:    proto.String("foo/bar/services.proto"),
		Package: proto.String("foo.bar"),
		Dependency: []string{
			"google/protobuf/any.proto",
			"google/api/annotations.proto",
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("SimpleMsg"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:   proto.String("id"),
						Number: proto.Int32(1),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
					},
				},
			},
			{
				Name: proto.String("DirectAnyMsg"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     proto.String("payload"),
						Number:   proto.Int32(1),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".google.protobuf.Any"),
					},
				},
			},
			{
				Name: proto.String("OuterNestedAnyMsg"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     proto.String("inner"),
						Number:   proto.Int32(1),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".foo.bar.DirectAnyMsg"),
					},
				},
			},
			{
				Name: proto.String("MapAnyMsg"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     proto.String("payloads"),
						Number:   proto.Int32(1),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".foo.bar.MapAnyMsg.PayloadsEntry"),
					},
				},
				NestedType: []*descriptorpb.DescriptorProto{
					{
						Name:    proto.String("PayloadsEntry"),
						Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
						Field: []*descriptorpb.FieldDescriptorProto{
							{
								Name:   proto.String("key"),
								Number: proto.Int32(1),
								Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
								Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
							},
							{
								Name:     proto.String("value"),
								Number:   proto.Int32(2),
								Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
								Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
								TypeName: proto.String(".google.protobuf.Any"),
							},
						},
					},
				},
			},
			{
				Name: proto.String("RecursiveAnyNode"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     proto.String("next"),
						Number:   proto.Int32(1),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".foo.bar.RecursiveAnyNode"),
					},
					{
						Name:     proto.String("payload"),
						Number:   proto.Int32(2),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".google.protobuf.Any"),
					},
				},
			},
			{
				Name: proto.String("RecursiveNoAnyNode"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     proto.String("next"),
						Number:   proto.Int32(1),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".foo.bar.RecursiveNoAnyNode"),
					},
					{
						Name:   proto.String("name"),
						Number: proto.Int32(2),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
					},
				},
			},
		},
		Service: []*descriptorpb.ServiceDescriptorProto{
			{
				Name: proto.String("Baz"),
				Method: []*descriptorpb.MethodDescriptorProto{
					{
						Name:       proto.String("GetBaz"),
						InputType:  proto.String(".foo.bar.SimpleMsg"),
						OutputType: proto.String(".foo.bar.SimpleMsg"),
						Options:    httpOpts,
					},
				},
			},
			{
				Name: proto.String("Qux"),
				Method: []*descriptorpb.MethodDescriptorProto{
					{
						Name:       proto.String("GetQux"),
						InputType:  proto.String(".foo.bar.SimpleMsg"),
						OutputType: proto.String(".foo.bar.SimpleMsg"),
						Options:    httpOpts,
					},
				},
			},
			{
				Name: proto.String("DirectAnyService"),
				Method: []*descriptorpb.MethodDescriptorProto{
					{
						Name:       proto.String("Do"),
						InputType:  proto.String(".foo.bar.DirectAnyMsg"),
						OutputType: proto.String(".foo.bar.SimpleMsg"),
						Options:    httpOpts,
					},
				},
			},
			{
				Name: proto.String("NestedAnyService"),
				Method: []*descriptorpb.MethodDescriptorProto{
					{
						Name:       proto.String("Do"),
						InputType:  proto.String(".foo.bar.SimpleMsg"),
						OutputType: proto.String(".foo.bar.OuterNestedAnyMsg"),
						Options:    httpOpts,
					},
				},
			},
			{
				Name: proto.String("MapAnyService"),
				Method: []*descriptorpb.MethodDescriptorProto{
					{
						Name:       proto.String("Do"),
						InputType:  proto.String(".foo.bar.MapAnyMsg"),
						OutputType: proto.String(".foo.bar.SimpleMsg"),
						Options:    httpOpts,
					},
				},
			},
			{
				Name: proto.String("RecursiveAnyService"),
				Method: []*descriptorpb.MethodDescriptorProto{
					{
						Name:       proto.String("Do"),
						InputType:  proto.String(".foo.bar.RecursiveAnyNode"),
						OutputType: proto.String(".foo.bar.SimpleMsg"),
						Options:    httpOpts,
					},
				},
			},
			{
				Name: proto.String("RecursiveNoAnyService"),
				Method: []*descriptorpb.MethodDescriptorProto{
					{
						Name:       proto.String("Do"),
						InputType:  proto.String(".foo.bar.RecursiveNoAnyNode"),
						OutputType: proto.String(".foo.bar.SimpleMsg"),
						Options:    httpOpts,
					},
				},
			},
			{
				Name: proto.String("NonHttpAnyService"),
				Method: []*descriptorpb.MethodDescriptorProto{
					{
						Name:       proto.String("GetSimple"),
						InputType:  proto.String(".foo.bar.SimpleMsg"),
						OutputType: proto.String(".foo.bar.SimpleMsg"),
						Options:    httpOpts,
					},
					{
						// No google.api.http option: not exposed over HTTP/JSON.
						Name:       proto.String("StreamAny"),
						InputType:  proto.String(".foo.bar.DirectAnyMsg"),
						OutputType: proto.String(".foo.bar.DirectAnyMsg"),
					},
				},
			},
		},
	}
	fds.File = append(fds.File, serviceFileProto)

	raw, err := proto.Marshal(fds)
	if err != nil {
		t.Fatalf("proto.Marshal(service fds) failed: %v", err)
	}
	path := filepath.Join(t.TempDir(), "service_descriptor_set.pb")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatalf("os.WriteFile(%q) failed: %v", path, err)
	}
	return path
}

func TestGenerateDeprecated(t *testing.T) {
	// Setup temporary environment
	tmpDir := t.TempDir()
	outputPath := filepath.Join(tmpDir, "asdf.go")
	fdsPath, directFDSPath := writeTestConfigDescriptorSet(t, []string{any.InstalledAssetsInterface})
	serviceFDSPath := writeTestServiceDescriptorSet(t)

	// Reset global variables used for CLI flags
	resetGenerateCommand()

	args := []string{
		"--service_go_importpath", "foo/bar/service_go_proto",
		"--grpc_service", "foo.bar.Baz",
		"--service_descriptor_set", serviceFDSPath,
		"--config_descriptor_set", fdsPath,
		"--config_direct_descriptor_set", directFDSPath,
		"--intrinsic_runtime_field", "foo.bar.BazConfig.intrinsic_runtime",
		"--openapi_path", testio.MustResolveRlocation(t, openapiPath),
		"--output", outputPath,
	}

	GenerateMainCmd.SetArgs(args)

	if err := GenerateMainCmd.Execute(); err != nil {
		t.Fatalf("GenerateMainCmd.Execute() failed: %v", err)
	}

	// Check main.go content
	content, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) failed: %v", outputPath, err)
	}
	wantMainLines := []string{
		`	pb0 "foo/bar/service_go_proto"`,
		`	"intrinsic/httpjson/cachecontrol"`,
		`	anyRes, err := any.NewAnyResolver(ingressAddress)`,
		`	iaRes, err := any.NewInstalledAssetsResolverFromDependency(ctx, dep)`,
		`	server := cachecontrol.NoCacheHeaders(http.NewCrossOriginProtection().Handler(mux))`,
	}
	for _, wantMainLine := range wantMainLines {
		if !strings.Contains(string(content), wantMainLine) {
			t.Errorf("main.go missing expected line: %s. Have content: \n%s", wantMainLine, string(content))
		}
	}
}

func TestGenerateMultiService(t *testing.T) {
	tmpDir := t.TempDir()
	outputPath := filepath.Join(tmpDir, "asdf.go")
	fdsPath, directFDSPath := writeTestConfigDescriptorSet(t, []string{any.InstalledAssetsInterface})
	serviceFDSPath := writeTestServiceDescriptorSet(t)

	resetGenerateCommand()

	args := []string{
		"--http_service", "foo.bar.Baz:foo/bar/service_go_proto",
		"--http_service", "foo.bar.Qux:foo/bar/qux_go_proto",
		"--service_descriptor_set", serviceFDSPath,
		"--config_descriptor_set", fdsPath,
		"--config_direct_descriptor_set", directFDSPath,
		"--intrinsic_runtime_field", "foo.bar.BazConfig.intrinsic_runtime",
		"--openapi_path", testio.MustResolveRlocation(t, openapiPath),
		"--output", outputPath,
	}

	GenerateMainCmd.SetArgs(args)

	if err := GenerateMainCmd.Execute(); err != nil {
		t.Fatalf("GenerateMainCmd.Execute() failed: %v", err)
	}

	content, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) failed: %v", outputPath, err)
	}

	wantMainLine1 := `	pb0 "foo/bar/service_go_proto"`
	wantMainLine2 := `	pb1 "foo/bar/qux_go_proto"`
	wantRuntimeFieldLine := `	intrinsicRuntimeField   = "foo.bar.BazConfig.intrinsic_runtime"`
	if !strings.Contains(string(content), wantMainLine1) {
		t.Errorf("main.go missing expected line: %s", wantMainLine1)
	}
	if !strings.Contains(string(content), wantMainLine2) {
		t.Errorf("main.go missing expected line: %s", wantMainLine2)
	}
	if !strings.Contains(string(content), wantRuntimeFieldLine) {
		t.Errorf("main.go missing expected line: %s", wantRuntimeFieldLine)
	}
	if !strings.Contains(string(content), `	iaRes, err := any.NewInstalledAssetsResolverFromDependency(ctx, dep)`) {
		t.Errorf("main.go missing expected NewInstalledAssetsResolverFromDependency call. Have content: \n%s", string(content))
	}
}

func TestGenerateInstalledAssetsResolverFlag(t *testing.T) {
	installedAssetsWantLines := []string{
		`	anyRes, err := any.NewAnyResolver(ingressAddress)`,
		`	iaRes, err := any.NewInstalledAssetsResolverFromDependency(ctx, dep)`,
		`	iaRes.StartBackgroundRefresh(ctx)`,
		`	defer iaRes.Close()`,
		`	resolver := any.NewGreedyResolver([]any.Resolver{anyRes, iaRes})`,
	}

	tests := []struct {
		name          string
		requires      []string
		extraArgs     []string
		wantLines     []string
		unwantedLines []string
	}{
		{
			name:          "DefaultFalse",
			requires:      []string{any.InstalledAssetsInterface},
			extraArgs:     nil,
			wantLines:     installedAssetsWantLines,
			unwantedLines: []string{`	resolver, err := any.NewAnyResolver(ingressAddress)`},
		},
		{
			name:          "ExplicitTrue",
			requires:      nil,
			extraArgs:     []string{"--incompatible_disallow_installed_assets_resolver=true"},
			wantLines:     []string{`	resolver, err := any.NewAnyResolver(ingressAddress)`},
			unwantedLines: []string{`any.NewInstalledAssetsResolverFromDependency`, `any.NewGreedyResolver`, `ExtractResolvedDependency`, `descriptorpb`},
		},
		{
			name:          "ExplicitFalse",
			requires:      []string{any.InstalledAssetsInterface},
			extraArgs:     []string{"--incompatible_disallow_installed_assets_resolver=false"},
			wantLines:     installedAssetsWantLines,
			unwantedLines: []string{`	resolver, err := any.NewAnyResolver(ingressAddress)`},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			outputPath := filepath.Join(tmpDir, "main.go")
			fdsPath, directFDSPath := writeTestConfigDescriptorSet(t, tc.requires)
			serviceFDSPath := writeTestServiceDescriptorSet(t)

			resetGenerateCommand()
			t.Cleanup(resetGenerateCommand)

			args := append([]string{
				"--http_service", "foo.bar.Baz:foo/bar/service_go_proto",
				"--service_descriptor_set", serviceFDSPath,
				"--config_descriptor_set", fdsPath,
				"--config_direct_descriptor_set", directFDSPath,
				"--intrinsic_runtime_field", "foo.bar.BazConfig.intrinsic_runtime",
				"--openapi_path", testio.MustResolveRlocation(t, openapiPath),
				"--output", outputPath,
			}, tc.extraArgs...)

			GenerateMainCmd.SetArgs(args)

			if err := GenerateMainCmd.Execute(); err != nil {
				t.Fatalf("GenerateMainCmd.Execute() failed: %v", err)
			}

			content, err := os.ReadFile(outputPath)
			if err != nil {
				t.Fatalf("os.ReadFile(%q) failed: %v", outputPath, err)
			}
			for _, wantLine := range tc.wantLines {
				if !strings.Contains(string(content), wantLine) {
					t.Errorf("main.go missing expected line %q. Have content:\n%s", wantLine, string(content))
				}
			}
			for _, unwantedLine := range tc.unwantedLines {
				if strings.Contains(string(content), unwantedLine) {
					t.Errorf("main.go contains unwanted line %q. Have content:\n%s", unwantedLine, string(content))
				}
			}
		})
	}
}

func TestGenerateIntrinsicHttpImageConfig(t *testing.T) {
	fdsPath, bazConfigDirectFDSPath := writeTestConfigDescriptorSet(t, nil)
	// Direct descriptor set for a Service Asset that uses IntrinsicHttpImageConfig as its config message.
	httpImageConfigDirectFDSPath := writeTestDirectDescriptorSet(t, (&httpcfgpb.IntrinsicHttpImageConfig{}).ProtoReflect().Descriptor().ParentFile().Path())
	serviceFDSPath := writeTestServiceDescriptorSet(t)

	tests := []struct {
		name                  string
		directFDSPath         string
		intrinsicRuntimeField string
		extraArgs             []string
	}{
		{
			name:                  "EmbeddedDefaultResolver",
			directFDSPath:         bazConfigDirectFDSPath,
			intrinsicRuntimeField: "foo.bar.BazConfig.http_image_config.intrinsic_runtime",
		},
		{
			name:                  "EmbeddedDisallowInstalledAssets",
			directFDSPath:         bazConfigDirectFDSPath,
			intrinsicRuntimeField: "foo.bar.BazConfig.http_image_config.intrinsic_runtime",
			extraArgs:             []string{"--incompatible_disallow_installed_assets_resolver=true"},
		},
		{
			name:                  "TopLevelDefaultResolver",
			directFDSPath:         httpImageConfigDirectFDSPath,
			intrinsicRuntimeField: "intrinsic_proto.httpjson.v1.IntrinsicHttpImageConfig.intrinsic_runtime",
		},
		{
			name:                  "TopLevelDisallowInstalledAssets",
			directFDSPath:         httpImageConfigDirectFDSPath,
			intrinsicRuntimeField: "intrinsic_proto.httpjson.v1.IntrinsicHttpImageConfig.intrinsic_runtime",
			extraArgs:             []string{"--incompatible_disallow_installed_assets_resolver=true"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			outputPath := filepath.Join(t.TempDir(), "main.go")
			resetGenerateCommand()
			t.Cleanup(resetGenerateCommand)

			args := append([]string{
				"--http_service", "foo.bar.DirectAnyService:foo/bar/service_go_proto",
				"--service_descriptor_set", serviceFDSPath,
				"--config_descriptor_set", fdsPath,
				"--config_direct_descriptor_set", tc.directFDSPath,
				"--intrinsic_runtime_field", tc.intrinsicRuntimeField,
				"--openapi_path", testio.MustResolveRlocation(t, openapiPath),
				"--output", outputPath,
			}, tc.extraArgs...)

			GenerateMainCmd.SetArgs(args)
			if err := GenerateMainCmd.Execute(); err != nil {
				t.Fatalf("GenerateMainCmd.Execute() failed: %v", err)
			}

			content, err := os.ReadFile(outputPath)
			if err != nil {
				t.Fatalf("os.ReadFile(%q) failed: %v", outputPath, err)
			}
			var wantLine string
			if len(tc.extraArgs) > 0 {
				wantLine = `	resolver, err := any.NewAnyResolver(ingressAddress)`
			} else {
				wantLine = `	intrinsicRuntimeField   = "` + tc.intrinsicRuntimeField + `"`
			}
			if !strings.Contains(string(content), wantLine) {
				t.Errorf("main.go missing expected line %q. Have content:\n%s", wantLine, string(content))
			}
		})
	}
}

func TestGenerateWithAnyAndDisallowInstalledAssetsWithoutConfig(t *testing.T) {
	serviceFDSPath := writeTestServiceDescriptorSet(t)
	outputPath := filepath.Join(t.TempDir(), "main.go")
	resetGenerateCommand()
	t.Cleanup(resetGenerateCommand)

	args := []string{
		"--http_service", "foo.bar.DirectAnyService:foo/bar/service_go_proto",
		"--service_descriptor_set", serviceFDSPath,
		"--incompatible_disallow_installed_assets_resolver=true",
		"--openapi_path", testio.MustResolveRlocation(t, openapiPath),
		"--output", outputPath,
	}

	GenerateMainCmd.SetArgs(args)
	if err := GenerateMainCmd.Execute(); err != nil {
		t.Fatalf("GenerateMainCmd.Execute() failed: %v", err)
	}

	content, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) failed: %v", outputPath, err)
	}
	wantLines := []string{
		`	"intrinsic/httpjson/any"`,
		`	ingressAddress          = "istio-ingressgateway.app-ingress.svc.cluster.local:80"`,
		`	resolver, err := any.NewAnyResolver(ingressAddress)`,
	}
	unwantedLines := []string{
		`configDescriptorSetPath`,
		`intrinsicRuntimeField`,
		`descriptorpb`,
		`ExtractResolvedDependency`,
		`protoregistry.GlobalTypes`,
	}
	for _, wantLine := range wantLines {
		if !strings.Contains(string(content), wantLine) {
			t.Errorf("main.go missing expected line %q. Have content:\n%s", wantLine, string(content))
		}
	}
	for _, unwantedLine := range unwantedLines {
		if strings.Contains(string(content), unwantedLine) {
			t.Errorf("main.go contains unwanted line %q. Have content:\n%s", unwantedLine, string(content))
		}
	}
}

func TestGenerateWithoutConfigWhenNoAny(t *testing.T) {
	serviceFDSPath := writeTestServiceDescriptorSet(t)

	tests := []struct {
		name        string
		grpcService string
	}{
		{
			name:        "SimpleService",
			grpcService: "foo.bar.Baz",
		},
		{
			name:        "RecursiveServiceWithoutAny",
			grpcService: "foo.bar.RecursiveNoAnyService",
		},
		{
			name:        "NonHttpRpcWithAnyIgnored",
			grpcService: "foo.bar.NonHttpAnyService",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			outputPath := filepath.Join(t.TempDir(), "main.go")
			resetGenerateCommand()
			t.Cleanup(resetGenerateCommand)

			args := []string{
				"--http_service", tc.grpcService + ":foo/bar/service_go_proto",
				"--service_descriptor_set", serviceFDSPath,
				"--openapi_path", testio.MustResolveRlocation(t, openapiPath),
				"--output", outputPath,
			}

			GenerateMainCmd.SetArgs(args)
			if err := GenerateMainCmd.Execute(); err != nil {
				t.Fatalf("GenerateMainCmd.Execute() failed: %v", err)
			}

			content, err := os.ReadFile(outputPath)
			if err != nil {
				t.Fatalf("os.ReadFile(%q) failed: %v", outputPath, err)
			}
			wantLines := []string{
				`	"google.golang.org/protobuf/reflect/protoregistry"`,
				`	resolver := protoregistry.GlobalTypes`,
			}
			unwantedLines := []string{
				`configDescriptorSetPath`,
				`intrinsicRuntimeField`,
				`intrinsic/httpjson/any`,
				`descriptorpb`,
				`ExtractResolvedDependency`,
			}
			for _, wantLine := range wantLines {
				if !strings.Contains(string(content), wantLine) {
					t.Errorf("main.go missing expected line %q. Have content:\n%s", wantLine, string(content))
				}
			}
			for _, unwantedLine := range unwantedLines {
				if strings.Contains(string(content), unwantedLine) {
					t.Errorf("main.go contains unwanted line %q. Have content:\n%s", unwantedLine, string(content))
				}
			}
		})
	}
}

func TestGenerateErrors(t *testing.T) {
	// Helper to create string pointers easily
	ptr := func(s string) *string { return &s }
	tmpDir := t.TempDir()
	validFDS, validDirectFDS := writeTestConfigDescriptorSet(t, []string{any.InstalledAssetsInterface})
	emptyRequiresFDS, _ := writeTestConfigDescriptorSet(t, nil)
	serviceFDS := writeTestServiceDescriptorSet(t)

	type flags struct {
		serviceGoImportpath             *string
		grpcService                     *string
		serviceDescriptorSets           []string
		configDescriptorSet             *string
		configDirectDescriptorSet       *string
		intrinsicRuntimeField           *string
		openapiPath                     *string
		outputPath                      *string
		httpServices                    []string
		disallowInstalledAssetsResolver bool
	}

	// The "Golden" state: all flags are valid
	knownGood := flags{
		serviceGoImportpath:       ptr("foo/bar/service_go_proto"),
		grpcService:               ptr("foo.bar.Baz"),
		serviceDescriptorSets:     []string{serviceFDS},
		configDescriptorSet:       ptr(validFDS),
		configDirectDescriptorSet: ptr(validDirectFDS),
		intrinsicRuntimeField:     ptr("foo.bar.BazConfig.intrinsic_runtime"),
		openapiPath:               ptr(testio.MustResolveRlocation(t, openapiPath)),
		outputPath:                ptr(filepath.Join(tmpDir, "asdf.go")),
		httpServices:              nil,
	}

	tests := []struct {
		name            string
		modify          func(f *flags)
		wantErrContains string
	}{
		{
			name: "Error when one deprecated flag is missing (serviceGoImportpath)",
			modify: func(f *flags) {
				f.serviceGoImportpath = nil
			},
			wantErrContains: "both --grpc_service and --service_go_importpath must be specified",
		},
		{
			name: "Error when one deprecated flag is missing (grpcService)",
			modify: func(f *flags) {
				f.grpcService = nil
			},
			wantErrContains: "both --grpc_service and --service_go_importpath must be specified",
		},
		{
			name: "Error when all services are missing",
			modify: func(f *flags) {
				f.serviceGoImportpath = nil
				f.grpcService = nil
				f.httpServices = nil
			},
			wantErrContains: "no services specified",
		},
		{
			name: "Error when openapi_path is missing",
			modify: func(f *flags) {
				f.openapiPath = nil
			},
			wantErrContains: "--openapi_path is required",
		},
		{
			name: "Error when service_descriptor_set is missing",
			modify: func(f *flags) {
				f.serviceDescriptorSets = nil
			},
			wantErrContains: "--service_descriptor_set is required",
		},
		{
			name: "Error when service is not found in service_descriptor_set",
			modify: func(f *flags) {
				f.grpcService = ptr("foo.bar.DoesNotExist")
			},
			wantErrContains: "not found in service descriptor sets",
		},
		{
			name: "Error when only config_descriptor_set is provided without intrinsic_runtime_field",
			modify: func(f *flags) {
				f.intrinsicRuntimeField = nil
			},
			wantErrContains: "must be specified together",
		},
		{
			name: "Error when only intrinsic_runtime_field is provided without config_descriptor_set",
			modify: func(f *flags) {
				f.configDescriptorSet = nil
			},
			wantErrContains: "must be specified together",
		},
		{
			name: "Error when config_direct_descriptor_set is missing",
			modify: func(f *flags) {
				f.configDirectDescriptorSet = nil
			},
			wantErrContains: "must be specified together",
		},
		{
			name: "Error when service with direct google.protobuf.Any omits config flags",
			modify: func(f *flags) {
				f.grpcService = ptr("foo.bar.DirectAnyService")
				f.configDescriptorSet = nil
				f.configDirectDescriptorSet = nil
				f.intrinsicRuntimeField = nil
			},
			wantErrContains: "foo.bar.DirectAnyService.Do (request): foo.bar.DirectAnyMsg.payload",
		},
		{
			name: "Error when service with nested google.protobuf.Any omits config flags",
			modify: func(f *flags) {
				f.grpcService = ptr("foo.bar.NestedAnyService")
				f.configDescriptorSet = nil
				f.configDirectDescriptorSet = nil
				f.intrinsicRuntimeField = nil
			},
			wantErrContains: "foo.bar.NestedAnyService.Do (response): foo.bar.OuterNestedAnyMsg.inner.payload",
		},
		{
			name: "Error when service with map-valued google.protobuf.Any omits config flags",
			modify: func(f *flags) {
				f.grpcService = ptr("foo.bar.MapAnyService")
				f.configDescriptorSet = nil
				f.configDirectDescriptorSet = nil
				f.intrinsicRuntimeField = nil
			},
			wantErrContains: "foo.bar.MapAnyService.Do (request): foo.bar.MapAnyMsg.payloads",
		},
		{
			name: "Error when service with recursive message containing google.protobuf.Any omits config flags",
			modify: func(f *flags) {
				f.grpcService = ptr("foo.bar.RecursiveAnyService")
				f.configDescriptorSet = nil
				f.configDirectDescriptorSet = nil
				f.intrinsicRuntimeField = nil
			},
			wantErrContains: "foo.bar.RecursiveAnyService.Do (request): foo.bar.RecursiveAnyNode.payload",
		},
		{
			name: "Error when config_descriptor_set does not exist",
			modify: func(f *flags) {
				f.configDescriptorSet = ptr("path/to/missing.pb")
			},
			wantErrContains: "failed to load config descriptor set",
		},
		{
			name: "Error when intrinsic_runtime_field is not found in descriptor set",
			modify: func(f *flags) {
				f.intrinsicRuntimeField = ptr("foo.bar.BazConfig.does_not_exist")
			},
			wantErrContains: `field "does_not_exist" not found on "foo.bar.BazConfig"`,
		},
		{
			name: "Error when intrinsic_runtime_field is a message instead of a field",
			modify: func(f *flags) {
				f.intrinsicRuntimeField = ptr("foo.bar.BazConfig")
			},
			wantErrContains: "must start with a top-level message declared in config_proto's srcs",
		},
		{
			name: "Error when intrinsic_runtime_field starts at a message outside config_proto's srcs",
			modify: func(f *flags) {
				f.intrinsicRuntimeField = ptr("intrinsic_proto.httpjson.v1.IntrinsicHttpImageConfig.intrinsic_runtime")
			},
			wantErrContains: "must start with a top-level message declared in config_proto's srcs",
		},
		{
			name: "Error when intrinsic_runtime_field is not a ResolvedDependency message",
			modify: func(f *flags) {
				f.intrinsicRuntimeField = ptr("foo.bar.BazConfig.name")
			},
			wantErrContains: "must be a singular message field",
		},
		{
			name: "Error when intrinsic_runtime_field points to IntrinsicHttpImageConfig instead of ResolvedDependency",
			modify: func(f *flags) {
				f.intrinsicRuntimeField = ptr("foo.bar.BazConfig.http_image_config")
			},
			wantErrContains: "must be a singular \"intrinsic_proto.assets.v1.ResolvedDependency\" field",
		},
		{
			name: "Error when intermediate field in intrinsic_runtime_field is repeated",
			modify: func(f *flags) {
				f.intrinsicRuntimeField = ptr("foo.bar.BazConfig.repeated_http_configs.intrinsic_runtime")
			},
			wantErrContains: "must be a singular message",
		},
		{
			name: "Error when intermediate field in intrinsic_runtime_field is not a message",
			modify: func(f *flags) {
				f.intrinsicRuntimeField = ptr("foo.bar.BazConfig.name.intrinsic_runtime")
			},
			wantErrContains: "must be a singular message",
		},
		{
			name: "Error when leaf field in nested intrinsic_runtime_field does not exist",
			modify: func(f *flags) {
				f.intrinsicRuntimeField = ptr("foo.bar.BazConfig.http_image_config.does_not_exist")
			},
			wantErrContains: `field "does_not_exist" not found on "intrinsic_proto.httpjson.v1.IntrinsicHttpImageConfig"`,
		},
		{
			name: "Error when intrinsic_runtime_field has an empty segment",
			modify: func(f *flags) {
				f.intrinsicRuntimeField = ptr("foo.bar.BazConfig..intrinsic_runtime")
			},
			wantErrContains: "invalid intrinsic_runtime_field",
		},
		{
			name: "Error when intrinsic_runtime_field is repeated",
			modify: func(f *flags) {
				f.intrinsicRuntimeField = ptr("foo.bar.BazConfig.repeated_runtime")
			},
			wantErrContains: "must be a singular message field",
		},
		{
			name: "Error when intrinsic_runtime_field is missing dependency annotation",
			modify: func(f *flags) {
				f.intrinsicRuntimeField = ptr("foo.bar.BazConfig.unannotated_runtime")
			},
			wantErrContains: "missing the (intrinsic_proto.assets.field_metadata).dependency annotation",
		},
		{
			name: "Error when InstalledAssets interface is missing and resolver is enabled",
			modify: func(f *flags) {
				f.configDescriptorSet = ptr(emptyRequiresFDS)
			},
			wantErrContains: any.InstalledAssetsInterface,
		},
		{
			name: "Error when openapi_path does not exist",
			modify: func(f *flags) {
				f.openapiPath = ptr("path/to/nowhere.yaml")
			},
			wantErrContains: "path/to/nowhere.yaml",
		},
		{
			name: "Error when --http_service mapping is invalid",
			modify: func(f *flags) {
				f.serviceGoImportpath = nil
				f.grpcService = nil
				f.httpServices = []string{"foo.bar.Baz"}
			},
			wantErrContains: "invalid --http_service mapping format",
		},
		{
			name: "Error when duplicate service targets are provided",
			modify: func(f *flags) {
				f.serviceGoImportpath = nil
				f.grpcService = nil
				f.httpServices = []string{
					"foo.bar.Baz:foo/bar/service_go_proto",
					"foo.bar.Baz:foo/bar/service_go_proto",
				}
			},
			wantErrContains: "duplicate --http_service argument",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resetGenerateCommand()

			// Start with a fresh copy of known good flags
			f := knownGood
			// Apply the modification for this specific test case
			tc.modify(&f)

			// Construct the args slice based on non-nil pointers
			var args []string
			if f.serviceGoImportpath != nil {
				args = append(args, "--service_go_importpath", *f.serviceGoImportpath)
			}
			if f.grpcService != nil {
				args = append(args, "--grpc_service", *f.grpcService)
			}
			for _, fds := range f.serviceDescriptorSets {
				args = append(args, "--service_descriptor_set", fds)
			}
			if f.configDescriptorSet != nil {
				args = append(args, "--config_descriptor_set", *f.configDescriptorSet)
			}
			if f.configDirectDescriptorSet != nil {
				args = append(args, "--config_direct_descriptor_set", *f.configDirectDescriptorSet)
			}
			if f.intrinsicRuntimeField != nil {
				args = append(args, "--intrinsic_runtime_field", *f.intrinsicRuntimeField)
			}
			if f.openapiPath != nil {
				args = append(args, "--openapi_path", *f.openapiPath)
			}
			if f.outputPath != nil {
				args = append(args, "--output", *f.outputPath)
			}
			if f.disallowInstalledAssetsResolver {
				args = append(args, "--incompatible_disallow_installed_assets_resolver=true")
			}
			for _, entry := range f.httpServices {
				args = append(args, "--http_service", entry)
			}

			GenerateMainCmd.SetArgs(args)
			err := GenerateMainCmd.Execute()

			if err == nil {
				t.Errorf("expected error containing %q, but got nil", tc.wantErrContains)
				return
			}

			if !strings.Contains(err.Error(), tc.wantErrContains) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.wantErrContains)
			}
		})
	}
}
