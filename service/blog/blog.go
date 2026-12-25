package blog

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"golang.org/x/net/html"
	stdhtml "html"
	"mu/internal/origin"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/editorial"
	"mu/internal/event"
	"mu/internal/flag"
	"mu/internal/service"
	"mu/internal/snapshot"
)

//go:embed topics.json
var topicsJSON []byte

// cardSnap is the go-micro read-plane channel for the blog preview card (store +
// broker); see internal/snapshot.
var cardSnap *snapshot.Snapshot

var mutex sync.RWMutex

// cached blog posts
var posts []*Post

// postsMap for O(1) lookups by ID
var postsMap map[string]*Post

// cached comments
var comments []*Comment

// cached HTML for home page preview
var postsPreviewHtml string

// listItem is one rendered post, kept beside its ids.
//
// The blog page is one HTML blob built when posts change and handed to every
// visitor, which is why hiding a post did nothing here: by the time a request
// arrives there is no post left to skip, only a string. Keeping the id and the
// author next to each item costs nothing and lets a viewer who has hidden or
// blocked something get a list without it.
type listItem struct {
	At       time.Time
	View     string
	ID       string
	AuthorID string
	HTML     string
	Search   string
	Tags     string
}

// postsItems is every visible post, rendered, newest first.
//
// It used to be joined into one string when posts changed and that string was
// what /blog served — every post ever written, to every visitor, on every load.
// The list is append-only, so that page had no upper bound and got slower for
// the rest of its life. The items are kept apart now and a window of them is
// joined per request. See postsPerPage.
var postsItems []listItem

// postsPerPage is how much of the blog one page is.
const postsPerPage = 20

// What the blog is about, read at build time because that is when it is
// decided.
//
// This was unmarshalled in Load, which meant Topics() answered nil to anything
// running before the server had started — including a test, which is how the
// file came to contain a single entry and nothing noticed. It is an embedded
// constant: no filesystem, no HOME, nothing to wait for.
//
// The fallback is not decoration. topics.json is edited by hand and a trailing
// comma there would otherwise leave the blog with no categories at all, which
// stops the opinion agent silently.
var topics = loadTopics()

func loadTopics() []string {
	var out []string
	if err := json.Unmarshal(topicsJSON, &out); err != nil || len(out) == 0 {
		return []string{"Crypto", "Dev", "Finance", "Islam", "Politics", "Tech", "UK", "World"}
	}
	return out
}

type Post struct {
	Published bool       `json:"published,omitempty"` // Completed private posts are not drafts.
	ShareKey  string     `json:"share_key,omitempty"`
	Community bool       `json:"community,omitempty"`
	Editorial bool       `json:"editorial,omitempty"`
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Content   string     `json:"content"` // Raw markdown content
	Author    string     `json:"author"`
	AuthorID  string     `json:"author_id"`
	Tags      string     `json:"tags"` // Comma-separated tags
	Private   bool       `json:"private"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at,omitempty"`
	Comments  []*Comment `json:"-"` // Not persisted, populated on load
}

type Comment struct {
	ID        string    `json:"id"`
	PostID    string    `json:"post_id"`
	Content   string    `json:"content"`
	Author    string    `json:"author"`
	AuthorID  string    `json:"author_id"`
	CreatedAt time.Time `json:"created_at"`
}

// tagRegex validates tag format: alphanumeric only
var tagRegex = regexp.MustCompile(`^[a-zA-Z0-9]+$`)

// Topics returns the list of valid topics/categories
func Topics() []string {
	return topics
}

// formatTags splits comma-separated tags and formats them as individual badges
func formatTags(tags string) string {
	if tags == "" {
		return ""
	}

	parts := strings.Split(tags, ",")
	var badges []string
	for _, tag := range parts {
		tag = strings.TrimSpace(tag)
		if tag != "" {
			badges = append(badges, fmt.Sprintf(`<a class="category" href="/blog?tag=%s">%s</a>`, url.QueryEscape(tag), stdhtml.EscapeString(tag)))
		}
	}

	if len(badges) == 0 {
		return ""
	}
	return strings.Join(badges, "")
}

// parseTags parses comma-separated tags, validates, and normalizes them
func parseTags(input string) string {
	if input == "" {
		return ""
	}

	// Split by comma
	parts := strings.Split(input, ",")
	var validTags []string
	seen := make(map[string]bool)

	for _, part := range parts {
		tag := strings.TrimSpace(part)
		if tag == "" {
			continue
		}

		// Check if it's alphanumeric
		if !tagRegex.MatchString(tag) {
			continue
		}

		// Normalize: capitalize first letter
		tag = strings.ToUpper(tag[:1]) + strings.ToLower(tag[1:])

		// Check for duplicates
		if seen[tag] {
			continue
		}
		seen[tag] = true

		validTags = append(validTags, tag)
	}

	return strings.Join(validTags, ", ")
}

// Load initializes the blog package and sets up event subscriptions
func Load() {
	if err := service.Register(Spec); err != nil {
		app.Log("blog", "service register failed: %v", err)
	}

	// Read plane: start the snapshot channel early so the first cache build
	// (below, async) publishes to the go-micro store + broker.
	cardSnap = snapshot.New("blog")

	// Register tools

	// Subscribe to tag generation responses
	tagSub := event.Subscribe(event.TagGenerated)
	go func() {
		for evt := range tagSub.Chan {
			postID, okID := evt.Data["post_id"].(string)
			tag, okTag := evt.Data["tag"].(string)
			eventType, okType := evt.Data["type"].(string)

			if okID && okTag && okType && eventType == "post" {
				app.Log("blog", "Received generated tag for post: %s", postID)

				// Update the post with the tag
				mutex.Lock()
				var post *Post
				for _, p := range posts {
					if p.ID == postID {
						p.Tags = tag
						post = p
						if err := indexPost(*p); err != nil {
							app.Log("blog", "Indexing tagged post: %v", err)
						}
						break
					}
				}
				if post == nil {
					mutex.Unlock()
					app.Log("blog", "Post %s not found for tagging", postID)
					continue
				}

				// Save to disk
				if err := save(); err != nil {
					mutex.Unlock()
					app.Log("blog", "Error saving auto-tag for post %s: %v", postID, err)
					continue
				}

				updateCacheUnlocked()
				mutex.Unlock()
				event.Publish(event.Event{Type: "blog_updated"})

				app.Log("blog", "Auto-tagged post %s with: %s", postID, tag)
			}
		}
	}()

	// Initialise the lookup map up front so it is never nil, even when
	// there are no posts on disk yet (fresh install). Otherwise the first
	// CreatePost — e.g. the news digest on startup — panics on a nil map.
	postsMap = make(map[string]*Post)

	// Load existing posts from disk.
	//
	// "Missing" and "unreadable" are not the same fact, and treating them the
	// same is how a restart could empty the blog. Both used to fall through to
	// an empty slice, and the very next thing that runs is seeding, which
	// saves — so one transient read error replaced every post on disk with a
	// single seed post, permanently, and nothing said anything. A file that is
	// there but cannot be read is the case where doing nothing is the only
	// safe move.
	readStarted := time.Now()
	b, err := data.LoadFile("blog.json")
	switch {
	case err != nil && os.IsNotExist(err):
		posts = []*Post{} // fresh install: nothing to lose
	case err != nil:
		posts, postsUnreadable = []*Post{}, true
		app.Log("blog", "REFUSING TO WRITE: blog.json exists but could not be read (%v). "+
			"Posts are intact on disk; fix the file or its permissions and restart.", err)
	default:
		if err := json.Unmarshal(b, &posts); err != nil {
			posts, postsUnreadable = []*Post{}, true
			app.Log("blog", "REFUSING TO WRITE: blog.json is not valid JSON (%v). "+
				"Posts are intact on disk; repair or move the file and restart.", err)
		}
	}

	for _, post := range posts {
		repairReading(post)
	}
	app.RecordStartup("blog.readAndDecode", time.Since(readStarted))

	migrateGeneratedPosts()

	// No seeded posts.
	//
	// A built-in announcement was published into every instance on every boot,
	// idempotent by fixed id — so a person who installed this found an article
	// about Mu, signed "Mu", already on their blog. It is our writing, and it
	// arrived in their store as though they had written it.
	//
	// Documentation is the right home for what it said, and /docs already has
	// it. An instance's blog starts empty, which is what a blog nobody has
	// written on looks like.

	// Sort posts by most recent activity (updated or created) newest first
	sort.Slice(posts, func(i, j int) bool {
		ti := posts[i].UpdatedAt
		if ti.IsZero() {
			ti = posts[i].CreatedAt
		}
		tj := posts[j].UpdatedAt
		if tj.IsZero() {
			tj = posts[j].CreatedAt
		}
		return ti.After(tj)
	})

	// Build postsMap for O(1) lookups
	postsMap = make(map[string]*Post)
	for _, post := range posts {
		postsMap[post.ID] = post
	}

	// Load comments
	commentData, err := data.LoadFile("comments.json")
	if err == nil {
		json.Unmarshal(commentData, &comments)
	} else {
		comments = []*Comment{}
	}

	// Sort comments by creation time (oldest first for threading)
	sort.Slice(comments, func(i, j int) bool {
		return comments[i].CreatedAt.Before(comments[j].CreatedAt)
	})

	// Link comments to posts
	populateComments()

	// Update cached HTML
	cacheStarted := time.Now()
	updateCache()
	app.RecordStartup("blog.renderCache", time.Since(cacheStarted))

	// The archive is maintained when posts change, not rebuilt on every boot.
	// Only withdraw explicitly private sources here, including records from
	// older versions that may have indexed them publicly.
	mutex.RLock()
	for _, post := range posts {
		if post.Private {
			if err := data.Unindex(post.ID); err != nil {
				app.Log("blog", "Withdrawing private post: %v", err)
			}
		}
	}
	mutex.RUnlock()

	// Register with moderation subsystem
	flag.RegisterDeleter("post", &postDeleter{})
	flag.RegisterDeleter("comment", commentModeration{})

	// Register with admin delete
	data.RegisterDeleter("blog", DeletePost)
}

