package admin

import (
	"strings"
	"testing"
)

func TestMailHealthDistinguishesConfigurationFromReachability(t *testing.T) {
	ready := mailHealth("example.test", true, "127.0.0.1:2525", true, false, "")
	if ready.Status != "ok" || !strings.Contains(ready.Detail, "outbound direct to recipient MX") || !strings.Contains(ready.Detail, "does not prove public reachability") || !strings.Contains(ready.Detail, "Unknown personal senders are rejected") {
		t.Fatalf("unexpected configured status: %+v", ready)
	}
	if !strings.Contains(ready.Fix, "/admin/server") || !strings.Contains(ready.Fix, "real client") {
		t.Fatalf("missing verification path: %+v", ready)
	}

	partial := mailHealth("example.test", false, "", false, true, "smtp.relay.example:587")
	if partial.Status != "warning" || !strings.Contains(partial.Detail, "incoming SMTP off") || !strings.Contains(partial.Detail, "outbound through relay smtp.relay.example:587") || !strings.Contains(partial.Fix, "DKIM signing is off") {
		t.Fatalf("unexpected partial status: %+v", partial)
	}
}
