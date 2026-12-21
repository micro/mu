package inbox

// /@somebody is the person: their explicitly published work, and, for a
// signed-in viewer, the relationship. Only accounts with visible public work
// get a guest projection, including their chosen public status. Presence, contact
// actions, private apps and correspondence remain in the authenticated view.

import (
	"html"
	"net/http"
	"net/url"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/origin"
	"mu/internal/thread"
	"mu/internal/user"
	"mu/service/blog"
	"mu/service/social"
)

// PersonHandler serves /@name.
func PersonHandler(w http.ResponseWriter, r *http.Request) {
	name := strings.ToLower(strings.Trim(strings.TrimPrefix(r.URL.Path, "/@"), "/"))
	if name == "" {
		http.Redirect(w, r, "/inbox", http.StatusSeeOther)
		return
	}

	_, acc := auth.TrySession(r)
	them, err := auth.GetAccount(name)
	if err != nil {
		if acc == nil {
			app.RedirectToLogin(w, r)
		} else {
			app.NotFound(w, r, "nobody here is called @"+name)
		}
		return
	}
	updates, articles := social.AuthorPreview(them.ID), blog.AuthorPreview(them.ID)
	w.Header().Set("Cache-Control", "private, no-store")
	if acc == nil {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			app.Unauthorized(w, r)
			return
		}
		publishedApps := personApps(them.ID, "")
		if updates == "" && articles == "" && publishedApps == "" {
			app.RedirectToLogin(w, r)
			return
		}
		canonical := origin.URL(r) + "/@" + url.PathEscape(them.ID)
		app.Respond(w, r, app.Response{
			Discovery:   &app.DiscoveryMetadata{Canonical: canonical, Title: profileTitle(them), Description: "Publications by @" + them.ID, Type: "profile", StructuredData: map[string]any{"@context": "https://schema.org", "@type": "ProfilePage", "url": canonical, "mainEntity": map[string]any{"@type": "Person", "name": profileTitle(them), "url": canonical}}},
			Title:       profileTitle(them),
			Description: "Publications by @" + them.ID,
			HTML: `<div class="ib-person page-stack">` + publicProfileHeader(them) +
				personPublications(them.ID, updates, articles, false) + publishedApps + `</div>`,
		})
		return
	}

	// Your own page is a page.
	//
	// It redirected to /inbox, on the argument that mail to your own address is
	// just mail so this would be a page of everything you have ever been sent.
	// True while this was only a correspondence — and it is a profile now, so
	// the thing at /@you is you, which is the one identity on this instance you
	// cannot currently look at. Clicking your own name in /users and landing in
	// your inbox is the report that found it.
	you := them.ID == acc.ID
	if r.Method == http.MethodPost {
		if !you {
			http.Error(w, "You can only edit your own status.", http.StatusForbidden)
			return
		}
		if r.FormValue("action") != "status" {
			http.Error(w, "Unknown action", http.StatusBadRequest)
			return
		}
		statusHandler(w, r)
		return
	}

	var convs []thread.Thread
	if !you {
		convs = thread.With(acc.ID, namesFor(them.ID)...)
	}

	title := them.Name
	if strings.TrimSpace(title) == "" {
		title = "@" + them.ID
	}
	handle := "@" + them.ID

	var b strings.Builder
	b.WriteString(`<div class="ib-person page-stack">`)
	b.WriteString(profileHeader(r, them, you))
	b.WriteString(personPublications(them.ID, updates, articles, you))
	b.WriteString(personApps(them.ID, acc.ID))
	// New message belongs on a page that already has one.
	//
	// On an empty page it was the fourth thing saying the same thing: the name,
	// "Your conversation with @x", a New message pill, "Nothing between you and
	// @x yet", and a Start a conversation button — five lines for one available
	// action, three of them naming the same person. Reported exactly that way.
	//
	// Where there are conversations it earns its place, because there it means
	// "a different one from these".
	head := `<section class="section-card section-stack"><h2>Connect</h2>` + reachTo(handle) + `</section>`

	// Nobody you have spoken to yet is still a page.
	//
	// This redirected to /inbox/new, on the reasoning that the empty state of a
	// conversation is a blank message and there was no sense keeping two compose
	// screens. What that does to a reader is different from what it does on
	// paper: you click @micro expecting to see @micro, and the address bar says
	// /inbox/new. The page you asked for is gone, and nothing explains that you
	// were sent somewhere. A redirect is the wrong shape for an empty state —
	// the empty state of a thing is that thing, empty.
	//
	// So the page stands, says whose it is, and offers the one action.
	if you {
		b.WriteString(`</div>`)
		app.Respond(w, r, app.Response{
			Title:       title,
			Description: handle + " on this instance",
			HTML:        b.String(),
		})
		return
	}

	if len(convs) == 0 {
		b.WriteString(`<section class="section-card section-stack"><h2>Connect</h2>` +
			`<p>Nothing between you yet.</p>` + reachTo(handle) + `</section></div>`)
		app.Respond(w, r, app.Response{
			Title:       title,
			Description: "Your conversation with " + title,
			HTML:        b.String(),
		})
		return
	}

	// All of them, as a list. None of them rendered whole.
	//
	// The newest one used to be printed in full at the top with the rest listed
	// under it, which made the page two things at once: a profile for one line
	// and a conversation for the rest of the screen. Three costs, and the middle
	// one is why it had to go.
	//
	// The page stopped being about the person. Everything a profile says — who
	// they are, whether they are here, how to reach them — was a strip above a
	// wall of messages, so the answer to "who is @henrik" was buried under the
	// answer to "what did we last say".
	//
	// It picked one channel and gave it the screen. Somebody who has written to
	// you by mail and by WhatsApp has two conversations, and rendering the newest
	// whole declares that one the real one because it happened most recently.
	//
	// And it was a second reader. /inbox?id= renders a conversation, with its
	// reply box and its threading and its read-marking; this had its own copy of
	// that call with its own arguments, so a fix to one was a fix to one. There
	// is one page that reads a conversation, and this points at it.
	b.WriteString(head)
	b.WriteString(conversationsWith(title, convs))
	b.WriteString(`</div>`)

	app.Respond(w, r, app.Response{
		Title:       title,
		Description: "Your conversation with " + title,
		HTML:        b.String(),
	})
}

