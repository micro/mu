package server

import (
	"mu/home"
	"mu/internal/service"
	"mu/service/alerts"
	"mu/service/archive"
	"mu/service/audio"
	"mu/service/banking"
	"mu/service/blog"
	"mu/service/bookmarks"
	"mu/service/browser"
	"mu/service/chat"
	"mu/service/code"
	"mu/service/contacts"
	"mu/service/dns"
	"mu/service/docs"
	"mu/service/files"
	"mu/service/flights"
	"mu/service/food"
	"mu/service/forms"
	groups "mu/service/groups/page"
	"mu/service/hazards"
	"mu/service/images"
	"mu/service/islam"
	"mu/service/mail"
	"mu/service/maps"
	"mu/service/markets"
	"mu/service/news"
	"mu/service/notes"
	"mu/service/notify"
	"mu/service/places"
	"mu/service/prayer"
	"mu/service/recall"
	"mu/service/routes"
	"mu/service/search"
	"mu/service/shell"
	"mu/service/sms"
	"mu/service/social"
	"mu/service/stream"
	"mu/service/text"
	"mu/service/transit"
	"mu/service/users"
	"mu/service/video"
	"mu/service/weather"
	"mu/service/web"
	"mu/work"
	"mu/x402/billing"
	"net/http"
)

// registerServicePages expands /{service} from the loaded declarations.
// Exact mounts preserve the mux's reserved paths and per-page access policy.
func registerServicePages(mux *http.ServeMux, specs []service.Spec) {
	pages := map[string]http.HandlerFunc{
		"alerts":    alerts.Handler,
		"apps":      home.AppPage,
		"archive":   archive.Handler,
		"audio":     audio.Handler,
		"banking":   banking.Handler,
		"blog":      blog.Handler,
		"bookmarks": bookmarks.Handler,
		"browser":   browser.Handler,
		"chat":      chat.Handler,
		"code":      code.Handler,
		"contacts":  contacts.Handler,
		"dns":       dns.Handler,
		"docs":      docs.Handler,
		"events":    eventsPageHandler,
		"files":     files.Handler,
		"flights":   flights.Handler,
		"food":      food.Handler,
		"forms":     forms.Handler,
		"groups":    groups.PageHandler,
		"hazards":   hazards.Handler,
		"images":    images.Handler,
		"islam":     islam.Handler,
		"mail":      mail.Handler,
		"maps":      maps.Handler,
		"markets":   markets.Handler,
		"news":      news.Handler,
		"notes":     notes.Handler,
		"notify":    notify.Handler,
		"places":    places.Handler,
		"prayer":    prayer.Handler,
		"recall":    recall.Handler,
		"routes":    routes.Handler,
		"search":    search.Handler,
		"shell":     shell.Handler,
		"sms":       sms.Handler,
		"social":    social.Handler,
		"stream":    stream.Handler,
		"tasks":     work.TasksHandler,
		"text":      text.Handler,
		"transit":   transit.Handler,
		"users":     users.Handler,
		"video":     video.Handler,
		"wallet":    billing.Wallet,
		"weather":   weather.Handler,
		"web":       web.Handler,
	}
	for _, spec := range specs {
		if spec.Headless() {
			continue
		}
		handler := pages[spec.Name]
		if handler == nil || spec.Page != "/"+spec.Name {
			panic("invalid service page: " + spec.Name)
		}
		mux.HandleFunc(spec.Page, handler)
	}
}
