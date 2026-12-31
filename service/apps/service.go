package apps

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"mu/internal/auth"
	"mu/internal/flag"
	"mu/internal/quota"
	"mu/internal/result"
	"mu/internal/service"
)

// Server is the go-micro service handler for apps.
type Server struct{}

// BuildRequest describes an app to generate. The owner is the authenticated
// caller, taken from the call context — never a model-supplied author.
type BuildRequest struct {
	RequestKey string   `json:"request_key" description:"Reuse this key when retrying the same request. Omit to deduplicate identical descriptions."`
	Prompt     string   `json:"prompt" required:"true" description:"Description of the app to build, e.g. 'an expense tracker', 'a packing checklist', 'a water intake counter'"`
	Services   []string `json:"services,omitempty" description:"Optional list of public services to use for live data. Use registered service names only."`
	AskMicro   bool     `json:"ask_micro,omitempty" description:"Include an Ask Micro button for requests the reader reviews and submits."`
}

// Match Studio's sorted choices so retries are independent of selection order.
func (r BuildRequest) connections() (buildConnections, error) {
	names := append([]string(nil), r.Services...)
	sort.Strings(names)
	for i, n := range names {
		if n == "" || strings.Contains(n, ",") || (i > 0 && n == names[i-1]) {
			return buildConnections{}, fmt.Errorf("choose distinct service names")
		}
	}
	return buildConnections{Services: strings.Join(names, ","), Agent: r.AskMicro}, nil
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
	connections, err := req.connections()
	if err != nil {
		return err
	}
	j, err := submitConnectedBuild(req.Prompt, account, req.RequestKey, connections, service.SourceThreadFrom(ctx))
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
	owner := service.AccountFrom(ctx)
	if owner == "" {
		return fmt.Errorf("authentication required to search apps")
	}
	query := normalizeAppSearch(req.Query)
	tag := strings.TrimSpace(req.Tag)
	words := strings.Fields(query)
	type match struct {
		a     *App
		score int
	}
	var matches []match
	// Public() and the directory use the same managed-catalogue retirement
	// rules. Private and unlisted apps remain discoverable only by their owner.
	mutex.RLock()
	aliases := make(map[string][]string)
	for _, a := range apps {
		if catalogueVisible(a) && !a.paid() && isManagedXYZ(a) {
			if target := supersededXYZReplacementLocked(a); target != nil {
				aliases[target.Slug] = append(aliases[target.Slug], normalizeAppSearch(a.Name+" "+a.Slug))
			}
		}
	}
	for _, a := range apps {
		if a.Official || (!catalogueVisible(a) && a.AuthorID != owner) || duplicateXYZLocked(a) ||
			auth.IsBanned(a.AuthorID) || flag.IsHidden("app", a.Slug) || (tag != "" && !hasTag(a.Tags, tag)) {
			continue
		}
		name := normalizeAppSearch(a.Name + " " + a.Slug)
		all := normalizeAppSearch(a.Name + " " + a.Slug + " " + a.Description + " " + a.Tags)
		nameMatches, allMatch := true, true
		for _, word := range words {
			nameMatches = nameMatches && strings.Contains(name, word)
			allMatch = allMatch && strings.Contains(all, word)
		}
		aliasMatch := false
		if len(words) > 0 {
			for _, alias := range aliases[a.Slug] {
				matched := true
				for _, word := range words {
					matched = matched && strings.Contains(alias, word)
				}
				aliasMatch = aliasMatch || matched
			}
		}
		intent := intentScore(a, query)
		if !allMatch && !aliasMatch && intent == 0 {
			continue
		}
		score := intent
		if query != "" && (normalizeAppSearch(a.Name) == query || normalizeAppSearch(a.Slug) == query) {
			score += 100
		} else if aliasMatch {
			score += 50
		} else if nameMatches {
			score += 20
		}
		if a.AuthorID == owner {
			score += 2
		}
		if !a.paid() {
			score++
		}
		matches = append(matches, match{a, score})
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].a.Slug < matches[j].a.Slug
	})
	if len(matches) > 12 {
		matches = matches[:12]
	}
	results := make([]App, 0, len(matches))
	for _, m := range matches {
		results = append(results, *m.a)
	}
	mutex.RUnlock()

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
		visibility := "public"
		if !catalogueVisible(&a) {
			visibility = a.visibilityLabel() + "; yours"
		}
		price := "free; can embed"
		if a.paid() {
			price = "paid; open its link to review price"
		}
		b.WriteString("- " + a.Name + " (" + a.Slug + "; " + visibility + "; " + price + "): " + a.Description + "\n")
	}
	rsp.Text = b.String()
	return nil
}

