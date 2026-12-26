package inbox

import (
	"mu/internal/app"
	"mu/internal/thread"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChannelSelection(t *testing.T) {
	channels := map[string]string{"assistant": "web", "chat": "chat", "mail": "mail", "sms": "sms", "whatsapp": "whatsapp", "calendar": "calendar"}
	for key, client := range channels {
		path := "/inbox?filter=" + key
		r := httptest.NewRequest("GET", path, nil)
		for _, other := range channels {
			if matchesFilter(r, thread.Thread{Client: other}) != (client == other) {
				t.Errorf("%s selected incorrectly for %s", key, other)
			}
		}
		if inboxURL(r, "next") != path+"&id=next" {
			t.Error("reader lost channel", key)
		}
		html := app.InboxControls("/inbox", messageFilter(r), "private", "csrf", "/mail?view=settings")
		if !strings.Contains(html, `action="`+path+`" method="POST"`) || !strings.Contains(html, `href="`+path+`" aria-current="page"`) {
			t.Error("search or selection lost", key)
		}
		post := httptest.NewRequest("POST", "/inbox", strings.NewReader("filter="+key))
		post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if messageFilter(post) != key {
			t.Error("bulk read lost filter", key)
		}
	}
}
