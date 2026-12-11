package auth

import (
	"errors"
	"slices"

	"mu/internal/data"
)

type FeedPreferences struct {
	Hidden  []string `json:"hidden,omitempty"`
	News    []string `json:"news,omitempty"`
	Video   []string `json:"video,omitempty"`
	Markets []string `json:"markets,omitempty"`
}

func (p FeedPreferences) clone() FeedPreferences {
	return FeedPreferences{slices.Clone(p.Hidden), slices.Clone(p.News), slices.Clone(p.Video), slices.Clone(p.Markets)}
}

func FeedSettings(owner string) FeedPreferences {
	mutex.Lock()
	defer mutex.Unlock()
	if acc := accounts[owner]; acc != nil {
		return acc.Feed.clone()
	}
	return FeedPreferences{}
}

// UpdateFeedSettings serialises edits from the Feed and the follow buttons.
func UpdateFeedSettings(owner string, edit func(*FeedPreferences)) error {
	mutex.Lock()
	defer mutex.Unlock()
	current := accounts[owner]
	if current == nil || current.System {
		return errors.New("account does not exist")
	}
	next := *current
	next.Feed = current.Feed.clone()
	edit(&next.Feed)
	accounts[owner] = &next
	if err := data.SaveJSON("accounts.json", accounts); err != nil {
		accounts[owner] = current
		return err
	}
	return nil
}
