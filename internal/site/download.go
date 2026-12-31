package site

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
)

type androidRelease struct {
	Desktop map[string]string
	WebURL  string
	URL     string
	Version string
	Checked bool
}

var androidDownload struct {
	sync.RWMutex
	release androidRelease
}
var downloadOnce sync.Once

// Refresh outside page requests: opening the landing never waits on GitHub.
func StartDownloadRefresh() {
	downloadOnce.Do(func() {
		go func() {
			client := &http.Client{Timeout: 10 * time.Second}
			for {
				release, err := fetchAndroidRelease(context.Background(), client, "https://api.github.com/repos/micro/mu/releases/latest")
				if err == nil {
					androidDownload.Lock()
					androidDownload.release = release
					androidDownload.Unlock()
				}
				time.Sleep(30 * time.Minute)
			}
		}()
	})
}
func currentAndroidRelease() androidRelease {
	androidDownload.RLock()
	defer androidDownload.RUnlock()
	return androidDownload.release
}
func fetchAndroidRelease(ctx context.Context, client *http.Client, endpoint string) (androidRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return androidRelease{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Mu-downloads")
	res, err := client.Do(req)
	if err != nil {
		return androidRelease{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return androidRelease{}, fmt.Errorf("release lookup returned %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil {
		return androidRelease{}, err
	}
	if len(body) > 1<<20 {
		return androidRelease{}, fmt.Errorf("release response too large")
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &release); err != nil {
		return androidRelease{}, err
	}
	result := androidRelease{Checked: true, Desktop: map[string]string{}}
	if release.Draft || release.Prerelease || release.Tag == "" {
		return result, nil
	}
	for _, asset := range release.Assets {
		// Release CI only gives this name to a release-signed APK. Never offer
		// unsigned or preview builds as the consumer installer.
		desktop := map[string]bool{"mu-windows-x64-setup.exe": true, "mu-macos-arm64.dmg": true, "mu-macos-x64.dmg": true, "mu-linux-x86_64.AppImage": true, "mu-linux-amd64.deb": true}
		if asset.Name != "mu-android.apk" && asset.Name != "mu-web.zip" && !desktop[asset.Name] {
			continue
		}
		u, err := url.Parse(asset.URL)
		if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			continue
		}
		if u.Path != "/micro/mu/releases/download/"+release.Tag+"/"+asset.Name || strings.Contains(release.Tag, "/") {
			continue
		}
		if desktop[asset.Name] {
			result.Desktop[asset.Name] = asset.URL
		} else if asset.Name == "mu-web.zip" {
			result.WebURL = asset.URL
		} else {
			result.URL = asset.URL
		}
		result.Version = release.Tag
	}
	return result, nil
}

func DownloadHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	if r.URL.Path == "/download/open-in-micro.zip" {
		downloadChromeExtension(w)
		return
	}
	release := currentAndroidRelease()
	if r.URL.Path == "/download/android" && release.URL != "" {
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, release.URL, http.StatusSeeOther)
		return
	}
	if r.URL.Path != "/download" && r.URL.Path != "/download/android" {
		http.NotFound(w, r)
		return
	}
	body := downloadPage(r.UserAgent(), release)
	_, acc := auth.TrySession(r)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, app.ConsoleHTML("Download", body, acc, "/download"))
}

// Device hints only change ordering. Every published option stays reachable.
func downloadPage(userAgent string, release androidRelease) string {
	type option struct{ name, content string }
	options := []option{
		{"Web", app.ActionLink("/home", "Open Micro") + `<a href="/app/">Micro Web</a>`},
		{"iPhone and iPad", `<p>Open <a href="/home">Micro</a> in Safari, tap Share, then Add to Home Screen.</p>`},
	}
	if release.URL != "" {
		options = append(options, option{"Android", app.ActionLink("/download/android", "Download for Android") +
			`<p class="text-muted">APK · ` + html.EscapeString(release.Version) + `. Open the file to install or update Micro.</p>`})
	} else if release.Checked {
		options = append(options, option{"Android", `<p>Installer unavailable. <a href="/home">Use Micro in your browser</a>.</p>`})
	}
	for _, platform := range []struct {
		name   string
		assets []struct{ file, label string }
	}{
		{"Windows", []struct{ file, label string }{{"mu-windows-x64-setup.exe", "Download for Windows (x64)"}}},
		{"Mac", []struct{ file, label string }{{"mu-macos-arm64.dmg", "Apple silicon"}, {"mu-macos-x64.dmg", "Intel"}}},
		{"Linux", []struct{ file, label string }{{"mu-linux-amd64.deb", "Debian (x64)"}, {"mu-linux-x86_64.AppImage", "AppImage (x64)"}}},
	} {
		var links []string
		for _, asset := range platform.assets {
			if url := release.Desktop[asset.file]; url != "" {
				links = append(links, app.ActionLink(url, asset.label))
			}
		}
		if len(links) > 0 {
			options = append(options, option{platform.name, strings.Join(links, "")})
		}
	}

	ua := strings.ToLower(userAgent)
	preferred := "Web"
	switch {
	case strings.Contains(ua, "android"):
		preferred = "Android"
	case strings.Contains(ua, "iphone"), strings.Contains(ua, "ipad"), strings.Contains(ua, "macintosh") && strings.Contains(ua, "mobile"):
		preferred = "iPhone and iPad"
	case strings.Contains(ua, "macintosh"):
		preferred = "Mac"
	case strings.Contains(ua, "windows nt"):
		preferred = "Windows"
	case strings.Contains(ua, "linux x86_64"):
		preferred = "Linux"
	}
	primary := 0
	for i, opt := range options {
		if opt.name == preferred {
			primary = i
		}
	}
	var page strings.Builder
	page.WriteString(app.PublicIntro("page-title", "Download", "Choose a version of Micro for your device.") + `<div class="card-grid" style="align-items:stretch">`)
	writePlatform := func(opt option) {
		page.WriteString(`<section class="page-section section-stack"><h2>` + opt.name + `</h2><div class="form-actions">` + opt.content + `</div></section>`)
	}
	writePlatform(options[primary])
	for i, opt := range options {
		if i != primary {
			writePlatform(opt)
		}
	}
	page.WriteString(`</div>` + extensionSection + `<p><a href="/developers">For developers</a></p>`)
	return page.String()
}
