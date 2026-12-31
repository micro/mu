package home

import (
	"mu/internal/app"
	"strings"
	"testing"
)

func TestPublicHomeNavigation(t *testing.T) {
	landing := app.ConsoleHTML("Home", publicView("overview", ""), nil)
	title := strings.Index(landing, `id="guest-home-title">Micro</h1>`)
	tabs := strings.Index(landing, `<nav class="view-tabs" aria-label="Public Home">`)
	if tabs < 0 || title <= tabs || !strings.Contains(landing, `href="/" aria-current="page">Home</a><a href="/?view=feed">Feed</a><a href="/?view=apps">Apps</a><a href="/?view=kids">Kids</a><a href="/?view=studio">Studio</a></nav>`) {
		t.Fatal("public Home heading or shared view navigation is missing")
	}

	if homeView("library", true).key != "overview" || homeView("studio", true).key != "studio" || homeView("studio", false).key != "overview" || homeView("library", false).key != "library" {
		t.Fatal("view visibility")
	}
}