// postDeleter implements flag.ContentDeleter interface
type postDeleter struct{}

var _ flag.PublicReporter = (*postDeleter)(nil)

func (*postDeleter) Public(id string) bool { _, ok := ModerationPublication("post", id); return ok }
func (*postDeleter) ReportPublic(id, username string) (int, bool, error) {
	mutex.RLock()
	defer mutex.RUnlock()
	c, ok := moderationPublicationLocked("post", id)
	if !ok {
		return 0, false, fmt.Errorf("public post not found")
	}
	return flag.AddRevision("post", id, c.Revision, username)
}

func (d *postDeleter) Delete(id string) error {
	return DeletePost(id)
}

func (d *postDeleter) Get(id string) interface{} {
	post := GetPost(id)
	if post == nil || post.Private {
		return nil
	}
	return flag.PostContent{
		Title:     post.Title,
		Content:   post.Content,
		Author:    post.Author,
		CreatedAt: post.CreatedAt,
	}
}

// PostsByNewAccounts returns blog posts from new accounts for the moderation page.
func PostsByNewAccounts() []flag.PostContent {
	mutex.RLock()
	defer mutex.RUnlock()

	var result []flag.PostContent
	for _, post := range posts {
		// This is a public-content queue. A private draft is never moderation
		// evidence, even when its author happens to be a new account.
		if post.Private || flag.IsHidden("post", post.ID) || auth.IsBanned(post.AuthorID) {
			continue
		}

		// Only include posts from new accounts
		if post.AuthorID != "" && auth.IsNewAccount(post.AuthorID) {
			result = append(result, flag.PostContent{
				ID:        post.ID,
				Title:     post.Title,
				Content:   post.Content,
				Author:    post.Author,
				AuthorID:  post.AuthorID,
				CreatedAt: post.CreatedAt,
			})
		}
	}

	return result
}

func (d *postDeleter) RefreshCache() {
	updateCache()
}

// countComments returns the number of comments for a given post
func countComments(post *Post) int {
	if post == nil {
		return 0
	}
	return len(post.Comments)
}

// populateComments links comments to their respective blog posts
func populateComments() {
	// Clear existing comments on blog posts
	for _, post := range posts {
		post.Comments = nil
	}

	// Build a map for quick lookup
	postMap := make(map[string]*Post)
	for _, post := range posts {
		postMap[post.ID] = post
	}

	// Link comments to posts
	for _, comment := range comments {
		if post, ok := postMap[comment.PostID]; ok {
			post.Comments = append(post.Comments, comment)
		}
	}
}

// postsUnreadable is set when blog.json was present at startup and could not be
// read or parsed. It makes every later write a no-op, because the in-memory
// posts are empty and the ones on disk are not — so any save would overwrite
// real posts with nothing. An instance in this state serves an empty blog,
// which is recoverable; one that has saved over the file is not.
var postsUnreadable bool

// Save blog posts to disk
func save() error {
	if postsUnreadable {
		return fmt.Errorf("blog.json could not be read at startup; refusing to overwrite it")
	}
	return data.SaveJSON("blog.json", posts)
}

// Update cached HTML
func updateCache() {
	mutex.Lock()
	defer mutex.Unlock()
	updateCacheUnlocked()

	// Publish event to refresh home page cache
	event.Publish(event.Event{
		Type: "blog_updated",
		Data: map[string]interface{}{},
	})
}

// updateCacheUnlocked updates the cache without locking (caller must hold lock)
func updateCacheUnlocked() {
	previewStarted := time.Now()
	// Re-sort posts by most recent activity (updated or created) newest first
	sort.Slice(posts, func(i, j int) bool {
		ti := posts[i].UpdatedAt
		if ti.IsZero() {
			ti = posts[i].CreatedAt
		}
		tj := posts[j].UpdatedAt
		if tj.IsZero() {
			tj = posts[j].CreatedAt
		}
		return ti.After(tj)
	})

	// Generate preview for home page (latest 1 post, exclude flagged and new accounts)
	var preview []string
	count := 0
	for i := 0; i < len(posts) && count < 1; i++ {
		post := posts[i]
		// Skip flagged posts
		if flag.IsHidden("post", post.ID) || auth.IsBanned(post.AuthorID) {
			continue
		}
		// Skip private posts (home page shows only public posts)
		if post.Private {
			continue
		}
		// Skip posts from new accounts (< 24 hours old)
		if post.AuthorID != "" && auth.IsNewAccount(post.AuthorID) {
			continue
		}
		count++

		item := previewPost(post)
		preview = append(preview, item)
	}

	if len(preview) == 0 {
		postsPreviewHtml = "<p>No posts yet. Be the first to share a thought!</p>"
	} else {
		postsPreviewHtml = strings.Join(preview, "\n")
	}

	app.RecordStartup("blog.preview", time.Since(previewStarted))
	archiveStarted := time.Now()
	// Generate full list for blog page (exclude flagged posts)
	var items []listItem
	for _, post := range posts {
		// Skip flagged posts
		if flag.IsHidden("post", post.ID) || auth.IsBanned(post.AuthorID) {
			continue
		}

		// Skip private posts (blog list shows only public posts)
		if post.Private {
			continue
		}

		// Skip posts from new accounts (< 24 hours old)
		if post.AuthorID != "" && auth.IsNewAccount(post.AuthorID) {
			continue
		}

		title := strings.TrimSpace(strings.TrimLeft(post.Title, "#"))
		if title == "" {
			title = "Untitled"
		}
		author := stdhtml.EscapeString(post.Author)
		if post.AuthorID != "" {
			author = `<a href="/@` + url.PathEscape(post.AuthorID) + `">` + author + `</a>`
		}
		item := fmt.Sprintf(`<article class="editorial-entry"><div class="metadata-row"><time datetime="%s">%s</time><span>%s</span></div><h2><a href="/blog/post?id=%s">%s</a></h2><p>%s</p><div class="metadata-row">%s</div></article>`, post.CreatedAt.Format(time.RFC3339), post.CreatedAt.Format("2 January 2006"), author, url.QueryEscape(post.ID), stdhtml.EscapeString(title), previewText(post.Content), formatTags(post.Tags))
		at := post.UpdatedAt
		if at.IsZero() {
			at = post.CreatedAt
		}
		items = append(items, listItem{At: at, View: postView(post), ID: post.ID, AuthorID: post.AuthorID, HTML: item, Tags: post.Tags, Search: strings.ToLower(post.Title + " " + post.Content + " " + post.Tags + " " + post.Author)})
	}

	postsItems = items
	app.RecordStartup("blog.archiveEntries", time.Since(archiveStarted))

	// Publish the rebuilt preview snapshot to the go-micro store + broker; runs
	// under the caller's lock (nil-safe before Load wires cardSnap).
	publishStarted := time.Now()
	cardSnap.Publish(postsPreviewHtml)
	app.RecordStartup("blog.publishCache", time.Since(publishStarted))
}

// visibleTo drops the posts this viewer has hidden, and the posts by accounts
// they have blocked. Nothing to drop means the list, untouched.
func visibleTo(viewer string, items []listItem) []listItem {
	if viewer == "" || len(items) == 0 {
		return items
	}
	// Nothing per-reader is filtered out here any more. Hide and Block author
	// are gone — they are the controls of a feed, and a blog anybody may read
	// is not one. What is still filtered is what an operator hid and who they
	// banned, above, which is a fact about the instance rather than about the
	// person looking.
	kept := make([]listItem, 0, len(items))
	kept = append(kept, items...)
	return kept
}

// joinItems is one page of the list as HTML.
func joinItems(items []listItem) string {
	if len(items) == 0 {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, it := range items {
		parts = append(parts, it.HTML)
	}
	return strings.Join(parts, "\n")
}

// Preview returns HTML preview of latest posts for home page
func Preview() string {
	// Serve the broker-fed snapshot mirror (go-micro read plane); fall back to
	// the locally-cached HTML if no snapshot has arrived yet.
	if s := cardSnap.Get(); s != "" {
		return s
	}
	mutex.RLock()
	defer mutex.RUnlock()
	return postsPreviewHtml
}

// Handler serves the blog page
func Handler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		handlePost(w, r)
		return
	}

	// GET - return posts as JSON or HTML
	handleGetBlog(w, r)
}

// Latest includes public listings across Updates and Editorial.
func matchesBlogView(view, placement string) bool {
	return view == placement || view == "latest" && placement == "reading" ||
		(view == "latest" || view == "updates") && (placement == "announcements" || placement == "community")
}

