package apps

import (
	"embed"
	"encoding/json"
	"fmt"
	"time"

	"mu/internal/data"

	"github.com/google/uuid"
)

//go:embed xyz/catalog.json xyz/*.html xyz/LICENSE
var xyzFiles embed.FS

const (
	xyzAuthorID = "catalog:micro-xyz"
	xyzShopping = "xyz-shopping-list"
)

type xyzEntry struct {
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
	Tags        string `json:"tags"`
	Icon        string `json:"icon"`
	Path        string `json:"path"`
	RequiresMu  bool   `json:"requires_mu"`
}

func xyzID(slug string) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("https://github.com/micro/xyz#"+slug)).String()
}

// seedXYZCatalog runs on the first boot of a space without an apps store.
// These are ordinary public apps: the same sandbox, storage, and Home shortcuts
// as any other app, without making an account own a separate copy. Never write
// when an apps store already exists, even if its owner removed all their apps.
func seedXYZCatalog() error {
	b, err := xyzFiles.ReadFile("xyz/catalog.json")
	if err != nil {
		return err
	}
	var entries []xyzEntry
	if err := json.Unmarshal(b, &entries); err != nil {
		return err
	}
	now := time.Now()
	records := make([]*App, 0, len(entries))
	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		slug := "xyz-" + e.Slug
		if !slugRe.MatchString(e.Slug) || !slugRe.MatchString(slug) || seen[slug] ||
			e.Path != "apps/"+e.Slug+"/index.html" || e.RequiresMu || e.Name == "" {
			return fmt.Errorf("invalid embedded XYZ entry %q", e.Slug)
		}
		seen[slug] = true
		body, err := xyzFiles.ReadFile("xyz/" + e.Slug + ".html")
		if err != nil {
			return err
		}
		if len(body) == 0 || len(body) > MaxHTMLSize || len(runtimeIssues(string(body))) != 0 {
			return fmt.Errorf("embedded XYZ app %q does not fit the app runtime", e.Slug)
		}
		record := &App{
			ID: xyzID(slug), Slug: slug, Name: e.Name, Description: e.Description,
			AuthorID: xyzAuthorID, Author: "Micro XYZ", Icon: e.Icon, Tags: e.Tags,
			HTML: string(body), Public: true, CreatedAt: now, UpdatedAt: now,
		}
		snapshotVersion(record, "")
		records = append(records, record)
	}
	mutex.Lock()
	defer mutex.Unlock()
	if len(apps) != 0 {
		return nil
	}
	if err := data.SaveJSON("apps.json", records); err != nil {
		return err
	}
	for _, a := range records {
		apps[a.Slug] = a
	}
	return nil
}

// RecommendedHomeApp suggests the bundled Shopping List when a viewer has
// nothing on Home. Existing upgraded instances without this app are unchanged.
func RecommendedHomeApp() (name, slug string) {
	mutex.RLock()
	defer mutex.RUnlock()
	a := apps[xyzShopping]
	if a == nil || !a.Public || a.Official || a.Price != 0 || a.AuthorID != xyzAuthorID || a.ID != xyzID(xyzShopping) {
		return "", ""
	}
	return a.Name, a.Slug
}
