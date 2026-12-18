package chat

import (
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// A direct room can predate Inbox projection, and web posts are currently
// archived under the sender's account. Keep only the latest real message as
// service-owned, derived metadata so either member can list the room without
// loading its transcript. No preview is itself a message or an account grant.
type directPreview struct {
	text string
	at   time.Time
}

var directPreviews = struct {
	sync.RWMutex
	byRoom map[string]directPreview
}{byRoom: make(map[string]directPreview)}

// DirectPreview never reads disk or creates a room. Membership is checked on
// every access, including for already-warmed or revoked rooms.
func DirectPreview(owner, room string) (string, time.Time) {
	if !strings.HasPrefix(room, privatePrefix) {
		return "", time.Time{}
	}
	memberMu.RLock()
	defer memberMu.RUnlock()
	allowed := false
	for _, id := range members[room] {
		if id == owner && owner != "" {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", time.Time{}
	}
	directPreviews.RLock()
	defer directPreviews.RUnlock()
	p := directPreviews.byRoom[room]
	return p.text, p.at
}

func cacheDirectPreview(room string, message RoomMessage) {
	if !strings.HasPrefix(room, privatePrefix) || message.System || message.Timestamp.IsZero() {
		return
	}
	text := strings.TrimSpace(message.Content)
	if text == "" {
		return
	}
	if utf8.RuneCountInString(text) > 512 {
		text = string([]rune(text)[:512]) + "…"
	}
	memberMu.RLock()
	defer memberMu.RUnlock()
	if len(members[room]) == 0 {
		return
	}
	directPreviews.Lock()
	defer directPreviews.Unlock()
	// Startup hydration can race with a newly committed message. Do not
	// overwrite a newer preview with the earlier persisted transcript.
	if old := directPreviews.byRoom[room]; message.Timestamp.After(old.at) {
		directPreviews.byRoom[room] = directPreview{text: text, at: message.Timestamp}
	}
}

func restoreDirectPreviews() {
	memberMu.RLock()
	ids := make([]string, 0, len(members))
	for id := range members {
		if strings.HasPrefix(id, privatePrefix) {
			ids = append(ids, id)
		}
	}
	memberMu.RUnlock()
	for _, id := range ids {
		messages := loadRoomMessages(id)
		for _, message := range messages {
			cacheDirectPreview(id, message)
		}
	}
}

func forgetDirectPreview(room string) {
	directPreviews.Lock()
	delete(directPreviews.byRoom, room)
	directPreviews.Unlock()
}
