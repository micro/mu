// Package flag provides content moderation primitives (flagging, hiding,
// auto-moderation). It lives in internal/ because it is infrastructure used by
// multiple building blocks, not a feature itself.
package flag

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"time"

	"fmt"
	"mu/internal/data"
	"mu/internal/event"
)

// FlaggedItem represents a piece of content that has been flagged.
type FlaggedItem struct {
	ApprovedRevision  string    `json:"approved_revision,omitempty"`
	ReviewedRevision  string    `json:"reviewed_revision,omitempty"`
	ReportedRevision  string    `json:"reported_revision,omitempty"`
	Approved          bool      `json:"approved,omitempty"`
	ContentType       string    `json:"content_type"` // "post", "thread", etc.
	ContentID         string    `json:"content_id"`
	FlagCount         int       `json:"flag_count"`
	Flagged           bool      `json:"flagged"`    // Hidden from public view
	FlaggedBy         []string  `json:"flagged_by"` // Usernames who flagged
	FlaggedAt         time.Time `json:"flagged_at"` // First flag timestamp
	VisibilityVersion uint64    `json:"visibility_version,omitempty"`
}

// ContentDeleter interface — each building block that supports moderation
// registers a deleter for its content type.
type ContentDeleter interface {
	Delete(id string) error
	Get(id string) interface{}
	RefreshCache()
}

// PublicReporter lets the owning service bind a report to the exact public
// revision while holding its own record lock. Moderated reports must use this
// path: resolving a revision before the service lock would let an edit race a
// threshold hide and apply old reports to new content.
type PublicReporter interface {
	ReportPublic(id, username string) (int, bool, error)
}

var (
	mutex    sync.RWMutex
	flags    = make(map[string]*FlaggedItem)
	deleters = make(map[string]ContentDeleter)
)

// Load reads persisted flags from disk.
func Load() {
	b, err := data.LoadFile("flags.json")
	if err != nil {
		return
	}
	mutex.Lock()
	defer mutex.Unlock()
	json.Unmarshal(b, &flags)
}

func saveUnlocked() error {
	return data.SaveJSON("flags.json", flags)
}

// RegisterDeleter registers a content type handler.
func RegisterDeleter(contentType string, deleter ContentDeleter) {
	deleters[contentType] = deleter
}

// Deleter returns the registered deleter for a content type.
func Deleter(contentType string) (ContentDeleter, bool) {
	d, ok := deleters[contentType]
	return d, ok
}

// No analyzer here, and no CheckContent.
//
// This package used to hold both: an `analyzer` function variable, a
// SetAnalyzer to fill it in, and a CheckContent that ran a model over a
// paragraph and decided it was spam. That is a judgement, and this is a
// record — every other function in this file answers a question about state.
//
// It also broke the layering in the way that is hardest to see. service/social,
// service/blog and service/apps called CheckContent, so three services were
// asking a model what their own answer should be; the variable was filled in
// by service/chat, so moderation for the whole instance depended on an
// unrelated service loading, and CheckContent opened by returning silently
// when it had not. "A function variable is an import the compiler cannot see."
//
// The services publish event.ContentPublished now and agent/flagged
// subscribes, which is the same shape as service/mail and agent/mail. What
// reaches this package is a revision-bound operator flag, exactly as it does
// when a person presses the flag button.

// Add adds a flag to content (returns new flag count, already flagged bool, error).
func Add(contentType, contentID, username string) (int, bool, error) {
	if username == "" || contentID == "" {
		return 0, false, fmt.Errorf("missing report identity")
	}
	if moderatedType(contentType) {
		d, ok := Deleter(contentType)
		if !ok {
			return 0, false, fmt.Errorf("public resource not found")
		}
		reporter, ok := d.(PublicReporter)
		if !ok {
			return 0, false, fmt.Errorf("public reporting is unavailable")
		}
		return reporter.ReportPublic(contentID, username)
	}
	if d, ok := Deleter(contentType); ok {
		if public, ok := d.(interface{ Public(string) bool }); ok && !public.Public(contentID) {
			return 0, false, fmt.Errorf("content is not public")
		}
	}
	return AddRevision(contentType, contentID, "", username)
}

