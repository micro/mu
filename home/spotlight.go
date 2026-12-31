package home

import (
	"mu/internal/app"
	"mu/service/apps"
	"strings"
)

// Public artwork and copy from micro/xyz. Never fetch unpublished app records.
var studioTitles = []struct{ name, description, icon string }{
	{"Reel", "Watch three related videos", `<svg aria-hidden="true" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="64" height="64"><rect width="64" height="64" rx="15" fill="#DB4227"/><g fill="none" stroke="white" stroke-width="4" stroke-linejoin="round" stroke-linecap="round"><path fill="white" d="M24 15 50 32 24 49Z"/><path d="M15 18v28"/></g></svg>`},
	{"Brief", "Read the story behind the headlines", `<svg aria-hidden="true" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="64" height="64"><rect width="64" height="64" rx="15" fill="#14644F"/><g fill="none" stroke="white" stroke-width="4" stroke-linejoin="round" stroke-linecap="round"><rect x="14" y="13" width="36" height="38" rx="4"/><path d="M22 23h20M22 32h20M22 41h11"/></g></svg>`},
	{"Wave", "Listen to three conversations", `<svg aria-hidden="true" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="64" height="64"><rect width="64" height="64" rx="15" fill="#5F3EC5"/><g fill="none" stroke="white" stroke-width="4" stroke-linejoin="round" stroke-linecap="round"><path d="M12 29v6m8-13v20m8-30v40m8-34v28m8-22v16m8-12v8"/></g></svg>`},
	{"Pulse", "Follow public discussions", `<svg aria-hidden="true" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="64" height="64"><rect width="64" height="64" rx="15" fill="#3458CF"/><g fill="none" stroke="white" stroke-width="4" stroke-linejoin="round" stroke-linecap="round"><path d="M9 33h12l7-19 10 36 6-17h11"/></g></svg>`},
	{"Circles", "Organise your groups", `<svg aria-hidden="true" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="64" height="64"><rect width="64" height="64" rx="15" fill="#9C317E"/><g fill="none" stroke="white" stroke-width="4" stroke-linejoin="round" stroke-linecap="round"><circle cx="32" cy="24" r="13"/><circle cx="23" cy="39" r="13"/><circle cx="41" cy="39" r="13"/></g></svg>`},
	{"Town", "Explore your neighbourhood", `<svg aria-hidden="true" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="64" height="64"><rect width="64" height="64" rx="15" fill="#087982"/><g fill="none" stroke="white" stroke-width="4" stroke-linejoin="round" stroke-linecap="round"><path d="M10 30 32 12 54 30M16 27v23h32V27M27 50V35h10v15"/></g></svg>`},
}

func studioShowcase(public []*apps.App, hosted bool) string {
	if !hosted {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<div class="studio-titles">`)
	for _, item := range studioTitles {
		slug := strings.ToLower(item.name)
		href, label := "https://github.com/micro/xyz/tree/main/"+slug, "In development · View source"
		for _, a := range public {
			if CatalogueApp(a) && !a.Unlisted && a.Slug == slug && strings.EqualFold(a.Name, item.name) {
				href, label = "/apps/"+slug, "Open app"
				break
			}
		}
		b.WriteString(`<a href="` + href + `">` + item.icon + `<span><strong>` + item.name + `</strong>` + item.description + `<small>` + label + `</small></span></a>`)
	}
	b.WriteString(`</div>`)
	return app.SectionCard("guest-studio", "From Micro Studio", "/?view=studio", b.String())
}