// handleGetBlog handles GET /blog - returns posts as JSON or HTML
func handleGetBlog(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("view") == "drafts" {
		draftsHandler(w, r)
		return
	}
	view := r.URL.Query().Get("view")
	switch view {
	case "latest", "updates", "announcements", "reading", "community", "archive":
	case "editorial":
		view = "reading"
	default:
		view = "latest"
	}
	authorFilter := strings.TrimSpace(r.URL.Query().Get("author"))
	tag := strings.TrimSpace(r.URL.Query().Get("tag"))
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	matches := func(text string) bool {
		for _, word := range strings.Fields(strings.ToLower(query)) {
			if !strings.Contains(strings.ToLower(text), word) {
				return false
			}
		}
		return true
	}
	// Return JSON if requested
	if app.WantsJSON(r) {
		mutex.RLock()
		_, acc := auth.TrySession(r)
		if acc != nil {
			w.Header().Set("Cache-Control", "private, no-store")
		}

		// Include completed private posts only for their owner.
		var visiblePosts []*Post
		for _, post := range posts {
			if authorFilter != "" && (post.AuthorID != authorFilter || post.Private || auth.IsNewAccount(post.AuthorID)) {
				continue
			}
			if r.URL.Query().Has("view") && !matchesBlogView(view, postView(post)) {
				continue
			}
			if !flag.IsHidden("post", post.ID) && !auth.IsBanned(post.AuthorID) && hasTag(post.Tags, tag) && matches(post.Title+" "+post.Content+" "+post.Tags+" "+post.Author) {
				// Drafts have a separate owner-only listing.
				if post.Private && (acc == nil || post.AuthorID != acc.ID || post.isDraft()) {
					continue
				}
				visiblePosts = append(visiblePosts, post)
			}
		}
		mutex.RUnlock()

		// The same window the page shows. A JSON caller asking for the blog
		// wants the blog, not a transfer of every post ever written — and one
		// answer in two encodings has to mean the same amount of answer.
		p := app.Paginate(r, len(visiblePosts), postsPerPage)
		app.RespondJSON(w, visiblePosts[p.From:p.To])
		return
	}

	mutex.RLock()
	items := append([]listItem(nil), postsItems...)
	if _, acc := auth.TrySession(r); acc != nil {
		w.Header().Set("Cache-Control", "private, no-store")
		if authorFilter == "" {
			items = append(privatePostItems(acc.ID), items...)
		}
		sort.SliceStable(items, func(i, j int) bool { return items[i].At.After(items[j].At) })
	}
	mutex.RUnlock()

	// What this viewer has hidden or blocked comes out of the list, and then one
	// page of what is left is joined. Hiding first, paging second: the other way
	// round gives a page of nineteen because one of the twenty was blocked.
	var selected []listItem
	for _, item := range items {
		if authorFilter != "" && item.AuthorID != authorFilter {
			continue
		}
		if (authorFilter != "" && !r.URL.Query().Has("view") || matchesBlogView(view, item.View) || tag != "" && !r.URL.Query().Has("view")) && hasTag(item.Tags, tag) {
			selected = append(selected, item)
		}
	}
	items = selected
	written := len(items)
	if _, acc := auth.TrySession(r); acc != nil {
		items = visibleTo(acc.ID, items)
	}
	if query != "" {
		var found []listItem
		for _, item := range items {
			if matches(item.Search) {
				found = append(found, item)
			}
		}
		items = found
	}
	pager := app.Paginate(r, len(items), postsPerPage)
	list := joinItems(items[pager.From:pager.To])
	switch {
	case list != "":
		navURL := "/blog"
		params := url.Values{}
		if authorFilter != "" {
			params.Set("author", authorFilter)
		}
		if tag != "" {
			params.Set("tag", tag)
		}
		if r.URL.Query().Has("view") {
			params.Set("view", view)
		}
		if query != "" {
			params.Set("q", query)
		}
		if len(params) > 0 {
			navURL += "?" + params.Encode()
		}
		list += pager.Nav(navURL)
	case query != "" || tag != "":
		list = "<p>No matching posts.</p>"
	case written > 0:
		list = "<p>Nothing to show — you have hidden everything here.</p>"
	default:
		list = `<p class="text-muted">No posts yet.</p>`
		if view == "reading" {
			list = `<p class="text-muted">No editorial posts yet.</p>`
		} else if view == "community" {
			list = `<p class="text-muted">No community posts yet.</p>`
		} else if view == "archive" {
			list = `<p class="text-muted">No archived posts.</p>`
		}
	}

	// Check if write mode is requested
	showWriteForm := r.URL.Query().Get("write") == "true"

	// Require authentication for write mode
	if showWriteForm {
		_, acc := auth.TrySession(r)
		if acc == nil {
			app.Unauthorized(w, r)
			return
		}
	}

	var content string
	if showWriteForm {
		// Where to go when it is written. The profile sends people here with
		// ?return=/@them, so a post started from a profile ends back on it
		// rather than on the blog index. Through returnTo, because the query
		// string is the caller's and a redirect that will follow it anywhere
		// is an open redirect.
		backTo := ""
		if asked := r.URL.Query().Get("return"); asked != "" {
			// Escaped as well as validated. returnTo guarantees a path on
			// this instance, which still leaves a quote free to close the
			// attribute early — /x">< is a path.
			backTo = `<input type="hidden" name="return" value="` +
				stdhtml.EscapeString(returnTo(asked)) + `">`
		}
		// Show only the posting form
		content = `<div id="blog" class="reading-list page-stack">
			<div class="mb-6">
				<form id="blog-form" class="form" method="POST" action="/blog">` + backTo + `
					<input type="text" id="post-title" name="title" placeholder="Title (optional)">
					<textarea id="post-content" name="content" rows="6" placeholder="Share a thought. Be mindful of God" required></textarea>
					<input type="text" id="post-tags" name="tags" placeholder="Tags (optional, comma-separated)">
					<div class="form-row">
						<select id="post-visibility" name="visibility">
							<option value="public" selected>Public</option>
							<option value="private">Private (draft)</option>
						</select>
						<div class="form-actions">
							<a href="/blog" class="btn btn-secondary">Cancel</a>
							<button type="submit">Post</button>
						</div>
					</div>
					<div class="note">
						<span id="char-count">Min 50 chars</span>
					</div>
				</form>
			</div>
			<script>
				// var, not const: soft navigation re-runs this script in the same
				// document, and a repeated top-level const throws "Identifier
				// 'form' has already been declared" — which kills the whole block
				// before a line of it runs, so the draft restore and the character
				// count silently stop working when you arrive by clicking rather
				// than by reloading. See test/rerun_test.go.
				var form = document.getElementById('blog-form');
				var titleInput = document.getElementById('post-title');
				var textarea = document.getElementById('post-content');
				var tagsInput = document.getElementById('post-tags');
				var visibilitySelect = document.getElementById('post-visibility');
				var charCount = document.getElementById('char-count');

				// Restore form values from localStorage
				function restoreFormValues() {
					const savedTitle = localStorage.getItem('blog-post-title');
					const savedContent = localStorage.getItem('blog-post-content');
					const savedTags = localStorage.getItem('blog-post-tags');
					const savedVisibility = localStorage.getItem('blog-post-visibility');

					if (savedTitle) titleInput.value = savedTitle;
					if (savedContent) textarea.value = savedContent;
					if (savedTags) tagsInput.value = savedTags;
					if (savedVisibility) visibilitySelect.value = savedVisibility;

					// Update character count and auto-grow
					updateCharCount();
					autoGrow();
				}

				// Save form values to localStorage
				function saveFormValues() {
					localStorage.setItem('blog-post-title', titleInput.value);
					localStorage.setItem('blog-post-content', textarea.value);
					localStorage.setItem('blog-post-tags', tagsInput.value);
					localStorage.setItem('blog-post-visibility', visibilitySelect.value);
				}

				// Clear form values from localStorage
				function clearFormValues() {
					localStorage.removeItem('blog-post-title');
					localStorage.removeItem('blog-post-content');
					localStorage.removeItem('blog-post-tags');
					localStorage.removeItem('blog-post-visibility');
				}

				// Calculate max height based on viewport
				function getMaxHeight() {
					// Reserve space for title input (60px), buttons (60px), header (100px), padding (80px)
					const reserved = 300;
					return Math.max(200, window.innerHeight - reserved);
				}

				// Auto-grow textarea
				function autoGrow() {
					textarea.style.height = 'auto';
					const maxHeight = getMaxHeight();
					textarea.style.height = Math.min(textarea.scrollHeight, maxHeight) + 'px';
				}

				// Update character count
				function updateCharCount() {
					const len = textarea.value.length;
					if (len < 50) {
						charCount.textContent = 'Min 50 chars (' + len + ')';
						charCount.classList.add('text-muted');
					} else {
						charCount.textContent = len + ' chars';
						charCount.classList.add('text-muted');
					}
				}

				// Save on input
				titleInput.addEventListener('input', saveFormValues);
				tagsInput.addEventListener('input', saveFormValues);
				visibilitySelect.addEventListener('change', saveFormValues);

				textarea.addEventListener('input', function() {
					autoGrow();
					updateCharCount();
					saveFormValues();
				});

				// Clear on successful submit
				form.addEventListener('submit', function() {
					clearFormValues();
				});

				// Recalculate on window resize
				window.addEventListener('resize', autoGrow);

				// Initial setup
				restoreFormValues();
			</script>
		</div>`
	} else {
		_, acc := auth.TrySession(r)
		active := view
		if matchesBlogView("updates", view) {
			active = "latest"
		}
		if tag != "" && !r.URL.Query().Has("view") {
			active = ""
		}
		nav := blogViews(active, acc != nil)
		actions := ""
		if acc != nil {
			actions = `<div class="form-actions">` + app.ActionLink("/blog?write=true", "New post") + `</div>`
		}
		description := "Posts and editorial from this instance."
		if view == "reading" {
			description = "AI-generated digests and commentary."
		} else if view == "community" {
			description = "Posts from the community."
		} else if view == "archive" {
			description = "Archived posts."
		}
		if tag != "" {
			description = "Posts tagged " + tag + "."
		}
		search := ""
		if written > 0 || query != "" || tag != "" {
			hidden := ""
			if r.URL.Query().Has("view") {
				hidden = `<input type="hidden" name="view" value="` + view + `">`
			}
			if tag != "" {
				hidden += `<input type="hidden" name="tag" value="` + stdhtml.EscapeString(tag) + `">`
			}
			search = `<form method="GET" action="/blog" class="search-bar">` + hidden + `<input type="search" name="q" placeholder="Search posts" aria-label="Search posts" value="` + stdhtml.EscapeString(query) + `"><button type="submit">Search</button></form>`
		}
		if tag != "" {
			search += `<p class="metadata-row">Tag: ` + stdhtml.EscapeString(tag) + ` <a href="/blog">Clear filter</a></p>`
		}
		content = `<div id="blog" class="editorial-page">` + app.PageControls(description, nav, actions+search) + `<div id="posts-list">` + list + `</div></div>`
	}

	var metadata *app.DiscoveryMetadata
	if _, acc := auth.TrySession(r); acc == nil && r.URL.RawQuery == "" {
		base := origin.URL(r)
		metadata = &app.DiscoveryMetadata{Canonical: base + "/blog", Title: "Blog", Description: "Public articles and commentary on this Micro instance.", Feed: base + "/blog/rss.xml", Type: "website"}
	}
	app.Respond(w, r, app.Response{Title: "Blog", Description: "Writing about Micro and the ideas behind it.", BodyClass: "reading-page editorial-reading", HTML: content, Discovery: metadata})
}

