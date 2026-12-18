package chat

import (
	"mu/internal/auth"
	"mu/internal/data"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDirectPreviewCachedAndMemberScoped(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner, peer, outsider = "preview-owner", "preview-peer", "preview-outsider"
	roomID := PairRoom(owner, peer)
	Open(roomID, owner, peer)
	defer Forget(owner)
	defer Forget(peer)
	at := time.Now().UTC().Add(-time.Hour)
	if err := saveRoomMessages(roomID, []RoomMessage{
		{UserID: owner, Content: "old saved message", Timestamp: at},
		{System: true, Content: "joined", Timestamp: at.Add(time.Minute)},
	}); err != nil {
		t.Fatal(err)
	}
	restoreDirectPreviews()
	// The list no longer depends on an available room transcript.
	if err := data.DeleteFile("room_" + roomID + ".json"); err != nil {
		t.Fatal(err)
	}
	for _, member := range []string{owner, peer} {
		if text, stamp, _ := DirectPreview(member, roomID); text != "old saved message" || !stamp.Equal(at) {
			t.Fatalf("member %s: %q %v", member, text, stamp)
		}
	}
	if text, stamp, _ := DirectPreview(outsider, roomID); text != "" || !stamp.IsZero() {
		t.Fatal("outsider received a cached private preview")
	}
	room := &Room{ID: roomID}
	now := time.Now().UTC()
	if err := room.keepMessage(RoomMessage{UserID: peer, Content: "committed message", Timestamp: now}); err != nil {
		t.Fatal(err)
	}
	hydrateDirectPreview(roomID, []RoomMessage{{UserID: owner, Content: "stale hydration", Timestamp: at}})
	for _, member := range []string{owner, peer} {
		if text, stamp, _ := DirectPreview(member, roomID); text != "committed message" || !stamp.Equal(now) {
			t.Fatalf("new preview for %s: %q %v", member, text, stamp)
		}
	}
	// Clear through the existing authenticated room handler. A stale startup
	// load that began before this action must not revive the deleted preview.
	auth.SetAccountForTest(&auth.Account{ID: owner, Admin: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodDelete, "/chat?id="+roomID, nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	w := httptest.NewRecorder()
	Handler(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("clear failed: %d %s", w.Code, w.Body.String())
	}
	hydrateDirectPreview(roomID, []RoomMessage{{UserID: peer, Content: "committed message", Timestamp: now}})
	if text, stamp, known := DirectPreview(peer, roomID); !known || text != "" || !stamp.IsZero() {
		t.Fatal("clear left or revived a stale room preview")
	}
	Forget(peer)
	if text, stamp, _ := DirectPreview(peer, roomID); text != "" || !stamp.IsZero() {
		t.Fatal("revoked member received a cached private preview")
	}
}
