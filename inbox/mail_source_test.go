package inbox

import (
	"mu/internal/thread"
	"strings"
	"testing"
)

func TestMailSourceLinks(t *testing.T) {
	m := thread.Message{From: "sender", Source: &thread.Source{Service: "mail", ID: "a&b"}}
	line := addressLine("reader", m)
	for _, want := range []string{"Show headers", "View raw email", "Download .eml", "id=a%26b"} {
		if !strings.Contains(line, want) {
			t.Error(want)
		}
	}
	m.Source.Service = "chat"
	if strings.Contains(addressLine("reader", m), "/mail?") {
		t.Error("mail links in chat")
	}
}
