package apps

// Making an app, rather than finding one.
//
// Create, Edit, Fork, Run and Test were the last apps tools written out by
// hand: apps_create pointed at POST /apps/new and went through the mux to reach
// the page's form handler, and the other four were closures in the assembly
// calling functions this package already exported. Either way the apps Spec
// said the service could be searched and read, and said nothing about the half
// where an app comes from.
//
// CreateApp is new; the rest call what was already here. It was inside the form
// handler, so the one path that could make an app was the one that had parsed a
// form — which is why apps_create had to arrive as a fake HTTP request to use
// it.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/result"
	"mu/internal/service"

	"github.com/google/uuid"
)

// CreateApp saves a new app owned by author. It is the whole of what creating
// an app is, extracted from the form handler so that a caller who is not a form
// can do it.
func CreateApp(authorID, name, slug, description, tags, html, icon string, price int, public bool, source ...string) (*App, error) {
	acc, err := auth.GetAccount(authorID)
	if err != nil {
		return nil, fmt.Errorf("account not found")
	}
	if slug == "" && name != "" {
		slug = slugify(name)
	}
	if description == "" {
		description = name
	}
	if name == "" || slug == "" || html == "" {
		return nil, fmt.Errorf("name and html are required")
	}
	if !slugRe.MatchString(slug) {
		return nil, fmt.Errorf("slug must be 3-50 characters: lowercase letters, numbers and hyphens")
	}
	if len(html) > MaxHTMLSize {
		return nil, fmt.Errorf("html exceeds the 256KB limit")
	}
	if err := checkAppSafety(name, description, tags, html, icon); err != nil {
		return nil, err
	}
	if issues := runtimeIssues(html); len(issues) > 0 {
		return nil, fmt.Errorf("app cannot run: %s", strings.Join(issues, "; "))
	}
	if price < 0 {
		price = 0
	}
	if price > 1000 {
		price = 1000
	}

	// A taken slug gets a number rather than an error: the caller asked for a
	// name, not for that exact URL, and refusing would make an agent guess.
	mutex.Lock()
	base := slug
	for i := 2; slugTaken(slug); i++ {
		slug = fmt.Sprintf("%s-%d", base, i)
	}

	now := time.Now()
	a := &App{
		ID: uuid.New().String(), Slug: slug, Name: name,
		Description: description, AuthorID: acc.ID, Author: acc.Name,
		Icon: icon, HTML: html, Tags: tags, Price: price, Public: public,
		CreatedAt: now, UpdatedAt: now,
	}
	if len(source) > 0 {
		a.Source = source[0]
	}
	snapshotVersion(a, "Initial version")
	apps[slug] = a
	moderation := *a
	mutex.Unlock()
	save()
	app.Log("apps", "Created app %q by %s", name, acc.ID)
	if moderation.Public {
		publishModerationReference(moderation)
	}
	return a, nil
}

func author(ctx context.Context) (string, error) {
	id := service.AccountFrom(ctx)
	if id == "" {
		return "", fmt.Errorf("sign in to author apps")
	}
	return id, nil
}

// ── Create ──────────────────────────────────────────────────────

type CreateRequest struct {
	Public      bool   `json:"public" description:"Publish only when explicitly requested by the owner. Personal apps are private by default."`
	Private     bool   `json:"private" description:"Keep this app private to its owner; use true for personal widgets"`
	Name        string `json:"name" required:"true" description:"App name, e.g. \"Pomodoro Timer\""`
	HTML        string `json:"html" required:"true" description:"The app's HTML, inline CSS and JavaScript included, up to 256KB"`
	Slug        string `json:"slug" description:"URL-friendly id, e.g. pomodoro-timer. Derived from the name if omitted"`
	Description string `json:"description" description:"What the app does. Defaults to the name"`
	Tags        string `json:"tags" description:"Comma-separated tags"`
	Icon        string `json:"icon" description:"An SVG icon"`
	Price       int    `json:"price" description:"Credits charged per hour, 0 for free, up to 1000"`
}

type CreateResponse struct {
	Item   *result.Item `json:"item,omitempty"`
	Result string       `json:"result" description:"Confirmation, with the app's slug and URL"`
}

