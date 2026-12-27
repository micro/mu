package apps

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/google/uuid"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
)

// Only the host can confirm a payment. Never add item to the generic SDK proxy.
var ChargeItem func(buyer, author, slug, id, item, request string, price int, confirm bool) (bool, error)

type paidItem struct {
	Title, Content, Revision string
	Price                    int
	Repeat, Paused           bool
}

var itemKey = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,63}$")
var itemMu sync.Mutex

// Store paid text outside the app document, versions, fork and public APIs.
func itemFile(a *App) string {
	return fmt.Sprintf("app-items-%x.json", sha256.Sum256([]byte(a.AuthorID+"\x00"+a.ID)))
}
func loadItems(a *App) (map[string]paidItem, error) {
	items := make(map[string]paidItem)
	err := data.LoadJSON(itemFile(a), &items)
	if errors.Is(err, os.ErrNotExist) {
		return items, nil
	}
	return items, err
}
func originalApp(a *App) bool {
	return a != nil && !a.IsKids() && a.ID != "" && !a.Official && a.Installation == nil && a.ForkedFrom == ""
}

func itemEditor(w http.ResponseWriter, r *http.Request, slug string) {
	w.Header().Set("Cache-Control", "private, no-store")
	_, u, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	if r.Method != "POST" && r.Method != "GET" {
		app.MethodNotAllowed(w, r)
		return
	}
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
		if r.ParseForm() != nil || !auth.StrictCSRF(r) {
			app.RespondError(w, 403, "Reload and try again")
			return
		}
	}
	mutex.RLock()
	p := apps[slug]
	if !originalApp(p) || p.AuthorID != u.ID {
		mutex.RUnlock()
		http.NotFound(w, r)
		return
	}
	a := *p
	mutex.RUnlock()
	base := "/apps/" + slug
	if r.Method == "POST" {
		itemMu.Lock()
		defer itemMu.Unlock()
	}
	items, err := loadItems(&a)
	if err != nil {
		app.RespondError(w, 503, "Items unavailable")
		return
	}
	if r.Method == "POST" {
		key := r.PostFormValue("key")
		old, exists := items[key]
		if r.PostFormValue("id") != a.ID || old.Revision != r.PostFormValue("revision") {
			app.RespondError(w, 409, "This item changed. Reopen it before editing.")
			return
		}
		price, e := strconv.Atoi(r.PostFormValue("price"))
		mode := r.PostFormValue("mode")
		it := paidItem{Title: strings.TrimSpace(r.PostFormValue("title")), Content: strings.TrimSpace(r.PostFormValue("content")), Repeat: mode == "request", Paused: r.PostFormValue("paused") == "on", Price: price, Revision: uuid.NewString()}
		if !itemKey.MatchString(key) || it.Title == "" || len(it.Title) > 160 || strings.ContainsAny(it.Title, "\r\n") || len(it.Content) > 64000 || e != nil || price < 1 || price > 1000 || (mode != "once" && mode != "request") || (!it.Repeat && it.Content == "") {
			app.RespondError(w, 400, "Check the key, title and price. One-time pages need text (up to 64 KB).")
			return
		}
		if exists && it.Repeat != old.Repeat {
			app.RespondError(w, 400, "Use a new key to change how often readers pay.")
			return
		}
		if !exists && len(items) >= 100 {
			app.RespondError(w, 400, "This app already has 100 items.")
			return
		}
		items[key] = it
		if data.SaveJSON(itemFile(&a), items) != nil {
			app.RespondError(w, 503, "Item could not be saved")
			return
		}
		indexItems(&a, items)
		http.Redirect(w, r, base+"/items?key="+key, 303)
		return
	}
	auth.SetCSRFCookie(w, r)
	key := r.URL.Query().Get("key")
	it, editing := items[key]
	var b strings.Builder
	b.WriteString(`<section class="record-card"><h2>Paid items</h2><p>Keep the app free to open. Charge once for each article or page, or per request for a repeatable action. You receive the full amount in Micro credits. Credits cannot be withdrawn.</p>`)
	if !a.Public || a.paid() {
		b.WriteString(`<p>Only you can preview items until you choose Public and Free to open in Publish.</p>`)
	}
	keys := make([]string, 0, len(items))
	for k := range items {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := items[k]
		label := "once"
		if v.Repeat {
			label = "per request"
		}
		if v.Paused {
			label += " · paused"
		}
		fmt.Fprintf(&b, `<p><a href="%s/items?key=%s">%s</a> · %d credits %s</p>`, base, k, html.EscapeString(v.Title), v.Price, label)
	}
	if editing {
		b.WriteString(`<a href="` + base + `/items">Add another item</a>`)
	} else {
		key = ""
		it.Price = 5
		it.Repeat = r.URL.Query().Get("mode") == "request"
	}
	b.WriteString(`<form method="post" class="form record-editor">` + app.CSRFField(auth.CSRFToken(r)))
	example, exampleKey := "A walk by the river", "river"
	if it.Repeat {
		example, exampleKey = "Generate a report", "report"
	}
	fmt.Fprintf(&b, `<input type="hidden" name="id" value="%s"><input type="hidden" name="revision" value="%s"><label>Title<input required name="title" value="%s" placeholder="%s"></label><label>Item key<input required pattern="[a-z0-9][a-z0-9_\-]{0,63}" name="key" placeholder="%s" value="%s" %s></label>`, html.EscapeString(a.ID), it.Revision, html.EscapeString(it.Title), example, exampleKey, key, attrIf(editing, "readonly"))
	if editing {
		mode := "once"
		if it.Repeat {
			mode = "request"
		}
		b.WriteString(`<input type="hidden" name="mode" value="` + mode + `">`)
	} else {
		b.WriteString(`<label>When to charge<select name="mode"><option value="once">Once per reader (article or page)</option><option value="request"` + attrIf(it.Repeat, " selected") + `>Per request (action)</option></select></label>`)
	}
	fmt.Fprintf(&b, `<label>Micro credits<input type="number" required name="price" min="1" max="1000" value="%d"></label><label>Private text<textarea rows="8" name="content" placeholder="Paste the article here. Optional for actions.">%s</textarea></label><label><input type="checkbox" name="paused" %s> Pause access</label><button>Save item</button></form>`, it.Price, html.EscapeString(it.Content), attrIf(it.Paused, "checked"))
	if editing {
		arg := ""
		if it.Repeat {
			arg = ", requestId"
		}
		fmt.Fprintf(&b, `<h3>Use in your app</h3><p>Call this from a button. Micro shows the price and asks before charging.</p><pre>const result = await mu.pay.open('%s'%s)</pre>`, key, arg)
		if it.Repeat {
			b.WriteString(`<p>Create a unique lowercase requestId per action. Save it before calling and reuse it for retries. Use result.receipt to avoid doing the same work twice. Payment does not run the action for you.</p>`)
		} else {
			b.WriteString(`<p>Display result.text with textContent. Keep paid text out of your app HTML.</p>`)
		}
	}
	app.Respond(w, r, app.Response{Title: "Paid items", HTML: app.EditorPage(base+"/share?view=payments", "Back to Payments", b.String()+"</section>")})
}
func attrIf(ok bool, value string) string {
	if ok {
		return value
	}
	return ""
}

