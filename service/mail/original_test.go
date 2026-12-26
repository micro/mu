package mail

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMailboxSource(t *testing.T) {
	old, key, enabled := byID, encKey, encEnabled
	defer func() { byID, encKey, encEnabled = old, key, enabled }()
	encKey, encEnabled = make([]byte, 32), true
	headers := "Received: first\r\nReceived: second\r\n folded\r\n"
	raw := headers + "\r\n<script>private</script>\xff"
	sealed, err := encrypt(raw)
	if err != nil {
		t.Fatal(err)
	}
	m := &Message{ID: "one", ToID: "reader", FromID: "other", original: sealed}
	public, _ := json.Marshal(m)
	if strings.Contains(string(public), sealed) {
		t.Fatal("source exposed in message JSON")
	}
	b, err := json.Marshal(storedMail{m, sealed})
	var saved storedMail
	if err != nil || json.Unmarshal(b, &saved) != nil || saved.ID != "one" {
		t.Fatal("snapshot round trip")
	}
	saved.original = saved.Original
	byID = map[string]*Message{"one": saved.Message}
	for action, want := range map[string]string{"headers": headers, "view_raw": raw, "download_eml": raw} {
		w := httptest.NewRecorder()
		serveSource(w, "reader", "one", action)
		if w.Code != 200 || w.Body.String() != want || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("failed %s", action)
		}
		w = httptest.NewRecorder()
		serveSource(w, "other", "one", action)
		if w.Code != 404 {
			t.Error("sender could read recipient SMTP data")
		}
	}
	saved.original = ""
	saved.Body = "older"
	w := httptest.NewRecorder()
	serveSource(w, "reader", "one", "view_raw")
	if !strings.HasPrefix(w.Body.String(), "X-Micro-Source: Reconstructed") {
		t.Error("missing reconstruction notice")
	}
	if headerBlock("X: 1\n\nbody") != "X: 1\n" {
		t.Error("LF separator")
	}
}