// Create saves a new app: a small, self-contained HTML tool hosted here.
// @example {"name": "Pomodoro Timer", "html": "<h1>…</h1>"}
func (Server) Create(ctx context.Context, req *CreateRequest, rsp *CreateResponse) error {
	who, err := author(ctx)
	if err != nil {
		return err
	}
	a, err := CreateApp(who, req.Name, req.Slug, req.Description, req.Tags, req.HTML, req.Icon, req.Price, req.Public && !req.Private, service.SourceThreadFrom(ctx))
	if err != nil {
		return err
	}
	rsp.Item = appResult(a)
	rsp.Result = fmt.Sprintf("Created %s at /apps/%s.", a.Name, a.Slug)
	if a.Public && !catalogueVisible(a) {
		rsp.Result += " Submitted for public review; only you can open it until approved."
	}
	return nil
}

// ── Edit ────────────────────────────────────────────────────────

type EditRequest struct {
	Slug        string `json:"slug" required:"true" description:"The app's URL slug, e.g. pomodoro-timer"`
	Name        string `json:"name" description:"New name. Left alone if omitted"`
	Description string `json:"description" description:"New description. Left alone if omitted"`
	Tags        string `json:"tags" description:"New comma-separated tags. Left alone if omitted"`
	HTML        string `json:"html" description:"New HTML, up to 256KB. Left alone if omitted"`
	Icon        string `json:"icon" description:"New SVG icon. Left alone if omitted"`
	Price       *int   `json:"price,omitempty" description:"Credits charged per hour, 0 for free, up to 1000. Left alone if omitted"`
}

type EditResponse struct {
	Item   *result.Item `json:"item,omitempty"`
	Result string       `json:"result" description:"Confirmation"`
}

// Edit updates an app the caller owns. Fields left out keep their value.
// @example {"slug": "pomodoro-timer", "description": "A 25-minute timer"}
func (Server) Edit(ctx context.Context, req *EditRequest, rsp *EditResponse) error {
	who, err := author(ctx)
	if err != nil {
		return err
	}
	if strings.TrimSpace(req.Slug) == "" {
		return fmt.Errorf("slug is required")
	}
	price := -1
	if req.Price != nil {
		price = *req.Price
	}
	a, err := UpdateAppOwned(who, req.Slug, req.Name, req.Description, req.Tags, req.HTML, req.Icon, price)
	if err != nil {
		return err
	}
	rsp.Item = appResult(a)
	rsp.Result = fmt.Sprintf("Updated %s — %s.", a.Name, edited(req))
	return nil
}

// edited names what this call changed.
//
// The result was "Updated <name>." however many times it was called and
// whatever it did. A run that edited an app ten times — which is what building
// one looks like — left a transcript of ten identical lines, and a person who
// reloaded the page mid-build read:
//
//	Updated Live Sports.
//	Updated Live Sports.
//	… eight more
//
// which says the tool ran and nothing about what happened. It is the same
// failure the brief had with counts: a true sentence carrying no information,
// repeated.
//
// Every field on the request is optional and the ones left out keep their
// value, so what changed is exactly what was sent. The HTML carries its size
// because that is the one field where "it changed" and "it changed by much" are
// different facts, and it is the field a build spends its time on.
//
// The model reads this too. A tool that answers the same way whatever it did
// gives a run no way to tell a no-op from a rewrite.
func edited(req *EditRequest) string {
	var what []string
	if strings.TrimSpace(req.HTML) != "" {
		what = append(what, fmt.Sprintf("%s of HTML", size(len(req.HTML))))
	}
	for _, f := range []struct{ name, val string }{
		{"name", req.Name},
		{"description", req.Description},
		{"tags", req.Tags},
		{"icon", req.Icon},
	} {
		if strings.TrimSpace(f.val) != "" {
			what = append(what, f.name)
		}
	}
	if req.Price != nil {
		what = append(what, fmt.Sprintf("%d credits/hour", *req.Price))
	}
	if len(what) == 0 {
		// Every field empty is a call that changed nothing, and saying so is
		// worth more than "Updated": it is the shape of a loop about to run
		// again for the same reason.
		return "nothing changed"
	}
	return strings.Join(what, ", ")
}

