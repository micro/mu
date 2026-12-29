// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// Exercise every method without performing its side effects. Include nonzero
// scalar values so JSON names and integer representations are checked.
func TestServiceAdapters(t *testing.T) {
	seen := map[string]string{}
	for _, s := range specs {
		for _, a := range s.Actions() {
			t.Run(a.RPC, func(t *testing.T) {
				key := a.Service + "/" + strings.ToLower(a.Method)
				if prior, ok := seen[key]; ok {
					t.Fatalf("%s also maps to %s", prior, key)
				}
				seen[key] = a.RPC
				if s.Adapt != nil {
					return
				}
				q := dynamicpb.NewMessage(a.Contract.Input())
				fields := q.Descriptor().Fields()
				for i := 0; i < fields.Len(); i++ {
					f := fields.Get(i)
					if !f.IsList() && !f.IsMap() && f.Message() != nil && !strings.HasPrefix(string(f.Message().FullName()), "google.protobuf.") {
						q.Mutable(f)
					}
					if f.IsList() || f.IsMap() || f.Message() != nil {
						continue
					}
					var v protoreflect.Value
					switch f.Kind() {
					case protoreflect.StringKind:
						v = protoreflect.ValueOfString("sample")
					case protoreflect.Int64Kind:
						v = protoreflect.ValueOfInt64(7)
					case protoreflect.Int32Kind:
						v = protoreflect.ValueOfInt32(7)
					case protoreflect.Uint64Kind:
						v = protoreflect.ValueOfUint64(7)
					case protoreflect.Uint32Kind:
						v = protoreflect.ValueOfUint32(7)
					case protoreflect.BoolKind:
						v = protoreflect.ValueOfBool(true)
					case protoreflect.DoubleKind:
						v = protoreflect.ValueOfFloat64(1.5)
					case protoreflect.FloatKind:
						v = protoreflect.ValueOfFloat32(1.5)
					case protoreflect.BytesKind:
						v = protoreflect.ValueOfBytes([]byte("sample"))
					default:
						continue
					}
					q.Set(f, v)
				}
				raw, err := protojson.Marshal(q)
				if err != nil {
					t.Fatal(err)
				}
				in, err := s.DecodeInput(a.Contract, raw)
				if err != nil {
					t.Fatal(err)
				}
				if p, ok := in.(proto.Message); ok {
					if !proto.Equal(p, q) {
						t.Fatal("request changed")
					}
					return
				}
				h, _ := reflect.TypeOf(s.Handler).MethodByName(a.Method)
				v := reflect.New(h.Type.In(2).Elem()).Interface()
				b, err := json.Marshal(in)
				if err != nil {
					t.Fatal(err)
				}
				if err = json.Unmarshal(b, v); err != nil {
					t.Fatal(err)
				}
				b, err = json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				back := dynamicpb.NewMessage(a.Contract.Input())
				if err = protojson.Unmarshal(b, back); err != nil || !proto.Equal(back, q) {
					t.Errorf("native round trip %s: %v", b, err)
				}
			})
		}
	}
}
