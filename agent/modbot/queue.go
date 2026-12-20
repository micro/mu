package modbot

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/event"
	"mu/internal/flag"
	"mu/service/apps"
	"mu/service/blog"
	"mu/service/mail"
	"mu/service/social"
)

const stateFile = "modbot.json"
const maxCalls = 8
const maxBatch = 32
const maxAttempts = 3
const noticeHidden = "hidden"
const noticeRestored = "restored"

type Review struct {
	Key            string    `json:"key"`
	Kind           string    `json:"kind"`
	ID             string    `json:"id"`
	Owner          string    `json:"owner"`
	Revision       string    `json:"revision"`
	Status         string    `json:"status"`
	Verdict        string    `json:"verdict,omitempty"`
	Reported       bool      `json:"reported,omitempty"`
	Attempts       int       `json:"attempts,omitempty"`
	NoticeAttempts int       `json:"notice_attempts,omitempty"`
	Notice         string    `json:"notice,omitempty"`
	NoticeID       string    `json:"notice_id,omitempty"`
	NoticeStatus   string    `json:"notice_status,omitempty"`
	Transition     string    `json:"visibility_transition,omitempty"`
	Appealed       bool      `json:"appealed,omitempty"`
	Created        time.Time `json:"created"`
	Updated        time.Time `json:"updated"`
	Next           time.Time `json:"next,omitempty"`
}
type store struct {
	LastHour time.Time         `json:"last_hour"`
	Reviews  map[string]Review `json:"reviews"`
}

var stateMu, runMu sync.Mutex

func read() (store, error) {
	s := store{Reviews: map[string]Review{}}
	if err := data.LoadJSON(stateFile, &s); err != nil && !errors.Is(err, os.ErrNotExist) {
		return s, err
	}
	if s.Reviews == nil {
		s.Reviews = map[string]Review{}
	}
	return s, nil
}
func edit(fn func(*store) bool) error {
	stateMu.Lock()
	defer stateMu.Unlock()
	s, err := read()
	if err != nil {
		return err
	}
	if !fn(&s) {
		return nil
	}
	return data.SaveJSON(stateFile, &s)
}
func key(c event.PublicationContent) string {
	return event.PublicationRevision(c.Kind, c.ID, c.Owner, c.Revision)
}
func add(s *store, c event.PublicationContent, report bool, now time.Time) bool {
	k := key(c)
	if old, ok := s.Reviews[k]; ok {
		if old.Status == "superseded" && !flag.IsApprovedRevision(c.Kind, c.ID, c.Revision) {
			old.Status = "pending"
			old.Verdict = ""
			old.Attempts = 0
			old.Next = time.Time{}
			old.Updated = now
			s.Reviews[k] = old
			return true
		}
		if !report || old.Reported {
			return false
		}
		old.Reported = true
		// One new report-driven reconsideration of previously approved content,
		// not one paid call per report. Respect explicit operator approval.
		if old.Status == "cleared" && !flag.IsApprovedRevision(c.Kind, c.ID, c.Revision) {
			old.Status = "pending"
			old.Verdict = ""
			old.Attempts = 0
			old.Next = time.Time{}
		}
		old.Updated = now
		s.Reviews[k] = old
		return true
	}
	s.Reviews[k] = Review{Key: k, Kind: c.Kind, ID: c.ID, Owner: c.Owner, Revision: c.Revision, Status: "pending", Reported: report, Created: now, Updated: now}
	return true
}
func current(r Review) (event.PublicationContent, bool) {
	c, ok := Publication(r.Kind, r.ID)
	return c, ok && c.Owner == r.Owner && c.Revision == r.Revision
}

func visibilityReason(e event.Record) string {
	if e.Account == "system:community-reports" {
		return "COMMUNITY_REPORTS"
	}
	if strings.HasPrefix(e.Account, "system:modbot:") {
		return strings.TrimPrefix(e.Account, "system:modbot:")
	}
	if e.Type == event.ContentReported {
		return "COMMUNITY_REPORTS"
	}
	return "OPERATOR_REVIEW"
}

