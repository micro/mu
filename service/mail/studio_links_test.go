package mail

import (
	"strings"
	"testing"
)

func TestGeneratedMailLinks(t *testing.T) {
	t.Setenv("MU_DOMAIN", "studio.example.org")
	m := &Message{Bridged: true, Markdown: true, Body: "Your app is ready. [View in Studio](/apps/builds/job-1) [App](/apps/puzzle) [External](https://example.net/game) ![image](/pixel)"}
	body, kind := imapTextBody(m)
	if kind != "HTML" {
		t.Fatal(kind)
	}
	for _, rendered := range []string{body, clientHTML(m)} {
		for _, href := range []string{"https://studio.example.org/apps/builds/job-1", "https://studio.example.org/apps/puzzle", "https://example.net/game"} {
			if !strings.Contains(rendered, `href="`+href+`"`) {
				t.Fatalf("missing %s in %s", href, rendered)
			}
		}
		if strings.Contains(rendered, "<img") || strings.Contains(rendered, `href="/`) {
			t.Fatal(rendered)
		}
	}
}
