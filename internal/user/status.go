package user

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"mu/internal/data"
	"mu/internal/event"
)

// Status is the line somebody chose to display to signed-in profile viewers.
func Status(id string) string {
	profileMutex.RLock()
	defer profileMutex.RUnlock()
	if p := profiles[id]; p != nil {
		return p.Status
	}
	return ""
}

// PublicStatus is an explicitly published status. A legacy status is not public
// until its owner saves it using the public status editor.
func PublicStatus(id string) string {
	profileMutex.RLock()
	defer profileMutex.RUnlock()
	if p := profiles[id]; p != nil && p.PublicStatus {
		return p.Status
	}
	return ""
}

func SetStatus(id, text string) error {
	return setStatus(id, text, false)
}

func SetPublicStatus(id, text string) error {
	return setStatus(id, text, true)
}

func setStatus(id, text string, public bool) error {
	text = strings.Join(strings.Fields(text), " ")
	if id == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 160 {
		return fmt.Errorf("status must be at most 160 characters")
	}
	profileMutex.Lock()
	if profiles == nil {
		profiles = map[string]*Profile{}
	}
	old := profiles[id]
	public = public && text != ""
	if old != nil && old.Status == text && old.PublicStatus == public {
		profileMutex.Unlock()
		return nil
	}
	profiles[id] = &Profile{UserID: id, Status: text, PublicStatus: public, UpdatedAt: time.Now()}
	err := data.SaveJSON("profiles.json", profiles)
	if err != nil {
		if old == nil {
			delete(profiles, id)
		} else {
			profiles[id] = old
		}
	}
	profileMutex.Unlock()
	if err != nil {
		return err
	}
	line := "@" + id + ": " + text
	if text == "" {
		line = "@" + id + " cleared their status"
	}
	event.Announce("users", line, "/@"+id, "")
	return nil
}

func DeleteProfile(id string) {
	profileMutex.Lock()
	defer profileMutex.Unlock()
	delete(profiles, id)
	data.SaveJSON("profiles.json", profiles) //nolint:errcheck
}
