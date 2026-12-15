package mail

import (
	"testing"
	"time"
)

func TestUnreadPreview(t *testing.T) {
	old := messages
	defer func() { messages = old }()
	messages = []*Message{
		{ID: "c", ToID: "owner", CreatedAt: time.Unix(42, 0)},
		{ID: "b", ToID: "owner"}, {ID: "a", ToID: "owner", RawHeaders: "secret"},
		{ID: "x", ToID: "other"}, {ID: "d", ToID: "owner", Spam: true}, {ID: "e", ToID: "owner", Read: true}}
	for _, tc := range [][3]string{{"", "a", "b"}, {"x", "a", "b"}, {"b", "b", "c"}, {"c", "c", "a"}} {
		page := UnreadPreview("owner", tc[0])
		if page.Count != 3 || page.Message.ID != tc[1] || page.Next != tc[2] {
			t.Fatal(tc, page)
		}
	}
	if UnreadPreview("", "").Count != 0 || messages[2].Read || UnreadPreview("other", "").Next != "" {
		t.Fatal("preview scope or mutation")
	}
}
