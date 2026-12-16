package apps

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/event"
	"mu/internal/origin"
	"mu/internal/settings"
	"slices"
)

const xyzSyncSetting = "XYZ_AUTO_UPDATES"

func xyzSyncEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(settings.Get(xyzSyncSetting))) {
	case "on", "true", "1":
		return true
	case "off", "false", "0":
		return false
	default:
		return strings.EqualFold(origin.Self(), "https://micro.mu")
	}
}

func isManagedXYZ(a *App) bool {
	return a.Installation != nil && a.Installation.Managed && a.Installation.Catalog == defaultCatalogURL
}

// PublicXYZSlug resolves the installed catalogue identity even when a local
// app already occupied the original slug.
func PublicXYZSlug(source string) string {
	for _, a := range Public() {
		if isManagedXYZ(a) && a.Installation.Slug == source && !a.paid() {
			return a.Slug
		}
	}
	return ""
}

// Only the built-in catalogue can publish instance-wide apps automatically.
func xyzPackage(address string) bool {
	u, err := catalogURL(address)
	return err == nil && u.Host == "raw.githubusercontent.com" &&
		strings.HasPrefix(u.Path, "/micro/xyz/main/packages/") &&
		strings.HasSuffix(u.Path, ".json") && !strings.Contains(u.Path, "..")
}

func syncXYZApps(ctx context.Context, snapshot catalogSnapshot, fetch catalogFetch) (failures int) {
	if snapshot.URL != defaultCatalogURL {
		return
	}
	// Curated placement can change without a new HTML package.
	roles := map[string][]string{}
	for _, entry := range snapshot.Entries {
		roles[entry.Slug] = entry.Placements
	}
	changed := false
	mutex.Lock()
	existing := make(map[string]bool)
	for _, a := range apps {
		if isManagedXYZ(a) {
			existing[a.Installation.Slug] = true
			if next := roles[a.Installation.Slug]; !slices.Equal(next, a.Installation.Placements) {
				copy := *a.Installation
				copy.Placements = next
				a.Installation = &copy
				changed = true
			}
		}
	}
	mutex.Unlock()
	if changed {
		save()
	}
	for _, entry := range snapshot.Entries {
		if ctx.Err() != nil || !xyzSyncEnabled() {
			return
		}
		if existing[entry.Slug] || !xyzPackage(entry.Package) {
			continue
		}
		spec, err := downloadUpdate(ctx, entry, fetch)
		if err != nil {
			failures++
			app.Log("apps", "Could not sync XYZ app %s: %v", entry.Slug, err)
			continue
		}
		addXYZApp(entry, spec)
	}
	if err := runShowcase(ctx, "seed", "", false, nil); err != nil {
		failures++
		app.Log("apps", "Could not seed Showcase: %v", err)
	}
	return
}

// addXYZApp leaves existing apps and their storage at their original slugs.
func addXYZApp(entry catalogEntry, spec CreateRequest) {
	mutex.Lock()
	if !xyzSyncEnabled() {
		mutex.Unlock()
		return
	}
	for _, a := range apps {
		if isManagedXYZ(a) && a.Installation.Slug == entry.Slug {
			mutex.Unlock()
			return
		}
	}
	slug := entry.Slug
	if a := apps[slug]; a != nil || aliasTarget(slug) != nil {
		// Link an identical, public, untracked copy in place. Keep its
		// owner, slug, storage and pins. Later local edits pause syncing.
		if a != nil && a.Public && !a.Official && !a.paid() && a.HTML == spec.HTML && a.Name == spec.Name && a.Description == spec.Description && a.Tags == spec.Tags && a.Icon == spec.Icon && a.Mode == "" && a.Spec == nil && a.Installation == nil {
			a.Installation = &Installation{Placements: entry.Placements, Catalog: defaultCatalogURL, Slug: entry.Slug, Version: entry.Version,
				SHA256: entry.SHA256, Fingerprint: appFingerprint(a), Auto: true, Managed: true}
			mutex.Unlock()
			save()
			return
		}
		base := "xyz-" + slug
		if len(base) > 46 {
			base = strings.TrimRight(base[:46], "-")
		}
		slug = base
		for i := 2; slugTaken(slug); i++ {
			slug = fmt.Sprintf("%s-%d", base, i)
		}
	}
	now := time.Now()
	a := &App{
		ID: uuid.NewString(), Slug: slug, Name: spec.Name, Description: spec.Description,
		AuthorID: auth.OperatorID, Author: "Micro", Icon: spec.Icon, HTML: spec.HTML,
		Tags: spec.Tags, Public: true, CreatedAt: now, UpdatedAt: now,
	}
	a.Installation = &Installation{Placements: entry.Placements, Catalog: defaultCatalogURL, Slug: entry.Slug, Version: entry.Version,
		SHA256: entry.SHA256, Fingerprint: appFingerprint(a), Auto: true, Managed: true}
	snapshotVersion(a, "XYZ "+entry.Version)
	apps[slug] = a
	mutex.Unlock()
	save()
	event.Publish(event.Event{Type: "apps_updated"})
}
