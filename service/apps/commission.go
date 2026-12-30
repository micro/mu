package apps

import (
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	"mu/internal/model"
	"mu/internal/persist"
	"mu/internal/userdb"
)

// A commission is a private review artifact, never an installed or listed app.
// The pilot has one slot per instance. Keep the claim even on a failed run.
type Commission struct {
	Owner, Week string
	Notified    bool
	Previous    []string
	Title       string
	Brief       string
	Issue       int
	Requests    int
	Started     time.Time
	State       string
	Detail      string
	HTML        string
}

const commissionKey = "studio/pilot.json"

var commissionMu sync.Mutex

func StudioCommission() (*Commission, error) {
	b, err := persist.Read(commissionKey)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c Commission
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func saveCommission(c Commission) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return persist.Write(commissionKey, b)
}

// Claim before inference. A restart or duplicate work receipt cannot buy a
// second generation. As elsewhere in persist, one process owns the data dir.
func ClaimCommission(c Commission) (bool, error) {
	commissionMu.Lock()
	defer commissionMu.Unlock()
	old, err := StudioCommission()
	if err != nil {
		return false, err
	}
	if old == nil || c.Owner == "" || c.Week == "" || old.State != "approved" || old.Owner != c.Owner || old.Week != c.Week || old.Brief != c.Brief || old.Title != c.Title || old.Issue != c.Issue || old.Requests != c.Requests {
		return false, nil
	}
	c.Previous = old.Previous
	c.State, c.HTML, c.Detail = "started", "", ""
	return true, saveCommission(c)
}

func FinishCommission(start time.Time, source, detail string) error {
	commissionMu.Lock()
	defer commissionMu.Unlock()
	c, err := StudioCommission()
	if err != nil {
		return err
	}
	if c == nil || c.State != "started" || !c.Started.Equal(start) {
		return errors.New("no matching Studio pilot claim")
	}
	c.State = "failed"
	if source != "" {
		c.State = "review"
	}
	c.HTML, c.Detail = source, detail
	return saveCommission(*c)
}

// Only public, open posts. Neither their text nor their authors travel to a model.
func PublicAppNeeds() ([]string, error) {
	if err := PrepareStudioRequests(); err != nil {
		return nil, err
	}
	visible := StudioRequestVisibility("")
	records, err := userdb.ListVisible(StudioRequestsNamespace, "", "posts", "public", nil, "", "desc", 100, func(r userdb.Record) bool {
		closed, _ := r.Data["closed"].(bool)
		slug, _ := r.Data["slug"].(string)
		return visible(r) && !closed && slug == ""
	})
	if err != nil {
		return nil, err
	}
	var needs []string
	for _, r := range records {
		title, _ := r.Data["title"].(string)
		body, _ := r.Data["body"].(string)
		needs = append(needs, title+" "+body)
	}
	return needs, nil
}

// Use the same safety gate as Studio builds. Never execute SDK calls in a
// system account while checking an untrusted draft.
func ReviewCommission(c Commission, source string, ask func(*model.Prompt) (string, error)) error {
	if len(source) > MaxHTMLSize || len(extractSDKCalls(source)) != 0 || len(ScanApp(source)) != 0 {
		return errors.New("draft failed offline source checks")
	}
	if err := reviewGeneratedApp("", c.Brief, written{Title: c.Title, HTML: source}, func(_ string, p *model.Prompt) (string, error) { return ask(p) }); err != nil {
		return errors.New("draft did not pass the safety review")
	}
	if !TestHTML(source, "").OK {
		return errors.New("draft failed structural checks")
	}
	return nil
}

// ProposeCommission retains one outstanding decision across week boundaries.
func ProposeCommission(c Commission) error {
	commissionMu.Lock()
	defer commissionMu.Unlock()
	old, err := StudioCommission()
	if err != nil {
		return err
	}
	if old != nil {
		if old.State != "closed" || old.Week == c.Week {
			return nil
		}
		c.Previous = old.Previous
	}
	c.State = "pending"
	return saveCommission(c)
}

func UpdateProposal(owner, week, action string) error {
	commissionMu.Lock()
	defer commissionMu.Unlock()
	c, err := StudioCommission()
	if err != nil {
		return err
	}
	stale := errors.New("refresh Micro Studio to see the current proposal")
	if c != nil && c.Owner == "" && action == "close" && c.Week == "" && (c.State == "review" || c.State == "failed") {
		c.Owner = owner
	}
	if c == nil || owner == "" || c.Owner != owner || c.Week != week {
		return stale
	}
	switch {
	case action == "delivered" && c.State == "pending":
		c.Notified = true
	case action == "approve" && c.State == "pending":
		c.State = "approved"
	case action == "close" && (c.State == "approved" || c.State == "pending" || c.State == "review" || c.State == "failed"):
		c.State = "closed"
		c.Previous = append(c.Previous, c.Title)
		c.HTML = ""
	default:
		return stale
	}
	return saveCommission(*c)
}