// AppReadRequest reads one app by slug.
type AppReadRequest struct {
	Slug   string `json:"slug" required:"true" description:"The app's URL slug, e.g. pomodoro-timer"`
	Cursor string `json:"cursor,omitempty" description:"For large owner HTML pass start, then the returned next_cursor until absent"`
}

// AppReadResponse is a model-ready description of an app.
type AppReadResponse struct {
	ID         string       `json:"id,omitempty"`
	Source     string       `json:"source,omitempty"`
	HTML       string       `json:"html,omitempty"`
	Item       *result.Item `json:"item,omitempty"`
	Text       string       `json:"text"`
	NextCursor string       `json:"next_cursor,omitempty"`
}

// Read returns the details of a specific app by its slug.
// @example {"slug": "expense-tracker"}
func (Server) Read(ctx context.Context, req *AppReadRequest, rsp *AppReadResponse) error {
	*rsp = AppReadResponse{}
	if err := readApp(ctx, req, rsp); err != nil {
		return err
	}
	if req.Cursor == "" {
		return nil
	}
	source := rsp.HTML
	if source == "" {
		return fmt.Errorf("no owner source available")
	}
	// Keep each response below 24 KB even when every byte needs JSON escaping.
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(source)))
	offset := 0
	if req.Cursor != "start" {
		key, pos, ok := strings.Cut(req.Cursor, ":")
		n, err := strconv.Atoi(pos)
		if !ok || err != nil || key != digest || n < 0 || n >= len(source) || !utf8.RuneStart(source[n]) {
			return fmt.Errorf("invalid cursor or source changed, restart the read")
		}
		offset = n
	}
	end := min(offset+3600, len(source))
	for end < len(source) && !utf8.RuneStart(source[end]) {
		end--
	}
	*rsp = AppReadResponse{HTML: source[offset:end], Text: "App source page"}
	if end < len(source) {
		rsp.NextCursor = digest + ":" + strconv.Itoa(end)
	}
	return nil
}

func readApp(ctx context.Context, req *AppReadRequest, rsp *AppReadResponse) error {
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
	if a == nil || (!catalogueVisible(a) && a.AuthorID != service.AccountFrom(ctx)) {
		return fmt.Errorf("app not found: %s", req.Slug)
	}
	rsp.Item = appResult(a)
	account := service.AccountFrom(ctx)
	if mayDeleteApp(account, a) {
		rsp.ID = a.ID
	}
	if a.AuthorID == account {
		rsp.HTML = a.RenderHTML()
		rsp.Source = a.Source
	}
	rsp.Text = a.Name + " (" + a.Slug + ") by " + a.Author + "\n" + a.Description + "\nTags: " + a.Tags + "\nOpen: /apps/" + shareSlug(a.Slug)
	return nil
}

// localSearch is a read-only projection for the account's universal search.
func localSearch(ctx context.Context, query string, limit int) []service.LocalMatch {
	owner := service.AccountFrom(ctx)
	if owner == "" || service.RestrictedCaller(ctx) || limit <= 0 || strings.TrimSpace(query) == "" {
		return nil
	}
	var matches []service.LocalMatch
	mutex.RLock()
	defer mutex.RUnlock()
	q := strings.ToLower(query)
	for _, a := range apps {
		if a.AuthorID != owner && (!catalogueVisible(a) || a.Official || duplicateXYZLocked(a) || auth.IsBanned(a.AuthorID) || flag.IsHidden("app", a.Slug)) {
			continue
		}
		if strings.Contains(strings.ToLower(a.Name+" "+a.Description+" "+a.Slug+" "+a.Tags), q) || intentScore(a, q) > 0 {
			slug := a.Slug
			if a.AuthorID != owner && a.PublicSlug != "" {
				slug = a.PublicSlug
			}
			matches = append(matches, service.LocalMatch{Kind: "app", Title: a.Name, Preview: a.Description, URL: "/apps/" + url.PathEscape(slug)})
		}
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].Title < matches[j].Title })
	if len(matches) > limit {
		matches = matches[:limit]
	}
	return matches
}

