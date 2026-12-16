package apps

import (
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// FeedbackRequest belongs to one app. A fresh request gets a fresh public room
// so old replies aren't attributed to a different question or a reused slug.
type FeedbackRequest struct {
	ID       string    `json:"id"`
	Question string    `json:"question"`
	Posted   time.Time `json:"posted"`
}

type FeedbackProject struct {
	Slug, Link, Name, Creator string
	Mine                      bool
	Request                   FeedbackRequest
}

func FeedbackProjects(viewer string) []FeedbackProject {
	mutex.RLock()
	defer mutex.RUnlock()
	var result []FeedbackProject
	for _, a := range apps {
		mine := viewer != "" && viewer == a.AuthorID
		if (!mine && a.Feedback == nil) || !visibleOnBoard(a) {
			continue
		}
		p := FeedbackProject{Name: a.Name, Link: shareSlugLocked(a.Slug), Creator: a.Author, Mine: mine}
		if mine {
			p.Slug = a.Slug
		}
		if a.Feedback != nil {
			p.Request = *a.Feedback
		}
		result = append(result, p)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Request.Posted.Equal(result[j].Request.Posted) {
			return result[i].Link < result[j].Link
		}
		return result[i].Request.Posted.After(result[j].Request.Posted)
	})
	return result
}

// ChangeFeedback checks ownership, current visibility and the form's request
// ID under the same lock as the write. Stale forms cannot end a newer request.
func ChangeFeedback(owner, slug, id, question string) error {
	mutex.Lock()
	defer mutex.Unlock()
	a := apps[slug]
	if owner == "" || a == nil || a.AuthorID != owner || !visibleOnBoard(a) {
		return errors.New("choose a free public app you own")
	}
	old := a.Feedback
	if id != "" {
		if old == nil || old.ID != id {
			return errors.New("this request has changed")
		}
		a.Feedback = nil
	} else {
		question = strings.TrimSpace(question)
		if old != nil {
			return errors.New("this app already has an open request")
		}
		if question == "" || !utf8.ValidString(question) || utf8.RuneCountInString(question) > 280 {
			return errors.New("write a question of up to 280 characters")
		}
		a.Feedback = &FeedbackRequest{ID: uuid.NewString(), Question: question, Posted: time.Now()}
	}
	if err := saveLocked(); err != nil {
		a.Feedback = old
		return errors.New("could not save your feedback request")
	}
	return nil
}
