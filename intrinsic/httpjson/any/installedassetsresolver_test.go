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

package any

import (
	"context"
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/testing/protocmp"
	descriptorpb "google.golang.org/protobuf/types/descriptorpb"
	dynamicpb "google.golang.org/protobuf/types/dynamicpb"
	anypb "google.golang.org/protobuf/types/known/anypb"

	gcpb "intrinsic/assets/proto/v1/grpc_connection_go_proto"
	rdpb "intrinsic/assets/proto/v1/resolved_dependency_go_proto"
	httpcfgpb "intrinsic/httpjson/proto/v1/intrinsic_http_image_config_go_proto"
	"intrinsic/util/proto/descriptor"
)

func TestInstalledAssetsResolver_FindMessageByURL(t *testing.T) {
	fakeServerURL := MustMakeFakeServer(t)

	resolver, err := NewInstalledAssetsResolver(fakeServerURL)
	if err != nil {
		t.Fatalf("Failed to create resolver: %v", err)
	}

	t.Run("BeforeRefresh", func(t *testing.T) {
		mt, err := resolver.FindMessageByURL("type.googleapis.com/google.protobuf.Any")
		if mt != nil {
			t.Errorf("Expected nil message type, got %v", mt)
		}
		if err != protoregistry.NotFound {
			t.Errorf("Expected protoregistry.NotFound, got %v", err)
		}
	})

	if err := resolver.RefreshInstalledAssets(); err != nil {
		t.Fatalf("RefreshInstalledAssets failed: %v", err)
	}

	t.Run("AfterRefresh", func(t *testing.T) {
		mt, err := resolver.FindMessageByURL("type.googleapis.com/google.protobuf.Any")
		if mt == nil {
			t.Fatal("Expected message type, got nil")
		}
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}
		if mt.Descriptor().FullName() != "google.protobuf.Any" {
			t.Errorf("Expected google.protobuf.Any, got %v", mt.Descriptor().FullName())
		}
	})
}

func TestInstalledAssetsResolver_FromDependency(t *testing.T) {
	server, fakeServerURL := MustMakeFakeServerWithServer(t)

	dep := &rdpb.ResolvedDependency{
		Interfaces: map[string]*rdpb.ResolvedDependency_Interface{
			InstalledAssetsInterface: {
				Protocol: &rdpb.ResolvedDependency_Interface_Grpc_{
					Grpc: &rdpb.ResolvedDependency_Interface_Grpc{
						Connection: &gcpb.GrpcConnection{
							Address: fakeServerURL,
							Metadata: []*gcpb.GrpcConnection_Metadata{
								{
									Key:   "x-resource-instance-name",
									Value: "intrinsic_runtime",
								},
							},
						},
					},
				},
			},
		},
	}

	resolver, err := NewInstalledAssetsResolverFromDependency(context.Background(), dep)
	if err != nil {
		t.Fatalf("NewInstalledAssetsResolverFromDependency failed: %v", err)
	}

	if err := resolver.RefreshInstalledAssets(); err != nil {
		t.Fatalf("RefreshInstalledAssets failed: %v", err)
	}

	gotMetadata := server.LastMetadata().Get("x-resource-instance-name")
	wantMetadata := []string{"intrinsic_runtime"}
	if diff := cmp.Diff(wantMetadata, gotMetadata); diff != "" {
		t.Errorf("x-resource-instance-name metadata mismatch (-want +got):\n%s", diff)
	}

	mt, err := resolver.FindMessageByURL("type.googleapis.com/google.protobuf.Any")
	if err != nil {
		t.Fatalf("FindMessageByURL failed: %v", err)
	}
	if mt == nil || mt.Descriptor().FullName() != "google.protobuf.Any" {
		t.Errorf("FindMessageByURL got %v, want google.protobuf.Any", mt)
	}
}

