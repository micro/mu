package dns

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	wire "github.com/miekg/dns"
	"mu/internal/auth"
	"mu/internal/resolver"
	"mu/internal/service"
)

func TestDNSPage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "dns-page-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &wire.Server{PacketConn: pc, Handler: wire.HandlerFunc(func(w wire.ResponseWriter, q *wire.Msg) {
		r := new(wire.Msg).SetReply(q)
		if q.Question[0].Qtype == wire.TypeMX && q.Question[0].Name == "example.org." {
			mx, _ := wire.NewRR("example.org. 120 IN MX 10 mail.example.org.")
			r.Answer = []wire.RR{mx}
		}
		_ = w.WriteMsg(r)
	})}
	go srv.ActivateAndServe()
	defer srv.Shutdown()
	t.Setenv("MU_DNS_SERVER", pc.LocalAddr().String())
	if _, ok := service.SpecFor("dns"); !ok {
		Load()
	}
	request := func(method, body string) *http.Request {
		r := httptest.NewRequest(method, "/dns", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		return r
	}
	get := request("GET", "")
	w := httptest.NewRecorder()
	Handler(w, get)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `value="A" selected`) {
		t.Fatalf("GET %d, no default", w.Code)
	}
	for _, typ := range resolver.Types {
		if !strings.Contains(w.Body.String(), `<option value="`+typ+`"`) {
			t.Error(typ)
		}
	}
	form := url.Values{"name": {"example.org"}, "type": {"MX"}}
	w = httptest.NewRecorder()
	Handler(w, request("POST", form.Encode()))
	if w.Code != 403 {
		t.Fatal("missing CSRF accepted", w.Code)
	}
	form.Set("_csrf", auth.CSRFToken(get))
	w = httptest.NewRecorder()
	Handler(w, request("POST", form.Encode()))
	for _, want := range []string{`value="MX" selected`, `value="example.org"`, "10 mail.example.org.", "TTL 120 s"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("POST status %d missing %s", w.Code, want)
		}
	}
}
func TestAnswerRendering(t *testing.T) {
	r := LookupResponse{Name: "example.org", Type: "TXT", Status: "NOERROR", Records: []resolver.Record{{Type: "TXT", Value: "<script>alert(1)</script>"}}}
	if !strings.Contains(answers(r), "&lt;script&gt;") {
		t.Error("unescaped record")
	}
	for status, part := range map[string]string{"NXDOMAIN": "does not exist", "NODATA": "No TXT records"} {
		r.Status = status
		if !strings.Contains(answers(r), part) {
			t.Error(status)
		}
	}
}
