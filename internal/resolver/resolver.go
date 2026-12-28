// Package resolver selects the upstream for service lookups and SMTP.
// Only the operator can override the system resolver.
package resolver

import (
	"context"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"
)

func upstream() string {
	a := strings.TrimSpace(os.Getenv("MU_DNS_SERVER"))
	if ip, err := netip.ParseAddr(a); err == nil {
		return netip.AddrPortFrom(ip, 53).String()
	}
	return a
}

// System keeps the platform's native behaviour unless explicitly configured.
func System() *net.Resolver {
	addr := upstream()
	if addr == "" {
		return net.DefaultResolver
	}
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		ep, err := netip.ParseAddrPort(addr)
		if err != nil {
			return nil, err
		}
		return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, ep.String())
	}}
}
