package apps

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/event"
	"mu/internal/flag"
	"mu/internal/origin"
	"mu/internal/settings"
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

// catalogueSourceFingerprint is also computed by XYZ's package generator.
// Lengths are UTF-8 byte lengths; all five installed fields must match.
func catalogueSourceFingerprint(a *App) string {
	h := sha256.New()
	for _, s := range []string{a.Name, a.Description, a.Tags, a.HTML, a.Icon} {
		fmt.Fprintf(h, "%d:%s", len(s), s)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Do not adopt paid, private, otherwise linked, or structurally edited apps.
func legacyXYZCandidate(a *App) bool {
	return a != nil && a.Public && !a.Unlisted && !a.Official && !a.paid() && !a.offersItems() &&
		a.ForkedFrom == "" && a.Mode == "" && a.Spec == nil && a.Config == nil && len(a.Blocks) == 0 &&
		a.Installation == nil && !auth.IsBanned(a.AuthorID) && !flag.IsHidden("app", a.Slug)
}

func matchesXYZSource(a *App, spec CreateRequest) bool {
	return a.HTML == spec.HTML && a.Name == spec.Name && a.Description == spec.Description &&
		a.Tags == spec.Tags && a.Icon == spec.Icon
}

// Agents and Studio Workflows provide the native experience; this optional
// template runner is no longer an automatic app-discovery destination.
func nativeXYZLauncher(source, slug string) bool {
	return source == defaultCatalogURL && slug == "specialists"
}

func isRetiredXYZLauncher(a *App) bool {
	if a == nil || !a.Public || a.Unlisted || a.Official || a.paid() || a.offersItems() {
		return false
	}
	if isManagedXYZ(a) {
		return nativeXYZLauncher(a.Installation.Catalog, a.Installation.Slug) && a.Installation.Fingerprint != "" && appFingerprint(a) == a.Installation.Fingerprint
	}
	// Recognise only exact previously published packages, not community apps
	// that happen to share the former title or slug.
	if a.Slug != "specialists" || !legacyXYZCandidate(a) {
		return false
	}
	switch catalogueSourceFingerprint(a) {
	case "a0309dc172c6043e8c6fc54ca036abf638e7db730f47115f91bbf8340008bdb6", "9fe599b0073115efbb6e3fd78425b4607416647e2ae5916795226b73497f4aae":
		return true
	}
	return false
}

// A managed copy can remain in use at its own slug, with its own per-user
// storage and pins. Only discovery omits it while an equivalent canonical
// installation is public. Local edits or a withdrawn canonical app make the
// distinct copy discoverable again. Caller holds mutex.
func duplicateXYZLocked(a *App) bool {
	// Studio now owns this board. Old installed links and SDK data still work,
	// but the native destination replaces its automatic discovery tile.
	if isStudioRequestsApp(a) || isRetiredXYZLauncher(a) {
		return true
	}
	if !isManagedXYZ(a) || a.paid() || !a.Public {
		return false
	}
	if supersededXYZLocked(a) {
		return true
	}
	if a.Slug == a.Installation.Slug {
		return false
	}
	canonical := apps[a.Installation.Slug]
	return canonical != nil && isManagedXYZ(canonical) && canonical.Installation.Slug == a.Installation.Slug &&
		canonical.Public && !canonical.Unlisted && !canonical.Official && !canonical.paid() &&
		!auth.IsBanned(canonical.AuthorID) && !flag.IsHidden("app", canonical.Slug) &&
		canonical.Installation.Fingerprint == a.Installation.Fingerprint &&
		appFingerprint(canonical) == canonical.Installation.Fingerprint &&
		appFingerprint(a) == a.Installation.Fingerprint
}

// Retired catalogue apps are omitted from discovery only when a verified,
// unmodified public replacement is installed. Direct links and storage survive.
func supersededXYZLocked(a *App) bool {
	return supersededXYZReplacementLocked(a) != nil
}

// Return a verified replacement for discovery aliases as well as suppression.
// Prefer the canonical slug, then a deterministic installed copy.
func supersededXYZReplacementLocked(a *App) *App {
	i := a.Installation
	if i.SupersededBy == "" || i.ReplacementSHA == "" || a.Unlisted || a.Official || a.offersItems() || appFingerprint(a) != i.Fingerprint {
		return nil
	}
	var best *App
	for _, target := range apps {
		if target == a || !isManagedXYZ(target) || target.Installation.Slug != i.SupersededBy ||
			target.Installation.SHA256 != i.ReplacementSHA || target.Installation.SupersededBy != "" ||
			!target.Public || target.Unlisted || target.Official || target.paid() || target.offersItems() ||
			auth.IsBanned(target.AuthorID) || flag.IsHidden("app", target.Slug) {
			continue
		}
		if appFingerprint(target) == target.Installation.Fingerprint &&
			(best == nil || target.Slug == i.SupersededBy || best.Slug != i.SupersededBy && target.Slug < best.Slug) {
			best = target
		}
	}
	return best
}

// IsDirectoryDuplicate excludes automatic discovery tiles, but not explicit
// pins or direct links to previously installed packages.
func IsDirectoryDuplicate(slug string) bool {
	mutex.RLock()
	defer mutex.RUnlock()
	a := apps[slug]
	return a != nil && duplicateXYZLocked(a)
}

// Only the trusted built-in catalogue can retire managed public installations.
// Save the reviewed replacement checksum, not merely a matching app name.
func markXYZSupersessions(snapshot catalogSnapshot) error {
	if snapshot.URL != defaultCatalogURL {
		return nil
	}
	entries := make(map[string]catalogEntry)
	for _, e := range snapshot.Entries {
		entries[e.Slug] = e
	}
	mutex.Lock()
	changed := make(map[*App]*Installation)
	for _, a := range apps {
		if !isManagedXYZ(a) {
			continue
		}
		e := entries[a.Installation.Slug]
		target := entries[e.SupersededBy]
		replacement, sha := "", ""
		if e.SupersededBy != "" && target.Slug == e.SupersededBy && target.discoverable(snapshot.URL) && xyzPackage(target.Package) {
			replacement, sha = target.Slug, target.SHA256
		}
		if a.Installation.SupersededBy != replacement || a.Installation.ReplacementSHA != sha {
			changed[a] = a.Installation
			next := *a.Installation
			next.SupersededBy, next.ReplacementSHA = replacement, sha
			a.Installation = &next
		}
	}
	if len(changed) == 0 {
		mutex.Unlock()
		return nil
	}
	if err := saveLocked(); err != nil {
		for a, original := range changed {
			a.Installation = original
		}
		mutex.Unlock()
		return err
	}
	mutex.Unlock()
	event.Publish(event.Event{Type: "apps_updated"})
	return nil
}

// PublicXYZSlug resolves the installed catalogue identity even when a local
// app already occupied the original slug.
func PublicXYZSlug(source string) string {
	for _, a := range Public() {
		if isManagedXYZ(a) && a.Installation.Slug == source && !a.Unlisted && !a.paid() && !a.offersItems() {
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
	matching := make(map[string]bool)
	for _, a := range apps {
		if isManagedXYZ(a) {
			existing[a.Installation.Slug] = true
			if local := apps[a.Installation.Slug]; legacyXYZCandidate(local) && appFingerprint(a) == a.Installation.Fingerprint && appFingerprint(local) == a.Installation.Fingerprint {
				matching[a.Installation.Slug] = true
			}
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
		if entry.Retired || nativeXYZLauncher(snapshot.URL, entry.Slug) || !xyzPackage(entry.Package) {
			continue
		}
		if entry.SupersededBy != "" && !existing[entry.Slug] {
			mutex.RLock()
			local := apps[entry.Slug]
			legacy := legacyXYZCandidate(local)
			mutex.RUnlock()
			if !legacy {
				continue
			}
		}
		if existing[entry.Slug] {
			mutex.RLock()
			local := apps[entry.Slug]
			reconcile := legacyXYZCandidate(local) && (matching[entry.Slug] || slices.Contains(entry.PriorFingerprints, catalogueSourceFingerprint(local)))
			mutex.RUnlock()
			if !reconcile {
				continue
			}
		}
		spec, err := downloadUpdate(ctx, entry, fetch)
		if err != nil {
			failures++
			app.Log("apps", "Could not sync XYZ app %s: %v", entry.Slug, err)
			continue
		}
		if err := addXYZApp(entry, spec); err != nil {
			failures++
			app.Log("apps", "Could not reconcile XYZ app %s: %v", entry.Slug, err)
		}
	}
	if err := runShowcase(ctx, "seed", "", false, nil); err != nil {
		failures++
		app.Log("apps", "Could not seed Showcase: %v", err)
	}
	return
}

// addXYZApp leaves existing apps and their storage at their original slugs.
func addXYZApp(entry catalogEntry, spec CreateRequest) error {
	if err := checkAppSafety(spec.Name, spec.Description, spec.Tags, spec.HTML, spec.Icon); err != nil {
		return err
	}
	mutex.Lock()
	if !xyzSyncEnabled() {
		mutex.Unlock()
		return nil
	}
	slug := entry.Slug
	// Reconcile before the managed-install check: older implementations could
	// already have created an xyz-prefixed copy. Verify the current package or
	// an exact historical fingerprint, then update the original in place.
	if a := apps[slug]; legacyXYZCandidate(a) && (matchesXYZSource(a, spec) || slices.Contains(entry.PriorFingerprints, catalogueSourceFingerprint(a))) {
		old := *a
		if !matchesXYZSource(a, spec) {
			snapshotVersion(a, "Before catalogue reconciliation")
			a.Name, a.Description, a.Tags, a.HTML, a.Icon = spec.Name, spec.Description, spec.Tags, spec.HTML, spec.Icon
			a.UpdatedAt = time.Now()
			snapshotVersion(a, "XYZ "+entry.Version)
		}
		a.Installation = &Installation{Placements: entry.Placements, Catalog: defaultCatalogURL, Slug: entry.Slug, Version: entry.Version,
			SHA256: entry.SHA256, Fingerprint: appFingerprint(a), Auto: true, Managed: true}
		if err := saveLocked(); err != nil {
			*a = old
			mutex.Unlock()
			return err
		}
		mutex.Unlock()
		event.Publish(event.Event{Type: "apps_updated"})
		return nil
	}
	for _, a := range apps {
		if isManagedXYZ(a) && a.Installation.Slug == entry.Slug {
			mutex.Unlock()
			return nil
		}
	}
	if a := apps[slug]; a != nil || aliasTarget(slug) != nil {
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
	if err := saveLocked(); err != nil {
		delete(apps, slug)
		mutex.Unlock()
		return err
	}
	mutex.Unlock()
	event.Publish(event.Event{Type: "apps_updated"})
	return nil
}
