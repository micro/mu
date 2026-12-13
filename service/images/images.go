// Package images is Mu's image service: on-demand text-to-image generation via
// Atlas Cloud (google/nano-banana-2-lite), plus a calming daily image generated
// once a day and shown on the home card. See dailyThemes for what it is a
// picture of — weather, water, sky, land, geometry, material.
package images

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/event"
	"mu/internal/model"
	"mu/internal/quota"
	"mu/internal/safety"
	"mu/internal/service"
	"mu/internal/settings"
	"mu/internal/userdb"
)

const (
	ns         = "images"    // userdb namespace for per-user generations
	collection = "generated" // per-user collection
	dailyKey   = "images/daily.json"
)

// Daily is the once-a-day ambient image shown on the home card and /images.
type Daily struct {
	URL    string `json:"url"`
	Prompt string `json:"prompt"`
	Theme  string `json:"theme"`
	Date   string `json:"date"` // YYYY-MM-DD (site timezone)
	// File is the local storage key for the downloaded image, empty if the
	// download failed and we are still relying on the provider URL.
	File string `json:"file,omitempty"`
}

var (
	dailyMu sync.RWMutex
	daily   Daily
)

// dailyThemes rotate day to day — always calm, never ragebait.
//
// There were five and they were the same picture: a serene landscape at soft
// light, in five locations. Rotating them changed the subject and not the
// image, and with five in the list the same one came round every five days, so
// somebody who opens the home page most mornings saw it repeat within a week.
//
// The families below are meant to differ from each other rather than within
// themselves. Light and weather, water, sky, land — those are the original
// idea, done properly. Then the ones that are not photographs at all: geometry,
// pattern and material, which are calm for a different reason. A Voronoi field
// and a beach at dawn have nothing in common except that neither is asking you
// for anything, and that is the actual brief.
//
// Two rules hold across all of them. Calm, because this sits on the home screen
// and nobody needs a jolt with their coffee. And "no text", because a model
// asked for a spiral or a contour map will letter it — axis labels, a caption,
// a signature — and a picture with words in it is a picture that says something
// nobody wrote.
var dailyThemes = []struct {
	name, prompt string
}{
	// Light and weather. What the sky is doing, which is the oldest reason to
	// look out of a window.
	{"sunshine", "Warm sunshine falling across an open meadow, long grass, clear air, deep blue above. Bright, joyful, unhurried, high detail, no text."},
	{"dawn", "First light over low hills, cool blue giving way to warm gold, mist in the hollows. Quiet, expectant, cinematic, high detail, no text."},
	{"dusk", "The last of the light after sunset, deep violet sky, a thin band of amber on the horizon. Still, spacious, cinematic, high detail, no text."},
	{"rain", "Soft rain on a still surface, concentric rings spreading and overlapping, muted greens and greys. Calm, close, high detail, no text."},
	{"snow", "Fresh snow over open ground under a pale sky, blue shadows, every edge softened. Silent, weightless, high detail, no text."},
	{"fog", "Thick fog thinning at the edges, shapes suggested rather than shown, almost monochrome. Hushed, minimal, high detail, no text."},

	// Water, in its several moods, all of them slow.
	{"beach", "An empty beach at low tide, wet sand holding the sky, gentle surf, pale warm light. Open, restful, cinematic, high detail, no text."},
	{"ocean", "A tranquil ocean horizon at dawn, gentle waves, soft pastel sky. Serene, cinematic, high detail, no text."},
	{"lake", "A still mountain lake at first light, a perfect reflection, faint mist on the water. Mirror-calm, high detail, no text."},
	{"tide pools", "Shallow tide pools between dark rocks, clear water, anemones and weed, low sun. Intricate, quiet, high detail, no text."},

	// Sky and space. Far away and indifferent, which is restful.
	{"stars", "A dense field of stars over a dark horizon, the Milky Way arching across, no light pollution. Vast, still, high detail, no text."},
	{"space", "A quiet, awe-inspiring view of deep space — a nebula and distant galaxies in soft colour. Calm, contemplative, high detail, no text."},
	{"aurora", "Green and violet aurora drifting over a snowbound landscape, reflected in ice. Slow, luminous, high detail, no text."},
	{"moon", "A full moon low over calm water, its light laid across the surface in a long path. Cool, spare, high detail, no text."},
	{"clouds", "Towering cumulus in late afternoon light, seen from above, gold on white. Immense, gentle, high detail, no text."},

	// Land. Somewhere to be, with nobody in it.
	{"nature", "A serene natural landscape at golden hour — misty mountains, still water, soft light. Peaceful, cinematic, high detail, no text."},
	{"forest", "Sunlight filtering through a quiet forest, moss and ferns, soft focus. Peaceful, immersive, high detail, no text."},
	{"desert", "Wind-carved dunes at low sun, long shadows, one clean curve after another. Minimal, warm, high detail, no text."},
	{"mountains", "A range of peaks above the cloud line, cold blue distance, snow catching the light. Remote, still, high detail, no text."},
	{"mindful", "A minimal, mindful scene evoking calm — a single tree, gentle fog, muted tones, negative space. Meditative, high detail, no text."},

	// Geometry. Not photographs of anything: the pleasure is the rule being
	// followed, which is a different kind of quiet.
	{"fractals", "A fractal in soft natural colour, self-similar detail receding inward, organic rather than neon. Intricate, hypnotic, high detail, no text, no labels, no numbers."},
	{"spirals", "Nested logarithmic spirals in fine lines, the golden ratio made visible, muted ink on warm paper. Precise, meditative, high detail, no text, no labels, no numbers."},
	{"waves", "Interference patterns from two wave sources, smooth bands crossing and cancelling, soft gradients. Rhythmic, calm, high detail, no text, no labels, no numbers."},
	{"contours", "A topographic contour field in fine concentric lines, elevation implied by spacing alone, two muted colours. Quiet, exact, high detail, no text, no labels, no numbers."},
	{"tessellation", "A tessellation of interlocking shapes drifting slowly out of true, muted earth tones. Ordered, absorbing, high detail, no text, no labels, no numbers."},
	{"voronoi", "A Voronoi field of irregular cells, thin borders, gently varied fill, like dried mud or a leaf. Natural, orderly, quiet, high detail, no text, no labels, no numbers."},
	{"flow", "A flow field of thousands of fine curved lines following an invisible current, single hue on off-white. Smooth, absorbing, calm, high detail, no text, no labels, no numbers."},

	// Material. Close up, where the pattern is something real doing what it
	// does on its own.
	{"ink", "A drop of ink blooming in still water, filaments unfurling, dark against pale. Slow, organic, high detail, no text."},
	{"marble", "Veined marble in cool greys and one thread of gold, polished, lit softly from one side. Rich, still, high detail, no text."},
	{"glass", "Light refracting through thick textured glass, soft caustics thrown on a plain surface. Luminous, quiet, high detail, no text."},
	{"textile", "Handwoven cloth in undyed fibres, the weave visible, raking light across the texture. Warm, tactile, high detail, no text."},
}