// size is a byte count somebody can read.
func size(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d bytes", n)
	}
	return fmt.Sprintf("%.1f KB", float64(n)/1024)
}

// ── Fork ────────────────────────────────────────────────────────

type ForkRequest struct {
	Slug    string `json:"slug" required:"true" description:"Slug of the app to fork"`
	NewSlug string `json:"new_slug" description:"Slug for the copy. Generated from the original if omitted"`
}

type ForkResponse struct {
	Result string `json:"result" description:"Confirmation, with the new app's slug and URL"`
}

// Fork copies an app into the caller's account, to change independently.
// @example {"slug": "pomodoro-timer"}
func (Server) Fork(ctx context.Context, req *ForkRequest, rsp *ForkResponse) error {
	who, err := author(ctx)
	if err != nil {
		return err
	}
	acc, err := auth.GetAccount(who)
	if err != nil {
		return fmt.Errorf("account not found")
	}
	a, err := ForkApp(req.Slug, req.NewSlug, acc.ID, acc.Name)
	if err != nil {
		return err
	}
	rsp.Result = fmt.Sprintf("Forked to /apps/%s.", a.Slug)
	return nil
}

// ── Embed ───────────────────────────────────────────────────────

type EmbedRequest struct {
	Slug string `json:"slug" required:"true" description:"The app's URL slug"`
}

type EmbedResponse struct {
	Item   *result.Embed `json:"item,omitempty"`
	Result string        `json:"result" description:"Confirmation of the in-conversation embed; access permissions remain unchanged"`
}

// Embed returns the existing app as a typed conversation object without publishing it.
// @example {"slug": "pomodoro-timer"}
func (Server) Embed(ctx context.Context, req *EmbedRequest, rsp *EmbedResponse) error {
	who, err := author(ctx)
	if err != nil {
		return err
	}
	a := GetApp(req.Slug)
	// GetApp does not check Public, so a private app is one slug guess away from
	// anybody. Said as "no app called that" rather than "you may not", because
	// the second answer confirms the app exists.
	if a == nil || (!catalogueVisible(a) && a.AuthorID != who) {
		return fmt.Errorf("no app called %q", req.Slug)
	}
	if a.paid() {
		return fmt.Errorf("%s charges %s and cannot be embedded", a.Slug, a.priceLabel())
	}
	rsp.Item = appResult(a)
	rsp.Result = "Open " + a.Name + " in this conversation. Its existing access permissions still apply."
	return nil
}

// ── Test ────────────────────────────────────────────────────────

type TestRequest struct {
	Slug string `json:"slug" required:"true" description:"The app's URL slug"`
}

type TestResponse struct {
	Text string `json:"text" description:"Which of the app's API calls work and which fail"`
}

// Test checks an app's HTML and checks supported SDK calls server-side, so an
// author finds out what is broken without opening it.
// @example {"slug": "pomodoro-timer"}
func (Server) Test(ctx context.Context, req *TestRequest, rsp *TestResponse) error {
	who, err := author(ctx)
	if err != nil {
		return err
	}
	result := TestApp(req.Slug, who)
	if result == nil {
		return fmt.Errorf("no app called %q", req.Slug)
	}
	var b strings.Builder
	if result.OK {
		b.WriteString("Static checks passed. This is not a browser execution test; interactions and dynamic network calls remain unverified.\n")
	}
	for _, issue := range result.Issues {
		b.WriteString("- " + issue + "\n")
	}
	for _, c := range result.APITests {
		switch {
		case c.Error != "":
			b.WriteString("- " + c.Call + ": failed — " + c.Error + "\n")
		case c.Status >= 400:
			b.WriteString(fmt.Sprintf("- %s: HTTP %d\n", c.Call, c.Status))
		default:
			b.WriteString("- " + c.Call + ": ok\n")
		}
	}
	if b.Len() == 0 {
		b.WriteString("The app makes no API calls and has no structural problems.\n")
	}
	rsp.Text = b.String()
	return nil
}
