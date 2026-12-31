package apps

// Build apps as HTML documents, preserving the requested behaviour through
// bounded repair attempts. A failed build must not become a different app.

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"mu/internal/flag"
	"mu/internal/model"
)

// buildAttempts bounds generation and repair costs.
const buildAttempts = 3
const incompleteDocument = "Incomplete document: close the script and HTML tags"

// buildTokens bounds one document. A single-page app with its styles and its
// script is a few thousand tokens; this is room for a generous one and short of
// the 256KB an app may be.
const buildTokens = 16000
const maxBuildTokens = 4 * buildTokens

// BuildApp writes an app from a description and saves it.
func BuildApp(description, authorID, authorName string) (*App, error) {
	written, err := writeApp(description, authorID)
	if err != nil {
		return nil, fmt.Errorf("could not build the requested app: %w", err)
	}

	a, err := CreateApp(authorID, written.Title, "", strings.TrimSpace(description),
		written.Tags, written.HTML, emojiSVG(written.Emoji), 0, false)
	if err != nil {
		return nil, fmt.Errorf("could not save the generated app: %w", err)
	}
	return a, nil
}

// written is one finished attempt: the document, and what to call it.
type written struct {
	Title string
	Emoji string
	Tags  string
	HTML  string
}

// refinement is one ask, check, ask-again-with-the-problems loop.
//
// Named and separated because there are two of these now and they differ in
// four strings. Writing an app and changing one are the same operation with a
// different opening question: produce a document, run the scanner and the
// tests over it, hand back what they said, ask again. Two copies of a loop
// that decides whether a program is fit to keep is two places for the checks
// to drift apart — and the one that drifts is always the one somebody added
// later, which here is the edit.
type refinement struct {
	progress func(string)
	system   string // what the model is
	caller   string // how the spend is attributed
	first    string // the question, the first time
	again    func(problems []string) string
	// describes is the app in a few words, used for a title when the model
	// returns a document without one.
	describes string
	author    string // whose app, so the tests run its calls as that account
}

// run asks until the checks pass, and reports how many turns that took.
func (rf refinement) run() (written, int, error) {
	return rf.runWith(func(owner string, p *model.Prompt) (string, error) {
		raw, err := model.AskHTMLApp(owner, p)
		if err != nil {
			return "", err
		}
		candidate := splitHeader(raw, rf.describes)
		if incompleteHTML(strings.ToLower(candidate.HTML)) {
			return raw, nil
		}
		if err := reviewGeneratedApp(owner, rf.describes, candidate, model.AskHTMLApp); err != nil {
			return "", err
		}
		return raw, nil
	})
}

func (rf refinement) runWith(ask func(string, *model.Prompt) (string, error)) (written, int, error) {
	question := rf.first
	profile, tokens := generationProfile(rf.describes)

	var last []string
	for attempt := 1; attempt <= buildAttempts; attempt++ {
		if rf.progress != nil {
			rf.progress(fmt.Sprintf("Editing your app · Attempt %d of %d", attempt, buildAttempts))
		}
		raw, err := ask(rf.author, &model.Prompt{
			System:    rf.system + profile,
			Question:  question,
			Caller:    rf.caller,
			MaxTokens: tokens,
		})
		if err != nil {
			return written{}, attempt, fmt.Errorf("could not reach the model: %w", err)
		}

		out := splitHeader(raw, rf.describes)
		if rf.progress != nil {
			rf.progress(fmt.Sprintf("Checking the changes · Attempt %d of %d", attempt, buildAttempts))
		}
		problems := []string{incompleteDocument}
		if !incompleteHTML(strings.ToLower(out.HTML)) {
			problems = candidateProblems(out.HTML, rf.author, rf.describes)
		}
		if len(problems) == 0 {
			return out, attempt, nil
		}
		last = problems
		if slices.Contains(problems, incompleteDocument) {
			// Reuse the intact source. Appending another partial copy can crowd
			// the requested change out of the context on large games.
			tokens = min(tokens*2, maxBuildTokens)
			question = rf.first + "\nThe previous response ended early. Keep the code concise and return the complete app including closing script and HTML tags."
			continue
		}
		question = rf.again(problems) + "\n\nPrevious candidate document (repair this implementation):\n" + out.HTML
	}
	if rf.caller == "app-edit" {
		if slices.Contains(last, incompleteDocument) {
			return written{}, buildAttempts, fmt.Errorf("Micro couldn’t finish the full app in %d attempts. Your saved version is unchanged. Try asking for one smaller change.", buildAttempts)
		}
		return written{}, buildAttempts, fmt.Errorf("The edit failed checks after %d attempts. Your saved version is unchanged. %s", buildAttempts, strings.Join(last, "; "))
	}
	return written{}, buildAttempts, fmt.Errorf("three attempts, still: %s",
		strings.Join(last, "; "))
}

