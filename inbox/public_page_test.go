package inbox

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicInboxEntryAndPrivateLinks(t *testing.T) {
	for _, tc := range []struct {
		path, accept string
		public       bool
	}{
		{"/inbox", "text/html", true},
		{"/inbox?id=private-thread", "text/html", false},
		{"/inbox/research", "text/html", false},
		{"/inbox", "application/json", false},
	} {
		r := httptest.NewRequest("GET", tc.path, nil)
		r.Header.Set("Accept", tc.accept)
		w := httptest.NewRecorder()
		Handler(w, r)
		if tc.public {
			if w.Code != 200 || !strings.Contains(w.Body.String(), "Sign in to your inbox") {
				t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body.String())
			}
		} else if w.Code == 200 {
			t.Errorf("private route %s (%s) returned 200", tc.path, tc.accept)
		}
	}
}
