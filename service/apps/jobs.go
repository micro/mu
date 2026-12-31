package apps

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/event"
	"mu/internal/model"
	"mu/internal/push"
	"mu/internal/result"
	"mu/internal/service"
)

// One durable record owns the request, candidate and final app. A process restart
// never changes the ID or resets the paid-attempt budget.
type BuildJob struct {
	OutputTokens   int              `json:"output_tokens,omitempty"`
	Connections    buildConnections `json:"connections,omitempty"`
	Thread         string           `json:"thread,omitempty"`
	Delivered      bool             `json:"delivered,omitempty"` // Legacy delivery marker.
	EventStored    bool             `json:"event_stored,omitempty"`
	ID             string           `json:"id"`
	Account        string           `json:"account"`
	Prompt         string           `json:"prompt"`
	Key            string           `json:"key"`
	State          string           `json:"state"`
	Attempts       int              `json:"attempts"`
	Recoveries     int              `json:"recoveries"`
	Created        time.Time        `json:"created"`
	Updated        time.Time        `json:"updated"`
	Error          string           `json:"error,omitempty"`
	Question       string           `json:"question"`
	SafetyReviewed bool             `json:"safety_reviewed,omitempty"`
	Candidate      *written         `json:"candidate,omitempty"`
	App            *App             `json:"app,omitempty"`
}

var buildMu sync.Mutex
var buildJobs = map[string]*BuildJob{}
var buildLoadError error

