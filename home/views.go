package home

import "mu/internal/app"

// Home and Feed belong to Home in both sessions. Apps and Kids are Home views.
// The Apps service keeps its own canonical directory and individual app URLs.
type homeTab struct{ key, label, public, personal, heading, summary string }

var homeTabs = []homeTab{
	{"overview", "Overview", "/", "/home", "Micro", "Your personal AI workspace"},
	{"feed", "Feed", "/?view=feed", "/home?view=feed", "Stay informed", "Follow the news, markets and public updates with a brief from Micro."},
	{"apps", "Apps", "/?view=apps", "/home?view=apps", "Discover apps", "Find useful tools for everyday tasks."},
	{"kids", "Kids", "/?view=kids", "/home?view=kids", "Play and learn", "Explore stories, games and learning activities."},
	{"studio", "Studio", "/?view=studio", "", "Create with AI", "Turn ideas into apps, agents and workflows."},
	{"library", "Library", "", "/home?view=library", "", ""},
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

// publicView keeps the introduction with the view it describes.
func publicView(key, content string) string {
	tab := homeView(key, true)
	id := tab.key
	if id == "overview" {
		id = "home"
	}
	return app.PublicHub(tab.key, app.PublicIntro("guest-"+id+"-title", tab.heading, tab.summary)+content)
}
