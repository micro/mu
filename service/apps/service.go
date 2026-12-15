package apps

import (
	"context"
	"fmt"
	"strings"

	"mu/internal/quota"
	"mu/internal/result"
	"mu/internal/service"
)

// Server is the go-micro service handler for apps.
type Server struct{}

// BuildRequest describes an app to generate. The owner is the authenticated
// caller, taken from the call context — never a model-supplied author.
type BuildRequest struct {
	RequestKey string `json:"request_key" description:"Reuse this key when retrying the same request. Omit to deduplicate identical descriptions."`
	Prompt     string `json:"prompt" required:"true" description:"Description of the app to build, e.g. 'an expense tracker', 'a packing checklist', 'a water intake counter'"`
}

// BuildResponse is the saved app's identity and URLs.
type BuildResponse struct {
	Item  *result.Item `json:"item,omitempty"`
	ID    string       `json:"id"`
	State string       `json:"state"`
	Name  string       `json:"name"`
	Slug  string       `json:"slug"`
	URL   string       `json:"url"`
	Run   string       `json:"run"`
}

// Build generates a self-contained HTML app from a natural
// language description, saves it, and returns its details with URLs.
// @example {"prompt": "an expense tracker"}
func (Server) Build(ctx context.Context, req *BuildRequest, rsp *BuildResponse) error {
	account := service.AccountFrom(ctx)
	if strings.TrimSpace(account) == "" {
		return fmt.Errorf("authentication required to build an app")
	}
	j, err := submitBuild(req.Prompt, account, req.RequestKey, service.SourceThreadFrom(ctx))
	if err != nil {
		return err
	}
	rsp.Item = &result.Item{Kind: "app-build", ID: j.ID, Title: "Building your app", URL: "/apps/builds/" + j.ID}
	rsp.ID = j.ID
	rsp.State = j.State
	rsp.Slug = "build-" + j.ID
	rsp.URL = "/apps/builds/" + j.ID
	if j.State == "complete" && j.App != nil {
		rsp.Item = appResult(j.App)
		rsp.Name = j.App.Name
		rsp.Slug = j.App.Slug
		rsp.URL = "/apps/" + shareSlug(j.App.Slug)
		rsp.Run = rsp.URL
	}

	return nil
}

// AppSearchRequest searches the apps directory.
type AppSearchRequest struct {
	Query string `json:"query" description:"Search query — name, description or tag"`
	Tag   string `json:"tag" description:"Filter to apps carrying this tag"`
}

// AppSearchResponse is a model-ready list of matching apps.
type AppSearchResponse struct {
	Text string `json:"text" description:"Matching apps: name, slug and description"`
}

// Search searches the apps directory for small, useful tools.
// @example {"query": "tracker"}
func (Server) Search(ctx context.Context, req *AppSearchRequest, rsp *AppSearchResponse) error {
	results := []*App{}
	query := strings.ToLower(strings.TrimSpace(req.Query))
	for _, a := range OwnedBy(service.AccountFrom(ctx)) {
		if strings.Contains(strings.ToLower(a.Name+" "+a.Description+" "+a.Tags), query) {
			results = append(results, a)
		}
	}

	// A tag narrows the result rather than being a second kind of search: an
	// empty query with a tag lists everything carrying it, which is what
	// "show me the trackers" means.
	if tag := strings.ToLower(strings.TrimSpace(req.Tag)); tag != "" {
		var kept []*App
		for _, a := range results {
			for _, t := range strings.Split(a.Tags, ",") {
				if strings.ToLower(strings.TrimSpace(t)) == tag {
					kept = append(kept, a)
					break
				}
			}
		}
		results = kept
	}

	if len(results) == 0 {
		what := req.Query
		if what == "" {
			what = req.Tag
		}
		rsp.Text = "No apps found for \"" + what + "\"."
		return nil
	}
	var b strings.Builder
	for _, a := range results {
		b.WriteString("- " + a.Name + " (" + a.Slug + "): " + a.Description + "\n")
	}
	rsp.Text = b.String()
	return nil
}

// AppReadRequest reads one app by slug.
type AppReadRequest struct {
	Slug string `json:"slug" required:"true" description:"The app's URL slug, e.g. pomodoro-timer"`
}

// AppReadResponse is a model-ready description of an app.
type AppReadResponse struct {
	Source string       `json:"source,omitempty"`
	HTML   string       `json:"html,omitempty"`
	Item   *result.Item `json:"item,omitempty"`
	Text   string       `json:"text"`
}

