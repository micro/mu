package home

import "mu/internal/app"

// Home and Feed belong to Home in both sessions. Apps and Kids are Home views.
// The Apps service keeps its own canonical directory and individual app URLs.
type homeTab struct{ key, label, public, personal string }

var homeTabs = []homeTab{
	{"overview", "Overview", "/", "/home"},
	{"feed", "Feed", "/?view=feed", "/home?view=feed"},
	{"apps", "Apps", "/?view=apps", "/home?view=apps"},
	{"studio", "Studio", "/?view=studio", ""},
	{"kids", "Kids", "/?view=kids", "/home?view=kids"},
	{"library", "Library", "", "/home?view=library"},
}

func init() { app.SetPublicViews(viewLinks(true)) }

func viewLinks(public bool) []app.ViewLink {
	var links []app.ViewLink
	for _, tab := range homeTabs {
		path, name := tab.personal, tab.label
		if public {
			path = tab.public
			if tab.key == "overview" {
				name = "Home"
			}
		}
		if path != "" {
			links = append(links, app.ViewLink{Key: tab.key, Label: name, URL: path})
		}
	}
	return links
}

func tabs(active string) string {
	return app.ViewNavigation("Home views", active, viewLinks(false), false)
}

func homeView(key string, public bool) homeTab {
	for _, tab := range homeTabs {
		if tab.key == key && ((public && tab.public != "") || (!public && tab.personal != "")) {
			return tab
		}
	}
	return homeTabs[0]
}
