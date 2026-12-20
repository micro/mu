package app

import (
	"mu/internal/auth"
	"strings"
	"testing"
)

func TestAppShellKeepsPublicFooterOutOfSignedInPages(t *testing.T) {
	for _, path := range []string{"/home", "/docs", "/mail", "/chat", "/sms", "/work"} {
		page := ConsoleHTML("Page", "<p>Content</p>", &auth.Account{ID: "shell-reader"}, path)
		if strings.Contains(page, `aria-label="Site information"`) {
			t.Fatalf("website footer on %s", path)
		}
		if !strings.Contains(page, `class="brand" aria-label="Micro home">Mu</a>`) || !strings.Contains(page, `aria-label="Main navigation"`) {
			t.Fatalf("missing app identity/navigation on %s", path)
		}
	}
	page := ConsoleHTML("About", "<p>About Micro</p>", nil, "/about")
	if !strings.Contains(page, `aria-label="Site information"`) {
		t.Fatal("public website lost its footer")
	}
	for _, want := range []string{
		`class="brand" aria-label="Micro home">Mu</a>`,
		`<title>About | Micro</title>`,
		`<meta name="application-name" content="Micro">`,
		`<meta name="apple-mobile-web-app-title" content="Micro">`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("public shell lost wordmark or product identity: %s", want)
		}
	}
}

func TestPublicPagesRetainFooterForSignedInReaders(t *testing.T) {
	for _, path := range []string{"/", "/about", "/contact", "/pricing", "/privacy", "/status", "/blog", "/blog/post?id=123"} {
		page := ConsoleHTML("Public page", "<p>Content</p>", &auth.Account{ID: "reader"}, path)
		if !strings.Contains(page, `aria-label="Site information"`) {
			t.Fatalf("missing public footer on %s", path)
		}
	}
}

func TestSignedInShellPreservesContentLayoutClasses(t *testing.T) {
	page := renderShell("en", "Article", "", "reading-page editorial-reading", "<p>Article</p>", &auth.Account{ID: "reader"}, "/work", "/work")
	if !strings.Contains(page, `class="document-page reading-page editorial-reading signed-in"`) {
		t.Fatal("lost content or account layout classes")
	}
	if strings.Contains(page, `class="runtime-brand"`) || !strings.Contains(page, `aria-label="Micro home">Mu</a>`) {
		t.Fatal("expected one shared Mu header wordmark")
	}
}

// The account menu is identity and administration only.
func TestAccountMenuOrder(t *testing.T) {
	for _, admin := range []bool{false, true} {
		page := ConsoleHTML("Home", "", &auth.Account{ID: "menu-reader", Admin: admin}, "/home")
		_, menu, ok := strings.Cut(page, `class="account-menu-links"`)
		menu, _, end := strings.Cut(menu, "</details>")
		if !ok || !end {
			t.Fatal("account menu missing")
		}
		want := []string{`href="/account"`, `href="/@menu-reader"`}
		if admin {
			want = append(want, `href="/admin"`)
		} else if strings.Contains(menu, `href="/admin"`) {
			t.Fatal("Admin link exposed to non-admin")
		}
		want = append(want, `href="/logout"`)
		for _, product := range []string{"/studio", "/services", "/home?view=kids"} {
			if strings.Contains(menu, `href="`+product+`"`) {
				t.Fatalf("product destination %s leaked into account menu", product)
			}
		}
		last := -1
		for _, link := range want {
			i := strings.Index(menu, link)
			if i <= last {
				t.Fatalf("menu link absent/out of order: %s", link)
			}
			last = i
		}
	}
}

func TestPrimaryWorkspaceDestinations(t *testing.T) {
	for _, tc := range []struct{ path, destination string }{
		{"/home", "Home"}, {"/inbox?id=abc", "Inbox"}, {"/agent?view=chats", "Inbox"}, {"/inbox?view=chats", "Inbox"}, {"/chats", "Inbox"}, {"/chats/new", "Inbox"}, {"/chats?agent=micro", "Agents"}, {"/agent?view=new-chat", "Inbox"}, {"/agent?view=chats&agent=micro", "Agents"},
		{"/agents?view=scheduled", "Agents"}, {"/agent/micro?session=abc", "Agents"},
		{"/?session=abc", "Agents"}, {"/chat?id=dm_example", "Inbox"}, {"/work?id=abc", "Agents"},
		{"/apps/example", "Apps"}, {"/studio", "Studio"}, {"/home?view=kids", "Apps"}, {"/services", "Services"}, {"/home/library", "Home"}, {"/home/apps", "Apps"}, {"/contacts", "Services"}, {"/contacts?new=1", "Services"}, {"/contacts/import", "Services"}, {"/groups?id=x", "Services"}, {"/mail", "Inbox"}, {"/agent/new", "Studio"}, {"/apps/example/edit", "Studio"}, {"/apps/builds/id", "Studio"},
	} {
		if got := activeDestination(tc.path); got != tc.destination {
			t.Errorf("%s highlights %s, want %s", tc.path, got, tc.destination)
		}
	}
}