// reachTo opens private chat or a mail draft for this person.
func reachTo(handle string) string {
	to := html.EscapeString(url.QueryEscape(handle))
	who := html.EscapeString(url.QueryEscape(strings.TrimPrefix(handle, "@")))
	return `<div class="form-actions"><a class="btn" href="/chat?with=` + who + `">` +
		iconChat + `Chat</a>` +
		`<a class="btn btn-quiet" href="/inbox/new?to=` + to + `">` +
		iconMail + `Mail</a></div>`
}

// iconChat is a speech bubble.
//
// The pair earns its keep: the shapes separate now from later faster than the
// words do, and the words say which is which for anybody who does not read
// icons. Both use the shared compact button treatment.
const iconChat = `<svg class="button-icon" viewBox="0 0 16 16" aria-hidden="true">` +
	`<path d="M14 9.5a1.5 1.5 0 0 1-1.5 1.5H6l-3 2.5V11H3.5A1.5 1.5 0 0 1 2 9.5v-6A1.5 1.5 0 0 1 3.5 2h9A1.5 1.5 0 0 1 14 3.5z" ` +
	`fill="none" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/></svg>`

// iconMail is an envelope, drawn rather than fetched.
//
// Inline SVG because it is two lines of markup and the alternative is a request
// for an image that has to exist, be cached and be found again by whoever moves
// it. currentColor so it takes the button's own colour rather than needing one
// of its own for every place a button appears.
const iconMail = `<svg class="button-icon" viewBox="0 0 16 16" aria-hidden="true">` +
	`<rect x="1.5" y="3.5" width="13" height="9" rx="1.5" fill="none" ` +
	`stroke="currentColor" stroke-width="1.3"/>` +
	`<path d="M2 4.5l6 4 6-4" fill="none" stroke="currentColor" ` +
	`stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/></svg>`