func recordVisibility(e event.Record, c event.PublicationContent, now time.Time) error {
	runMu.Lock()
	defer runMu.Unlock()
	return edit(func(s *store) bool {
		changed := add(s, c, e.Type == event.ContentReported, now)
		v := s.Reviews[key(c)]
		notice := noticeHidden
		if e.Type == event.ContentRestored {
			notice = noticeRestored
		}
		if e.Correlation != "" && v.Transition != "" {
			if e.Correlation == v.Transition {
				return changed
			}
			incoming, incomingErr := strconv.ParseUint(e.Correlation, 10, 64)
			current, currentErr := strconv.ParseUint(v.Transition, 10, 64)
			if incomingErr == nil && currentErr == nil && incoming <= current {
				return changed
			}
		}
		if e.Correlation == "" && v.Notice == notice && v.NoticeStatus != "" {
			return changed
		}
		v.Status = "notice"
		v.Notice = notice
		v.Transition = e.Correlation
		v.NoticeID = noticeIdentity(v.Key, v.Transition)
		v.NoticeStatus = "pending"
		v.NoticeAttempts = 0
		v.Next = time.Time{}
		v.Appealed = false
		v.Updated = now
		if notice == noticeRestored {
			v.Verdict = "Operator restored"
		} else if v.Verdict == "" {
			v.Verdict = visibilityReason(e)
		}
		s.Reviews[v.Key] = v
		return true
	})
}

func noticeIdentity(k, transition string) string {
	if transition == "" {
		return uuid.NewString()
	}
	return event.PublicationRevision(k, transition)
}

func currentVisibilityRevision(e event.Record, c event.PublicationContent) bool {
	// Operator/community visibility events created before publication events
	// carried no version. Keep accepting those for the current resource, but a
	// versioned transition must never change the moderation state of a later
	// edit that happens to reuse the same public resource ID.
	return e.Version == "" || e.Version == c.Revision
}

func ingest(e event.Record) error {
	if !supported(e.Service) {
		return nil
	}
	c, ok := Publication(e.Service, e.Resource)
	if !ok || c.Owner == "" {
		return nil
	}
	return ingestPublication(e, c)
}

func ingestPublication(e event.Record, c event.PublicationContent) error {
	report := e.Type == event.ContentReported
	visibility := e.Type == event.ContentHidden || e.Type == event.ContentRestored
	if visibility && !currentVisibilityRevision(e, c) {
		return nil
	}
	if !report && !visibility && (c.Owner != e.Account || c.Revision != e.Version) {
		return nil
	}
	now := time.Now().UTC()
	if visibility {
		return recordVisibility(e, c, now)
	}
	// The correlated ContentHidden fact immediately following a threshold
	// report owns the notice identity. Record the report, but do not create a
	// competing takedown transition while that durable fact is in flight.
	if report && flag.IsHidden(c.Kind, c.ID) {
		return edit(func(s *store) bool { return add(s, c, true, now) })
	}
	needsAction := false
	if err := edit(func(s *store) bool {
		changed := add(s, c, report, now)
		v := s.Reviews[key(c)]
		if v.Status == "pending" && !flag.IsApprovedRevision(c.Kind, c.ID, c.Revision) && flag.Profane(c.Title+"\n"+c.Text) {
			v.Status = "decision"
			v.Verdict = "HARMFUL"
			v.Updated = now
			s.Reviews[v.Key] = v
			changed = true
		}
		needsAction = v.Status == "decision" && v.Verdict != "OK"
		return changed
	}); err != nil {
		return err
	}
	if !needsAction {
		return nil
	}
	// Cheap deterministic actions happen on arrival if the scheduled worker is
	// idle. The recorded decision is recoverable by the hourly worker otherwise.
	if !runMu.TryLock() {
		return nil
	}
	defer runMu.Unlock()
	_, rows, err := Snapshot()
	if err != nil {
		return err
	}
	for _, old := range rows {
		if old.Key != key(c) || old.Status != "decision" || old.Verdict == "OK" {
			continue
		}
		v := old
		v.Updated = now
		applied, transition, e := hide(c, v.Verdict)
		if e != nil {
			return e
		}
		if applied {
			v.Status = "notice"
			v.Notice = noticeHidden
			v.Transition = transition
			v.NoticeID = noticeIdentity(v.Key, v.Transition)
			v.NoticeStatus = "pending"
			v.NoticeAttempts = 0
		} else {
			v.Status = "superseded"
		}
		return replace(old, v)
	}
	return nil
}

