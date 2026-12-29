package service

import (
	"context"
	"encoding/json"
	"testing"

	codepb "mu/proto/service/code/v1"
	dnspb "mu/proto/service/dns/v1"
)

type NativeFixture struct{}
type NativeQuery struct {
	Name string `json:"name"`
}
type NativeAnswer struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

func (NativeFixture) Lookup(ctx context.Context, q *NativeQuery, r *NativeAnswer) error {
	r.Name = AccountFrom(ctx) + "/" + q.Name
	r.Status = "ok"
	return nil
}

func TestContractThroughNativeGateway(t *testing.T) {
	spec := Spec{Name: "dns", Handler: new(NativeFixture), Scoped: true, Endpoints: map[string]Endpoint{"Lookup": {}}}
	if err := Register(spec); err != nil {
		t.Fatal(err)
	}
	ctx := WithAccount(context.Background(), "owner")
	q := &dnspb.LookupRequest{Name: "example.org"}
	if _, err := Invoke(context.Background(), "Dns.Lookup", q); err == nil {
		t.Fatal("scope bypass")
	}
	if _, err := Invoke(ctx, "Dns.Lookup", &codepb.IssuesRequest{}); err == nil {
		t.Fatal("wrong input accepted")
	}
	got, err := Invoke(ctx, "Dns.Lookup", q)
	if err != nil {
		t.Fatal(err)
	}
	if got.(*dnspb.LookupResponse).Name != "owner/example.org" {
		t.Fatal(got)
	}
	for _, name := range []string{"lookup", "Dns.Lookup", "NativeFixture.Lookup"} {
		if ep, err := ResolveEndpoint("dns", name); err != nil || ep != "Dns.Lookup" {
			t.Fatal(ep, err)
		}
	}
	spec.Endpoints = nil
	if spec.ValidateContract() == nil {
		t.Fatal("missing policy accepted")
	}
}

func TestNativeIntegerPrecision(t *testing.T) {
	input, err := nativeInput((&codepb.IssuesRequest{Page: 9007199254740993}).ProtoReflect())
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(input)
	if err != nil || string(b) != `{"page":9007199254740993}` {
		t.Fatal(string(b), err)
	}
}
