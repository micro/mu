package agent

// The agents this instance ships with, listed where somebody can find them.
//
// # Signed out only, because signed in the roster already draws them
//
// This started as a second listing under your own agents, on the strength of a
// comment on the roster page saying the instance's agents were not listed
// there. They were: the loop over PlatformNames has drawn a row per built-in
// for a long time, and the comment underneath it was stale prose describing a
// state the code had since left. So Micro and Code appeared twice on one page.
//
// The lesson is not about agents. A comment that disagrees with the code five
// lines above it is worse than no comment, because it is read as a fact about
// the present and acted on — which is exactly what happened.
//
// What is left here is the page a stranger gets. They have no roster, so
// bouncing them to /login sends them to something empty by definition; "here is
// what this instance can already do, and the address of each" is a real answer,
// and it is the same argument /contact makes. See client.All, which exists
// because a way in that nothing enumerates quietly stops being maintained.

import (
	"html"
	"strings"

	"mu/agent/micro"
)

// Builtin is one of the instance's own agents, as a page needs it.
type Builtin struct {
	ID          string
	Name        string
	Description string
	// Address is agent+<name>@<domain>, or "" on an instance with no mail
	// domain — where there is nothing to write to, the row does not claim
	// otherwise.
	Address string
	// Example is one thing worth asking it, in its own words. The first of the
	// agent's own Examples, which is also the placeholder on its page.
	Example string
}

// Builtins is every agent this instance ships, sorted, default first.
//
// Default first because it is the one to try: somebody reading this list is
// deciding whether to write to a specialist at all, and the general one is the
// answer for most of them.
func Builtins() []Builtin {
	var out []Builtin
	for _, id := range PlatformNames() {
		a := micro.Get(id)
		if a == nil {
			continue
		}
		b := Builtin{
			ID:          a.ID,
			Name:        strings.TrimSpace(a.Name),
			Description: strings.TrimSpace(a.Description),
			Address:     PlatformAddress(a.ID),
		}
		if b.Name == "" {
			b.Name = a.ID
		}
		if len(a.Examples) > 0 {
			b.Example = strings.TrimSpace(a.Examples[0])
		}
		out = append(out, b)
	}
	return out
}

// builtinsSection renders them, for the signed-out page.
//
// It took a `mine` flag once, to say "these come with the instance rather than
// being yours" on the signed-in roster — which turned out to be a second copy
// of a list that page had been drawing all along. One caller and one value is a
// decision wearing a choice's clothes, so the flag went with the duplicate.
//
// Empty on an instance with none registered, which is a build that has not
// loaded the platform agents rather than a state anybody is in.
func builtinsSection() string {
	list := Builtins()
	if len(list) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString(`<div class="card-grid">`)
	for _, a := range list {
		b.WriteString(`<article class="record-card"><h2><a href="` + html.EscapeString(Path("", a.ID)) + `">` + html.EscapeString(a.Name) + `</a></h2>`)
		if a.Description != "" {
			b.WriteString(`<p>` + html.EscapeString(a.Description) + `</p>`)
		}
		if a.Example != "" {
			b.WriteString(`<p class="text-secondary">Try asking: &ldquo;` + html.EscapeString(a.Example) + `&rdquo;</p>`)
		}
		b.WriteString(`</article>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

// builtinsPage is the whole page for somebody with no account.
//
// A stranger has no roster, so the login form this used to be was a door with
// nothing behind it that they could see. What this instance can already do, and
// the address of each, is a better answer — and it is the same argument the
// contact card makes: the question "how do I use this" should not need an
// account to ask.
func builtinsPage() string {
	return `<p class="text-secondary">Ask Micro for help, or create an assistant with its own instructions and tools.</p>` + builtinsSection() +
		`<section class="record-card"><h2>Make your own assistant</h2><p>Choose its name, describe what it should do and select the services it can use.</p><div class="form-actions"><a class="btn btn-primary" href="/login?redirect=%2Fagents">Sign in to your agents</a><a class="btn" href="/signup">Create an account</a></div></section>`
}