// writeApp asks for a document, checks it, and asks again with the problems.
func writeApp(description, authorID string) (written, error) {
	description = strings.TrimSpace(description)
	if description == "" {
		return written{}, fmt.Errorf("description is required")
	}
	if err := checkAppSafety(description); err != nil {
		return written{}, err
	}
	out, _, err := refinement{
		system:    buildSystem,
		caller:    "app-build",
		first:     "Build this app: " + description,
		describes: description,
		author:    authorID,
		// The correction, said as a list rather than as prose. The model is
		// being asked to fix a document it wrote, so it gets the description
		// again — a repair prompt without the original goal drifts towards
		// satisfying the complaints and away from the app.
		again: func(problems []string) string {
			return "Build this app: " + description +
				"\n\nYour previous attempt had these problems:\n- " +
				strings.Join(problems, "\n- ") +
				"\n\nReturn the whole corrected document, in the same format."
		},
	}.run()
	return out, err
}

// buildProblems is everything wrong with a candidate document, in the words the
// model will be given.
//
// Two sources, and they answer different questions. ScanApp is what an app may
// not contain; TestHTML is whether this one works, including running its mu.
// calls for real. Neither is new — see the package comment on why they were
// both sitting unused.
func buildProblems(html, authorID string) []string {
	if err := checkAppSafety(html); err != nil {
		return []string{err.Error()}
	}
	var out []string
	out = append(out, ScanApp(html)...)

	result := TestHTML(html, authorID)
	out = append(out, result.Issues...)
	for _, c := range result.APITests {
		switch {
		case c.Error != "":
			out = append(out, c.Call+" failed: "+c.Error)
		case c.Status >= 400:
			out = append(out, fmt.Sprintf("%s returned HTTP %d", c.Call, c.Status))
		}
	}
	if len(html) > MaxHTMLSize {
		out = append(out, "the document is over the 256KB limit — make it smaller")
	}
	return out
}

// splitHeader takes the metadata line off the front and returns the document.
//
// A comment rather than a JSON envelope with the HTML inside it. A whole
// document as a JSON string is a wall of escapes that models truncate and
// mangle, and a truncated envelope loses the app as well as the title. This
// way the worst case is a missing title, and there is a <title> to fall back
// on.
func splitHeader(raw, description string) written {
	body := stripBuildFences(strings.TrimSpace(raw))

	out := written{}
	if m := buildHeaderRe.FindStringSubmatch(body); m != nil {
		out.Title = strings.TrimSpace(jsonField(m[1], "title"))
		out.Emoji = strings.TrimSpace(jsonField(m[1], "emoji"))
		out.Tags = strings.TrimSpace(jsonField(m[1], "tags"))
		body = strings.TrimSpace(strings.Replace(body, m[0], "", 1))
	}
	out.HTML = body

	if out.Title == "" {
		if m := buildTitleRe.FindStringSubmatch(body); m != nil {
			out.Title = strings.TrimSpace(m[1])
		}
	}
	if out.Title == "" {
		out.Title = trimTitle(description)
	}
	if out.Emoji == "" {
		out.Emoji = "🔧"
	}
	return out
}

// jsonField pulls one string value out of the header object.
//
// By hand rather than through encoding/json, because a model that emits a
// trailing comma or a smart quote would otherwise cost the whole attempt over a
// title. The header is three known keys; the document is the part that matters.
func jsonField(obj, key string) string {
	m := regexp.MustCompile(`"` + key + `"\s*:\s*"([^"]*)"`).FindStringSubmatch(obj)
	if m == nil {
		return ""
	}
	return m[1]
}

// trimTitle makes a name out of a description when nothing better exists.
func trimTitle(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "App"
	}
	if i := strings.IndexAny(s, ".\n"); i > 0 {
		s = s[:i]
	}
	r := []rune(s)
	if len(r) > 40 {
		s = strings.TrimSpace(string(r[:40]))
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// stripBuildFences removes a markdown code fence around the whole answer.
func stripBuildFences(s string) string {
	if !strings.HasPrefix(s, "```") {
		return s
	}
	if i := strings.Index(s, "\n"); i >= 0 {
		s = s[i+1:]
	}
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "```"))
}

var (
	buildHeaderRe = regexp.MustCompile(`(?s)^<!--\s*mu\s*(\{.*?\})\s*-->`)
	buildTitleRe  = regexp.MustCompile(`(?is)<title>(.*?)</title>`)
)