// personFacts is the two things a profile says about somebody that are true
// whether or not you have ever spoken: since when, and whether they are about.
//
// Both are facts this instance already held and neither was on any page. The
// join date is what turns a handle into a person with a history here — "@sara,
// since March" is somebody who was here before you, and that is most of what
// you want to know about a name you do not recognise. Presence is the other
// half, and it is the half that decides whether writing to them is a message
// or a conversation.
//
// Above the way to write to them on purpose. Knowing they are here changes what
// you do next; finding out afterwards does not.
//
// Silent about presence rather than saying "Offline". Most people are, most of
// the time, so the word would be on this page nearly always and would be the
// loudest thing on it — the same argument that keeps Home's brief quiet on a
// quiet day. Here is worth saying; not here is the default.
func personFacts(them *auth.Account) string {
	// No join date.
	//
	// It was the first fact this page said about somebody and it is the least
	// useful one: when an account was made says nothing about the person, does
	// not change what you would do next, and on an instance a year old it says
	// the same thing about nearly everybody. It was reached for because a
	// profile felt like it ought to have a fact under the name, which is the
	// wrong reason to put anything on a page.
	//
	// What is left is presence, which is about right now and is the one thing
	// here that changes what you do.
	var parts []string
	for _, id := range auth.OnlineUsers() {
		if id == them.ID {
			parts = append(parts, `<p class="ib-person-fact ib-person-live">`+
				`<span class="here-dot"></span>Here now</p>`)
			break
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "")
}

// conversationsWith is everything you have with one person.
//
// Named for what they are rather than "Threads". Somebody who has written to
// you by mail and by WhatsApp has two of these, and the useful thing to say is
// which channel each one is, because that is the difference a reader is
// actually navigating by.
//
// This was alsoWith, and it started at the second conversation because the
// first was printed above it in full. All of them now, on the argument in the
// handler: a profile lists what you have with somebody and /inbox?id= is the
// page that reads one.
//
// Channel and date on the right, the way the inbox rows put them there, so the
// subjects line up as a column somebody can run an eye down.
func conversationsWith(who string, convs []thread.Thread) string {
	if len(convs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<section class="section-card section-stack"><h2>Conversations with ` +
		html.EscapeString(who) + `</h2><ul class="addr-list">`)
	for i := range convs {
		t := convs[i]
		subject := strings.TrimSpace(t.Subject)
		if subject == "" {
			subject = "Untitled"
		}
		b.WriteString(`<li><a href="/inbox?id=` + html.EscapeString(url.QueryEscape(t.ID)) + `">` +
			html.EscapeString(subject) + `</a>` +
			`<span class="inline-row text-muted"><span class="pill">` +
			html.EscapeString(app.ClientName(t.Client)) + `</span>` +
			`<span class="ib-person-when">` + html.EscapeString(app.TimeAgo(t.Updated)) +
			`</span></span></li>`)
	}
	b.WriteString(`</ul></section>`)
	return b.String()
}

func profileTitle(person *auth.Account) string {
	if name := strings.TrimSpace(person.Name); name != "" {
		return name
	}
	return "@" + person.ID
}

// A public status is part of the public profile. Account avatar, presence,
// contact information and actions remain in the authenticated view.
func publicProfileHeader(person *auth.Account) string {
	identity := &auth.Account{ID: person.ID, Name: person.Name}
	return `<section class="section-card section-stack"><div class="inline-row items-center">` +
		app.Avatar(identity) + `<div><h2>` + html.EscapeString(profileTitle(person)) +
		`</h2><span class="text-muted">@` + html.EscapeString(person.ID) + `</span></div></div>` + profileStatus(user.PublicStatus(person.ID)) + `</section>`
}

func profileStatus(status string) string {
	if status != "" {
		return `<p class="profile-status-text">` + html.EscapeString(status) + `</p>`
	}
	return ""
}

func personPublications(owner, updates, articles string, own bool) string {
	var b strings.Builder
	for _, section := range []struct{ title, path, body, create, empty string }{
		{"Social", "/social", updates, "/social", "Post an update"},
		{"Blog", "/blog", articles, "/blog?write=true", "Write a post"},
	} {
		if section.body == "" && !own {
			continue
		}
		b.WriteString(`<section class="section-card section-stack"><div class="section-card-head"><h2>` + section.title + `</h2>`)
		if section.body != "" {
			b.WriteString(`<a class="section-more" href="` + section.path + `?author=` + url.QueryEscape(owner) + `">View all</a>`)
		} else {
			b.WriteString(`<a class="section-more" href="` + section.create + `">` + section.empty + `</a>`)
		}
		b.WriteString(`</div>` + section.body)
		if section.body == "" {
			b.WriteString(`<p class="text-muted">No public posts yet.</p>`)
		}
		b.WriteString(`</section>`)
	}
	return b.String()
}

func profileHeader(r *http.Request, person *auth.Account, own bool) string {
	var b strings.Builder
	// Account photos are private. Use the display initial for visitors.
	identity := &auth.Account{ID: person.ID, Name: person.Name}
	if own {
		identity.Avatar = person.Avatar
	}
	b.WriteString(`<section class="section-card section-stack"><div class="section-card-head items-center"><div class="inline-row items-center">` + app.Avatar(identity) + `<div>`)
	if name := strings.TrimSpace(person.Name); name != "" {
		b.WriteString(`<h2>` + html.EscapeString(name) + `</h2><span class="text-muted">@` + html.EscapeString(person.ID) + `</span>`)
	} else {
		b.WriteString(`<h2>@` + html.EscapeString(person.ID) + `</h2>`)
	}
	b.WriteString(`</div></div>`)
	if own {
		b.WriteString(`<a class="section-more" href="/account#profile">Edit profile</a>`)
	}
	b.WriteString(`</div>`)
	b.WriteString(personFacts(person))
	if own {
		b.WriteString(statusForm(r, person.ID))
	} else {
		b.WriteString(profileStatus(user.Status(person.ID)))
	}
	b.WriteString(`</section>`)
	return b.String()
}

// namesFor is every way this instance's record might name one of its accounts.
//
// The id, the address mail reaches them at, and their display name — a
// conversation records whichever the channel knew, and a page that matched only
// one of them would be empty for somebody you have plainly been talking to.
//
// The address through the same resolution the To box uses, so the two agree by
// construction: if writing to @henrik reaches an address, that address is one
// this page looks for.
func namesFor(accountID string) []string {
	out := []string{accountID}
	if addr, ok := addressOfPerson("@" + accountID); ok {
		out = append(out, addr)
	}
	if acc, err := auth.GetAccount(accountID); err == nil {
		if n := strings.TrimSpace(acc.Name); n != "" {
			out = append(out, n)
		}
	}
	return out
}