// Load restores the image library and starts the shared daily image schedule.
func Load() {
	if err := service.Register(Spec); err != nil {
		app.Log("images", "service register failed: %v", err)
	}
	loadArchive()
	var d Daily
	if err := data.LoadJSON(dailyKey, &d); err == nil && d.URL != "" {
		dailyMu.Lock()
		daily = d
		dailyMu.Unlock()
		// The archive is newer than the daily record, so an instance upgrading
		// from before it existed has a current image that was never archived.
		// Pull it in, and fetch its bytes if the provider URL still resolves.
	}
	go func() {
		backfill(d)
		dailyLoop()
	}()
}

// imageLocation uses an explicit IANA timezone even in minimal containers.
// UTC is the default for the shared site image, independent of reader timezones.
func imageLocation() *time.Location {
	zone := strings.TrimSpace(settings.Get("TZ"))
	if zone != "" && zone != "Local" {
		if loc, err := time.LoadLocation(zone); err == nil {
			return loc
		}
	}
	return time.UTC
}

// today returns the current site-local date as YYYY-MM-DD.
func today() string { return time.Now().In(imageLocation()).Format("2006-01-02") }

// themeStride is how far along the list one day moves.
//
// Not one. The themes are grouped into families so the list can be read and
// added to, and stepping one at a time means six weather days in a row and then
// four of water — a bigger list that is less varied day to day than the small
// one it replaced. Striding jumps families, and any stride coprime with the
// length visits every theme exactly once before repeating any.
//
// TestEveryThemeComesRound holds that, which is the part that breaks silently:
// a stride sharing a factor with the length quietly reduces the rotation to a
// handful of themes and everything still runs.
const themeStride = 7

// themeFor is which theme a day of the year gets.
func themeFor(day int) struct{ name, prompt string } {
	return dailyThemes[(day*themeStride)%len(dailyThemes)]
}

