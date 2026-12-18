package chat

import (
	"mu/internal/data"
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
		if text, stamp := DirectPreview(member, roomID); text != "old saved message" || !stamp.Equal(at) {
			t.Fatalf("member %s: %q %v", member, text, stamp)
		}
	}
	if text, stamp := DirectPreview(outsider, roomID); text != "" || !stamp.IsZero() {
		t.Fatal("outsider received a cached private preview")
	}
	room := &Room{ID: roomID}
	now := time.Now().UTC()
	if err := room.keepMessage(RoomMessage{UserID: peer, Content: "committed message", Timestamp: now}); err != nil {
		t.Fatal(err)
	}
	cacheDirectPreview(roomID, RoomMessage{UserID: owner, Content: "stale hydration", Timestamp: at})
	for _, member := range []string{owner, peer} {
		if text, stamp := DirectPreview(member, roomID); text != "committed message" || !stamp.Equal(now) {
			t.Fatalf("new preview for %s: %q %v", member, text, stamp)
		}
	}
	Forget(peer)
	if text, stamp := DirectPreview(peer, roomID); text != "" || !stamp.IsZero() {
		t.Fatal("revoked member received a cached private preview")
	}
}
