// Package dns exposes single-name DNS queries through the service gateway.
package dns

import (
	"context"
	"errors"
	"mu/internal/abuse"
	"mu/internal/app"
	"mu/internal/resolver"
	"mu/internal/service"
	"net"
	"strings"
)

type Server struct{}
type LookupRequest struct {
	Name string `json:"name" required:"true" description:"Fully qualified domain such as example.org"`
	Type string `json:"type" description:"A (default), AAAA, MX, TXT, NS, CNAME or SOA"`
}
type LookupResponse struct {
	Name    string            `json:"name"`
	Type    string            `json:"type"`
	Status  string            `json:"status"`
	Records []resolver.Record `json:"records"`
}

func ValidName(s string) bool {
	s = strings.TrimSuffix(s, ".")
	if len(s) > 253 || !strings.Contains(s, ".") || net.ParseIP(s) != nil {
		return false
	}
	for _, l := range strings.Split(s, ".") {
		if len(l) == 0 || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for _, c := range l {
			if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return false
			}
		}
	}
	return true
}

// Lookup returns DNS answers with TTLs in seconds.
// @example {"name":"example.org","type":"MX"}
func (Server) Lookup(ctx context.Context, req *LookupRequest, rsp *LookupResponse) error {
	name := strings.TrimSpace(req.Name)
	if !ValidName(name) {
		return errors.New("enter a domain name such as example.org")
	}
	rsp.Name = strings.ToLower(strings.TrimSuffix(name, "."))
	rsp.Type = strings.ToUpper(strings.TrimSpace(req.Type))
	if rsp.Type == "" {
		rsp.Type = "A"
	}
	release, err := abuse.Start(service.AccountFrom(ctx), "dns", 240, 1200, 4)
	if err != nil {
		return err
	}
	defer release()
	rsp.Records, rsp.Status, err = resolver.Lookup(ctx, rsp.Name, rsp.Type)
	return err
}
func commands() []service.Command {
	var out []service.Command
	for _, prefix := range []string{"dns lookup", "dig", "dns"} {
		out = append(out, service.Command{Pattern: prefix + " {name}"})
		for _, t := range resolver.Types {
			args := map[string]any{"type": t}
			out = append(out, service.Command{Pattern: prefix + " " + t + " {name}", Defaults: args}, service.Command{Pattern: prefix + " {name}", Suffix: t, Defaults: args})
		}
	}
	return out
}

var Spec = service.Spec{Name: "dns", Label: "DNS", Page: "/dns", Icon: "dns.svg", Handler: new(Server), Description: "Look up DNS records", Endpoints: map[string]service.Endpoint{
	"Lookup": {Needs: service.Account, Doc: "Look up A, AAAA, MX, TXT, NS, CNAME or SOA records and TTLs for one domain", Commands: commands()},
}}

func Load() {
	if err := service.Register(Spec); err != nil {
		app.Log("dns", "register: %v", err)
	}
}
