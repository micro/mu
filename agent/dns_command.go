package agent

import (
	"context"
	"fmt"
	"mu/internal/service"
	dnspb "mu/proto/service/dns/v1"
	"mu/service/dns"
	"strings"
)

// Only explicit commands in personal Micro chat take this shortcut. Keep
// the normal gateway and account restrictions even when skipping inference.
func dnsCommand(account, prompt string, opts QueryOpts) (string, bool) {
	words := strings.Fields(prompt)
	explicit := len(words) >= 2 && strings.EqualFold(words[0], "dns") && strings.EqualFold(words[1], "lookup")
	if len(words) < 2 || (len(words) > 3 && !explicit) || (!strings.EqualFold(words[0], "dig") && !strings.EqualFold(words[0], "dns")) {
		return "", false
	}
	if account == "" || !defaultMicroChat(opts) || opts.NoTools || opts.anonymousTools || len(opts.Context.Messages) > 0 || opts.Extra != "" {
		return "", false
	}
	call, ok := service.MatchCommandFor(prompt, selectedServices(opts, nativeServices(false)), true)
	if !ok || call.Service != "dns" || call.Method != "Lookup" {
		return "", false
	}
	name, _ := call.Args["name"].(string)
	typ, _ := call.Args["type"].(string)
	if !dns.ValidName(name) {
		if explicit {
			return "Use `dns lookup example.org` or `dns lookup example.org MX`.", true
		}
		if strings.EqualFold(words[0], "dig") {
			return "Use `dig example.org` or `dig example.org MX`.", true
		}
		return "", false
	}
	ctx := opts.RunContext
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = service.WithAgentRun(service.WithAccount(ctx, account))
	reply, err := service.Invoke(ctx, "Dns.Lookup", &dnspb.LookupRequest{Name: name, Type: typ})
	if err != nil {
		return "DNS lookup failed. Please try again later.", true
	}
	r := reply.(*dnspb.LookupResponse)
	switch r.Status {
	case "NXDOMAIN":
		return fmt.Sprintf("DNS name `%s` does not exist.", r.Name), true
	case "NODATA":
		return fmt.Sprintf("No %s records for `%s`.", r.Type, r.Name), true
	case "NOERROR":
	default:
		return "DNS lookup failed.", true
	}
	var b strings.Builder

	for _, rr := range r.Records {
		fmt.Fprintf(&b, "%s  %ds  %s  %s\n", rr.Name, rr.Ttl, rr.Type, rr.Value)
	}
	// DNS data, particularly TXT, must stay inside the literal block.
	return "DNS · " + r.Name + "\n\n```text\n" + strings.ReplaceAll(b.String(), "`", "\\x60") + "```", true
}