func storeBuild(j *BuildJob) error {
	j.Updated = time.Now()
	j.EventStored = true
	changed := event.Record{Type: "apps.build.changed", Service: "apps", Account: j.Account, Resource: j.ID, Version: j.Updated.UTC().Format(time.RFC3339Nano)}
	records := []event.Record{changed}
	// Emit only on a live transition. Restoring old jobs must not send alerts.
	if prior := buildJobs[j.ID]; prior != nil && prior.State != "complete" && prior.State != "failed" && (j.State == "complete" || j.State == "failed") && j.Thread == "" {
		done := changed
		done.Type = "apps.build.finished"
		done.Data = map[string]interface{}{"state": j.State}
		records = append(records, done)
	}
	return data.CommitJSON("app-builds/"+j.ID+".json", j, records...)
}
func loadBuilds() {
	keys, err := data.ListKeys("app-builds")
	if err != nil {
		buildLoadError = err
		return
	}
	for _, key := range keys {
		if !strings.HasSuffix(key, ".json") {
			continue
		}
		b, err := data.LoadFile("app-builds/" + key)
		var j BuildJob
		if err == nil {
			err = json.Unmarshal(b, &j)
		}
		if err != nil || j.ID == "" || j.Account == "" || key != j.ID+".json" {
			buildLoadError = fmt.Errorf("could not recover build record %s", key)
			continue
		}
		if j.State == "generating" {
			j.Recoveries++
			j.State = "queued"
			j.Error = "Model call interrupted by restart; recovery uses the remaining attempt budget."
			if err = storeBuild(&j); err != nil {
				buildLoadError = err
				continue
			}
		}
		// Upgrade pending legacy completions once; the owning product consumer
		// deduplicates delivery by build ID.
		if !j.EventStored && !j.Delivered {
			if err := storeBuild(&j); err != nil {
				buildLoadError = err
				continue
			}
		}
		buildJobs[j.ID] = &j
	}
	if buildLoadError != nil {
		app.Log("apps", "Build recovery paused: %v", buildLoadError)
		return
	}

	go func() {
		for {
			runNextBuild()
			time.Sleep(time.Second)
		}
	}()
}
func submitBuild(prompt, account, key string, source ...string) (*BuildJob, error) {
	return submitConnectedBuild(prompt, account, key, buildConnections{}, source...)
}
func submitConnectedBuild(prompt, account, key string, c buildConnections, source ...string) (*BuildJob, error) {
	if _, err := c.instructions(); err != nil {
		return nil, err
	}
	sourceThread := ""
	if len(source) > 0 {
		sourceThread = source[0]
	}
	prompt = strings.TrimSpace(prompt)
	if prompt == "" || len(prompt) > 16000 || len(key) > 128 {
		return nil, fmt.Errorf("provide an app description up to 16000 bytes and a request key up to 128 bytes")
	}
	if err := checkAppSafety(prompt); err != nil {
		return nil, err
	}
	if err := auth.CheckCredentialAccess(account); err != nil {
		return nil, err
	}
	if key == "" {
		identity := sourceThread + "\x00" + prompt
		if c != (buildConnections{}) {
			b, err := json.Marshal([]any{sourceThread, prompt, c})
			if err != nil {
				return nil, err
			}
			identity = "connected\x00" + string(b)
		}
		sum := sha256.Sum256([]byte(identity))
		key = hex.EncodeToString(sum[:])
	}
	buildMu.Lock()
	defer buildMu.Unlock()
	if buildLoadError != nil {
		return nil, fmt.Errorf("build storage requires operator attention")
	}
	active, total := 0, 0
	for _, j := range buildJobs {
		if j.Account == account && j.Key == key {
			if j.Prompt != prompt || j.Thread != sourceThread || j.Connections != c {
				return nil, fmt.Errorf("request key already belongs to another build")
			}
			copy := *j
			return &copy, nil
		}
		if j.State != "complete" && j.State != "failed" {
			total++
			if j.Account == account {
				active++
			}
		}
	}
	if active >= 2 || total >= 32 {
		return nil, fmt.Errorf("build queue is full; wait for an existing build")
	}
	j := &BuildJob{Connections: c, Thread: sourceThread, ID: uuid.New().String(), Account: account, Prompt: prompt, Key: key, State: "queued", Created: time.Now(), Question: "Build this app: " + prompt}
	if err := storeBuild(j); err != nil {
		return nil, err
	}
	buildJobs[j.ID] = j
	copy := *j
	return &copy, nil
}
func runNextBuild() {
	buildMu.Lock()
	if buildLoadError != nil {
		buildMu.Unlock()
		return
	}
	var next *BuildJob
	for _, j := range buildJobs {
		if j.State != "complete" && j.State != "failed" && (next == nil || j.Created.Before(next.Created)) {
			next = j
		}
	}
	if next == nil {
		buildMu.Unlock()
		return
	}
	j := *next
	buildMu.Unlock()
	defer func() {
		if v := recover(); v != nil {
			j.State = "failed"
			j.Error = "Build interrupted by an internal error"
			checkpointBuild(&j)
		}
	}()
	if err := auth.CheckCredentialAccess(j.Account); err != nil {
		j.State = "failed"
		j.Error = "Account unavailable"
		checkpointBuild(&j)
		return
	}
	if j.App != nil {
		// A pre-upgrade job might have reached saving without review.
		if !j.SafetyReviewed {
			if err := reviewGeneratedApp(j.Account, j.Prompt, written{Title: j.App.Name, Tags: j.App.Tags, HTML: j.App.HTML}, model.AskHTMLApp); err != nil {
				j.State, j.Error = "failed", err.Error()
				checkpointBuild(&j)
				return
			}
			j.SafetyReviewed = true
			if !checkpointBuild(&j) {
				return
			}
		}
		finishBuild(&j)
		return
	}
	if j.Candidate == nil {
		if j.Attempts >= buildAttempts {
			j.State = "failed"
			j.Error = "Build attempt limit reached. Review before submitting another request."
			checkpointBuild(&j)
			return
		}
		j.Attempts++
		j.State = "generating"
		if !checkpointBuild(&j) {
			return
		}
		if _, err := j.Connections.instructions(); err != nil {
			j.State = "failed"
			j.Error = err.Error()
			checkpointBuild(&j)
			return
		}
		start := time.Now()
		raw, err := model.AskHTMLApp(j.Account, buildPrompt(&j))
		app.Log("timing", "phase=studio_generation build=%s attempt=%d duration_ms=%d bytes=%d", j.ID, j.Attempts, time.Since(start).Milliseconds(), len(raw))
		if err != nil {
			buildFailure(&j, err)
			checkpointBuild(&j)
			return
		}
		candidate := splitHeader(raw, j.Prompt)
		j.SafetyReviewed = false
		j.Candidate = &candidate
		j.State = "validating"
		if !checkpointBuild(&j) {
			return
		}
	}
	// Reject a truncated document before spending another call reviewing it.
	// Never execute, publish or reuse partial source in the retry.
	if incompleteHTML(strings.ToLower(j.Candidate.HTML)) {
		repairBuild(&j, []string{incompleteDocument})
		checkpointBuild(&j)
		return
	}
	if !j.SafetyReviewed {
		start := time.Now()
		err := reviewGeneratedApp(j.Account, j.Prompt, *j.Candidate, model.AskHTMLApp)
		app.Log("timing", "phase=studio_review build=%s attempt=%d duration_ms=%d", j.ID, j.Attempts, time.Since(start).Milliseconds())
		if err != nil {
			j.State, j.Error = "failed", err.Error()
			checkpointBuild(&j)
			return
		}
		j.SafetyReviewed = true
		if !checkpointBuild(&j) {
			return
		}
	}
	start := time.Now()
	problems := candidateProblems(j.Candidate.HTML, j.Account, j.Prompt)
	app.Log("timing", "phase=studio_validation build=%s attempt=%d duration_ms=%d", j.ID, j.Attempts, time.Since(start).Milliseconds())
	problems = append(problems, j.Connections.problems(j.Candidate.HTML)...)
	if len(problems) > 0 {
		repairBuild(&j, problems)
		checkpointBuild(&j)
		return
	}
	out := j.Candidate
	j.App = &App{Source: j.Thread, ID: j.ID, Slug: "build-" + j.ID, Name: out.Title, Description: j.Prompt, AuthorID: j.Account, Author: AuthorNameFor(j.Account), HTML: out.HTML, Tags: out.Tags, Icon: emojiSVG(out.Emoji), Public: false, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	snapshotVersion(j.App, "Initial version")
	j.State = "saving"
	if !checkpointBuild(&j) {
		return
	}
	finishBuild(&j)
}

func repairBuild(j *BuildJob, problems []string) {
	j.State = "queued"
	j.Error = strings.Join(problems, "; ")
	if slices.Contains(problems, incompleteDocument) {
		// A partial implementation can be almost as large as the output limit.
		// Retry from the original request without feeding all of it back.
		j.OutputTokens = min(buildPrompt(j).MaxTokens*2, maxBuildTokens)
		j.Question = "Build this app: " + j.Prompt + "\nThe previous response stopped early. Use concise procedural code. Return one complete HTML document including the closing script and HTML tags."
		j.Error = "The app was incomplete. Retrying from your original request."
		if j.Attempts >= buildAttempts {
			j.Error = "Micro couldn’t finish the full app. Try a simpler scene or fewer features."
		}
	} else {
		j.Question = "Build this app: " + j.Prompt + "\nCorrect these problems: " + j.Error + "\nPrevious candidate:\n" + j.Candidate.HTML
	}
	j.SafetyReviewed = false
	j.Candidate = nil
	if j.Attempts >= buildAttempts {
		j.State = "failed"
	}
}

func buildPrompt(j *BuildJob) *model.Prompt {
	profile, budget := generationProfile(j.Prompt)
	p := &model.Prompt{System: buildSystem + profile, Question: j.Question, Caller: "app-build", MaxTokens: max(budget, j.OutputTokens)}
	extra, _ := j.Connections.instructions()
	p.System += extra
	if j.Error == retryEmpty {
		p.MaxTokens = min(maxBuildTokens, p.MaxTokens*2)
		p.Question += "\nReturn a compact, working single HTML document now. Preserve the requested interaction. Prioritise playable controls and a complete scene over extra features."
	}
	return p
}

const retryEmpty = "The model returned no app. Retrying with more room for the response."

func buildFailure(j *BuildJob, err error) {
	j.State = "failed"
	j.Error = model.FailureMessage(err)
	if errors.Is(err, model.ErrEmptyText) {
		if j.Attempts < buildAttempts {
			j.State, j.Error = "queued", retryEmpty
			return
		}
		j.Error = "The model returned no app after several attempts. Try a smaller first version."
	}
}

func checkpointBuild(j *BuildJob) bool {
	buildMu.Lock()
	defer buildMu.Unlock()
	if err := storeBuild(j); err != nil {
		buildLoadError = err
		app.Log("apps", "Build checkpoint failed: %v", err)
		return false
	}
	copy := *j
	buildJobs[j.ID] = &copy
	return true
}
func finishBuild(j *BuildJob) {
	mutex.Lock()
	existing := apps[j.App.Slug]
	if existing != nil && (existing.ID != j.ID || existing.AuthorID != j.Account) {
		mutex.Unlock()
		j.State = "failed"
		j.Error = "App identity conflict"
		checkpointBuild(j)
		return
	}
	if existing == nil {
		copy := *j.App
		apps[j.App.Slug] = &copy
	}
	list := make([]*App, 0, len(apps))
	for _, a := range apps {
		list = append(list, a)
	}
	err := data.SaveJSON("apps.json", list)
	mutex.Unlock()
	if err != nil {
		j.Error = "Could not persist app; will retry saving without another model call"
		checkpointBuild(j)
		return
	}
	j.State = "complete"
	j.Question = ""
	j.Candidate = nil
	j.Error = ""
	checkpointBuild(j)
}
func readBuild(id, account string) (*BuildJob, error) {
	buildMu.Lock()
	defer buildMu.Unlock()
	j := buildJobs[id]
	if j == nil || j.Account != account {
		return nil, fmt.Errorf("build not found")
	}
	copy := *j
	return &copy, nil
}

type BuildStatusRequest struct {
	ID string `json:"id" required:"true"`
}
type BuildStatusResponse struct {
	Thread     string       `json:"thread,omitempty"`
	Prompt     string       `json:"prompt"`
	Created    time.Time    `json:"created"`
	Updated    time.Time    `json:"updated"`
	Item       *result.Item `json:"item,omitempty"`
	ID         string       `json:"id"`
	State      string       `json:"state"`
	Attempts   int          `json:"attempts"`
	Recoveries int          `json:"recoveries"`
	Error      string       `json:"error,omitempty"`
	URL        string       `json:"url,omitempty"`
}

func buildMessage(j *BuildJob) string {
	if j.Error == "atlascloud: failed to parse response: unexpected end of JSON input" {
		return "The model response ended before the app was complete. You can edit the request and try again."
	}
	if j.Error == retryEmpty {
		return "The model returned no app. Retrying automatically with a higher output limit."
	}
	if j.Error == model.ErrEmptyText.Error() {
		return "The model returned no app. You can edit the request and try again."
	}
	return j.Error
}

func buildStatus(j *BuildJob) BuildStatusResponse {
	r := BuildStatusResponse{Thread: j.Thread, Prompt: j.Prompt, Created: j.Created, Updated: j.Updated, ID: j.ID, State: j.State, Attempts: j.Attempts, Recoveries: j.Recoveries, Error: buildMessage(j)}
	if j.State == "complete" && j.App != nil {
		r.Item = appResult(j.App)
		r.URL = "/apps/" + shareSlug(j.App.Slug)
	}
	return r
}
func (Server) BuildStatus(ctx context.Context, req *BuildStatusRequest, rsp *BuildStatusResponse) error {
	j, err := readBuild(req.ID, service.AccountFrom(ctx))
	if err != nil {
		return err
	}
	*rsp = buildStatus(j)
	return nil
}
func buildPage(w http.ResponseWriter, r *http.Request) {
	_, acc := auth.TrySession(r)
	if acc == nil {
		app.Unauthorized(w, r)
		return
	}
	j, err := readBuild(strings.TrimPrefix(r.URL.Path, "/apps/builds/"), acc.ID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if app.WantsJSON(r) {
		app.RespondJSON(w, buildStatus(j))
		return
	}
	if j.State == "complete" {
		http.Redirect(w, r, "/apps/"+shareSlug(j.App.Slug), http.StatusSeeOther)
		return
	}
	auth.SetCSRFCookie(w, r)
	title := "Building your app"
	body := `<section class="record-card studio-progress"><p><a href="/studio?view=builds">Back to Builds</a></p><p>` + html.EscapeString(j.Prompt) + `</p>`
	if j.State == "failed" {
		title = "Build failed"
		body += `<p>` + html.EscapeString(buildMessage(j)) + `</p><div class="form-actions"><a class="btn" href="/studio?retry=` + html.EscapeString(j.ID) + `">Edit and retry</a></div>`
	} else {
		body += `<div data-build-watch role="status"><strong data-build-state>` + html.EscapeString(j.State) + `</strong><p data-build-detail>` + html.EscapeString(buildMessage(j)) + `</p></div>
<p class="text-muted">This page updates automatically. <a href="/apps/builds/` + html.EscapeString(j.ID) + `">Refresh now</a></p>` + BuildUpdates(r, acc.ID)
	}
	app.Respond(w, r, app.Response{Title: title, BodyClass: "studio-page", HTML: body + `</section>`})
}

// BuildUpdates keeps the Inbox fallback visible even without browser push.
func BuildUpdates(r *http.Request, owner string) string {
	return `<div class="studio-updates"><p>You can leave this page. Studio sends a message to your <a href="/inbox">Inbox</a> when a build finishes or fails.</p>` + push.Ask(r, owner) + `<a href="/account#notifications">Manage device notifications</a></div>`
}

// BuildSummary is the owner's progress entry, without prompts or candidates.
type BuildSummary struct {
	ID      string
	Title   string
	State   string
	Updated time.Time
}

// BuildsFor returns unfinished and failed builds for this account only.
func BuildsFor(owner string) []BuildSummary {
	buildMu.Lock()
	defer buildMu.Unlock()
	var out []BuildSummary
	for _, j := range buildJobs {
		if owner == "" || j.Account != owner || j.State == "complete" {
			continue
		}
		title := []rune(strings.Join(strings.Fields(j.Prompt), " "))
		if len(title) > 80 {
			title = append(title[:80], '…')
		}
		if len(title) == 0 {
			title = []rune("App build")
		}
		out = append(out, BuildSummary{ID: j.ID, Title: string(title), State: j.State, Updated: j.Updated})
	}
	return out
}