// aiReady reports whether an AI provider (and thus image generation) is usable.
func aiReady() bool { return model.Configured() }

// getDaily returns a copy of the current daily image.
func getDaily() Daily {
	dailyMu.RLock()
	defer dailyMu.RUnlock()
	return daily
}

// Generate creates an image for a user, charging the image-generation credit
// cost to their wallet, and stores it in their gallery. Returns the image URL.
// Charging lives here so every path (web form, MCP/REST tool) bills once.
func Generate(owner, prompt string) (string, error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return "", fmt.Errorf("prompt is required")
	}
	if owner == "" {
		return "", fmt.Errorf("sign in to generate images")
	}
	// What this instance will not make, whoever asks. Before the quota check
	// and before the model, so a refused request costs nobody anything and
	// leaves no half-charge to explain.
	if reason, refused := safety.Refused(prompt); refused {
		app.Log("images", "refused a generation for %s", owner)
		return "", fmt.Errorf("%s", reason)
	}

	url, err := model.GenerateImage(prompt)
	if err != nil {
		return "", err
	}

	rec, err := userdb.Create(ns, owner, collection, map[string]interface{}{
		"prompt": prompt,
		"url":    url,
	}, false)
	if err != nil {
		// The image exists and was paid for; a storage hiccup shouldn't fail
		// the call — just log and return the provider's URL.
		app.Log("images", "failed to save generation for %s: %v", owner, err)
		return url, nil
	}

	// Take our own copy of the bytes, exactly as the daily image does. Someone
	// who has paid 15 credits owns a picture, not a link to somebody's CDN: the
	// provider URL expires, and until it does it is a cross-origin embed that
	// any content blocker, hotlink rule or resource policy can refuse — which
	// renders as a broken image on a page that has just charged for it.
	if key := storeImage(url, genPrefix(rec.ID)); key != "" {
		rec.Data["file"] = key
		if _, err := userdb.Update(ns, owner, collection, rec.ID, rec.Data, rec.Public); err != nil {
			app.Log("images", "failed to record stored image for %s: %v", owner, err)
		}
	}

	// Theirs, so the timeline shows it to them and to nobody else. The prompt
	// is the only description there is and people put private things in it.
	event.Announce("images", "Generated an image: "+prompt, DisplayURL(rec.ID), owner)

	return DisplayURL(rec.ID), nil
}

// DisplayURL is where an image is rendered from: this instance, always. The
// handler behind it serves our stored copy, or fetches it on first sight for an
// image generated before they were stored.
func DisplayURL(id string) string { return "/images/file/" + id }

// AbsoluteURL is DisplayURL with this instance's public origin in front, for
// callers outside a browser on this site: an agent handed "/images/file/abc"
// has nowhere to send it.
func AbsoluteURL(id string) string {
	if base := app.PublicURL(); base != "" {
		return base + DisplayURL(id)
	}
	if d := strings.TrimSpace(settings.Get("MU_DOMAIN")); d != "" && d != "localhost" {
		return "https://" + d + DisplayURL(id)
	}
	return DisplayURL(id)
}

// hasImage reports whether a record has an image to show — our own copy, or a
// provider URL the handler can still fall back to.
func hasImage(rec userdb.Record) bool {
	if file, _ := rec.Data["file"].(string); file != "" {
		return true
	}
	url, _ := rec.Data["url"].(string)
	return url != ""
}

// gallery returns a user's recent generations, newest first.
func gallery(owner string) []userdb.Record {
	if owner == "" {
		return nil
	}
	recs, err := userdb.List(ns, owner, collection, "mine", nil, "", "desc", 24)
	if err != nil {
		return nil
	}
	return recs
}

// Search finds generated images by prompt text. With an empty caller it
// searches only the public stock pool; with a caller it searches that user's
// own images plus everyone's public ones. An empty query lists recent images.
func Search(caller, query string) []userdb.Record {
	query = strings.TrimSpace(query)
	var where map[string]interface{}
	if query != "" {
		where = map[string]interface{}{"prompt": map[string]interface{}{"contains": query}}
	}
	scope := "all"
	if caller == "" {
		scope = "public"
	}
	recs, err := userdb.List(ns, caller, collection, scope, where, "", "desc", 48)
	if err != nil {
		return nil
	}
	return recs
}

// SetPublic shares one of the caller's images into the stock pool (or pulls it
// back private). Owner-only, enforced by userdb.
func SetPublic(owner, id string, public bool) error {
	rec, err := userdb.Get(ns, owner, collection, id)
	if err != nil {
		return err
	}
	_, err = userdb.Update(ns, owner, collection, id, rec.Data, public)
	return err
}

