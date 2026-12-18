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
func DirectPreview(owner, room string) (string, time.Time, bool) {
	if !strings.HasPrefix(room, privatePrefix) {
		return "", time.Time{}, false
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
		return "", time.Time{}, false
	}
	directPreviews.RLock()
	defer directPreviews.RUnlock()
	p, known := directPreviews.byRoom[room]
	return p.text, p.at, known
}

func previewOf(message RoomMessage) (directPreview, bool) {
	if message.System || message.Timestamp.IsZero() {
		return directPreview{}, false
	}
	text := strings.TrimSpace(message.Content)
	if text == "" {
		return directPreview{}, false
	}
	if utf8.RuneCountInString(text) > 512 {
		text = string([]rune(text)[:512]) + "…"
	}
	return directPreview{text: text, at: message.Timestamp}, true
}

func cacheDirectPreview(room string, message RoomMessage) {
	if !strings.HasPrefix(room, privatePrefix) {
		return
	}
	preview, ok := previewOf(message)
	if !ok {
		return
	}
	memberMu.RLock()
	defer memberMu.RUnlock()
	if len(members[room]) == 0 {
		return
	}
	directPreviews.Lock()
	defer directPreviews.Unlock()
	// Called only after the room commits a real message, in room order.
	directPreviews.byRoom[room] = preview
}

// hydrateDirectPreview initializes only an unknown room. A committed post or
// explicit clear leaves an entry (even an empty one), so a startup read that
// raced either operation cannot replace its result.
func hydrateDirectPreview(room string, messages []RoomMessage) {
	var preview directPreview
	for i := len(messages) - 1; i >= 0; i-- {
		if p, ok := previewOf(messages[i]); ok {
			preview = p
			break
		}
	}
	memberMu.RLock()
	defer memberMu.RUnlock()
	if len(members[room]) == 0 {
		return
	}
	directPreviews.Lock()
	defer directPreviews.Unlock()
	if _, known := directPreviews.byRoom[room]; !known {
		directPreviews.byRoom[room] = preview
	}
}

func clearDirectPreview(room string) {
	if !strings.HasPrefix(room, privatePrefix) {
		return
	}
	memberMu.RLock()
	defer memberMu.RUnlock()
	if len(members[room]) == 0 {
		return
	}
	directPreviews.Lock()
	defer directPreviews.Unlock()
	directPreviews.byRoom[room] = directPreview{}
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
		hydrateDirectPreview(id, loadRoomMessages(id))
	}
}

func forgetDirectPreview(room string) {
	directPreviews.Lock()
	delete(directPreviews.byRoom, room)
	directPreviews.Unlock()
}