// AddRevision records a report for the exact canonical public revision. It is
// called by an owning service while that service holds its record lock.
func AddRevision(contentType, contentID, revision, username string) (int, bool, error) {
	if username == "" || contentID == "" {
		return 0, false, fmt.Errorf("missing report identity")
	}
	if moderatedType(contentType) && revision == "" {
		return 0, false, fmt.Errorf("missing public revision")
	}
	key := contentType + ":" + contentID

	mutex.Lock()
	defer mutex.Unlock()

	item, exists := flags[key]
	previous := item
	if exists {
		copy := *item
		copy.FlaggedBy = append([]string(nil), item.FlaggedBy...)
		item = &copy
		flags[key] = item
		// Reports are votes about one revision, not a permanent vote against a
		// resource name. A later public edit starts a fresh report set unless the
		// resource is already hidden pending a reversible operator decision.
		if !item.Flagged && item.ReportedRevision != revision {
			item.FlagCount = 0
			item.FlaggedBy = nil
			item.FlaggedAt = time.Time{}
		}
	}
	if !exists {
		item = &FlaggedItem{
			ContentType: contentType,
			ContentID:   contentID,
			FlagCount:   0,
			Flagged:     false,
			FlaggedBy:   []string{},
			FlaggedAt:   time.Now(),
		}
		flags[key] = item
	}
	item.ReportedRevision = revision

	for _, flagger := range item.FlaggedBy {
		if flagger == username {
			return item.FlagCount, true, nil
		}
	}

	if item.FlagCount == 0 {
		item.FlaggedAt = time.Now()
	}
	item.FlaggedBy = append(item.FlaggedBy, username)
	item.FlagCount++

	if item.FlagCount >= 3 {
		item.Flagged = true
	}
	wasHidden := previous != nil && previous.Flagged
	transition := ""
	if item.Flagged && !wasHidden {
		item.VisibilityVersion++
		transition = strconv.FormatUint(item.VisibilityVersion, 10)
	}

	b, err := json.Marshal(flags)
	if err == nil {
		if moderatedType(contentType) {
			records := []event.Record{{Type: event.ContentReported, Service: contentType, Account: username, Resource: contentID, Version: revision}}
			if item.Flagged && !wasHidden {
				records = append(records, event.Record{Type: event.ContentHidden, Service: contentType, Account: "system:community-reports", Resource: contentID, Version: revision, Correlation: transition})
			}
			err = event.Commit(map[string][]byte{"flags.json": b}, records...)
		} else {
			err = saveUnlocked()
		}
	}
	if err != nil {
		if exists {
			flags[key] = previous
		} else {
			delete(flags, key)
		}
		return 0, false, err
	}
	return item.FlagCount, false, nil
}

// Count returns flag count for content.
func Count(contentType, contentID string) int {
	count, _ := Flags(contentType, contentID)
	return count
}

// Flags returns flag info for content (flagCount, isFlagged).
func Flags(contentType, contentID string) (int, bool) {
	key := contentType + ":" + contentID
	mutex.RLock()
	defer mutex.RUnlock()
	if item, exists := flags[key]; exists {
		return item.FlagCount, item.Flagged
	}
	return 0, false
}

// Item returns full flag details.
func Item(contentType, contentID string) *FlaggedItem {
	key := contentType + ":" + contentID
	mutex.RLock()
	defer mutex.RUnlock()
	if item, exists := flags[key]; exists {
		copy := *item
		copy.FlaggedBy = append([]string(nil), item.FlaggedBy...)
		return &copy
	}
	return nil
}

// All returns all flagged items.
func All() []*FlaggedItem {
	mutex.RLock()
	defer mutex.RUnlock()
	var items []*FlaggedItem
	for _, item := range flags {
		if item.FlagCount > 0 {
			copy := *item
			copy.FlaggedBy = append([]string(nil), item.FlaggedBy...)
			items = append(items, &copy)
		}
	}
	return items
}

// Approve clears flags for content.
func Approve(contentType, contentID string) error { return ApproveRevision(contentType, contentID, "") }

func ApproveRevision(contentType, contentID, revision string) error {
	_, err := ApproveRevisionTransition(contentType, contentID, revision)
	return err
}

