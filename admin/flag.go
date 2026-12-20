package admin

import (
	"fmt"
	"html"
	"net/http"
	"strings"

	"mu/agent/modbot"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/flag"
)

// Re-export types from moderation subsystem for backward compatibility
// in admin dashboard handlers.
type PostContent = flag.PostContent
type FlaggedItem = flag.FlaggedItem
type ContentDeleter = flag.ContentDeleter

// Import blog to get new account blog posts - will be set by blog package to avoid circular import
var GetNewAccountBlog func() []PostContent

// RefreshBlogCache is set by blog package to refresh cache after account approval
var RefreshBlogCache func()

// Delegated functions — building blocks should import internal/flag directly.
// These exist only so admin's own handlers can call them.
//
// SetAnalyzer and CheckContent are gone with the analyzer: deciding that a
// paragraph is spam is a judgement and lives in agent/modbot now, while this
// package and internal/flag keep the record. The comment above said
// "internal/moderation", which no package has ever been called — a re-export
// list is exactly where a name goes stale unnoticed.
var (
	RegisterDeleter = flag.RegisterDeleter
	IsHidden        = flag.IsHidden
)

// AdminFlag is not re-exported. It stuttered — admin.AdminFlag says the
// package twice at the call site — and it had no callers at all: the only
// thing that hides content without a person pressing a button is
// agent/modbot, which calls flag.AdminFlag directly.
//
// A re-export with no callers is the easiest kind of stutter to make and the
// easiest to miss, because nothing reads it.

func Load() {
	flag.Load()
}

// ============================================
// HTTP HANDLERS
// ============================================

// FlagHandler handles flag submissions
func FlagHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var contentType, contentID string

	if app.SendsJSON(r) {
		var req struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		}
		if err := app.DecodeJSON(r, &req); err != nil {
			app.RespondError(w, http.StatusBadRequest, "invalid json")
			return
		}
		contentType = req.Type
		contentID = req.ID
	} else {
		contentType = r.FormValue("type")
		contentID = r.FormValue("id")
	}

	if contentID == "" || contentType == "" {
		http.Error(w, "Content ID and type required", http.StatusBadRequest)
		return
	}

	// Get the authenticated user
	flagger := "Anonymous"
	_, acc := auth.TrySession(r)
	if acc != nil {
		flagger = acc.ID
	}

	// An authenticated operator can hide content directly, including an
	// item they previously approved. Ordinary reports retain the vote threshold.
	count, alreadyFlagged, err := 0, false, error(nil)
	if acc != nil && acc.Admin {
		switch contentType {
		case "post", "app", "comment", "social":
			err = modbot.HidePublication(contentType, contentID)
		default:
			err = flag.AdminFlag(contentType, contentID, acc.ID)
		}
		count = 3
	} else {
		count, alreadyFlagged, err = flag.Add(contentType, contentID, flagger)
	}
	if err != nil {
		http.Error(w, "Failed to flag content", http.StatusInternalServerError)
		return
	}

	if alreadyFlagged {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"success": false, "message": "Already flagged"}`))
		return
	}

	// Refresh cache if content was hidden
	if count >= 3 {
		if deleter, ok := flag.Deleter(contentType); ok {
			deleter.RefreshCache()
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"success": true, "count": ` + fmt.Sprintf("%d", count) + `}`))
}