// CardHTML renders the home card: today's ambient image with its theme.
// FeedImage returns the cached daily preview without starting generation.
func FeedImage() (src, theme string, ok bool) {
	d := getDaily()
	if d.URL == "" {
		return "", "", false
	}
	return d.previewURL(), strings.Title(d.Theme), true
}

func CardHTML() string {
	src, theme, ok := FeedImage()
	if !ok {
		return ""
	}
	theme = html.EscapeString(theme)
	return `<a href="/images" class="no-underline inherit-color"><img src="` + html.EscapeString(src) + `" decoding="async" alt="Daily ` + theme + ` image" class="w-full rounded-lg d-block" loading="lazy">
<p class="text-sm text-muted mt-2 m-0">Daily image · ` + theme + `</p></a>`
}

// Today is the day's image, for a page that wants to show it without knowing
// how one is made.
//
// Three plain values rather than the Daily record, because a caller outside
// this package wants a picture and a word for it, and the record carries a
// prompt, a storage key and the provider URL the local copy replaced.
// displayURL is the one that has already decided which of the two to serve.
//
// False when there is none — a new instance, or a day the generator has not run
// for. A caller renders nothing then, the same as CardHTML does.
func Today() (url, theme string, ok bool) {
	d := getDaily()
	if d.URL == "" {
		return "", "", false
	}
	return d.displayURL(), d.Theme, true
}