func itemPayment(w http.ResponseWriter, r *http.Request, slug string) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/json")
	fail := func(status int, msg string) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]string{"error": msg})
	}
	if r.Method != "POST" {
		fail(405, "POST required")
		return
	}
	session, u := auth.TrySession(r)
	if session == nil || u == nil {
		fail(401, "Sign in to open paid items.")
		return
	}
	if !auth.StrictCSRF(r) {
		fail(403, "Reload and try again.")
		return
	}
	var q struct{ Key, Request, Quote string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&q) != nil || !itemKey.MatchString(q.Key) {
		fail(400, "Invalid item key")
		return
	}
	mutex.RLock()
	p := apps[slug]
	if !originalApp(p) || (p.AuthorID != u.ID && (!catalogueVisible(p) || p.paid())) {
		mutex.RUnlock()
		fail(404, "Item unavailable")
		return
	}
	a := *p
	mutex.RUnlock()
	// Reads use atomic file snapshots. Do not hold a lock while returning paid content.
	items, err := loadItems(&a)
	if err != nil {
		fail(503, "Items unavailable")
		return
	}
	it, ok := items[q.Key]
	if !ok || it.Paused {
		fail(404, "Item unavailable")
		return
	}
	if it.Repeat && !itemKey.MatchString(q.Request) || !it.Repeat && q.Request != "" {
		fail(400, "Supply a request ID only for repeatable actions.")
		return
	}
	if q.Quote != "" && q.Quote != it.Revision {
		fail(409, "Item changed. Check the new price.")
		return
	}
	preview := a.AuthorID == u.ID
	if !preview {
		if ChargeItem == nil {
			fail(503, "Credits unavailable")
			return
		}
		mutex.Lock()
		current := apps[slug]
		if current == nil || current.ID != a.ID || current.AuthorID != a.AuthorID || !catalogueVisible(current) || current.paid() {
			mutex.Unlock()
			fail(409, "Listing changed. Reopen the app.")
			return
		}
		fresh, err := ChargeItem(u.ID, a.AuthorID, slug, a.ID, q.Key, q.Request, it.Price, q.Quote != "")
		if fresh && err == nil {
			current.Earnings += it.Price
		}
		mutex.Unlock()
		if fresh && err == nil {
			save()
		}
		if err != nil {
			if q.Quote != "" {
				fail(402, "Payment failed. Check your credit balance.")
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"quote": it.Revision, "title": it.Title, "price": it.Price, "repeat": it.Repeat})
			return
		}
	}
	receipt := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join([]string{u.ID, a.AuthorID, a.ID, q.Key, q.Request}, "\x00"))))
	json.NewEncoder(w).Encode(map[string]any{"text": it.Content, "receipt": receipt, "preview": preview})
}

// This index is for listing labels only. Checkout always reads the saved item.
var activeCatalogs sync.Map

func indexItems(a *App, items map[string]paidItem) {
	for _, it := range items {
		if !it.Paused {
			activeCatalogs.Store(itemFile(a), true)
			return
		}
	}
	activeCatalogs.Delete(itemFile(a))
}
func (a *App) offersItems() bool {
	if !a.Public || a.paid() || !originalApp(a) {
		return false
	}
	_, ok := activeCatalogs.Load(itemFile(a))
	return ok
}
