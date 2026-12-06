package chat

import (
	"strings"
	"testing"
	"time"
)

func TestRoomPicker(t *testing.T) {
	mutex.Lock()
	previous := topics
	topics = []string{"Tech", "Finance", "<News>"}
	mutex.Unlock()
	defer func() { mutex.Lock(); topics = previous; mutex.Unlock() }()
	roomsMutex.Lock()
	previousRooms := rooms
	rooms = map[string]*Room{
		"dm_secret":    {ID: "dm_secret", Title: "Private conversation", Messages: []RoomMessage{{Content: "Hi"}}},
		"post_article": {ID: "post_article", Title: "A long article & discussion", Messages: []RoomMessage{{Content: "Hi"}}, LastActivity: time.Now()},
	}
	roomsMutex.Unlock()
	defer func() { roomsMutex.Lock(); rooms = previousRooms; roomsMutex.Unlock() }()
	html := channels("chat_Tech")
	for _, want := range []string{`<select name="id"`, `value="chat_Tech" selected`, `value="chat_lobby"`, `value="rooms"`, `&lt;News&gt;`, `A long article &amp; discussion`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(html, "dm_secret") || strings.Contains(html, "Private conversation") {
		t.Fatal("private room exposed")
	}
	if strings.Contains(html, `class="head"`) {
		t.Fatal("room links still rendered")
	}
	html = channels("chat_unlisted")
	if !strings.Contains(html, `value="chat_unlisted" selected`) {
		t.Fatal("current room missing")
	}
}