// blogViews keeps public posts and signed-in drafts on the same navigation.
func blogViews(active string, signedIn bool) string {
	links := []app.ViewLink{
		{Key: "latest", Label: "Latest", URL: "/blog"},
		{Key: "reading", Label: "Editorial", URL: "/blog?view=editorial"},
		{Key: "archive", Label: "Archive", URL: "/blog?view=archive"},
	}
	if signedIn {
		links = append(links, app.ViewLink{Key: "drafts", Label: "Drafts", URL: "/blog?view=drafts"})
	}
	return app.ViewNavigation("Blog", active, links, false)
}

// CreatePost creates a new post and returns error if any. Callers which need
// the persisted identity should use CreatePostRecord; generating an id outside
// this write boundary can never name the record that was actually saved.
func CreatePost(title, content, author, authorID, tags string, private bool) error {
	_, err := CreatePostRecord(title, content, author, authorID, tags, private)
	return err
}

// removePostUnlocked removes a post from both in-memory indexes by canonical
// identity. Callers must hold mutex. The posts slice may have been sorted
// since insertion, so its position must never be assumed during rollback.
func removePostUnlocked(id string) {
	delete(postsMap, id)
	for i, post := range posts {
		if post.ID == id {
			posts = append(posts[:i], posts[i+1:]...)
			return
		}
	}
}

// CreatePostRecord creates a post and returns the canonical saved record.
func CreatePostRecord(title, content, author, authorID, tags string, private bool) (*Post, error) {
	// Create new post
	post := &Post{
		Community: true,
		ID:        fmt.Sprintf("%d", time.Now().UnixNano()),
		Title:     title,
		Content:   content,
		Author:    author,
		AuthorID:  authorID,
		Tags:      tags,
		Private:   private,
		CreatedAt: time.Now(),
	}

	if generatedPost(post) {
		if err := editorial.Validate(title, content); err != nil {
			return nil, err
		}
		post.Editorial, post.Community = true, false
	}

	// Persist and publish while holding the source lock. A later update must
	// not be followed by an older public index write from this creation.
	mutex.Lock()
	posts = append([]*Post{post}, posts...)
	postsMap[post.ID] = post
	if err := save(); err != nil {
		removePostUnlocked(post.ID)
		mutex.Unlock()
		return nil, err
	}
	updateCacheUnlocked()
	event.Publish(event.Event{Type: "blog_updated"})
	if err := indexPost(*post); err != nil {
		removePostUnlocked(post.ID)
		if rollbackErr := save(); rollbackErr != nil {
			app.Log("blog", "Rolling back post after index failure: %v", rollbackErr)
		}
		updateCacheUnlocked()
		mutex.Unlock()
		return nil, err
	}
	saved := *post
	revision := postPublicationRevision(&saved)
	mutex.Unlock()

	// A private post is announced to its author alone, so the timeline shows
	// them their own writing without publishing it.
	owner := ""
	if private {
		owner = authorID
	}
	event.Announce("blog", "New post: "+saved.Title, "/blog/post?id="+saved.ID, owner)
	if !private {
		event.PublicationChanged("post", saved.ID, saved.AuthorID, revision)
		announceArticle(saved)
	}

	return &saved, nil
}

// SavePrivatePost saves a completed private article once, without announcing it before
// its scheduled delivery. Replays cannot overwrite an edited or published post.
func SavePrivatePost(id, title, content, author, owner string) error {
	if id == "" || owner == "" || strings.TrimSpace(content) == "" {
		return fmt.Errorf("post identity, owner and content required")
	}
	mutex.Lock()
	defer mutex.Unlock()
	if old := postsMap[id]; old != nil {
		if old.AuthorID != owner {
			return fmt.Errorf("post belongs to another account")
		}
		return nil
	}
	post := &Post{ID: id, Title: title, Content: content, Author: author, AuthorID: owner, Private: true, Published: true, Community: true, Tags: "Research", CreatedAt: time.Now()}
	posts = append([]*Post{post}, posts...)
	postsMap[id] = post
	if err := save(); err != nil {
		posts = posts[1:]
		delete(postsMap, id)
		return err
	}
	updateCacheUnlocked()
	return indexPost(*post)
}

// CreateComment adds a comment to a post and returns the new comment.
func CreateComment(postID, content, author, authorID string) (*Comment, error) {
	comment := &Comment{
		ID:        fmt.Sprintf("%d", time.Now().UnixNano()),
		PostID:    postID,
		Content:   content,
		Author:    author,
		AuthorID:  authorID,
		CreatedAt: time.Now(),
	}

	mutex.Lock()
	comments = append(comments, comment)

	// Add comment directly to the post's Comments slice using map lookup
	public := false
	post := postsMap[postID]
	if post != nil {
		post.Comments = append(post.Comments, comment)
		public = !post.Private
	}
	if err := data.SaveJSON("comments.json", comments); err != nil {
		comments = comments[:len(comments)-1]
		if post != nil && len(post.Comments) > 0 {
			post.Comments = post.Comments[:len(post.Comments)-1]
		}
		updateCacheUnlocked()
		mutex.Unlock()
		return nil, err
	}
	updateCacheUnlocked()
	mutex.Unlock()
	if public {
		event.PublicationChanged("comment", comment.ID, comment.AuthorID, commentPublicationRevision(comment))
	}
	return comment, nil
}

func postPublicationRevision(post *Post) string {
	if post == nil {
		return ""
	}
	return event.PublicationRevision(post.ID, post.AuthorID, post.Title, post.Content, post.Tags, fmt.Sprint(post.Private))
}

func commentPublicationRevision(comment *Comment) string {
	if comment == nil {
		return ""
	}
	return event.PublicationRevision(comment.ID, comment.PostID, comment.AuthorID, comment.Content)
}

// ModerationPublication re-reads the current public blog resource. Private
// drafts and comments whose parent was withdrawn never leave this boundary.
func ModerationPublication(kind, id string) (event.PublicationContent, bool) {
	mutex.RLock()
	defer mutex.RUnlock()
	return moderationPublicationLocked(kind, id)
}
func moderationPublicationLocked(kind, id string) (event.PublicationContent, bool) {
	switch kind {
	case "post":
		post := postsMap[id]
		if post == nil || post.Private {
			return event.PublicationContent{}, false
		}
		return event.PublicationContent{Kind: kind, ID: id, Owner: post.AuthorID, Revision: postPublicationRevision(post), Title: post.Title, Text: post.Content, CreatedAt: post.CreatedAt}, true
	case "comment":
		for _, comment := range comments {
			if comment == nil || comment.ID != id {
				continue
			}
			post := postsMap[comment.PostID]
			if post == nil || post.Private {
				return event.PublicationContent{}, false
			}
			return event.PublicationContent{Kind: kind, ID: id, Owner: comment.AuthorID, Revision: commentPublicationRevision(comment), Text: comment.Content}, true
		}
	}
	return event.PublicationContent{}, false
}