// Handler serves /images: GET renders the page (or JSON), POST generates.
func Handler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Query().Get("search") == "1" {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		handleHTML(w, r)
		return
	}
	if r.Method == http.MethodPost && r.URL.Query().Get("upload") == "1" {
		uploadHandler(w, r)
		return
	}
	if r.Method == http.MethodPost && r.URL.Query().Get("web") == "1" {
		webSearchPage(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		if app.WantsJSON(r) {
			handleJSON(w, r)
			return
		}
		handleHTML(w, r)
	case http.MethodPost:
		handlePost(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func handleJSON(w http.ResponseWriter, r *http.Request) {
	_, acc := auth.TrySession(r)
	caller := ""
	if acc != nil {
		caller = acc.ID
	}
	// Search mode: /images?q=... searches own + public (or public-only for guests).
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		app.RespondJSON(w, map[string]interface{}{"query": q, "results": Search(caller, q)})
		return
	}
	out := map[string]interface{}{
		"daily":   getDaily(),
		"archive": Archive(60),
		"stock":   Search("", ""),
	}
	if acc != nil {
		out["images"] = gallery(acc.ID)
	}
	app.RespondJSON(w, out)
}

// handlePost handles POST /images: {"prompt":"..."} generates a new image;
// {"id":"...","public":true} shares/unshares an existing one to the stock pool.
func handlePost(w http.ResponseWriter, r *http.Request) {
	_, acc := auth.TrySession(r)
	if acc == nil {
		w.WriteHeader(http.StatusUnauthorized)
		app.RespondJSON(w, map[string]string{"error": "Sign in to generate images."})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if !auth.StrictCSRF(r) {
		app.RespondError(w, http.StatusForbidden, "Invalid CSRF token")
		return
	}
	var req struct {
		Action string `json:"action"`
		Prompt string `json:"prompt"`
		ID     string `json:"id"`
		Public bool   `json:"public"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		app.RespondError(w, http.StatusBadRequest, "Invalid image request")
		return
	}
	if req.Action == "delete" {
		var rsp DeleteResponse
		err := (Server{}).Delete(service.WithAccount(r.Context(), acc.ID), &GetRequest{ID: req.ID}, &rsp)
		if err != nil {
			if errors.Is(err, userdb.ErrNotFound) || errors.Is(err, userdb.ErrForbidden) {
				app.RespondError(w, http.StatusNotFound, "Image not found")
			} else {
				app.Log("images", "deleting image: %v", err)
				app.RespondError(w, http.StatusInternalServerError, "Could not completely delete the image. Please try again.")
			}
			return
		}
		app.RespondJSON(w, rsp)
		return
	}
	if req.Action != "" {
		app.RespondError(w, http.StatusBadRequest, "Unknown image action")
		return
	}

	// Publish toggle.
	if strings.TrimSpace(req.ID) != "" {
		if err := SetPublic(acc.ID, req.ID, req.Public); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			app.RespondJSON(w, map[string]string{"error": err.Error()})
			return
		}
		app.RespondJSON(w, map[string]interface{}{"id": req.ID, "public": req.Public})
		return
	}

	settle, err := quota.Reserve(acc.ID, quota.OpImageGenerate)
	if err != nil {
		app.RespondError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	completed := false
	defer func() {
		if err := settle(completed); err != nil {
			app.Log("images", "settling generation: %v", err)
		}
	}()
	url, err := Generate(acc.ID, req.Prompt)
	if err != nil {
		w.WriteHeader(http.StatusPaymentRequired)
		app.RespondJSON(w, map[string]string{"error": err.Error()})
		return
	}
	completed = true

	// id lets the page show the new image with its share button without
	// reloading — the reload is what used to throw the result away.
	app.RespondJSON(w, map[string]string{
		"url":    url,
		"id":     strings.TrimPrefix(url, "/images/file/"),
		"prompt": strings.TrimSpace(req.Prompt),
	})
}

// imageGrid renders a responsive grid of image records (link to full image,
// prompt as the hover title). Used for search results and the stock pool.
func imageGrid(recs []userdb.Record) string {
	var b strings.Builder
	b.WriteString(`<div class="thumb-grid">`)
	for _, rec := range recs {
		prompt, _ := rec.Data["prompt"].(string)
		if !hasImage(rec) {
			continue
		}
		url := DisplayURL(rec.ID)
		b.WriteString(`<a href="` + html.EscapeString(url) + `" target="_blank" title="` + html.EscapeString(prompt) + `"><img src="` + html.EscapeString(url+"?size=thumb") + `" decoding="async" alt="` + html.EscapeString(prompt) + `" class="w-full rounded-lg d-block" loading="lazy"><span class="text-sm d-block mt-2">` + html.EscapeString(prompt) + `</span></a>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

func handleHTML(w http.ResponseWriter, r *http.Request) {
	_, acc := auth.TrySession(r)
	caller := ""
	if acc != nil {
		caller = acc.ID
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if r.Method == http.MethodPost {
		q = strings.TrimSpace(r.PostFormValue("q"))
	}

	var b strings.Builder

	auth.SetCSRFCookie(w, r)
	if r.Method == http.MethodGet && (r.URL.Query().Get("import") == "1" || r.URL.Query().Get("generate") == "1") {
		if acc == nil {
			app.RedirectToLogin(w, r)
			return
		}
		title, form := "Import image", uploadForm(r)
		if r.URL.Query().Get("generate") == "1" {
			title = "Generate image"
			form = `<form class="form record-editor" data-image-generate><label for="img-prompt">Describe the image</label><div class="composer"><textarea id="img-prompt" name="prompt" rows="3" required placeholder="A cat astronaut drifting past Saturn, watercolour"></textarea><button id="img-go" type="submit">Generate</button></div><span id="img-status" class="text-sm text-muted" role="status"></span><div id="img-result" aria-live="polite"></div></form>`
		}
		app.Respond(w, r, app.Response{Title: title, HTML: app.EditorPage("/images", "All images", form)})
		return
	}
	search := `<form id="image-search" method="POST" action="/images?search=1" class="search-bar">` + app.CSRFField(auth.CSRFToken(r)) + `<input name="q" aria-label="Search images" value="` + html.EscapeString(q) + `" placeholder="Search images"><button type="submit">Search</button>`
	if caller != "" {
		search += `<button type="submit" formaction="/images?web=1">Search web</button>`
	}
	search += `</form>`
	b.WriteString(app.CollectionControls(search, app.ActionLink("/images?import=1", "Import")+app.ActionLink("/images?generate=1", "Generate"), ""))

	// Search results.
	if q != "" {
		res := Search(caller, q)
		b.WriteString(`<div class="page-section"><h3>Results for &ldquo;` + html.EscapeString(q) + `&rdquo;</h3>`)
		if len(res) == 0 {
			b.WriteString(`<p class="text-muted text-base">No matching images.</p>`)
		} else {
			b.WriteString(imageGrid(res))
		}
		b.WriteString(`</div>`)
		b.WriteString(`<p class="m-0 mb-3"><a href="/images">All images</a></p>`)
	}

	// Daily image hero.
	d := getDaily()
	b.WriteString(`<div class="page-section">`)
	b.WriteString(`<h3>Image of the day</h3>`)
	if d.URL != "" {
		b.WriteString(`<img src="` + html.EscapeString(d.previewURL()) + `" decoding="async" alt="Daily image" class="media-preview">`)
		b.WriteString(`<p class="card-meta text-muted text-sm">` + html.EscapeString(strings.Title(d.Theme)) + ` · generated ` + html.EscapeString(d.Date) + `</p>`)
	} else {
		b.WriteString(`<p class="text-muted">Today's image is being generated — check back shortly.</p>`)
	}
	b.WriteString(`</div>`)

	// Past dailies — the archive, newest first, today's excluded since it is
	// already the hero above.
	if past := pastDailies(d.Date, 60); len(past) > 0 {
		b.WriteString(`<div class="page-section">`)
		b.WriteString(`<h3>Past dailies</h3>`)
		b.WriteString(`<div class="thumb-grid">`)
		for _, e := range past {
			title := strings.Title(e.Theme) + " · " + e.Date
			b.WriteString(`<a href="` + html.EscapeString(e.displayURL()) + `" target="_blank" title="` + html.EscapeString(title) + `">`)
			b.WriteString(`<img src="` + html.EscapeString(e.previewURL()) + `" decoding="async" alt="Daily image for ` + html.EscapeString(e.Date) + `" class="w-full rounded-lg d-block" loading="lazy">`)
			b.WriteString(`<span class="d-block text-xs text-muted mt-1">` + html.EscapeString(e.Date) + `</span></a>`)
		}
		b.WriteString(`</div></div>`)
	}

	// Your images — owner controls stay beneath the image.
	if acc != nil {
		recs := gallery(acc.ID)
		b.WriteString(`<div class="page-section">`)
		b.WriteString(`<h3>Your images</h3>`)
		b.WriteString(`<p class="card-desc">Share an image to the public stock pool so others (and their agents) can find and reuse it.</p>`)
		b.WriteString(`<div id="img-gallery" class="thumb-grid wide">`)
		if len(recs) == 0 {
			b.WriteString(`<p class="text-muted text-base span-all" id="img-empty">Nothing yet — import an image or generate your first one.</p>`)
		}
		for _, rec := range recs {
			prompt, _ := rec.Data["prompt"].(string)
			if !hasImage(rec) {
				continue
			}
			url := DisplayURL(rec.ID)
			label, next := "Share", "true"
			if rec.Public {
				label, next = "Shared ✓", "false"
			}
			b.WriteString(`<div class="relative">`)
			b.WriteString(`<a href="` + html.EscapeString(url) + `" target="_blank" title="` + html.EscapeString(prompt) + `"><img src="` + html.EscapeString(url+"?size=thumb") + `" decoding="async" alt="` + html.EscapeString(prompt) + `" class="w-full rounded-lg d-block" loading="lazy"><span class="text-sm d-block mt-2">` + html.EscapeString(prompt) + `</span></a>`)
			b.WriteString(`<div class="form-actions"><button type="button" data-id="` + html.EscapeString(rec.ID) + `" data-next="` + next + `" data-image-share class="mini-btn">` + label + `</button><button type="button" data-image-delete data-id="` + html.EscapeString(rec.ID) + `" class="mini-btn btn-danger">Delete</button></div><p data-image-status role="status" class="text-sm text-muted"></p>`)
			b.WriteString(`</div>`)
		}
		b.WriteString(`</div></div>`)
	}

	// Community stock — public images anyone can reuse.
	stock := Search("", "")
	if len(stock) > 0 {
		b.WriteString(`<div class="page-section">`)
		b.WriteString(`<h3>Community stock</h3>`)
		b.WriteString(imageGrid(stock))
		b.WriteString(`</div>`)
	}

	app.Respond(w, r, app.Response{
		Title:       "Images",
		Description: "Generate images, search your library, and browse community stock",
		HTML:        b.String(),
	})
}

// DeleteAll removes everything images holds for an owner.
//
// Called when the account is deleted (internal/server/hooks.go). Without it
// the records outlived the account that made them: there was no way to ask
// this store for everything one owner had, so the deletion hooks had nothing
// to call and somebody's generated images was simply left behind.
func DeleteAll(owner string) {
	if owner == "" {
		return
	}
	if n, err := userdb.DeleteOwner(ns, owner); err != nil {
		app.Log("images", "deleting %s's records: %v", owner, err)
	} else if n > 0 {
		app.Log("images", "deleted %d records for %s", n, owner)
	}
}

// imageTime uses civil time so daylight-saving changes keep the six o'clock job.
func imageTime(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day(), 6, 0, 0, 0, now.Location())
}

func imageDue(now time.Time, d Daily) bool {
	return !now.Before(imageTime(now)) && (d.Date != now.Format("2006-01-02") || d.URL == "")
}
