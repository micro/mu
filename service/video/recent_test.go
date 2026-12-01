package video

import (
	"mu/internal/auth"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecentVideoIdentityAndEscaping(t *testing.T) {
	r := httptest.NewRequest("GET", "/video", nil)
	if recentOwner(r) != "guest" {
		t.Fatal("guest identity")
	}
	const owner = "video-recents-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner})
	defer auth.RemoveAccountForTest(owner)
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	if recentOwner(r) != "account:"+owner {
		t.Fatal("account identity")
	}
	markup := recentVideo(r, "abcdefghijk", `<script>bad</script>`, `"channel`)
	if strings.Contains(markup, "<script>") || !strings.Contains(markup, "&lt;script&gt;") {
		t.Fatal("metadata not escaped")
	}
	if !strings.Contains(recentVideos(r), "data-video-clear") {
		t.Fatal("no clear control")
	}
}
