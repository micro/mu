package site

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"mu/internal/app"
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
	// Preserve bookmarks and the Android fallback without a second catalogue.
	http.Redirect(w, r, "https://github.com/micro/mu/releases/latest", http.StatusSeeOther)
}
