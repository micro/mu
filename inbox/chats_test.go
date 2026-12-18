package inbox

import (
	"mu/internal/auth"
	"mu/internal/group"
	"mu/internal/thread"
	"mu/service/chat"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestChatsMembershipAndOrder(t *testing.T) {
	owner := "chat-composition-owner"
	g, err := group.Create(owner, "Shared plans", false)
	if err != nil {
		t.Fatal(err)
	}
	c, err := group.SaveConversation(g.ID, owner, "", "Weekend", "")
	if err != nil {
		t.Fatal(err)
	}
	personal := thread.Open(owner, thread.WebClient, "composition-personal")
	thread.Name(owner, personal.ID, "Private ideas")
	thread.Add(thread.Message{Account: owner, Thread: personal.ID, Text: "Latest", At: time.Now().Add(time.Minute)})
	stranger := thread.Open("composition-stranger", thread.WebClient, "secret")
	thread.Name("composition-stranger", stranger.ID, "Secret")
	got := Chats(owner)
	if len(got) != 3 || got[0].ID != personal.ID {
		t.Fatalf("wrong selection or ordering: %+v", got)
	}
	found := false
	for _, row := range got {
		if row.ID == c.ID {
			found = row.Shared && row.Context == g.Name
		}
	}
	if !found {
		t.Fatal("shared chat missing group context")
	}
	if err := group.Change(g.ID, owner, "invite", "composition-member", ""); err != nil {
		t.Fatal(err)
	}
	if len(Chats("composition-member")) != 0 {
		t.Fatal("invitation exposed history")
	}
	if err := group.Change(g.ID, "composition-member", "accept", "", ""); err != nil {
		t.Fatal(err)
	}
	if len(Chats("composition-member")) != 2 {
		t.Fatal("member cannot see chats")
	}
	if err := group.Change(g.ID, owner, "remove", "composition-member", ""); err != nil {
		t.Fatal(err)
	}
	if len(Chats("composition-member")) != 0 {
		t.Fatal("removed member sees chats")
	}
}

func TestDirectRoomChatsUseExistingMembership(t *testing.T) {
	owner, peer, stranger := "direct-list-owner", "direct-list-peer", "direct-list-stranger"
	room := chat.PairRoom(owner, peer)
	chat.Open(room, owner, peer)
	defer chat.Forget(owner)
	defer chat.Forget(peer)
	for _, c := range []struct{ account, title string }{{owner, "@" + peer}, {peer, "@" + owner}} {
		rows := Chats(c.account)
		if len(rows) != 1 || rows[0].ID != room || rows[0].Title != c.title || rows[0].URL != "/chat?id="+room || rows[0].Agent != "none" {
			t.Fatalf("direct chat for %s: %+v", c.account, rows)
		}
	}
	if rows := Chats(stranger); len(rows) != 0 {
		t.Fatalf("private room exposed: %+v", rows)
	}
}

func TestDirectRoomChatPreservesAccountReadState(t *testing.T) {
	owner, peer := "direct-unread-owner", "direct-unread-peer"
	room := chat.PairRoom(owner, peer)
	chat.Open(room, owner, peer)
	defer chat.Forget(owner)
	defer chat.Forget(peer)
	first := thread.Open(owner, thread.ChatClient, room)
	second := thread.Open(peer, thread.ChatClient, room)
	thread.MarkSeen(peer, second.ID)
	if rows := Chats(owner); len(rows) != 1 || !rows[0].Unread {
		t.Fatalf("owner unread state lost: %+v", rows)
	}
	if rows := Chats(peer); len(rows) != 1 || rows[0].Unread {
		t.Fatalf("peer read state changed: %+v", rows)
	}
	thread.MarkSeen(owner, first.ID)
	if rows := Chats(owner); len(rows) != 1 || rows[0].Unread {
		t.Fatalf("owner read state not reflected: %+v", rows)
	}
}

func TestOpeningDirectRoomMarksOnlyViewerSeen(t *testing.T) {
	owner, peer, outsider := "direct-read-owner", "direct-read-peer", "direct-read-outsider"
	for _, id := range []string{owner, peer, outsider} {
		auth.SetAccountForTest(&auth.Account{ID: id, Approved: true})
		defer auth.RemoveAccountForTest(id)
		defer chat.Forget(id)
		defer thread.Forget(id)
	}
	room := chat.PairRoom(owner, peer)
	chat.Open(room, owner, peer)
	first := thread.Open(owner, thread.ChatClient, room)
	second := thread.Open(peer, thread.ChatClient, room)
	prev := chat.DirectRoomOpened
	chat.DirectRoomOpened = MarkDirectRoomSeen
	defer func() { chat.DirectRoomOpened = prev }()
	open := func(account, accept string) int {
		sess, err := auth.CreateSession(account)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodGet, "/chat?id="+room, nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
		r.Header.Set("Accept", accept)
		w := httptest.NewRecorder()
		chat.Handler(w, r)
		return w.Code
	}
	if code := open(outsider, "text/html"); code != http.StatusNotFound {
		t.Fatal("outsider got private room", code)
	}
	if code := open(owner, "application/json"); code != http.StatusOK || !thread.Unread(*thread.Get(owner, first.ID)) {
		t.Fatal("read-only room JSON changed read state", code)
	}
	if code := open(owner, "text/html"); code != http.StatusOK || thread.Unread(*thread.Get(owner, first.ID)) || !thread.Unread(*thread.Get(peer, second.ID)) {
		t.Fatal("opening room did not mark only the viewer seen", code)
	}
}

func TestDirectChatUsesOfflineAccountProjection(t *testing.T) {
	owner, peer := "direct-cache-owner", "direct-cache-peer"
	room := chat.PairRoom(owner, peer)
	chat.Open(room, owner, peer)
	defer chat.Forget(owner)
	defer chat.Forget(peer)
	defer thread.Forget(owner)
	defer thread.Forget(peer)
	at := time.Now().Add(-time.Hour)
	th := thread.OpenAt(owner, thread.ChatClient, room, at)
	thread.Add(thread.Message{Account: owner, Thread: th.ID, Text: "Cached message", At: at, From: peer})
	rows := Chats(owner)
	if len(rows) != 1 || rows[0].Preview != "Cached message" || !rows[0].Updated.Equal(at) || !rows[0].Unread {
		t.Fatalf("cached conversation lost: %+v", rows)
	}
	if rows := sharedChats(owner); len(rows) != 0 {
		t.Fatalf("personal chat included in Inbox's group rows: %+v", rows)
	}
}
