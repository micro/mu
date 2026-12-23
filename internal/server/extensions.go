package server

import (
	"archive/zip"
	"bytes"
	"embed"
	"net/http"
)

const extensionSection = `<section id="extensions" class="page-section">
<h2>Extensions</h2>
<h3>Open in Micro for Chrome</h3>
<p>Open a YouTube video in the Micro player without the sidebar or comments. YouTube may still show ads inside the player.</p>
<div class="form-actions"><a class="btn" href="/download/open-in-micro.zip" download>Download for Chrome (ZIP)</a></div>
<details><summary>How to install</summary>
<ol>
<li>Unzip the download and keep the folder on your computer.</li>
<li>Enter <code>chrome://extensions</code> in desktop Chrome and enable <strong>Developer mode</strong>.</li>
<li>Choose <strong>Load unpacked</strong> and select the folder containing <code>manifest.json</code>.</li>
<li>Pin <strong>Open in Micro</strong> from the Extensions menu.</li>
</ol>
<p>Click the extension on a YouTube video to watch it in the same tab, or right-click a video link and choose <strong>Watch in Micro</strong> to open a new tab. The extension sends only the video ID to micro.mu. Playback starts from the beginning.</p>
</details></section>`

//go:embed extensions/chrome/manifest.json extensions/chrome/worker.js extensions/chrome/README.txt
var chromeFiles embed.FS

func downloadChromeExtension(w http.ResponseWriter) {
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	for _, name := range []string{"manifest.json", "worker.js", "README.txt"} {
		data, err := chromeFiles.ReadFile("extensions/chrome/" + name)
		if err != nil {
			http.Error(w, "Extension unavailable", http.StatusInternalServerError)
			return
		}
		entry, err := archive.Create(name)
		if err == nil {
			_, err = entry.Write(data)
		}
		if err != nil {
			http.Error(w, "Extension unavailable", http.StatusInternalServerError)
			return
		}
	}
	if err := archive.Close(); err != nil {
		http.Error(w, "Extension unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="Open-in-Micro.zip"`)
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(buf.Bytes())
}