// FlaggedHandler shows all flagged content
func FlaggedHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		handleFlagged(w, r)
		return
	}

	// Check if user is admin
	_, acc, err := auth.RequireAdmin(r)
	if err != nil {
		app.Forbidden(w, r, "Admin access required")
		return
	}

	_ = acc // acc.Admin is always true here
	auth.SetCSRFCookie(w, r)

	flaggedItems := flag.All()

	filter := `<a class="btn" href="/admin/flagged?source=social">Include imported social content</a>`
	if r.URL.Query().Get("source") == "social" {
		filter = `<a class="btn" href="/admin/flagged">Hide imported social content</a>`
	}
	var itemsList []string
	for _, item := range flaggedItems {
		if item.ContentType == "social" && r.URL.Query().Get("source") != "social" {
			if _, ok := modbot.Publication("social", item.ContentID); !ok {
				continue
			}
		}
		if item.ContentType == "post" || item.ContentType == "comment" || item.ContentType == "app" {
			if _, ok := modbot.Publication(item.ContentType, item.ContentID); !ok {
				continue
			}
		}
		var contentHTML string
		var title string
		var author string
		var createdAt string

		// Get content from the appropriate handler
		if deleter, ok := flag.Deleter(item.ContentType); ok {
			content := deleter.Get(item.ContentID)
			switch item.ContentType {
			case "post", "comment", "app":
				if post, ok := content.(PostContent); ok {
					title = html.EscapeString(post.Title)
					if title == "" {
						title = "Untitled"
					}
					text := post.Content
					if len(text) > 300 {
						text = text[:300] + "..."
					}
					contentHTML = fmt.Sprintf(`<p class="whitespace-pre-wrap">%s</p>`, html.EscapeString(text))
					author = html.EscapeString(post.Author)
					createdAt = app.TimeAgo(post.CreatedAt)
				}
			case "social":
				if post, ok := content.(PostContent); ok {
					title = "Social thread"
					contentHTML = "<p class=\"whitespace-pre-wrap\">" + html.EscapeString(post.Content) + "</p>"
					author = html.EscapeString(post.Author)
					createdAt = app.TimeAgo(post.CreatedAt)
				}
			case "news":
				title = "News Article"
				contentHTML = `<p>[News content]</p>`
			case "video":
				title = "Video"
				contentHTML = `<p>[Video content]</p>`
			}
		}

		status := "Under review"
		if item.Flagged {
			status = "Hidden"
		}

		actionButtons := fmt.Sprintf(`
				<form class="form-action" method="POST" action="/admin/flagged">
					<input type="hidden" name="action" value="approve">
					<input type="hidden" name="type" value="%s">
					<input type="hidden" name="id" value="%s">
					<button type="submit" class="btn">Approve</button>
				</form>
				<form class="form-action" method="POST" action="/admin/flagged" onsubmit="event.preventDefault(); muConfirm('Permanently delete this content?').then(function(ok){if(ok)event.target.submit()})">
					<input type="hidden" name="action" value="delete">
					<input type="hidden" name="type" value="%s">
					<input type="hidden" name="id" value="%s">
					<button type="submit" class="btn-danger">Delete</button>
				</form>`,
			html.EscapeString(item.ContentType), html.EscapeString(item.ContentID),
			html.EscapeString(item.ContentType), html.EscapeString(item.ContentID))

		if item.ContentType == "comment" {
			actionButtons = strings.Split(actionButtons, `<form class="form-action" method="POST" action="/admin/flagged" onsubmit=`)[0]
		}
		html := fmt.Sprintf(`<div class="card page-stack">
			<div>
				<span class="status-badge">%s</span>
				<h3>%s</h3>
			</div>
			%s
			<div class="text-sm text-muted">
				%s by %s · Flags: %d · Status: %s<br>
				Flagged by: %s
			</div>
			<div class="form-actions">
				%s
				<a href="/%s?id=%s" target="_blank" class="btn">View</a>
			</div>
		</div>`,
			item.ContentType,
			title,
			contentHTML,
			createdAt,
			author,
			item.FlagCount,
			status,
			html.EscapeString(strings.Join(item.FlaggedBy, ", ")),
			actionButtons,
			getViewPath(item.ContentType),
			item.ContentID)

		itemsList = append(itemsList, html)
	}

	listHTML := "<p class='text-muted'>No flagged content</p>"
	if len(itemsList) > 0 {
		listHTML = strings.Join(itemsList, "\n")
	}

	// Get new account blog posts section
	newAccountPostsHTML := ""
	if GetNewAccountBlog != nil {
		newPosts := GetNewAccountBlog()
		if len(newPosts) > 0 {
			var newPostsList []string
			for _, post := range newPosts {
				title := post.Title
				if title == "" {
					title = "Untitled"
				}

				content := post.Content
				if len(content) > 300 {
					content = content[:300] + "..."
				}

				item := fmt.Sprintf(`<div class="card page-stack">
				<div>
					<span class="status-badge">post</span>
					<h3>%s</h3>
				</div>
				<p class="whitespace-pre-wrap">%s</p>
				<div class="text-sm text-muted">
					%s by %s · New Account (&lt; 24h) · Hidden from homepage
				</div>
				<div class="form-actions">
					<form class="form-action" method="POST" action="/admin/flagged">
						<input type="hidden" name="action" value="approve_account">
						<input type="hidden" name="type" value="post">
						<input type="hidden" name="id" value="%s">
						<button type="submit" class="btn">Approve</button>
					</form>
					<form class="form-action" method="POST" action="/admin/flagged" onsubmit="event.preventDefault(); muConfirm('Flag this post?').then(function(ok){if(ok){fetch('/admin/flag',{method:'POST',headers:{'Content-Type':'application/json'},credentials:'same-origin',body:JSON.stringify({type:'post',id:'%s'})}).then(r=>r.json()).then(d=>{if(d.success){location.reload()}else{alert(d.message||'Failed')}}).catch(()=>alert('Error'))}});return false;">
						<button type="submit" class="btn-danger">Flag</button>
					</form>
					<a href="/blog/post?id=%s" target="_blank" class="btn">View</a>
				</div>
			</div>`,
					title,
					content,
					app.TimeAgo(post.CreatedAt),
					post.Author,
					post.AuthorID,
					post.ID,
					post.ID)

				newPostsList = append(newPostsList, item)
			}

			newAccountPostsHTML = fmt.Sprintf(`
				<h2 class="mt-6">New Account Blog Posts (< 24 hours old)</h2>
				<p class="text-muted mb-4">These blog posts are hidden from the public homepage but can still be flagged if inappropriate.</p>
				<div id="new-account-blog" class="page-stack">
					%s
				</div>`, strings.Join(newPostsList, "\n"))
		}
	}

	// No <h2>Flagged Content</h2>, and no banner repeating the page's own name
	// above it. The shell draws the title; what is left here is the one thing a
	// reader does not already know — the rule that hides something at three
	// flags — said once, in a sentence.
	content := fmt.Sprintf(`<div class="page-action">`+filter+`</div><div id="flagged" class="page-stack">
		<h2>Reports and hidden content</h2>
		<p class="text-sm text-muted">Reports from people and automatic checks appear here. Three reports hide an item. Modbot reviews public content in context, and an operator can hide or restore it. A mention or quotation alone is not grounds for removal. Deleting is permanent.</p>
		<div id="flagged-content" class="page-stack">
			%s
		</div>
		%s
	</div>`, listHTML, newAccountPostsHTML)

	if !modbot.Configured() {
		content = `<p class="text-sm text-muted">Automatic AI review is off. Community reports and operator review remain available.</p>` + content
	}
	app.Respond(w, r, app.Response{Title: "Modbot", Description: "Public content review and reports", HTML: modbotQueueHTML(r) + content})
}