// ApproveRevisionTransition returns the exact visibility transition committed
// with the restore event. Callers must not reread mutable flag state to infer
// the transition.
func ApproveRevisionTransition(contentType, contentID, revision string) (string, error) {
	return approveRevisionTransition(contentType, contentID, revision, true)
}

// ApproveRevisionTransitionLocked is the owning-service variant for moderated
// public content. The caller holds its canonical record lock through this
// commit, then refreshes its projection after releasing that lock.
func ApproveRevisionTransitionLocked(contentType, contentID, revision string) (string, error) {
	return approveRevisionTransition(contentType, contentID, revision, false)
}

func approveRevisionTransition(contentType, contentID, revision string, refresh bool) (string, error) {
	key := contentType + ":" + contentID

	mutex.Lock()
	old := flags[key]
	nextVisibility := uint64(0)
	if old != nil {
		nextVisibility = old.VisibilityVersion
		if old.Flagged {
			nextVisibility++
		}
	}
	flags[key] = &FlaggedItem{ContentType: contentType, ContentID: contentID, Approved: true, ApprovedRevision: revision, VisibilityVersion: nextVisibility}
	b, err := json.Marshal(flags)
	if err == nil {
		if old != nil && old.Flagged && moderatedType(contentType) {
			err = event.Commit(map[string][]byte{"flags.json": b}, event.Record{Type: event.ContentRestored, Service: contentType, Account: "system:moderation", Resource: contentID, Version: revision, Correlation: strconv.FormatUint(nextVisibility, 10)})
		} else {
			err = saveUnlocked()
		}
	}
	if err != nil {
		if old == nil {
			delete(flags, key)
		} else {
			flags[key] = old
		}
	}
	mutex.Unlock()

	if err != nil {
		return "", err
	}

	if refresh {
		deleter, ok := deleters[contentType]
		if ok {
			deleter.RefreshCache()
		}
	}

	if old != nil && old.Flagged && moderatedType(contentType) {
		return strconv.FormatUint(nextVisibility, 10), nil
	}
	return "", nil
}

// IsHidden checks if content is flagged/hidden.
func IsHidden(contentType, contentID string) bool {
	_, flagged := Flags(contentType, contentID)
	return flagged
}

// AdminFlag immediately hides legacy, non-moderated content. Public submitted
// content must use AdminFlagRevisionTransition through its owning service.
func AdminFlag(contentType, contentID, username string) error {
	if moderatedType(contentType) {
		return fmt.Errorf("public moderation requires an exact revision")
	}
	_, err := adminFlag(contentType, contentID, username, "")
	return err
}

// AdminFlagRevisionTransition records an operator visibility decision for an
// exact publication revision. The owning service must call it while holding
// the same lock used to verify that revision.
func AdminFlagRevisionTransition(contentType, contentID, revision, username string) (string, error) {
	if moderatedType(contentType) && revision == "" {
		return "", fmt.Errorf("missing public revision")
	}
	return adminFlag(contentType, contentID, username, revision)
}

// ModbotFlag checks operator approval for the exact revision while holding the
// same lock as ApproveRevision. An approval of an old edit is not a bypass.
func ModbotFlag(contentType, contentID, revision, reason string) error {
	_, err := ModbotFlagTransition(contentType, contentID, revision, reason)
	return err
}

// ModbotFlagTransition returns the exact transition committed with the hide
// event while the flag mutation is still serialized.
func ModbotFlagTransition(contentType, contentID, revision, reason string) (string, error) {
	return adminFlag(contentType, contentID, "system:modbot:"+reason, revision)
}

