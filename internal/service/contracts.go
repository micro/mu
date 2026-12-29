package service

import (
	"context"
	"encoding/json"
	"fmt"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"reflect"
	"strings"
)

// Contract returns the compiled interface of a built-in service. External
// services without a linked schema retain native registry discovery.
func Contract(name string) protoreflect.ServiceDescriptor {
	return contracts[CanonicalName(name)]
}

// ValidateContract requires a one-to-one mapping between the contract, policy
// and implementation before any method becomes callable.
func (s Spec) ValidateContract() error {
	d := Contract(s.Name)
	if d == nil {
		return nil
	}
	if s.Handler == nil || string(d.Name()) != RPCName(s.Name) || d.Methods().Len() != len(s.Endpoints) {
		return fmt.Errorf("%s: contract does not match service declaration", s.Name)
	}
	typ := reflect.TypeOf(s.Handler)
	for i := 0; i < d.Methods().Len(); i++ {
		m := d.Methods().Get(i)
		name := string(m.Name())
		h, found := typ.MethodByName(name)
		if _, ok := s.Endpoints[name]; !ok || !found || h.Type.NumIn() != 4 || h.Type.In(1) != reflect.TypeFor[context.Context]() || h.Type.NumOut() != 1 || h.Type.Out(0) != reflect.TypeFor[error]() {
			return fmt.Errorf("%s: missing policy or incompatible handler", m.FullName())
		}
		for j, desc := range []protoreflect.MessageDescriptor{m.Input(), m.Output()} {
			t := h.Type.In(j + 2)
			if t.Kind() != reflect.Pointer {
				return fmt.Errorf("%s: expected pointer", m.FullName())
			}
			if p, ok := reflect.New(t.Elem()).Interface().(proto.Message); ok && p.ProtoReflect().Descriptor().FullName() != desc.FullName() {
				return fmt.Errorf("%s: wrong message %s", m.FullName(), desc.FullName())
			}
		}
	}
	return nil
}

// Invoke accepts a protobuf request and returns the contract's generated
// response. The service gateway remains responsible for identity and metering.
func Invoke(ctx context.Context, rpc string, request proto.Message) (proto.Message, error) {
	owner, method, ok := strings.Cut(rpc, ".")
	s, registered := SpecFor(owner)
	if !ok || !registered || owner != RPCName(s.Name) || Contract(s.Name) == nil {
		return nil, fmt.Errorf("unknown RPC %q", rpc)
	}
	m := Contract(s.Name).Methods().ByName(protoreflect.Name(method))
	if m == nil || request == nil || !request.ProtoReflect().IsValid() || request.ProtoReflect().Descriptor() != m.Input() {
		return nil, fmt.Errorf("invalid request for %s", rpc)
	}
	if s.Adapt != nil {
		t, err := protoregistry.GlobalTypes.FindMessageByName(m.Input().FullName())
		if err != nil {
			return nil, err
		}
		q := t.New().Interface()
		proto.Merge(q, request)
		return s.Adapt(ctx, q)
	}
	t, err := protoregistry.GlobalTypes.FindMessageByName(m.Output().FullName())
	if err != nil {
		return nil, err
	}
	response := t.New().Interface()
	input, err := s.gatewayInput(method, request)
	if err != nil {
		return nil, err
	}
	if err := Call(ctx, s.Name, rpc, input, response); err != nil {
		return nil, err
	}
	return response, nil
}

func (s Spec) gatewayInput(method string, request proto.Message) (any, error) {
	h, ok := reflect.TypeOf(s.Handler).MethodByName(method)
	if !ok || h.Type.NumIn() != 4 {
		return nil, fmt.Errorf("unknown handler %s.%s", s.Name, method)
	}
	if !h.Type.In(2).Implements(reflect.TypeFor[proto.Message]()) {
		// Native Go handlers consume JSON numbers, whereas ProtoJSON quotes
		// 64-bit integers. Copy the wire fields without a float64 round trip.
		return nativeInput(request.ProtoReflect())
	}
	return request, nil
}

// DecodeInput uses the compiled request type for JSON clients. Keep the
// existing response envelope and the explicit Contacts pagination adapter.
func (s Spec) DecodeInput(m protoreflect.MethodDescriptor, raw []byte) (any, error) {
	if m == nil || m.Parent() != Contract(s.Name) || s.Handler == nil {
		return nil, fmt.Errorf("invalid contract for %s", s.Name)
	}
	t, err := protoregistry.GlobalTypes.FindMessageByName(m.Input().FullName())
	if err != nil {
		return nil, err
	}
	q := t.New().Interface()
	// Existing JSON clients can send extra fields. Only declared inputs cross
	// the gateway, and account identity still travels exclusively in context.
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, q); err != nil {
		return nil, err
	}
	return s.gatewayInput(string(m.Name()), q)
}

func nativeInput(m protoreflect.Message) (any, error) {
	if strings.HasPrefix(string(m.Descriptor().FullName()), "google.protobuf.") {
		b, err := protojson.Marshal(m.Interface())
		return json.RawMessage(b), err
	}
	out := map[string]any{}
	var err error
	m.Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		var val any
		switch {
		case f.IsMap():
			data := map[string]any{}
			v.Map().Range(func(k protoreflect.MapKey, x protoreflect.Value) bool {
				data[k.String()], err = nativeValue(f.MapValue(), x)
				return err == nil
			})
			val = data
		case f.IsList():
			l := v.List()
			items := make([]any, l.Len())
			for i := range items {
				items[i], err = nativeValue(f, l.Get(i))
				if err != nil {
					return false
				}
			}
			val = items
		default:
			val, err = nativeValue(f, v)
		}
		out[f.JSONName()] = val
		return err == nil
	})
	return out, err
}

func nativeValue(f protoreflect.FieldDescriptor, v protoreflect.Value) (any, error) {
	if f.Message() != nil {
		return nativeInput(v.Message())
	}
	return v.Interface(), nil
}
