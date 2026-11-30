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

package resolvingmessage

import (
	"encoding/json"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func TestResolvingMessage(t *testing.T) {
	fdp := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("custom_config.proto"),
		Package: proto.String("intrinsic_proto.test"),
		Syntax:  proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("CustomConfig"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     proto.String("name"),
						Number:   proto.Int32(1),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						JsonName: proto.String("name"),
					},
				},
			},
		},
	}
	fd, err := protodesc.NewFile(fdp, nil)
	if err != nil {
		t.Fatalf("protodesc.NewFile() failed: %v", err)
	}
	md := fd.Messages().ByName("CustomConfig")
	types := new(protoregistry.Types)
	if err := types.RegisterMessage(dynamicpb.NewMessageType(md)); err != nil {
		t.Fatalf("types.RegisterMessage() failed: %v", err)
	}

	dynMsg := dynamicpb.NewMessage(md)
	dynMsg.Set(md.Fields().ByName("name"), protoreflect.ValueOfString("inference_runtime"))
	anyMsg, err := anypb.New(dynMsg)
	if err != nil {
		t.Fatalf("anypb.New() failed: %v", err)
	}

	typed := NewTyped(types, anyMsg)
	if typed.Typed() != anyMsg {
		t.Errorf("Typed() returned unexpected message")
	}
	gotJSON, err := json.Marshal(typed)
	if err != nil {
		t.Fatalf("json.Marshal(typed) failed: %v", err)
	}
	if !strings.Contains(string(gotJSON), `"@type":"type.googleapis.com/intrinsic_proto.test.CustomConfig"`) ||
		!strings.Contains(string(gotJSON), `"name":"inference_runtime"`) {
		t.Errorf("json.Marshal(typed) = %s, want resolved CustomConfig", string(gotJSON))
	}
}

func TestNilResolverUsesEmptyResolver(t *testing.T) {
	tsMsg := New(nil, &timestamppb.Timestamp{Seconds: 123})
	got, err := json.Marshal(tsMsg)
	if err != nil {
		t.Fatalf("json.Marshal(tsMsg) failed: %v", err)
	}
	if string(got) != `"1970-01-01T00:02:03Z"` {
		t.Errorf("json.Marshal(tsMsg) = %s, want %q", string(got), `"1970-01-01T00:02:03Z"`)
	}

	wellKnownAny, err := anypb.New(wrapperspb.String("hello"))
	if err != nil {
		t.Fatalf("anypb.New() failed: %v", err)
	}
	if _, err := json.Marshal(NewTyped(nil, wellKnownAny)); err == nil {
		t.Errorf("json.Marshal with nil resolver unexpectedly resolved a global type")
	}
}