// Read returns the details of a specific app by its slug.
// @example {"slug": "expense-tracker"}
func (Server) Read(ctx context.Context, req *AppReadRequest, rsp *AppReadResponse) error {
	if GetApp(req.Slug) == nil && strings.HasPrefix(req.Slug, "build-") {
		if j, err := readBuild(strings.TrimPrefix(req.Slug, "build-"), service.AccountFrom(ctx)); err == nil {
			if j.State == "complete" {
				rsp.Item = appResult(j.App)
				if j.App != nil && j.App.AuthorID == service.AccountFrom(ctx) {
					rsp.HTML = j.App.RenderHTML()
				}
			}
			status := buildStatus(j)
			rsp.Text = fmt.Sprintf("Build %s: %s. Attempts: %d. Recoveries: %d. %s %s", status.ID, status.State, status.Attempts, status.Recoveries, status.Error, status.URL)
			return nil
		}
	}

	a := GetApp(req.Slug)
	if a == nil || (!a.Public && a.AuthorID != service.AccountFrom(ctx)) {
		return fmt.Errorf("app not found: %s", req.Slug)
	}
	rsp.Item = appResult(a)
	if a.AuthorID == service.AccountFrom(ctx) {
		rsp.HTML = a.RenderHTML()
		rsp.Source = a.Source
	}
	rsp.Text = a.Name + " (" + a.Slug + ") by " + a.Author + "\n" + a.Description + "\nTags: " + a.Tags + "\nOpen: /apps/" + shareSlug(a.Slug)
	return nil
}

var Spec = service.Spec{
	Name:        "apps",
	Handler:     new(Server),
	Description: "Build and run web apps",
	Page:        "/apps",
	Icon:        "apps.svg",
	Card:        service.Glance(Preview),
	Endpoints: map[string]service.Endpoint{
		"Showcase":    {Doc: "This week’s free public app submissions, ranked by upvotes.", AppPermission: "View the public app showcase."},
		"Submit":      {Doc: "Submit a free public Micro app you own by slug or an external HTTPS app URL in slug. Up to three submissions per day, resetting at midnight UTC.", Needs: service.Account, Writes: true, AppPermission: "Submit a free public Micro app or HTTPS link to this week’s Showcase."},
		"Upvote":      {Doc: "Upvote an app in this week’s showcase or remove your vote.", Needs: service.Account, Writes: true, AppPermission: "Change your vote on one app in this week’s Showcase."},
		"Versions":    {Needs: service.Caller, Doc: "List saved versions of your app, oldest first. Use the last number as current when restoring"},
		"Restore":     {Writes: true, Needs: service.Caller, Doc: "Restore a saved version of your app immediately, including public copies. Confirm the change with the owner first. Disables automatic catalogue updates"},
		"Diagnostics": {Needs: service.Caller, Doc: "Recent errors reported by your own browser for this app version. Locations refer to the rendered frame. Empty results do not prove the app works"},
		"Share":       {Writes: true, Needs: service.Caller, Doc: "Set an owned app to private, unlisted or public. Shares the app, not account data or credits. Returns its link and your public Apps page"},
		"Collection":  {Needs: service.Caller, Doc: "List your saved apps and their source references"},
		"Builds":      {Needs: service.Caller, Doc: "List your app build jobs and outcomes"},
		"BuildStatus": {Doc: "Read your saved app build status by ID. Poll until complete or failed; the same ID survives restarts.", Needs: service.Caller},
		"Build": {Writes: true, Doc: "Queue a durable app build and immediately return its ID and status URL. Use BuildStatus to retrieve progress and the completed app. Reuse request_key on retries. Builds survive server restarts",
			Cost: quota.OpAppBuild, Needs: service.Caller},
		"Read":   {Doc: "Read an app or build status by slug, including source HTML for apps you own", Needs: service.Caller},
		"Search": {Doc: "Find your saved private micro apps by name, description or tag", Needs: service.Caller},

		// Where an app comes from. Implemented in authoring.go.
		"Publish": {Writes: true, Needs: service.Caller, Cost: quota.OpAppPublish, Doc: "Publish self-contained HTML as a public web app on the x402 host. Pay once with a wallet and receive a public URL. With a Micro account use apps_create for free instead. Only publish content you have permission to share."},
		"Create": {Writes: true, Doc: "Create an app — a small, self-contained HTML tool hosted here. Takes the HTML; apps_build writes it for you from a description" + authoringContract,
			Cost: quota.OpAppCreate, Needs: service.Caller},
		"Edit": {Writes: true, Doc: "Edit an app you own — its name, description, tags, icon, HTML or price. Fields left out keep their value" + authoringContract,
			Cost: quota.OpAppEdit, Needs: service.Caller},
		"Fork":  {Writes: true, Doc: "Fork an app into your own account, to change independently of the original", Needs: service.Caller},
		"Embed": {Needs: service.Caller, Doc: "Show a saved micro app in the conversation. Embedding preserves access permissions and does not publish the app"},
		"Test":  {Writes: true, Doc: "Test an app by checking its HTML and checking supported SDK calls; this is not browser execution, so an author finds out what is broken without opening it", Needs: service.Caller},
	},
}

// appResult contains identity only; the owning route checks access on each load.
func appResult(a *App) *result.Item {
	if a == nil || a.paid() {
		return nil
	}
	return &result.Item{Kind: "app", ID: a.Slug, URL: "/apps/" + shareSlug(a.Slug), Title: a.Name}
}
