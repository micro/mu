package video

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChannelLinksStayLocal(t *testing.T) {
	got := channelLink("A & B", "UC123")
	if !strings.Contains(got, `href="/video?channel=UC123"`) || !strings.Contains(got, "A &amp; B") {
		t.Fatal(got)
	}
	if got := channelLink("Plain", ""); got != "Plain" {
		t.Fatal(got)
	}
}

func TestWatchHasAudioControls(t *testing.T) {
	w := httptest.NewRecorder()
	Handler(w, httptest.NewRequest("GET", "https://micro.mu/video?id=abcdefghijk&audio=1", nil))
	for _, want := range []string{`id="audioBtn"`, `id="playBtn"`, `/video/thumb?id=abcdefghijk`, `id="nextVideo"`, `id="ytplayer"`, `enablejsapi=1`, `/mu.js?v=video-3-`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("missing %s", want)
		}
	}
}

func TestPlayerStartsWithoutFeedOrEmbed(t *testing.T) {
	w := httptest.NewRecorder()
	Handler(w, httptest.NewRequest("GET", "https://micro.mu/video?view=player", nil))
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "YouTube link") || !strings.Contains(body, "video controls") || strings.Contains(body, "<iframe") || strings.Contains(body, "video-grid") {
		t.Fatal("expected standalone player")
	}
	if !strings.Contains(embedVideo("abcdefghijk"), "rel=0") {
		t.Fatal("limit related videos to the selected channel")
	}
}