// Reconcile on boot only, including older public content and the exceptional
// source-save/outbox-write crash window. No private text or model calls.
// Each unchanged revision is a cheap map lookup.
func reconcile() error {
	refs := append(blog.ModerationReferences(), social.ModerationReferences()...)
	refs = append(refs, apps.ModerationReferences()...)
	now := time.Now().UTC()
	return edit(func(s *store) bool {
		changed := false
		for _, r := range refs {
			c := event.PublicationContent{Kind: r.Service, ID: r.Resource, Owner: r.Account, Revision: r.Version}
			if add(s, c, false, now) {
				changed = true
			}
		}
		return changed
	})
}

// Migrate only exact successful decisions from the durable pre-gate queue.
func restoreAppApprovals() error {
	_, list, err := Snapshot()
	if err != nil {
		return err
	}
	for _, r := range list {
		if r.Kind != "app" || r.Status != "cleared" || r.Verdict != "OK" {
			continue
		}
		if c, ok := current(r); ok {
			if _, err := apps.ModerationApprove(c); err != nil {
				return err
			}
		}
	}
	return nil
}
func Load() {
	if err := restoreAppApprovals(); err != nil {
		app.Log(ID, "restore catalogue approvals: %v", err)
	}

	register()
	if err := EnsureSchedule(time.Now()); err != nil {
		app.Log(ID, "schedule: %v", err)
	}
	if err := reconcile(); err != nil {
		app.Log(ID, "reconcile: %v", err)
	}
	go func() {
		for {
			if err := event.Consume(context.Background(), ID, []string{event.ContentPublished, event.ContentReported, event.ContentHidden, event.ContentRestored}, ingest); err != nil {
				app.Log(ID, "event queue unavailable: %v", err)
			}
			time.Sleep(5 * time.Second)
		}
	}()
}

func Snapshot() (time.Time, []Review, error) {
	stateMu.Lock()
	defer stateMu.Unlock()
	s, err := read()
	if err != nil {
		return time.Time{}, nil, err
	}
	list := make([]Review, 0, len(s.Reviews))
	for _, r := range s.Reviews {
		list = append(list, r)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Created.Equal(list[j].Created) {
			return list[i].Key < list[j].Key
		}
		return list[i].Created.Before(list[j].Created)
	})
	return s.LastHour, list, nil
}

// replace won't overwrite a concurrent report or operator resolution.
func replace(old, r Review) error {
	return edit(func(s *store) bool {
		v, ok := s.Reviews[old.Key]
		if !ok || v.Status != old.Status || v.Attempts != old.Attempts {
			return false
		}
		r.Reported = r.Reported || v.Reported
		s.Reviews[r.Key] = r
		return true
	})
}
func sendNotice(r Review) error {
	if _, err := auth.GetAccount(r.Owner); err != nil {
		return err
	}
	subject := "Modbot: public content hidden"
	body := fmt.Sprintf("Your public %s was hidden under the instance community guidelines (%s). This is a reversible visibility decision, not a deletion.\n\nRequest human review: %s\n\nReference: %s.", r.Kind, strings.ToLower(strings.ReplaceAll(r.Verdict, "_", " ")), appealLink(r.Key), r.ID)
	if r.Notice == noticeRestored {
		subject = "Modbot: public content restored"
		body = fmt.Sprintf("Your public %s was restored after human review.\n\nReference: %s.", r.Kind, r.ID)
	}
	// A stable Message-ID per transition makes retry after crash idempotent in
	// local mail without suppressing the later restoration notice.
	return mail.DeliverHere(mail.Local{Display: "Modbot", From: "agent+modbot@" + mail.ConfiguredDomain(), To: r.Owner, Subject: subject, Body: body, MessageID: noticeMessageID(r)})
}

func noticeMessageID(r Review) string {
	domain := mail.ConfiguredDomain()
	if r.NoticeID == "" {
		// Preserve the complete pre-transition format for an upgrade retry.
		return fmt.Sprintf("<modbot.%s@%s>", r.Key, domain)
	}
	kind := r.Notice
	if kind == "" {
		kind = noticeHidden
	}
	return fmt.Sprintf("<modbot.%s.%s@%s>", kind, r.NoticeID, domain)
}

func appealLink(key string) string {
	path := "/agent/modbot/appeal?review=" + url.QueryEscape(key)
	if base := app.PublicURL(); base != "" {
		return base + path
	}
	return path
}

type runner struct {
	classify func(string, string) (string, error)
	canAsk   func() bool
	current  func(Review) (event.PublicationContent, bool)
	hide     func(event.PublicationContent, string) (bool, string, error)
	approve  func(event.PublicationContent) (bool, error)
	notify   func(Review) error
}

