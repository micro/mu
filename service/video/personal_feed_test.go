package video

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"mu/internal/auth"
)

func TestFollowChannelUsesSharedCacheAndAccountSettings(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "video-feed-owner"
	const other = "video-feed-other"
	const channelID = "UC1234567890123456789012"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)

	mutex.Lock()
	savedChannels, savedVideos := channels, videos
	channels = map[string]string{"Nature": "NatureChannel", "Science": "ScienceChannel"}
	videos = map[string]Channel{
		"Nature":  {Videos: []*Result{{ID: "abcdefghijk", ChannelID: channelID, Title: "A Walk in Nature", Published: time.Now().Add(-time.Hour)}}},
		"Science": {Videos: []*Result{{ID: "ABCDEFGHIJK", Title: "Unfollowed Science", Published: time.Now()}}},
	}
	mutex.Unlock()
	defer func() {
		mutex.Lock()
		channels, videos = savedChannels, savedVideos
		mutex.Unlock()
	}()

	request := func(action, id string) *httptest.ResponseRecorder {
		t.Helper()
		form := url.Values{"feed_action": {action}, "feed_channel": {id}}
		r := httptest.NewRequest(http.MethodPost, "/video", strings.NewReader(form.Encode()))
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		w := httptest.NewRecorder()
		Handler(w, r)
		return w
	}

	if response := request("follow", "unknown"); response.Code != http.StatusBadRequest {
		t.Fatalf("unknown channel accepted: %d", response.Code)
	}
	for i := 0; i < 2; i++ {
		if response := request("follow", channelID); response.Code != http.StatusSeeOther {
			t.Fatalf("follow failed: %d", response.Code)
		}
	}
	prefs := auth.FeedSettings(owner)
	if len(prefs.Video) != 1 || len(auth.FeedSettings(other).Video) != 0 {
		t.Fatalf("follow was duplicated or leaked: %+v", prefs)
	}
	if card := PersonalVideos(prefs.Video); !strings.Contains(card, "A Walk in Nature") || strings.Contains(card, "Unfollowed Science") {
		t.Fatalf("personal card did not filter cached videos: %s", card)
	}
	if response := request("unfollow", channelID); response.Code != http.StatusSeeOther || len(auth.FeedSettings(owner).Video) != 0 {
		t.Fatal("unfollow left a channel selected")
	}
}