func getViewPath(contentType string) string {
	switch contentType {
	case "post":
		return "blog/post"
	case "news":
		return "news"
	case "video":
		return "video"
	default:
		return ""
	}
}

func handleFlagged(w http.ResponseWriter, r *http.Request) {
	action := r.FormValue("action")
	contentType := r.FormValue("type")
	contentID := r.FormValue("id")

	if contentID == "" || contentType == "" {
		app.BadRequest(w, r, "Content ID and type required")
		return
	}

	_, _, err := auth.RequireAdmin(r)
	if err != nil {
		app.Forbidden(w, r, "Admin access required")
		return
	}

	switch action {
	case "modbot_approve", "modbot_hide":
		if !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Could not verify form")
			return
		}
		if err := modbot.Resolve(r.FormValue("key"), action == "modbot_hide"); err != nil {
			app.BadRequest(w, r, "Review changed or could not be resolved")
			return
		}
		http.Redirect(w, r, "/admin/flagged", http.StatusSeeOther)
	case "approve":
		revision := ""
		if c, ok := modbot.Publication(contentType, contentID); ok {
			revision = c.Revision
		}
		if err := flag.ApproveRevision(contentType, contentID, revision); err != nil {
			app.BadRequest(w, r, "Could not approve content")
			return
		}
		http.Redirect(w, r, "/admin/flagged", http.StatusSeeOther)

	case "delete":
		if contentType == "comment" {
			app.BadRequest(w, r, "Comments can be hidden or restored.")
			return
		}
		if contentType == "post" || contentType == "app" || contentType == "social" {
			if _, ok := modbot.Publication(contentType, contentID); !ok {
				app.BadRequest(w, r, "Public resource not found")
				return
			}
		}
		if err := flag.Delete(contentType, contentID); err != nil {
			app.BadRequest(w, r, "Could not delete content")
			return
		}
		http.Redirect(w, r, "/admin/flagged", http.StatusSeeOther)

	case "approve_account":
		if err := auth.ApproveAccount(contentID); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if RefreshBlogCache != nil {
			RefreshBlogCache()
		}
		http.Redirect(w, r, "/admin/flagged", http.StatusSeeOther)

	default:
		http.Error(w, "Invalid action", http.StatusBadRequest)
	}
}