func ModerationReferences() []event.Record {
	mutex.RLock()
	defer mutex.RUnlock()
	var refs []event.Record
	for _, p := range posts {
		if p != nil && !p.Private && p.AuthorID != "" {
			refs = append(refs, event.Record{Type: event.ContentPublished, Service: "post", Account: p.AuthorID, Resource: p.ID, Version: postPublicationRevision(p)})
		}
	}
	for _, c := range comments {
		if c != nil && c.AuthorID != "" {
			if p := postsMap[c.PostID]; p != nil && !p.Private {
				refs = append(refs, event.Record{Type: event.ContentPublished, Service: "comment", Account: c.AuthorID, Resource: c.ID, Version: commentPublicationRevision(c)})
			}
		}
	}
	return refs
}
func ModerationHide(c event.PublicationContent, reason string) (bool, string, error) {
	mutex.RLock()
	defer mutex.RUnlock()
	current, ok := moderationPublicationLocked(c.Kind, c.ID)
	operator := reason == "OPERATOR_REVIEW"
	if !ok || current.Owner != c.Owner || current.Revision != c.Revision || !operator && flag.IsApprovedRevision(c.Kind, c.ID, c.Revision) {
		return false, "", nil
	}
	var transition string
	var err error
	if operator {
		transition, err = flag.AdminFlagRevisionTransition(c.Kind, c.ID, c.Revision, "system:moderation")
	} else {
		transition, err = flag.ModbotFlagTransition(c.Kind, c.ID, c.Revision, reason)
	}
	return err == nil && flag.IsHidden(c.Kind, c.ID), transition, err
}

// ModerationRestore applies an operator approval only while the exact public
// post or comment revision is still canonical. A concurrent edit or parent
// withdrawal therefore cannot be exposed by an approval of older content.
func ModerationRestore(c event.PublicationContent) (bool, string, error) {
	mutex.RLock()
	current, ok := moderationPublicationLocked(c.Kind, c.ID)
	if !ok || current.Owner != c.Owner || current.Revision != c.Revision {
		mutex.RUnlock()
		return false, "", nil
	}
	transition, err := flag.ApproveRevisionTransitionLocked(c.Kind, c.ID, c.Revision)
	mutex.RUnlock()
	if err == nil && c.Kind == "post" {
		updateCache()
	}
	return err == nil, transition, err
}

// GetComments retrieves all comments for a post
func GetComments(postID string) []*Comment {
	mutex.RLock()
	defer mutex.RUnlock()

	// Get from post's Comments field using map lookup
	if post := postsMap[postID]; post != nil {
		return post.Comments
	}

	// Fallback: iterate through comments array (shouldn't happen normally)
	var postComments []*Comment
	for _, comment := range comments {
		if comment.PostID == postID {
			postComments = append(postComments, comment)
		}
	}
	return postComments
}

// GetPost retrieves a post by ID
func GetPost(id string) *Post {
	mutex.RLock()
	defer mutex.RUnlock()

	return postsMap[id]
}

// DeletePost removes a post by ID
func DeletePost(id string) error {
	mutex.Lock()
	var withdrawal *Post
	defer func() {
		mutex.Unlock()
		if withdrawal != nil {
			event.PublicationChanged("post", withdrawal.ID, withdrawal.AuthorID, postPublicationRevision(withdrawal))
		}
	}()

	// Check if post exists in map first
	if _, exists := postsMap[id]; !exists {
		return fmt.Errorf("post not found")
	}

	// Remove the reading reference before reporting deletion to the caller.
	if err := data.Unindex(id); err != nil {
		return err
	}
	previousPosts := append([]*Post(nil), posts...)
	previous := postsMap[id]

	// Remove from map
	delete(postsMap, id)

	// Remove from slice
	for i, post := range posts {
		if post.ID == id {
			posts = append(posts[:i], posts[i+1:]...)
			break
		}
	}

	if err := save(); err != nil {
		posts, postsMap[id] = previousPosts, previous
		if indexErr := indexPost(*previous); indexErr != nil {
			app.Log("blog", "Restoring deleted post index: %v", indexErr)
		}
		return err
	}
	updateCacheUnlocked()
	if !previous.Private {
		copy := *previous
		withdrawal = &copy
	}
	return nil
}

// indexPost writes one post into the archive.
//
// # When it was written, not when it was indexed
//
// The metadata below was built by hand in four places and none of them carried
// posted_at, so data.PostedAt fell through to IndexedAt — a fact about the
// index, not about the post. Every post is re-indexed at boot, so the whole
// blog read "1 minute ago" on every restart: a question asked eight months ago
// sat in the archive stamped with this morning. Sorting by time put the oldest
// post first if it happened to be indexed last.
//
// One function, so the next field that has to be there is added once. Take a
// current value while the caller holds mutex. Publication and withdrawal are
// synchronous on both backends, ordered with changes to the source post.
func indexPost(p Post) error {
	if p.Private {
		return data.Unindex(p.ID)
	}
	return data.IndexSync(p.ID, data.KindPost, p.Title, p.Content, map[string]interface{}{
		"url":       "/blog/post?id=" + p.ID,
		"public":    true,
		"author":    p.Author,
		"tags":      p.Tags,
		"posted_at": p.CreatedAt,
	})
}

// UpdatePost updates an existing post
func UpdatePost(id, title, content, tags string, private bool) error {
	mutex.Lock()

	post := postsMap[id]
	if post == nil {
		mutex.Unlock()
		return fmt.Errorf("post not found")
	}
	wasPublic := !post.Private

	// Validate the proposed public state before changing storage or indexes.
	candidate := *post
	candidate.Title, candidate.Content, candidate.Tags, candidate.Private = title, content, tags, private
	originalPublic := *post
	originalPublic.Private = false
	if !private && (generatedPost(&candidate) || generatedPost(&originalPublic)) {
		if err := editorial.Validate(title, content); err != nil {
			mutex.Unlock()
			return err
		}
	}

	// Withdraw before acknowledging a private change. If the index cannot be
	// updated, the source remains public and the caller receives the error.
	if private {
		if err := data.Unindex(id); err != nil {
			mutex.Unlock()
			return err
		}
	}
	previous := *post
	if post.Private && !post.isDraft() {
		post.Published = true
	}
	post.Title, post.Content, post.Tags, post.Private = title, content, tags, private
	// Editing content does not change its publication. Making a post private
	// withdraws it; publishing it again requires an explicit editorial selection.
	if private {
		post.Editorial = false
	}
	post.UpdatedAt = time.Now()
	if err := save(); err != nil {
		*post = previous
		if indexErr := indexPost(previous); indexErr != nil {
			app.Log("blog", "Restoring post index: %v", indexErr)
		}
		mutex.Unlock()
		return err
	}
	updateCacheUnlocked()
	revision := postPublicationRevision(post)
	if !private {
		if err := indexPost(*post); err != nil {
			*post = previous
			if rollbackErr := save(); rollbackErr != nil {
				app.Log("blog", "Rolling back post update after index failure: %v", rollbackErr)
			}
			updateCacheUnlocked()
			if indexErr := indexPost(previous); indexErr != nil {
				app.Log("blog", "Restoring post index after update failure: %v", indexErr)
			}
			mutex.Unlock()
			return err
		}
	}
	owner := post.AuthorID
	mutex.Unlock()
	if wasPublic || !private {
		event.PublicationChanged("post", id, owner, revision)
	}
	return nil
}

// RefreshCache updates the cached HTML
func RefreshCache() {
	updateCache()
}

// PostsByAuthor returns all posts by a specific author (for user profiles)
func PostsByAuthor(authorName string) []*Post {
	mutex.RLock()
	defer mutex.RUnlock()

	var userPosts []*Post
	for _, post := range posts {
		if post.Author == authorName {
			userPosts = append(userPosts, post)
		}
	}
	return userPosts
}

// PostsByAuthorID returns an account's posts, matched on the id the post
// was written with rather than on the name it was displayed under.
//
// The profile page used the name, and the blog links an author at /@<id> while
// displaying their <name> — so the two only agreed when an account's display
// name happened to equal the string stored on the post. It did not for the
// system user, whose posts say "Mu" and whose id is "micro": every digest
// linked to a profile that then showed no posts at all. It also broke for
// anybody who had renamed themselves since writing something.
//
// Posts written before AuthorID existed have none, so those still match on
// name. Dropping them would make old posts vanish from a profile to fix a
// join.
func PostsByAuthorID(authorID, authorName string) []*Post {
	mutex.RLock()
	defer mutex.RUnlock()

	var userPosts []*Post
	for _, post := range posts {
		switch {
		case post.AuthorID != "":
			if post.AuthorID == authorID {
				userPosts = append(userPosts, post)
			}
		case authorName != "" && post.Author == authorName:
			userPosts = append(userPosts, post)
		}
	}
	return userPosts
}

// PostsOwnedByID is the account ownership view used by private data export.
// Legacy name-only attribution is deliberately excluded: display names are
// editable and therefore cannot grant access to another person's private post.
func PostsOwnedByID(authorID string) []*Post {
	mutex.RLock()
	defer mutex.RUnlock()

	var owned []*Post
	for _, post := range posts {
		if post.AuthorID != authorID {
			continue
		}
		copy := *post
		owned = append(owned, &copy)
	}
	return owned
}

// FindTodayDigest returns today's digest post if one exists, or nil.
// It looks for a post tagged "digest" by the system user created today.
func FindTodayDigest() *Post {
	mutex.RLock()
	defer mutex.RUnlock()

	now := time.Now()
	y, m, d := now.Date()
	for _, post := range posts {
		if !strings.EqualFold(post.AuthorID, auth.MicroID) {
			continue
		}
		if !strings.Contains(strings.ToLower(post.Tags), "digest") {
			continue
		}
		py, pm, pd := post.CreatedAt.Date()
		if py == y && pm == m && pd == d {
			return post
		}
	}
	return nil
}

