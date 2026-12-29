package agent

import (
	"context"
	wire "github.com/miekg/dns"
	gmai "go-micro.dev/v6/model"
	"mu/internal/auth"
	"mu/internal/resolver"
	"mu/internal/service"
	"mu/internal/thread"
	"mu/service/dns"
	"net"
	"strings"
	"testing"
)

func TestDNSCommand(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &wire.Server{PacketConn: pc, Handler: wire.HandlerFunc(func(w wire.ResponseWriter, q *wire.Msg) {
		r := new(wire.Msg).SetReply(q)
		if q.Question[0].Name == "missing.example." {
			r.Rcode = wire.RcodeNameError
		} else if q.Question[0].Qtype == wire.TypeMX {
			mx, _ := wire.NewRR("example.org. 120 IN MX 10 mail.example.org.")
			r.Answer = []wire.RR{mx}
		}
		_ = w.WriteMsg(r)
	})}
	go srv.ActivateAndServe()
	defer srv.Shutdown()
	t.Setenv("MU_DNS_SERVER", pc.LocalAddr().String())
	if _, ok := service.SpecFor("dns"); !ok {
		dns.Load()
	}
	opts := QueryOpts{interactive: true, Context: ClientContext{Room: "home"}}
	if op := namedOperation("DNS Lookup example.org", []string{"dns"}, opts); op != "dns_lookup" {
		t.Fatalf("operation %q", op)
	}
	if namedOperation("dns lookup example.org", []string{"news"}, opts) != "" {
		t.Fatal("expanded service scope")
	}
	called := 0
	f := onlyOperation("dns_lookup")(func(ctx context.Context, c gmai.ToolCall) gmai.ToolResult { called++; return gmai.ToolResult{} })
	f(context.Background(), gmai.ToolCall{Name: "dns.Server.Lookup"})
	f(context.Background(), gmai.ToolCall{Name: "dns.Server.Write"})
	f(context.Background(), gmai.ToolCall{Name: "news.Server.List"})
	if called != 1 {
		t.Fatalf("dispatched %d operations", called)
	}
	for prompt, want := range map[string]string{"dns lookup example.org": "No A records", "DNS lookup MX example.org": "120s", "dns lookup example.org TXT": "No TXT records", "dns lookup example.org ANY": "Use", "dig example.org MX": "10 mail.example.org.", "dns mx example.org": "120s", "dig example.org": "No A records", "dig missing.example": "does not exist", "dig example.org ANY": "Use"} {
		got, ok := dnsCommand("test", prompt, opts)
		if !ok || !strings.Contains(got, want) {
			t.Errorf("%s: %q matched=%t", prompt, got, ok)
		}
	}
	for _, o := range []QueryOpts{{}, {interactive: true, Public: true}, {interactive: true, NoTools: true}, {interactive: true, Tools: []string{"mail"}}} {
		if _, ok := dnsCommand("test", "dig example.org", o); ok {
			t.Fatal("out of scope")
		}
	}
	const owner = "dns-test-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true, Admin: true})
	defer auth.RemoveAccountForTest(owner)
	a, err := Ask(AskRequest{Account: owner, Client: thread.WebClient, Text: "dns lookup example.org MX", Agent: DefaultPlatformAgent})
	if err != nil || !strings.Contains(a.Text, "mail.example.org.") {
		t.Fatalf("chat: %q %v", a.Text, err)
	}
	mx, err := resolver.System().LookupMX(context.Background(), "example.org.")
	if err != nil || len(mx) != 1 || mx[0].Host != "mail.example.org." {
		t.Fatalf("SMTP resolver: %v %v", mx, err)
	}
}
