package apps

import (
	"bytes"
	"encoding/json"
	"html"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/url"
	"sync"
)

// Keep the pilot to Maths and the XYZ app that opens in Maths mode. A
// catalogue collision may give Learning Companion a different local slug.
func deviceEligible(a *App) bool {
	if a == nil || !a.Public || a.Unlisted || a.Price != 0 || a.ID == "" || !slugRe.MatchString(a.Slug) {
		return false
	}
	return a.Slug == "maths" || a.Slug == "learning-companion" ||
		(isManagedXYZ(a) && a.Installation.Slug == "learning-companion")
}

// The manifest belongs to the trusted shell, never the app document.
func deviceHead(a *App) string {
	base := "/apps/" + a.Slug
	return `<link rel="canonical" href="` + base + `"><link rel="manifest" href="` + base +
		`/manifest.webmanifest"><link rel="apple-touch-icon" href="` + base +
		`/icon-192.png"><link rel="icon" href="` + base + `/icon-192.png"><meta name="theme-color" content="#28664f">`
}

func deviceInstall(a *App) string {
	if !deviceEligible(a) {
		return ""
	}
	// Unsupported browsers render the empty element and retain the Open link.
	return `<install manifest="/apps/` + a.Slug + `/manifest.webmanifest" aria-label="Install ` + html.EscapeString(a.Name) + ` on this device"></install>`
}

func deviceControls(a *App) string {
	if !deviceEligible(a) {
		return ""
	}
	return deviceInstall(a) + `<button class="btn btn-quiet" type="button" id="device-install" hidden>Install</button>` +
		`<button class="btn btn-quiet" type="button" id="device-share">Share</button>`
}

func deviceAsset(w http.ResponseWriter, r *http.Request, slug, asset string) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	mutex.RLock()
	a := apps[slug]
	if !deviceEligible(a) {
		mutex.RUnlock()
		http.NotFound(w, r)
		return
	}
	id, name, description := a.ID, a.Name, a.Description
	mutex.RUnlock()
	if asset == "manifest.webmanifest" {
		base := "/apps/" + slug + "/"
		// The trailing slash keeps similarly named apps outside our scope.
		// Bind the launch to the record so a recycled slug cannot take over.
		start := base + "?launch=" + url.QueryEscape(id)
		w.Header().Set("Content-Type", "application/manifest+json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": start, "scope": base, "start_url": start, "display": "standalone",
			"name": name, "short_name": name, "description": description,
			"theme_color": "#28664f", "background_color": "#ffffff",
			"icons": []map[string]string{
				{"src": base + "icon-192.png", "type": "image/png", "sizes": "192x192"},
				{"src": base + "icon-512.png", "type": "image/png", "sizes": "512x512", "purpose": "any maskable"},
			},
		})
		return
	}
	w.Header().Set("Content-Type", "image/png")
	if asset == "icon-192.png" {
		w.Write(mathsSmall())
	} else {
		w.Write(mathsLarge())
	}
}

// Match the catalogue's green plus without parsing creator-supplied SVG.
var mathsSmall = sync.OnceValue(func() []byte { return mathsIcon(192) })
var mathsLarge = sync.OnceValue(func() []byte { return mathsIcon(512) })

func mathsIcon(size int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{40, 102, 79, 255}), image.Point{}, draw.Src)
	u := size / 16
	draw.Draw(img, image.Rect(7*u, 4*u, 9*u, 12*u), image.White, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(4*u, 7*u, 12*u, 9*u), image.White, image.Point{}, draw.Src)
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