// handlePost processes the POST request to create a new blog post
// PostHandler serves individual blog posts (public, no auth required) and handles PATCH for editing
// Supports both HTML and JSON requests
func PostHandler(w http.ResponseWriter, r *http.Request) {
	// Support both /blog/post/{id} path style and /blog/post?id={id} query style
	id := strings.TrimPrefix(r.URL.Path, "/blog/post/")
	if id == "" || id == r.URL.Path {
		id = r.URL.Query().Get("id")
	}

	// A title is as good as an id for reading or deleting one post. Without
	// this an agent asked about "the post on the migration" had to list
	// everything, scan for a name and copy a uuid — two model calls for a
	// thing somebody says in one sentence. Ambiguity resolves to nothing, so a
	// vague title fails rather than deleting a plausible neighbour.
	if id == "" {
		if title := strings.TrimSpace(r.URL.Query().Get("title")); title != "" {
			if p := ByTitle(title); p != nil {
				id = p.ID
			}
		}
	}

	// Handle POST to create new post (no id required)
	if r.Method == "POST" && id == "" {
		var title, content, tags string
		var private bool

		if app.SendsJSON(r) {
			var req struct {
				Title   string `json:"title"`
				Content string `json:"content"`
				Tags    string `json:"tags"`
				Private bool   `json:"private"`
			}
			if err := app.DecodeJSON(r, &req); err != nil {
				app.RespondError(w, http.StatusBadRequest, "invalid json")
				return
			}
			title = strings.TrimSpace(req.Title)
			content = strings.TrimSpace(req.Content)
			tags = parseTags(req.Tags)
			private = req.Private
		} else {
			if err := r.ParseForm(); err != nil {
				http.Error(w, "Failed to parse form", http.StatusBadRequest)
				return
			}
			title = strings.TrimSpace(r.FormValue("title"))
			content = strings.TrimSpace(r.FormValue("content"))
			tags = parseTags(r.FormValue("tags"))
			private = r.FormValue("visibility") == "private"
		}

		// Validate content
		if content == "" {
			http.Error(w, "Content is required", http.StatusBadRequest)
			return
		}

		if len(content) < 50 {
			hasURL := strings.Contains(content, "http://") || strings.Contains(content, "https://")
			if !hasURL {
				http.Error(w, "Post content must be at least 50 characters", http.StatusBadRequest)
				return
			}
		}

		// Require authenticated user
		_, acc, err := auth.RequireSession(r)
		if err != nil {
			app.Unauthorized(w, r)
			return
		}
		author := acc.Name
		authorID := acc.ID

		// Create post
		post, err := CreatePostRecord(title, content, author, authorID, tags, private)
		if err != nil {
			http.Error(w, "Failed to save post", http.StatusInternalServerError)
			return
		}

		if app.SendsJSON(r) {
			app.RespondJSON(w, map[string]interface{}{
				"success": true,
				"id":      post.ID,
			})
			return
		}

		destination := "/blog?view=community"
		if private {
			destination = "/blog?view=drafts"
		}
		http.Redirect(w, r, destination, http.StatusSeeOther)
		return
	}

	// For other methods, id is required
	if id == "" {
		http.Redirect(w, r, "/blog", 302)
		return
	}

	post := GetPost(id)
	if post == nil {
		http.Error(w, "Post not found", 404)
		return
	}

	if r.Method == http.MethodPost && r.FormValue("sharing") != "" {
		_, acc, err := auth.RequireSession(r)
		if err != nil || acc.ID != post.AuthorID || !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Only the author can change sharing")
			return
		}
		action := r.FormValue("sharing")
		if action != "enable" && action != "disable" {
			app.BadRequest(w, r, "Invalid sharing action")
			return
		}
		if err := setShareKey(id, acc.ID, action == "enable"); err != nil {
			app.BadRequest(w, r, "Could not update sharing")
			return
		}
		http.Redirect(w, r, "/blog/post?id="+url.QueryEscape(id), http.StatusSeeOther)
		return
	}
	if r.Method == http.MethodPost && r.FormValue("publication") != "" {
		_, acc := auth.TrySession(r)
		if acc == nil || !acc.Admin {
			app.Forbidden(w, r, "Only admins can change publication")
			return
		}
		if !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "This form could not be verified. Reopen the page and try again.")
			return
		}
		selection := r.FormValue("publication")
		if selection != "editorial" && selection != "archive" {
			app.BadRequest(w, r, "Invalid publication")
			return
		}
		if err := selectEditorial(id, selection == "editorial"); err != nil {
			app.BadRequest(w, r, err.Error())
			return
		}
		http.Redirect(w, r, "/blog/post?id="+url.QueryEscape(id), http.StatusSeeOther)
		return
	}

	// An upheld public moderation decision also blocks direct public links.
	if !post.Private && flag.IsHidden("post", post.ID) {
		_, viewer := auth.TrySession(r)
		if viewer == nil || (!viewer.Admin && viewer.ID != post.AuthorID) {
			http.NotFound(w, r)
			return
		}
	}
	// Private drafts are readable by their author and instance administrators.
	if post.Private {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		_, acc := auth.TrySession(r)
		isAdmin := acc != nil && acc.Admin
		shared := r.Method == http.MethodGet && post.ShareKey != "" && subtle.ConstantTimeCompare([]byte(post.ShareKey), []byte(r.URL.Query().Get("share"))) == 1
		if !shared && (acc == nil || (!isAdmin && acc.ID != post.AuthorID)) {
			app.Forbidden(w, r, "This post is private")
			return
		}
	}

	// Handle PATCH - update the post
	if r.Method == "PATCH" || (r.Method == "POST" && r.FormValue("_method") == "PATCH") {
		// Must be authenticated
		_, acc, err := auth.RequireSession(r)
		if err != nil {
			app.Unauthorized(w, r)
			return
		}

		// Check if user is the author or admin
		if post.AuthorID != acc.ID && !acc.Admin {
			app.Forbidden(w, r, "You can only edit your own posts")
			return
		}

		var title, content, tags string
		var private bool

		if app.SendsJSON(r) {
			var req struct {
				Title      string `json:"title"`
				Content    string `json:"content"`
				Tags       string `json:"tags"`
				Visibility string `json:"visibility"`
			}
			if err := app.DecodeJSON(r, &req); err != nil {
				app.RespondError(w, http.StatusBadRequest, "invalid json")
				return
			}
			title = strings.TrimSpace(req.Title)
			content = strings.TrimSpace(req.Content)
			tags = parseTags(req.Tags)
			private = req.Visibility == "private"
		} else {
			if err := r.ParseForm(); err != nil {
				http.Error(w, "Failed to parse form", http.StatusBadRequest)
				return
			}
			title = strings.TrimSpace(r.FormValue("title"))
			content = strings.TrimSpace(r.FormValue("content"))
			tags = parseTags(r.FormValue("tags"))
			private = r.FormValue("visibility") == "private"
		}

		if content == "" {
			http.Error(w, "Content is required", http.StatusBadRequest)
			return
		}

		// Same validation as creating a post
		hasURL := strings.Contains(content, "http://") || strings.Contains(content, "https://")
		if !hasURL && len(content) < 50 {
			http.Error(w, "Post content must be at least 50 characters", http.StatusBadRequest)
			return
		}

		if err := UpdatePost(id, title, content, tags, private); err != nil {
			http.Error(w, "Failed to update post", http.StatusInternalServerError)
			return
		}

		if app.SendsJSON(r) {
			app.RespondJSON(w, map[string]interface{}{
				"success": true,
				"id":      id,
			})
			return
		}

		http.Redirect(w, r, "/blog/post?id="+id, http.StatusSeeOther)
		return
	}

	// Handle DELETE - remove the post
	if r.Method == "DELETE" || (r.Method == "POST" && r.FormValue("_method") == "DELETE") {

		// Must be authenticated
		_, acc, err := auth.RequireSession(r)
		if err != nil {
			app.Unauthorized(w, r)
			return
		}

		// Check if user is the author or admin
		if post.AuthorID != acc.ID && !acc.Admin {
			app.Forbidden(w, r, "You can only delete your own posts")
			return
		}

		if err := DeletePost(id); err != nil {
			app.ServerError(w, r, "Failed to delete post")
			return
		}

		if app.SendsJSON(r) {
			app.RespondJSON(w, map[string]interface{}{"success": true})
			return
		}

		destination := "/blog?view=" + postView(post)
		http.Redirect(w, r, destination, http.StatusSeeOther)
		return
	}

	// GET - return JSON if requested
	if r.Method == "GET" && r.URL.Query().Get("client") == "1" && app.WantsJSON(r) {
		_, acc := auth.TrySession(r)
		canEdit := acc != nil && (acc.Admin || acc.ID == post.AuthorID)
		app.RespondJSON(w, map[string]any{"post": post, "comments": post.Comments, "can_edit": canEdit})
		return
	}
	if r.Method == "GET" && app.WantsJSON(r) {
		app.RespondJSON(w, post)
		return
	}

	// Check if edit mode is requested
	if r.URL.Query().Get("edit") == "true" {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		// Must be authenticated
		_, acc, err := auth.RequireSession(r)
		if err != nil {
			app.RedirectToLogin(w, r)
			return
		}

		// Check if user is the author
		if post.AuthorID != acc.ID && !acc.Admin {
			app.Forbidden(w, r, "You can only edit your own posts")
			return
		}

		// Show edit form
		pageTitle := "Edit Post"
		if post.Title != "" {
			pageTitle = "Edit: " + post.Title
		}

		publicSelected := ""
		privateSelected := ""
		if post.Private {
			privateSelected = "selected"
		} else {
			publicSelected = "selected"
		}

		content := fmt.Sprintf(`<div id="blog" class="reading-list page-stack">
			<form method="POST" action="/blog/post?id=%s" class="form">
				<input type="hidden" name="_method" value="PATCH">
				<input type="text" name="title" placeholder="Title (optional)" value="%s">
				<textarea name="content" rows="15" required>%s</textarea>
				<input type="text" name="tags" placeholder="Tags (optional, comma-separated)" value="%s">
				<select name="visibility">
					<option value="public" %s>Public</option>
					<option value="private" %s>Private</option>
				</select>
				<div class="note">
					Supports markdown: **bold**, *italic**, `+"`code`"+`, `+"```"+` for code blocks, # headers, - lists
				</div>
				<div class="form-actions">
					<button type="submit">Save Changes</button>
					<a href="/blog/post?id=%s" class="btn btn-secondary">Cancel</a>
				</div>
			</form>
		</div>`, post.ID, stdhtml.EscapeString(post.Title), stdhtml.EscapeString(post.Content), stdhtml.EscapeString(post.Tags), publicSelected, privateSelected, post.ID)

		app.Respond(w, r, app.Response{Title: pageTitle, Description: "", HTML: content})
		return
	}

	title := post.Title
	if title == "" {
		title = "Untitled"
	}

	// Render the full post, preserving its inline citations.
	contentHTML := Linkify(post.Content)

	authorLink := stdhtml.EscapeString(post.Author)
	if post.AuthorID != "" {
		authorLink = fmt.Sprintf(`<a href="/@%s" class="text-muted">%s</a>`, url.PathEscape(post.AuthorID), stdhtml.EscapeString(post.Author))
	}

	// Admin controls (edit/delete for author or admin)
	_, acc := auth.TrySession(r)
	var userID string
	var isAdmin bool
	if acc != nil {
		userID = acc.ID
		isAdmin = acc.Admin
	}
	editButton := app.ItemControls(userID, isAdmin, "post", post.ID, post.AuthorID, "/blog/post?id="+post.ID+"&edit=true", "/blog/post?id="+post.ID)

	var contentSB strings.Builder
	view := postView(post)
	back := "/blog?view=" + view
	if matchesBlogView("updates", view) {
		back = "/blog"
	}
	backLabel := map[string]string{"announcements": "Latest", "reading": "Editorial", "community": "Latest", "archive": "Archive"}[view]
	if post.Private {
		back, backLabel = "/blog", "Blog"
		if post.isDraft() {
			back, backLabel = "/blog?view=drafts", "Drafts"
		}
	}
	contentSB.WriteString(`<div id="blog" class="editorial-page"><a class="editorial-back" href="` + back + `">← ` + backLabel + `</a>`)
	contentSB.WriteString(`<div class="metadata-row"><time datetime="` + post.CreatedAt.Format(time.RFC3339) + `">` + post.CreatedAt.Format("2 January 2006") + `</time><span>` + authorLink + `</span></div>`)
	if tags := formatTags(post.Tags); tags != "" {
		contentSB.WriteString(`<div class="metadata-row">` + tags + `</div>`)
	}
	if !post.UpdatedAt.IsZero() {
		contentSB.WriteString(`<div class="metadata-row"><time datetime="` + post.UpdatedAt.Format(time.RFC3339) + `">Updated ` + post.UpdatedAt.Format("2 January 2006") + `</time></div>`)
	}
	if post.Private {
		contentSB.WriteString(`<p class="text-muted text-sm">Private article</p>`)
		if userID == post.AuthorID {
			action, label := "enable", "Create share link"
			if post.ShareKey != "" {
				action, label = "disable", "Revoke share link"
				link := origin.Self() + "/blog/post?id=" + url.QueryEscape(post.ID) + "&share=" + url.QueryEscape(post.ShareKey)
				contentSB.WriteString(`<label class="field-label">Unlisted link<input readonly value="` + stdhtml.EscapeString(link) + `"></label><p class="text-muted text-sm">Anyone with this link can read this article. It is not listed publicly.</p>`)
			}
			contentSB.WriteString(`<form method="POST" class="form-actions" action="/blog/post?id=` + url.QueryEscape(post.ID) + `">` + app.CSRFField(auth.CSRFToken(r)) + `<button name="sharing" value="` + action + `">` + label + `</button><a class="btn" href="/blog/post?id=` + url.QueryEscape(post.ID) + `&amp;edit=true">Edit or publish</a></form>`)
		}
	}
	if !post.Editorial && !post.Private {
		contentSB.WriteString(`<p class="editorial-notice">` + backLabel + ` · This post is not part of Micro’s editorial publication.</p>`)
	}
	contentSB.WriteString(`<article class="reader-content record-card">` + contentHTML + `</article><div class="reading-actions">`)
	if !post.Private {
		w.Header().Set("Cache-Control", "private, no-store")
		contentSB.WriteString(app.ReadingActionItems(r, post.ID))
	}
	contentSB.WriteString(editButton + `</div>`)
	if isAdmin && !post.Private {
		action, label := "editorial", "Add to Latest"
		if generatedPost(post) {
			label = "Add to Editorial"
		}
		if post.Editorial {
			action, label = "archive", "Move to archive"
		}
		contentSB.WriteString(`<form method="POST" action="/blog/post?id=` + url.QueryEscape(post.ID) + `" class="form-actions"><input type="hidden" name="_csrf" value="` + stdhtml.EscapeString(auth.CSRFToken(r)) + `"><button type="submit" name="publication" value="` + action + `">` + label + `</button></form>`)
	}
	contentSB.WriteString(`<details class="disclosure"><summary>Comments</summary>` + renderComments(post.ID, r) + `</details></div>`)
	content := contentSB.String()

	var metadata *app.DiscoveryMetadata
	if discoverable(post) && r.URL.Query().Get("share") == "" {
		metadata = articleMetadata(post, origin.URL(r), title)
	} else {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	}
	app.Respond(w, r, app.Response{Title: title, BodyClass: "reading-page editorial-reading", HTML: content, Discovery: metadata})
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// renderComments displays comments for a post
func renderComments(postID string, r *http.Request) string {
	postComments := GetComments(postID)

	var commentsHTML strings.Builder

	// Add comment form if authenticated
	_, acc := auth.TrySession(r)
	isAuthenticated := acc != nil

	if isAuthenticated {
		commentsHTML.WriteString(fmt.Sprintf(`
			<form method="POST" action="/blog/post/%s/comment" class="form my-5">
				<textarea name="content" rows="3" placeholder="Add a comment..." required></textarea>
				<div class="form-actions">
					<button type="submit">Add Comment</button>
				</div>
			</form>
		`, postID))
	} else {
		commentsHTML.WriteString(`<p class="text-muted my-5"><a href="/login">Login</a> to add a comment</p>`)
	}

	if len(postComments) == 0 {
		commentsHTML.WriteString(`<p class="text-muted italic my-5">No comments yet. Be the first to comment!</p>`)
		return commentsHTML.String()
	}

	commentsHTML.WriteString(`<div class="mt-5">`)
	// Display newest comments first
	isAdmin := acc != nil && acc.Admin
	for i := len(postComments) - 1; i >= 0; i-- {
		comment := postComments[i]
		// Skip flagged/hidden comments unless viewer is admin.
		if !isAdmin && flag.IsHidden("comment", comment.ID) {
			continue
		}
		authorLink := comment.Author
		if comment.AuthorID != "" {
			authorLink = fmt.Sprintf(`<a href="/@%s">%s</a>`, comment.AuthorID, comment.Author)
		}

		renderedContent := app.RenderString(comment.Content)
		commentsHTML.WriteString(fmt.Sprintf(`
			<div class="p-4 bg-light rounded mb-3">
				<div class="text-muted text-xs mb-1">%s · %s</div>
				<div>%s</div>
			</div>
		`, app.TimeAgo(comment.CreatedAt), authorLink, renderedContent))
	}
	commentsHTML.WriteString(`</div>`)

	return commentsHTML.String()
}