// buildSystem is what the model is told. It carries the API surface, because
// an app that invents mu.calendar() is one TestHTML will reject and a fault the
// prompt could have prevented.
const buildSystem = flag.SafetyPolicy + "\n\n" + `Build a complete, private web application for the requested task. It opens in a dedicated responsive frame. Choose the layout and complexity the task requires. Keep utilities concise. Give games, editors and visual experiences the space and depth they need. Support distinct views in a single document when useful. Start with the primary activity.

Answer with the metadata line, then the document, and nothing else — no prose, no explanation, no markdown fences:

<!-- mu {"title":"Unit Converter","emoji":"📐","tags":"tools,convert"} -->
<!doctype html>
<html>...</html>

Before writing, identify the domain-specific behaviour implied by the request, the data it needs, and how the user completes the main action. Implement that behaviour; a generic checklist with a different title is not a substitute. Include sensible domain defaults where they are unambiguous. Do not add unrelated features.
Check your implementation against every requested behaviour before returning it: initial state, interaction, persistence, revisiting saved data, and narrow-screen layout. Never claim runtime verification you have not performed.

Rules for the document:
- Everything inline. No external scripts, stylesheets, fonts or images — they are blocked, and the app will simply fail.
- localStorage works and is per-user: it survives a reload and follows the person, not the browser. Use it the ordinary way.
- fetch works for this instance only: fetch('/api/v1/<service>/<method>') with query string or JSON body, and it returns JSON. Any other URL is refused.
- Supply your own complete inline CSS for the requested design, including responsive layout, accessible focus and touch controls. The SDK does not automatically style Studio apps. Only when the user requests Micro's shared theme, use <html data-mu-theme="calm"> and the mu-page, mu-panel, mu-stack, mu-row and mu-primary classes. Preserve an existing app's theme choice when editing.
- For video playback use mu.media.play(videoID, {audio:true}) for the runtime player; do not embed YouTube inside the app sandbox. mu.media.recent() asks permission to import this browser's recent videos/searches. Use /video/thumb?id=ID for thumbnails.
- No <script src="/apps/sdk.js">. The API below is injected for you.
- For learning activities, use mu.learning.mount(container, {retry, next, onHint}) once and mu.learning.set({level, instruction, hints:[{text,target}]}) for each question. These local controls read instructions aloud and show hints; target is an element ID in the app. Do not use generated speech for individual phonemes. No AI or private data access is granted.
- Plain JavaScript. No build step, no framework, no import from a CDN.
- Works on a phone first. It runs in a frame, so size to the width it is given.
- No document.cookie, no redirecting to another site, no eval of anything built from input.
- Style it yourself, simply and legibly. A system font stack, generous spacing, one accent colour.
- Handle the empty state: an app with nothing in it yet should say what to do.

Beyond those two there is a window.mu API, for the things the web has no name for. Use it only when the app needs it — a calculator needs none of this:

  mu.db.create(coll,data) / get(coll,id) / list(coll,{scope,where,sort,limit}) / update(coll,id,data) / del(coll,id)
  mu.user()                                      the signed-in user
  mu.pay.open(itemKey)                           hosted paid article, returns {text, receipt, preview}. Only on explicit user action. Render text with textContent. Never embed paid text in app source.
  mu.pay.open(itemKey, requestId)                repeatable action. Persist one unique ID per action and reuse for retries. Never charge on page load. Owner configures matching keys and prices in Publish → In-app pricing. Handle declines. No paid items in Kids apps.
  mu.ai(prompt)                                  a model call, returns text
  mu.agent(prompt)                               the agent, with tools, returns an answer
  mu.agent.stream(prompt, {context_id, onEvent})   streamed answer; resolves {answer, flow_id, thread}. Continue with thread as context_id. onEvent receives stream_token.text and progress; final response replaces deltas
  mu.web.wikipedia(query)                   anonymous English Wikipedia introductions; no account or credits
  mu.web.fetch(url,{method,headers,body})        fetch a page from the open web
  mu.service(name, method, args)                 call a registered service; returns its JSON response directly
  mu.services()                                  what services exist here

mu.api does not exist. Never invent SDK functions or response fields. A cached list is not a market-cap ranking, and fetching cached data does not make it live or offline. Preserve source timestamps and staleness.

Every one returns a Promise. localStorage and fetch, and everything above, only work while the app is open on this site — an app meant to work anywhere should hold its state in memory and do its own work.

Prefer doing the work in the page. Reach for mu.ai or mu.agent only when the app genuinely needs a model — a converter, a timer and a tracker do not.`
