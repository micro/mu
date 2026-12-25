package apps

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/json"
	"mu/internal/auth"
	"net/http"
)

//go:embed project/*
var projectTemplate embed.FS

// Export only authored source, never user stores, injected runtime or session data.
func projectDownload(w http.ResponseWriter, r *http.Request, slug string) {
	w.Header().Set("Cache-Control", "private, no-store")
	_, acc, err := auth.RequireSession(r)
	if err != nil || acc == nil || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	mutex.RLock()
	a := apps[slug]
	if a == nil || a.AuthorID != acc.ID || a.Installation != nil || a.Spec != nil || a.Official || !slugRe.MatchString(slug) {
		mutex.RUnlock()
		http.NotFound(w, r)
		return
	}
	source := a.HTML
	manifest, _ := json.MarshalIndent(map[string]any{"name": a.Name, "slug": slug, "version": latestVersion(a)}, "", "  ")
	mutex.RUnlock()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	files := map[string]string{"index.html": source, "style.css": "", "main.js": "", "app.json": string(manifest), ".gitignore": "dist.html\n.env*\nnode_modules/\n"}
	for _, path := range []string{"README.md", "build.mjs", "deploy.yml.example"} {
		b, e := projectTemplate.ReadFile("project/" + path)
		if e != nil {
			http.Error(w, "Project template unavailable", 500)
			return
		}
		files[path] = string(b)
	}
	for path, body := range files {
		f, e := z.Create(path)
		if e == nil {
			_, e = f.Write([]byte(body))
		}
		if e != nil {
			http.Error(w, "Project export failed", 500)
			return
		}
	}
	if err := z.Close(); err != nil {
		http.Error(w, "Project export failed", 500)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+slug+`.zip"`)
	w.Write(buf.Bytes())
}
