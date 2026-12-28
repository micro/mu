package resolver

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/miekg/dns"
)

var Types = []string{"A", "AAAA", "MX", "TXT", "NS", "CNAME", "SOA"}

type Record struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	TTL   uint32 `json:"ttl"`
	Value string `json:"value"`
}

func servers() ([]string, error) {
	if addr := upstream(); addr != "" {
		ep, err := netip.ParseAddrPort(addr)
		if err != nil {
			return nil, err
		}
		return []string{ep.String()}, nil
	}
	cfg, err := dns.ClientConfigFromFile("/etc/resolv.conf")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, ip := range cfg.Servers {
		out = append(out, net.JoinHostPort(ip, cfg.Port))
	}
	return out, nil
}

func Lookup(ctx context.Context, name, typ string) ([]Record, string, error) {
	var qtype uint16
	for _, t := range Types {
		if typ == t {
			qtype = dns.StringToType[t]
		}
	}
	if qtype == 0 {
		return nil, "", errors.New("unsupported record type")
	}
	hosts, err := servers()
	if err != nil {
		return nil, "", errors.New("DNS resolver unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	q := new(dns.Msg).SetQuestion(dns.Fqdn(name), qtype)
	for _, host := range hosts {
		c := dns.Client{Timeout: 2 * time.Second}
		r, _, err := c.ExchangeContext(ctx, q, host)
		if err == nil && r.Truncated {
			c.Net = "tcp"
			r, _, err = c.ExchangeContext(ctx, q, host)
		}
		if err != nil || r.Truncated || !r.Response || len(r.Question) != 1 || r.Question[0] != q.Question[0] {
			continue
		}
		if r.Rcode == dns.RcodeNameError {
			return nil, "NXDOMAIN", nil
		}
		if r.Rcode != dns.RcodeSuccess {
			continue
		}
		var records []Record
		for _, rr := range r.Answer {
			h := rr.Header()
			if h.Rrtype != qtype && h.Rrtype != dns.TypeCNAME {
				continue
			}
			records = append(records, Record{h.Name, dns.TypeToString[h.Rrtype], h.Ttl, strings.TrimPrefix(rr.String(), h.String())})
		}
		if len(records) == 0 {
			return nil, "NODATA", nil
		}
		return records, "NOERROR", nil
	}
	return nil, "", errors.New("DNS lookup failed, try again later")
}