func drain(now time.Time, r runner) error {
	runMu.Lock()
	defer runMu.Unlock()
	now = now.UTC()
	claimed := false
	if err := edit(func(s *store) bool {
		h := now.Truncate(time.Hour)
		if !s.LastHour.Before(h) {
			return false
		}
		s.LastHour = h
		claimed = true
		for k, v := range s.Reviews {
			if v.Status == "reviewing" {
				v.Status = "manual"
				v.Verdict = "Interrupted review"
				v.Updated = now
				s.Reviews[k] = v
			}
		}
		return true
	}); err != nil || !claimed {
		return err
	}
	_, list, err := Snapshot()
	if err != nil {
		return err
	}
	calls, processed := 0, 0
	// Persisted decisions and notices never wait behind unavailable inference.
	// Within each pending class, least-recently inspected records come first so
	// the bounded source budget advances across the durable backlog each hour.
	priority := func(v Review) int {
		switch v.Status {
		case "decision", "notice":
			return 0
		case "pending":
			if v.Reported {
				return 1
			}
			return 2
		default:
			return 3
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		pi, pj := priority(list[i]), priority(list[j])
		if pi != pj {
			return pi < pj
		}
		if list[i].Status == "pending" && !list[i].Updated.Equal(list[j].Updated) {
			return list[i].Updated.Before(list[j].Updated)
		}
		return false
	})
	for _, old := range list {
		if processed >= maxBatch {
			break
		}
		if old.Next.After(now) {
			continue
		}
		if old.Status != "pending" && old.Status != "decision" && old.Status != "notice" {
			continue
		}
		v := old
		v.Updated = now
		processed++
		c, ok := r.current(v)
		// Operator approval supersedes an undecided review, but a restoration
		// notice is created by that same approval and still has to be delivered.
		if !ok || v.Status != "notice" && flag.IsApprovedRevision(v.Kind, v.ID, v.Revision) {
			v.Status = "superseded"
			if err = replace(old, v); err != nil {
				return err
			}
			continue
		}
		if v.Status == "pending" {
			// No provider call for deterministic violations or oversized source.
			if flag.Profane(c.Title + "\n" + c.Text) {
				v.Verdict = "HARMFUL"
			} else if len(c.Title)+len(c.Text) > maxContentBytes {
				v.Verdict = "REVIEW"
			} else {
				if !r.canAsk() || calls >= maxCalls {
					// Record bounded inspection progress without changing the
					// pending verdict. The next hour starts with older rows.
					if err = replace(old, v); err != nil {
						return err
					}
					continue
				}
				v.Status = "reviewing"
				v.Attempts++
				if err = replace(old, v); err != nil {
					return err
				}
				old = v
				calls++
				v.Verdict, err = r.classify(c.Title, c.Text)
				if err != nil {
					v.Status = "pending"
					v.Next = now.Add(time.Hour)
					if v.Attempts >= maxAttempts {
						v.Status = "manual"
						v.Verdict = "Model unavailable"
					}
					if err = replace(old, v); err != nil {
						return err
					}
					continue
				}
			}
			switch v.Verdict {
			case "OK":
				if v.Kind == "app" {
					v.Status = "decision"
				} else {
					v.Status = "cleared"
				}
			case "SPAM", "HARMFUL", "LOW_QUALITY":
				v.Status = "decision"
			default:
				v.Status = "manual"
				v.Verdict = "Needs human review"
			}
			if err = replace(old, v); err != nil {
				return err
			}
			old = v
		}
		if v.Status == "decision" && v.Verdict == "OK" {
			approved := false
			if r.approve != nil {
				var e error
				approved, e = r.approve(c)
				if e != nil {
					return e
				}
			}
			if approved {
				v.Status = "cleared"
			} else {
				v.Status = "superseded"
			}
			if err = replace(old, v); err != nil {
				return err
			}
			continue
		}
		if v.Status == "decision" {
			hidden, transition, e := r.hide(c, v.Verdict)
			if e != nil {
				return e
			} // Persisted decision can resume without another model call.
			if hidden {
				v.Status = "notice"
				v.Notice = noticeHidden
				v.Transition = transition
				v.NoticeID = noticeIdentity(v.Key, v.Transition)
				v.NoticeStatus = "pending"
				v.NoticeAttempts = 0
			} else {
				v.Status = "superseded"
			}
			if err = replace(old, v); err != nil {
				return err
			}
			old = v
		}
		if v.Status == "notice" {
			if v.Notice != noticeRestored && !flag.IsHidden(v.Kind, v.ID) {
				v.Status = "superseded"
			} else if v.Notice == noticeRestored && flag.IsHidden(v.Kind, v.ID) {
				v.Status = "superseded"
			} else if e := r.notify(v); e != nil {
				v.NoticeAttempts++
				v.NoticeStatus = "pending"
				v.Next = now.Add(time.Hour)
				if v.NoticeAttempts >= maxAttempts {
					v.Status = "notice_failed"
					v.NoticeStatus = "failed"
				}
			} else {
				v.NoticeStatus = "sent"
				if v.Notice == noticeRestored {
					v.Status = "cleared"
				} else {
					v.Status = "hidden"
				}
			}
			if err = replace(old, v); err != nil {
				return err
			}
		}
	}
	app.Log(ID, "hourly review: %d items, %d model calls", processed, calls)
	return nil
}