// Linkify renders post markdown. Inline video citations stay links; replacing
// them with the whole /video page breaks sentences and nests the app in itself.
func Linkify(text string) string {
	return string(app.Render([]byte(text)))
}

// returnTo is where a finished post lands.
//
// /blog, unless the form asked for somewhere else — the compose box on a
// profile posts here, and being dropped on /blog after writing from your own
// page is the form taking you somewhere you did not ask to go.
//
// A path on this instance and nothing else. /blog is a page anybody can be
// sent a link to, so a redirect here that will forward to an arbitrary host is
// a phishing hop wearing this instance's name.
//
// # Why this is not two prefix checks
//
// It was: starts with "/", does not start with "//". That reads as complete
// and is not, because the string this function sees is not the string the
// browser follows. Browsers strip tab, newline and carriage return from a URL
// before resolving it, so "/\t/example.test" passes both checks here and then
// becomes "//example.test" — a host — in the client. A test found it; the
// prefix pair had looked obviously sufficient.
//
// So the string is parsed as a URL rather than inspected as text, and asked
// the question directly: no scheme, no host, and a path that starts at the
// root. url.Parse refuses ASCII control characters outright, which closes the
// stripping trick at the same time as the plain ones.
func returnTo(asked string) string {
	to := strings.TrimSpace(asked)
	u, err := url.Parse(to)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" ||
		!strings.HasPrefix(u.Path, "/") || strings.HasPrefix(to, "//") {
		return "/blog?view=community"
	}
	return to
}

