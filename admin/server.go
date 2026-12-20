package admin

// What this process is doing and what it is sitting on.
//
// It used to also deploy: Update ran `git pull` and `go install` and
// `systemctl restart mu`, Restart ran the last of those, Generate Digest
// kicked a background job, and a fourth button offered to delete files the
// SQLite migration had superseded.
//
// All four are gone. The three deploy actions are a shell command each, on a
// box whose owner has a shell — and having them here meant a web request could
// pull whatever was on main and restart the server, which is a deploy pipeline
// with a single admin cookie in front of it. The digest generates on its own
// schedule and did not need a fifth way to start it. The migration sweep now
// happens at boot in internal/data, because "superseded stores" is a sentence
// about our storage layer and the person reading it only runs the thing.

import (
	"fmt"
	"html"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
)

// ServerHandler shows the server page. It was UpdateHandler, which named the
// button that used to be on it — the one that ran git pull and restarted the
// process from a web request.
func ServerHandler(w http.ResponseWriter, r *http.Request) {
	_, _, err := auth.RequireAdmin(r)
	if err != nil {
		app.Forbidden(w, r, "Admin access required")
		return
	}

	content, pending := serverSnapshot()
	if r.URL.Query().Get("view") == "snapshot" {
		app.RespondJSON(w, map[string]any{"html": content, "pending": pending})
		return
	}
	content = fmt.Sprintf(`<div data-server-snapshot data-pending="%t">%s</div>`, pending, content)

	app.Respond(w, r, app.Response{Title: "Server", Description: "What this process is doing and what it is sitting on", HTML: content})
}

// One bounded snapshot avoids repeating filesystem scans for every page visit.
var serverView struct {
	sync.Mutex
	refreshing bool
	html       string
	expires    time.Time
}

func serverSnapshot() (string, bool) {
	serverView.Lock()
	defer serverView.Unlock()
	if time.Now().Before(serverView.expires) && serverView.html != "" {
		return serverView.html, false
	}
	if !serverView.refreshing {
		serverView.refreshing = true
		go func() {
			content := `<p class="text-sm text-muted">Snapshot refreshed every minute. Listener and DNS checks describe this configuration; they do not prove public TLS reachability, delivery acceptance or inbox placement.</p>` + app.RenderSettledInternalStatusHTML() + startupTable() + storesTable()
			serverView.Lock()
			serverView.html = content
			serverView.expires = time.Now().Add(time.Minute)
			serverView.refreshing = false
			serverView.Unlock()
		}()
	}
	if serverView.html != "" {
		return serverView.html, true
	}
	return `<p role="status">Loading server snapshot…</p>` + startupTable(), true
}

// storesShown is how much of the data directory the table lists. The question
// it answers is "has anything got big", and the answer is at the top.
const storesShown = 12

// storesTable is what is on disk, largest first.
//
// Every store is a whole-file blob rewritten in one go, so a file that has
// quietly become the largest thing in the directory is a page or a background
// loop paying for its whole size on every write. Nothing said so anywhere, and
// the only way to find out was to go and look with ls on the box.
func storesTable() string {
	stores := data.Stores()
	if len(stores) == 0 {
		return ""
	}

	var total int64
	for _, s := range stores {
		total += s.Size
	}
	if len(stores) > storesShown {
		stores = stores[:storesShown]
	}

	// Which files the live backend does not write, so a large one can be read
	// as an archive rather than as a cost. Two index implementations leave two
	// files, and from outside a hot index and a dead one look the same.
	stale := map[string]bool{}
	for _, name := range data.Stale() {
		stale[name] = true
	}

	var b strings.Builder
	b.WriteString(`<section class="page-section"><h3>Stores</h3><table class="data-table"><thead><tr><th>Store</th><th class="cell-right">Size</th></tr></thead><tbody>`)
	for _, s := range stores {
		where := html.EscapeString(s.Name)
		if s.Files > 1 {
			where += fmt.Sprintf(` <span class="text-muted text-sm">%d files</span>`, s.Files)
		}
		if stale[strings.TrimSuffix(s.Name, "/")] {
			where += ` <span class="text-muted text-sm">not written</span>`
		}
		b.WriteString(fmt.Sprintf(`<tr><td>%s</td><td class="cell-right">%s</td></tr>`, where, app.Bytes(s.Size)))
	}
	b.WriteString(`</tbody></table>`)
	b.WriteString(fmt.Sprintf(`<p class="text-muted text-sm">%s in the data directory. `+
		`Each of these is rewritten whole when it changes, except where marked. `+
		`Search index: %s.</p>`, app.Bytes(total), html.EscapeString(data.SearchBackend())))
	b.WriteString(`</section>`)
	return b.String()
}

// Keep these on the authenticated server page: component names are internal.
func startupTable() string {
	steps, total := app.StartupTimings()
	if len(steps) == 0 {
		return `<section class="page-section"><h3>Startup</h3><p>No startup timings recorded for this process.</p></section>`
	}
	sort.SliceStable(steps, func(i, j int) bool { return steps[i].Duration > steps[j].Duration })
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<section class="page-section"><h3>Startup</h3><p>Initialization: <strong>%s</strong>. Recorded once at startup, not on page visits. Slowest steps first. Nested steps such as blog.renderCache are included in their parent loader, not additional time.</p><table class="data-table"><thead><tr><th>Component</th><th class="cell-right">Time</th></tr></thead><tbody>`, total.Round(time.Millisecond)))
	for _, step := range steps {
		b.WriteString(fmt.Sprintf(`<tr><td>%s</td><td class="cell-right">%.1f ms</td></tr>`, html.EscapeString(step.Component), float64(step.Duration)/float64(time.Millisecond)))
	}
	b.WriteString(`</tbody></table><p class="text-muted text-sm">Loader start and completion events are also recorded in the server log.</p></section>`)
	return b.String()
}
