package dns

import (
	"context"
	"strings"
	"testing"
)

func TestRejectInvalidLookups(t *testing.T) {
	for _, name := range []string{"localhost", "127.0.0.1", "bad..org", "https://example.org", "@example.org", "-example.org", "example.org; whoami", strings.Repeat("a", 64) + ".org"} {
		if ValidName(name) {
			t.Errorf("accepted %q", name)
		}
	}
	if !ValidName("_dmarc.example.org.") {
		t.Error("expected TXT owner")
	}
	if (Server{}).Lookup(context.Background(), &LookupRequest{Name: "example.org", Type: "AXFR"}, new(LookupResponse)) == nil {
		t.Fatal("unsupported type")
	}
}