func adminFlag(contentType, contentID, username, revision string) (string, error) {
	key := contentType + ":" + contentID

	mutex.Lock()
	// Social messages are immutable. An operator's approval must also win
	// against a classifier that was already in flight when Approve ran.
	if item := flags[key]; strings.HasPrefix(username, "system:modbot:") && item != nil && item.Approved && !item.Flagged && (contentType == "social" || (revision != "" && item.ApprovedRevision == revision)) {
		mutex.Unlock()
		return "", nil
	}
	old := flags[key]
	wasHidden := old != nil && old.Flagged
	adminFlagger := username + " (admin)"
	if item, exists := flags[key]; exists {
		copy := *item
		copy.FlaggedBy = append([]string(nil), item.FlaggedBy...)
		item = &copy
		flags[key] = item
		item.Approved = false
		item.FlagCount = 3
		item.Flagged = true
		if !contains(item.FlaggedBy, adminFlagger) {
			item.FlaggedBy = append(item.FlaggedBy, adminFlagger)
		}
	} else {
		flags[key] = &FlaggedItem{
			ContentType: contentType,
			ContentID:   contentID,
			FlagCount:   3,
			Flagged:     true,
			FlaggedBy:   []string{adminFlagger},
			FlaggedAt:   time.Now(),
		}
	}
	if !wasHidden {
		flags[key].VisibilityVersion++
	}
	transition := ""
	if moderatedType(contentType) && flags[key].VisibilityVersion > 0 {
		transition = strconv.FormatUint(flags[key].VisibilityVersion, 10)
	}
	b, err := json.Marshal(flags)
	if err == nil {
		if !wasHidden && moderatedType(contentType) {
			err = event.Commit(map[string][]byte{"flags.json": b}, event.Record{Type: event.ContentHidden, Service: contentType, Account: username, Resource: contentID, Version: revision, Correlation: transition})
		} else {
			err = saveUnlocked()
		}
	}
	if err != nil {
		if old == nil {
			delete(flags, key)
		} else {
			flags[key] = old
		}
	}
	mutex.Unlock()

	if err != nil {
		return "", err
	}

	if deleter, ok := deleters[contentType]; ok {
		go deleter.RefreshCache()
	}

	return transition, nil
}

// Delete removes both the flag and the content.
func Delete(contentType, contentID string) error {
	key := contentType + ":" + contentID

	mutex.Lock()
	delete(flags, key)
	err := saveUnlocked()
	mutex.Unlock()

	if err != nil {
		return err
	}

	if deleter, ok := deleters[contentType]; ok {
		if err := deleter.Delete(contentID); err != nil {
			return err
		}
		go deleter.RefreshCache()
	}

	return nil
}

func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

func moderatedType(contentType string) bool {
	return contentType == "social" || contentType == "post" || contentType == "comment" || contentType == "app"
}

// PostContent represents post data for display in moderation views.
type PostContent struct {
	ID        string
	Title     string
	Content   string
	Author    string
	AuthorID  string
	CreatedAt time.Time
}

// IsApproved reports an explicit operator approval, retained across restarts.
func IsApproved(contentType, contentID string) bool {
	mutex.RLock()
	defer mutex.RUnlock()
	item := flags[contentType+":"+contentID]
	return item != nil && item.Approved && !item.Flagged
}

// IsApprovedRevision honours social's immutable identity and versioned
// approvals for editable resources.
func IsApprovedRevision(contentType, contentID, revision string) bool {
	mutex.RLock()
	defer mutex.RUnlock()
	item := flags[contentType+":"+contentID]
	return item != nil && item.Approved && !item.Flagged && (contentType == "social" || (revision != "" && item.ApprovedRevision == revision))
}

// MarkReviewed records an automated clearance, without clearing reports or
// granting the operator-approval exception to subsequent report reviews.
func MarkReviewed(contentType, contentID, revision string) error {
	if revision == "" {
		return fmt.Errorf("missing publication revision")
	}
	mutex.Lock()
	defer mutex.Unlock()
	key := contentType + ":" + contentID
	old := flags[key]
	item := FlaggedItem{ContentType: contentType, ContentID: contentID}
	if old != nil {
		item = *old
	}
	if item.ReviewedRevision == revision {
		return nil
	}
	item.ReviewedRevision = revision
	flags[key] = &item
	if err := saveUnlocked(); err != nil {
		if old == nil {
			delete(flags, key)
		} else {
			flags[key] = old
		}
		return err
	}
	return nil
}

func IsReviewedRevision(contentType, contentID, revision string) bool {
	mutex.RLock()
	defer mutex.RUnlock()
	item := flags[contentType+":"+contentID]
	return revision != "" && item != nil && !item.Flagged &&
		(item.ReviewedRevision == revision || (item.Approved && item.ApprovedRevision == revision))
}