func TestExtractResolvedDependency(t *testing.T) {
	// Build a FileDescriptorSet containing IntrinsicHttpImageConfig (and transitively
	// ResolvedDependency) plus a synthetic TestServiceConfig message.
	fds := descriptor.FileDescriptorSetFrom(&httpcfgpb.IntrinsicHttpImageConfig{})
	depFileName := (&rdpb.ResolvedDependency{}).ProtoReflect().Descriptor().ParentFile().Path()
	httpCfgFileName := (&httpcfgpb.IntrinsicHttpImageConfig{}).ProtoReflect().Descriptor().ParentFile().Path()
	configFileProto := &descriptorpb.FileDescriptorProto{
		Syntax:     proto.String("proto3"),
		Name:       proto.String("example/test_config.proto"),
		Package:    proto.String("example"),
		Dependency: []string{depFileName, httpCfgFileName},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("TestServiceConfig"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     proto.String("intrinsic_runtime"),
						Number:   proto.Int32(4),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".intrinsic_proto.assets.v1.ResolvedDependency"),
					},
					{
						Name:   proto.String("name"),
						Number: proto.Int32(5),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
					},
					{
						Name:     proto.String("http_image_config"),
						Number:   proto.Int32(6),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".intrinsic_proto.httpjson.v1.IntrinsicHttpImageConfig"),
					},
					{
						Name:     proto.String("repeated_http_configs"),
						Number:   proto.Int32(7),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".intrinsic_proto.httpjson.v1.IntrinsicHttpImageConfig"),
					},
				},
			},
		},
	}
	fds.File = append(fds.File, configFileProto)

	// Look up the dynamic descriptors to construct serialized Any payloads for the test cases.
	files, err := protodesc.NewFiles(fds)
	if err != nil {
		t.Fatalf("protodesc.NewFiles failed: %v", err)
	}
	desc, err := files.FindDescriptorByName("example.TestServiceConfig.intrinsic_runtime")
	if err != nil {
		t.Fatalf("FindDescriptorByName failed: %v", err)
	}
	fieldDesc := desc.(protoreflect.FieldDescriptor)
	msgDesc := fieldDesc.ContainingMessage()

	// Construct a TestServiceConfig with intrinsic_runtime populated.
	wantDep := &rdpb.ResolvedDependency{
		Name: "ai.intrinsic.runtime",
		Interfaces: map[string]*rdpb.ResolvedDependency_Interface{
			InstalledAssetsInterface: {
				Protocol: &rdpb.ResolvedDependency_Interface_Grpc_{
					Grpc: &rdpb.ResolvedDependency_Interface_Grpc{
						Connection: &gcpb.GrpcConnection{
							Address: "ingress:80",
						},
					},
				},
			},
		},
	}
	depBytes, err := proto.Marshal(wantDep)
	if err != nil {
		t.Fatalf("proto.Marshal(wantDep) failed: %v", err)
	}

	// TestServiceConfig is built synthetically above with no generated Go type, so
	// dynCfg must be dynamic. dynDep must also be dynamic (rather than passing
	// wantDep directly) because dynamicpb.Message.Set requires the value's
	// descriptor to be the exact instance from protodesc.NewFiles, not the
	// compiled-in rdpb descriptor.
	dynCfg := dynamicpb.NewMessage(msgDesc)
	dynDep := dynamicpb.NewMessage(fieldDesc.Message())
	if err := proto.Unmarshal(depBytes, dynDep); err != nil {
		t.Fatalf("proto.Unmarshal(depBytes, dynDep) failed: %v", err)
	}
	dynCfg.Set(fieldDesc, protoreflect.ValueOfMessage(dynDep))

	cfgBytes, err := proto.Marshal(dynCfg)
	if err != nil {
		t.Fatalf("proto.Marshal(dynCfg) failed: %v", err)
	}
	cfgAny := &anypb.Any{
		TypeUrl: "type.googleapis.com/example.TestServiceConfig",
		Value:   cfgBytes,
	}

	// Construct a TestServiceConfig with embedded http_image_config.intrinsic_runtime populated.
	httpCfgFieldDesc := msgDesc.Fields().ByName("http_image_config")
	httpCfgMsgBytes, err := proto.Marshal(&httpcfgpb.IntrinsicHttpImageConfig{IntrinsicRuntime: wantDep})
	if err != nil {
		t.Fatalf("proto.Marshal(IntrinsicHttpImageConfig) failed: %v", err)
	}
	dynHTTPCfg := dynamicpb.NewMessage(httpCfgFieldDesc.Message())
	if err := proto.Unmarshal(httpCfgMsgBytes, dynHTTPCfg); err != nil {
		t.Fatalf("proto.Unmarshal(httpCfgMsgBytes, dynHTTPCfg) failed: %v", err)
	}
	dynCfgWithEmbeddedDep := dynamicpb.NewMessage(msgDesc)
	dynCfgWithEmbeddedDep.Set(httpCfgFieldDesc, protoreflect.ValueOfMessage(dynHTTPCfg))
	cfgWithEmbeddedDepBytes, err := proto.Marshal(dynCfgWithEmbeddedDep)
	if err != nil {
		t.Fatalf("proto.Marshal(dynCfgWithEmbeddedDep) failed: %v", err)
	}
	cfgWithEmbeddedDepAny := &anypb.Any{
		TypeUrl: "type.googleapis.com/example.TestServiceConfig",
		Value:   cfgWithEmbeddedDepBytes,
	}

	// Construct a TestServiceConfig with http_image_config set but its intrinsic_runtime unset.
	dynCfgWithEmptyEmbedded := dynamicpb.NewMessage(msgDesc)
	dynCfgWithEmptyEmbedded.Set(httpCfgFieldDesc, protoreflect.ValueOfMessage(dynamicpb.NewMessage(httpCfgFieldDesc.Message())))
	cfgWithEmptyEmbeddedBytes, err := proto.Marshal(dynCfgWithEmptyEmbedded)
	if err != nil {
		t.Fatalf("proto.Marshal(dynCfgWithEmptyEmbedded) failed: %v", err)
	}
	cfgWithEmptyEmbeddedAny := &anypb.Any{
		TypeUrl: "type.googleapis.com/example.TestServiceConfig",
		Value:   cfgWithEmptyEmbeddedBytes,
	}

	// Construct a top-level IntrinsicHttpImageConfig Any payload.
	topLevelHTTPConfigAny, err := anypb.New(&httpcfgpb.IntrinsicHttpImageConfig{IntrinsicRuntime: wantDep})
	if err != nil {
		t.Fatalf("anypb.New(IntrinsicHttpImageConfig) failed: %v", err)
	}

	// Construct a TestServiceConfig with intrinsic_runtime unset (only a non-dependency field set).
	nameFieldDesc := msgDesc.Fields().ByName("name")
	dynCfgWithoutDep := dynamicpb.NewMessage(msgDesc)
	dynCfgWithoutDep.Set(nameFieldDesc, protoreflect.ValueOfString("my_instance"))
	cfgWithoutDepBytes, err := proto.Marshal(dynCfgWithoutDep)
	if err != nil {
		t.Fatalf("proto.Marshal(dynCfgWithoutDep) failed: %v", err)
	}
	cfgWithoutDepAny := &anypb.Any{
		TypeUrl: "type.googleapis.com/example.TestServiceConfig",
		Value:   cfgWithoutDepBytes,
	}

	tests := []struct {
		name          string
		configAny     *anypb.Any
		fds           *descriptorpb.FileDescriptorSet
		fieldFullName string
		wantDep       *rdpb.ResolvedDependency
		wantErr       bool
	}{
		{
			name:          "ValidConfig",
			configAny:     cfgAny,
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.intrinsic_runtime",
			wantDep:       wantDep,
			wantErr:       false,
		},
		{
			name:          "ValidEmbeddedIntrinsicHttpImageConfig",
			configAny:     cfgWithEmbeddedDepAny,
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.http_image_config.intrinsic_runtime",
			wantDep:       wantDep,
			wantErr:       false,
		},
		{
			name:          "ValidTopLevelIntrinsicHttpImageConfig",
			configAny:     topLevelHTTPConfigAny,
			fds:           fds,
			fieldFullName: "intrinsic_proto.httpjson.v1.IntrinsicHttpImageConfig.intrinsic_runtime",
			wantDep:       wantDep,
			wantErr:       false,
		},
		{
			name:          "NilConfigReturnsNil",
			configAny:     nil,
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.intrinsic_runtime",
			wantDep:       nil,
			wantErr:       false,
		},
		{
			name:          "EmptyConfigReturnsNil",
			configAny:     &anypb.Any{},
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.intrinsic_runtime",
			wantDep:       nil,
			wantErr:       false,
		},
		{
			name:          "TypedEmptyConfigReturnsNil",
			configAny:     &anypb.Any{TypeUrl: "type.googleapis.com/example.TestServiceConfig"},
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.intrinsic_runtime",
			wantDep:       nil,
			wantErr:       false,
		},
		{
			name:          "TypedEmptyConfigMismatchedType",
			configAny:     &anypb.Any{TypeUrl: "type.googleapis.com/intrinsic_proto.httpjson.v1.IntrinsicHttpImageConfig"},
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.intrinsic_runtime",
			wantDep:       nil,
			wantErr:       true,
		},
		{
			name:          "TypedEmptyConfigInvalidFieldPath",
			configAny:     &anypb.Any{TypeUrl: "type.googleapis.com/example.TestServiceConfig"},
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.missing_field",
			wantDep:       nil,
			wantErr:       true,
		},
		{
			name:          "UnsetFieldReturnsNil",
			configAny:     cfgWithoutDepAny,
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.intrinsic_runtime",
			wantDep:       nil,
			wantErr:       false,
		},
		{
			name:          "UnsetIntermediateFieldReturnsNil",
			configAny:     cfgWithoutDepAny,
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.http_image_config.intrinsic_runtime",
			wantDep:       nil,
			wantErr:       false,
		},
		{
			name:          "UnsetLeafInEmbeddedFieldReturnsNil",
			configAny:     cfgWithEmptyEmbeddedAny,
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.http_image_config.intrinsic_runtime",
			wantDep:       nil,
			wantErr:       false,
		},
		{
			name:          "NilFDS",
			configAny:     cfgAny,
			fds:           nil,
			fieldFullName: "example.TestServiceConfig.intrinsic_runtime",
			wantDep:       nil,
			wantErr:       true,
		},
		{
			name:          "EmptyFieldFullName",
			configAny:     cfgAny,
			fds:           fds,
			fieldFullName: "",
			wantDep:       nil,
			wantErr:       true,
		},
		{
			name:          "MismatchedMessageType",
			configAny:     cfgAny,
			fds:           fds,
			fieldFullName: "example.OtherConfig.intrinsic_runtime",
			wantDep:       nil,
			wantErr:       true,
		},
		{
			name:          "NonExistentField",
			configAny:     cfgAny,
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.missing_field",
			wantDep:       nil,
			wantErr:       true,
		},
		{
			name:          "NonResolvedDependencyField",
			configAny:     cfgWithoutDepAny,
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.name",
			wantDep:       nil,
			wantErr:       true,
		},
		{
			name:          "EmbeddedMessageInsteadOfResolvedDependency",
			configAny:     cfgWithEmbeddedDepAny,
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.http_image_config",
			wantDep:       nil,
			wantErr:       true,
		},
		{
			name:          "NonMessageIntermediateField",
			configAny:     cfgWithoutDepAny,
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.name.intrinsic_runtime",
			wantDep:       nil,
			wantErr:       true,
		},
		{
			name:          "RepeatedIntermediateField",
			configAny:     cfgWithoutDepAny,
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.repeated_http_configs.intrinsic_runtime",
			wantDep:       nil,
			wantErr:       true,
		},
		{
			name:          "NonExistentLeafInEmbeddedField",
			configAny:     cfgWithEmbeddedDepAny,
			fds:           fds,
			fieldFullName: "example.TestServiceConfig.http_image_config.missing_field",
			wantDep:       nil,
			wantErr:       true,
		},
		{
			name:          "EmptySegmentInFieldPath",
			configAny:     cfgAny,
			fds:           fds,
			fieldFullName: "example.TestServiceConfig..intrinsic_runtime",
			wantDep:       nil,
			wantErr:       true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotDep, err := ExtractResolvedDependency(tc.configAny, tc.fds, tc.fieldFullName)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ExtractResolvedDependency() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if diff := cmp.Diff(tc.wantDep, gotDep, protocmp.Transform()); diff != "" {
				t.Errorf("ExtractResolvedDependency() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestInstalledAssetsResolver_FindExtension(t *testing.T) {
	resolver, err := NewInstalledAssetsResolver("localhost:0")
	if err != nil {
		t.Fatalf("Failed to create resolver: %v", err)
	}

	if ext, err := resolver.FindExtensionByName("some.extension"); ext != nil || !errors.Is(err, protoregistry.NotFound) {
		t.Errorf("FindExtensionByName: expected nil, NotFound; got %v, %v", ext, err)
	}

	if ext, err := resolver.FindExtensionByNumber("some.message", 42); ext != nil || !errors.Is(err, protoregistry.NotFound) {
		t.Errorf("FindExtensionByNumber: expected nil, NotFound; got %v, %v", ext, err)
	}
}

func TestInstalledAssetsResolver_RefreshOnVersionChange(t *testing.T) {
	server, serverURL := MustMakeFakeServerWithServer(t)

	server.SetVersion("1.0.0+hash1")
	resolver, err := NewInstalledAssetsResolver(serverURL)
	if err != nil {
		t.Fatalf("Failed to create resolver: %v", err)
	}

	// First refresh should fetch asset.
	if err := resolver.RefreshInstalledAssets(); err != nil {
		t.Fatalf("RefreshInstalledAssets failed: %v", err)
	}
	if got := server.BatchGetCount(); got != 1 {
		t.Errorf("Expected BatchGetCount 1, got %d", got)
	}

	// Second refresh with same version (and hash) should not fetch.
	if err := resolver.RefreshInstalledAssets(); err != nil {
		t.Fatalf("RefreshInstalledAssets failed: %v", err)
	}
	if got := server.BatchGetCount(); got != 1 {
		t.Errorf("Expected BatchGetCount 1, got %d", got)
	}

	// Third refresh with different hash should fetch.
	server.SetVersion("1.0.0+hash2")
	if err := resolver.RefreshInstalledAssets(); err != nil {
		t.Fatalf("RefreshInstalledAssets failed: %v", err)
	}
	if got := server.BatchGetCount(); got != 2 {
		t.Errorf("Expected BatchGetCount 2 after hash change, got %d", got)
	}

	// Fourth refresh with lower semver version should also fetch because version is different.
	server.SetVersion("0.9.0")
	if err := resolver.RefreshInstalledAssets(); err != nil {
		t.Fatalf("RefreshInstalledAssets failed: %v", err)
	}
	if got := server.BatchGetCount(); got != 3 {
		t.Errorf("Expected BatchGetCount 3 after version change, got %d", got)
	}
}