// Resolve is called only by the authenticated operator's CSRF-protected admin
// screen. It never sends content to a model and checks current publication scope.
func Resolve(k string, hidden bool) error {
	runMu.Lock()
	defer runMu.Unlock()
	_, list, err := Snapshot()
	if err != nil {
		return err
	}
	for _, old := range list {
		if old.Key != k {
			continue
		}
		c, ok := current(old)
		if !ok {
			return fmt.Errorf("publication changed")
		}
		if old.Status != "pending" && old.Status != "manual" && old.Status != "notice_failed" {
			return fmt.Errorf("review changed")
		}
		v := old
		v.Updated = time.Now().UTC()
		v.Next = time.Time{}
		if hidden {
			// The same guarded service action, not a model or unrestricted tool.
			if old.Status == "notice_failed" {
				v.Status = "notice"
				v.NoticeAttempts = 0
				v.NoticeStatus = "pending"
			} else {
				applied, transition, e := hide(c, "OPERATOR_REVIEW")
				if e != nil {
					return e
				}
				if !applied {
					return fmt.Errorf("publication changed or approved")
				}
				v.Status = "notice"
				v.Verdict = "OPERATOR_REVIEW"
				v.Notice = noticeHidden
				v.Transition = transition
				v.NoticeID = noticeIdentity(v.Key, v.Transition)
				v.NoticeStatus = "pending"
				v.NoticeAttempts = 0
			}
		} else {
			wasHidden := flag.IsHidden(c.Kind, c.ID)
			transition, err := flag.ApproveRevisionTransition(c.Kind, c.ID, c.Revision)
			if err != nil {
				return err
			}
			if wasHidden {
				v.Status = "notice"
				v.Notice = noticeRestored
				v.Transition = transition
				v.NoticeID = noticeIdentity(v.Key, v.Transition)
				v.NoticeStatus = "pending"
				v.NoticeAttempts = 0
				v.Verdict = "Operator restored"
			} else {
				v.Status = "cleared"
				v.Verdict = "Operator approved"
			}
		}
		return replace(old, v)
	}
	return fmt.Errorf("review not found")
}

// Appeal moves one delivered, reversible takedown into the existing operator
// queue. It neither restores the publication nor invokes a model. Ownership
// and the exact current revision are checked again at the request boundary.
func Appeal(k, owner string) error {
	if k == "" || owner == "" {
		return fmt.Errorf("review not found")
	}
	runMu.Lock()
	defer runMu.Unlock()
	_, list, err := Snapshot()
	if err != nil {
		return err
	}
	for _, old := range list {
		if old.Key != k || old.Owner != owner {
			continue
		}
		if old.Status == "manual" && old.Appealed {
			return nil
		}
		c, ok := current(old)
		if !ok || !flag.IsHidden(c.Kind, c.ID) || old.Status != "hidden" {
			return fmt.Errorf("review changed")
		}
		v := old
		v.Status = "manual"
		v.Appealed = true
		v.Updated = time.Now().UTC()
		v.Next = time.Time{}
		return replace(old, v)
	}
	return fmt.Errorf("review not found")
}

// AppealReview returns only the queue metadata belonging to this author. The
// page never reads or displays another account's content.
func AppealReview(k, owner string) (Review, bool) {
	_, list, err := Snapshot()
	if err != nil {
		return Review{}, false
	}
	for _, v := range list {
		if v.Key == k && v.Owner == owner {
			return v, true
		}
	}
	return Review{}, false
}