var Spec = service.Spec{
	LocalSearch: localSearch,
	Name:        "apps",
	Handler:     new(Server),
	Description: "Build and run web apps",
	Page:        "/apps",
	Icon:        "apps.svg",
	Card:        service.Glance(Preview),
	Endpoints: map[string]service.Endpoint{
		"SDK":         {Doc: "Discover the Micro app SDK before writing HTML. Omit arguments for runtime capabilities, pass service for methods and permissions, then add method for its contract and example."},
		"Showcase":    {Doc: "This week’s free public app submissions, ranked by upvotes.", AppPermission: "View the public app showcase."},
		"Submit":      {Doc: "Submit a free public Micro app you own by slug or an external HTTPS app URL in slug. Up to three submissions per day, resetting at midnight UTC.", Needs: service.Account, Writes: true, AppPermission: "Submit a free public Micro app or HTTPS link to this week’s Showcase."},
		"Upvote":      {Doc: "Upvote an app in this week’s showcase or remove your vote.", Needs: service.Account, Writes: true, AppPermission: "Change your vote on one app in this week’s Showcase."},
		"Source":      {Needs: service.Account, Doc: "Read a bounded piece of an owned app source when Read is too large. Pass next as offset and the returned version until next is zero."},
		"Versions":    {Needs: service.Caller, Doc: "List saved versions of your app, oldest first. Use the last number as current when restoring"},
		"Restore":     {Writes: true, Needs: service.Caller, Doc: "Restore a saved version of your app immediately, including public copies. Confirm the change with the owner first. Disables automatic catalogue updates"},
		"Diagnostics": {Needs: service.Caller, Doc: "Recent errors reported by your own browser for this app version. Locations refer to the rendered frame. Empty results do not prove the app works"},
		"Share":       {Writes: true, Needs: service.Caller, Doc: "Set an owned app to private, unlisted or public. Shares the app, not account data or credits. Returns its link and your public Apps page"},
		"Collection":  {Needs: service.Caller, Doc: "List your saved apps and their source references"},
		"Builds":      {Needs: service.Caller, Doc: "List your app build jobs and outcomes"},
		"BuildStatus": {Doc: "Read your saved app build status by ID. Poll until complete or failed; the same ID survives restarts.", Needs: service.Caller},
		"Build": {Writes: true, Doc: "Queue a durable app build and immediately return its ID and status URL. Use BuildStatus to retrieve progress and the completed app. Reuse request_key on retries. Builds survive server restarts",
			Cost: quota.OpAppBuild, Needs: service.Caller},
		"Read":   {Doc: "Read an app or build status by slug, including source HTML for apps you own. Use cursor=start for paginated HTML.", Needs: service.Caller},
		"Search": {Doc: "Find suitable existing public apps and your own private apps by task, input, output, name, slug, description or tag. Reuse a matching free app with apps_embed before building a new widget.", Needs: service.Caller},
		"Delete": {Writes: true, Destructive: true, Needs: service.Caller, Doc: "Permanently delete a free app you own. Administrators may also delete an operator-managed XYZ catalogue copy. First call apps_read and use its exact id, then obtain explicit confirmation and pass confirm=true. Paid, wallet-published and commerce-enabled apps cannot be deleted here."},

		// Where an app comes from. Implemented in authoring.go.
		"Preview": {Writes: true, Doc: "Host self-contained HTML for 24 hours without an account. Anyone with the link can run it and keep a private copy. Never include secrets or personal data. Inline scripts and styles only, no services or remote resources."},
		"Publish": {Writes: true, Needs: service.Caller, Cost: quota.OpAppPublish, Doc: "Host self-contained HTML as an unlisted web app on the x402 host. Pay once with a wallet and receive a durable share link. Payment does not place the app in the public catalogue. With a Micro account use apps_create for free instead. Only publish content you have permission to share."},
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
