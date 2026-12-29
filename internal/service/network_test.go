package service

import "testing"

func TestNetworkRegistryCannotExposeRPC(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_REGISTRY", "mdns")
	t.Setenv("MU_ADVERTISE", ":9000")
	Init()
	if advertiseAddress() != "127.0.0.1:0" {
		t.Fatal("network-facing address advertised")
	}
	if tr.String() != "memory" || reg.String() != "memory" {
		t.Fatal("unauthenticated network transport enabled")
	}
}

type testReceiver struct{}

func TestRPCTransportBoundary(t *testing.T) {
	s := Spec{Name: "dns", Handler: testReceiver{}, Endpoints: map[string]Endpoint{"Lookup": {}}}
	a := s.Actions()[0]
	if a.RPC != "Dns.Lookup" || a.Tool != "dns_lookup" || s.transportEndpoint(a.RPC) != "testReceiver.Lookup" {
		t.Fatal(a)
	}
	for _, e := range []string{"Other.Lookup", "Dns.Unknown", "testReceiver.Lookup"} {
		if s.transportEndpoint(e) != e {
			t.Fatal(e)
		}
	}
}