func handlePost(w http.ResponseWriter, r *http.Request) {
	// Require authentication for posting
	sess, acc, err := auth.RequireSession(r)
	if err != nil {
		app.Unauthorized(w, r)
		return
	}

	if err := r.ParseForm(); err != nil {
		app.BadRequest(w, r, "Failed to parse form")
		return
	}

	title := strings.TrimSpace(r.FormValue("title"))
	content := strings.TrimSpace(r.FormValue("content"))
	tags := parseTags(r.FormValue("tags"))
	private := r.FormValue("visibility") == "private"

	if content == "" {
		app.BadRequest(w, r, "Content is required")
		return
	}

	// Use session and account
	_ = sess
	author := acc.Name
	authorID := acc.ID

	// Content validation: minimum and maximum length
	if len(content) < 50 {
		http.Error(w, "Post content must be at least 50 characters", http.StatusBadRequest)
		return
	}
	if len(content) > 10000 {
		http.Error(w, "Post content must not exceed 10,000 characters", http.StatusBadRequest)
		return
	}

	// Spam detection: check for common test patterns and inappropriate content
	contentLower := strings.ToLower(content)
	titleLower := strings.ToLower(title)
	combined := titleLower + " " + contentLower

	spamPatterns := []string{
		"this is a test",
		"test post",
		"testing",
		"asdf",
		"qwerty",
		"lorem ipsum",
		"topkek",
		"lmao",
		"lmfao",
		"lol",
		"haha",
		"hehe",
		"dawg",
		"bruh",
		"yolo",
	}

	for _, pattern := range spamPatterns {
		if strings.Contains(combined, pattern) && len(content) < 200 {
			http.Error(w, "Post appears to be spam or inappropriate. Please share meaningful content.", http.StatusBadRequest)
			return
		}
	}

	// Advanced spam detection: check for low-quality content
	// Allow URLs to pass through
	hasURL := strings.Contains(content, "http://") || strings.Contains(content, "https://")
	if !hasURL {
		// Count words
		wordCount := len(strings.Fields(content))

		// Require at least 3 words/spaces for non-URL content
		if wordCount < 3 {
			http.Error(w, "Post must contain at least 3 words. Share something meaningful.", http.StatusBadRequest)
			return
		}

		// Check for excessive repeated characters (e.g., "aaaaaa" or "asdfasdfasdf")
		repeatedChars := 0
		lastChar := rune(0)
		for _, char := range content {
			if char == lastChar && char != ' ' && char != '\n' {
				repeatedChars++
				if repeatedChars > 4 {
					http.Error(w, "Post contains too many repeated characters. Please share something meaningful.", http.StatusBadRequest)
					return
				}
			} else {
				repeatedChars = 0
			}
			lastChar = char
		}

		// Check character diversity (should have at least 10 unique characters for 50+ char posts)
		uniqueChars := make(map[rune]bool)
		for _, char := range strings.ToLower(content) {
			if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') {
				uniqueChars[char] = true
			}
		}
		if len(uniqueChars) < 10 {
			http.Error(w, "Post lacks character diversity. Please share something meaningful.", http.StatusBadRequest)
			return
		}
	}

	// Create the post
	if _, err := CreatePostRecord(title, content, author, authorID, tags, private); err != nil {
		http.Error(w, "Failed to save post", http.StatusInternalServerError)
		return
	}

	destination := returnTo(r.FormValue("return"))
	if private {
		destination = "/blog?view=drafts"
	}
	http.Redirect(w, r, destination, http.StatusSeeOther)
}

// CommentHandler handles comment submissions
func CommentHandler(w http.ResponseWriter, r *http.Request) {
	// Only handle /blog/post/{postID}/comment paths
	if !strings.Contains(r.URL.Path, "/comment") {
		// Not a comment path, pass through to PostHandler
		PostHandler(w, r)
		return
	}

	if r.Method != "POST" {
		app.MethodNotAllowed(w, r)
		return
	}

	// Require authentication
	sess, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	_ = sess // used for consistency

	// Extract post ID from URL path (/blog/post/{postID}/comment)
	path := strings.TrimPrefix(r.URL.Path, "/blog/post/")
	path = strings.TrimSuffix(path, "/comment")
	postID := path

	// Verify post exists
	post := GetPost(postID)
	if post == nil {
		app.NotFound(w, r, "Post not found")
		return
	}

	if err := r.ParseForm(); err != nil {
		app.BadRequest(w, r, "Failed to parse form")
		return
	}

	content := strings.TrimSpace(r.FormValue("content"))
	if content == "" {
		app.BadRequest(w, r, "Comment content is required")
		return
	}

	// Get the authenticated user
	author := acc.Name
	authorID := acc.ID

	// Create the comment
	_, err = CreateComment(postID, content, author, authorID)
	if err != nil {
		app.ServerError(w, r, "Failed to save comment")
		return
	}

	// Redirect back to the post
	http.Redirect(w, r, "/blog/post?id="+postID, http.StatusSeeOther)
}

// DeletePostsByAuthor removes all posts and comments by a user.
// Called when an account is deleted.
func DeletePostsByAuthor(authorID string) {
	mutex.Lock()
	var kept []*Post
	for _, p := range posts {
		if p.AuthorID != authorID {
			kept = append(kept, p)
		} else if err := data.Unindex(p.ID); err != nil {
			app.Log("blog", "Removing deleted account's post index: %v", err)
		}
	}
	posts = kept
	postsMap = make(map[string]*Post)
	for _, p := range posts {
		postsMap[p.ID] = p
	}
	var keptComments []*Comment
	for _, c := range comments {
		if c.AuthorID != authorID {
			keptComments = append(keptComments, c)
		}
	}
	comments = keptComments
	populateComments()
	updateCacheUnlocked()
	if err := save(); err != nil {
		app.Log("blog", "Saving account post deletion: %v", err)
	}
	if err := data.SaveJSON("comments.json", comments); err != nil {
		app.Log("blog", "Saving account comment deletion: %v", err)
	}
	mutex.Unlock()
	event.Publish(event.Event{Type: "blog_updated"})
}

func postExcerpt(markdown string) string {
	return stdhtml.EscapeString(Excerpt(markdown))
}

// Excerpt returns bounded plain text for previews, without Markdown or HTML.
// Callers escape this text for their own rendering format.
func Excerpt(markdown string) string {
	// An archive preview needs only the opening text, not a rendered copy of
	// every complete article. Bound markdown parsing even for book-length posts.
	const previewBytes = 4096
	if len(markdown) > previewBytes {
		end := previewBytes
		for end > 0 && !utf8.RuneStart(markdown[end]) {
			end--
		}
		markdown = markdown[:end]
	}
	z := html.NewTokenizer(strings.NewReader(string(app.RenderNoImages([]byte(markdown)))))
	var text strings.Builder
	for {
		t := z.Next()
		if t == html.ErrorToken {
			break
		}
		if t == html.TextToken {
			text.Write(z.Text())
			text.WriteByte(' ')
		}
	}
	runes := []rune(strings.Join(strings.Fields(text.String()), " "))
	if len(runes) > 260 {
		runes = append(runes[:260], '…')
	}
	return string(runes)
}

// Operators can select or archive any public post. Shared system digests start
// in Editorial; other posts require explicit selection.
func selectEditorial(id string, selected bool) error {
	mutex.Lock()
	defer mutex.Unlock()
	post := postsMap[id]
	if post == nil {
		return fmt.Errorf("post not found")
	}
	if selected && post.Private {
		return fmt.Errorf("make the post public before changing its publication")
	}
	previous, previousCommunity := post.Editorial, post.Community
	post.Editorial = selected
	if !selected {
		post.Community = false
	}
	if err := save(); err != nil {
		post.Editorial, post.Community = previous, previousCommunity
		return err
	}
	updateCacheUnlocked()
	return nil
}

// Missing community metadata keeps legacy content archived without a migration.
// Editorial selection takes precedence over a post's original community placement.
func publication(editorial, community bool) string {
	if editorial {
		return "editorial"
	}
	if community {
		return "community"
	}
	return "archive"
}

func setShareKey(id, owner string, enabled bool) error {
	mutex.Lock()
	defer mutex.Unlock()
	p := postsMap[id]
	if p == nil || p.AuthorID != owner {
		return fmt.Errorf("post not owned")
	}
	old := p.ShareKey
	if enabled {
		if old != "" {
			return nil
		}
		var key [32]byte
		if _, err := rand.Read(key[:]); err != nil {
			return err
		}
		p.ShareKey = hex.EncodeToString(key[:])
	} else {
		p.ShareKey = ""
	}
	if err := save(); err != nil {
		p.ShareKey = old
		return err
	}
	return nil
}
