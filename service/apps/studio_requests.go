package apps

import (
	"mu/internal/auth"
	"mu/internal/flag"
	"mu/internal/userdb"
)

const StudioRequestsNamespace = "studio/requests"

// StudioRequestVisibility follows the site's shadow-ban policy: muted
// authors see their own contributions, never those of other muted accounts.
func StudioRequestVisibility(viewer string) func(userdb.Record) bool {
	return func(rec userdb.Record) bool {
		return (viewer != "" && rec.Owner == viewer) || !auth.IsBanned(rec.Owner)
	}
}

// Only an actual, free, public managed XYZ Requests installation is a
// legacy board. A community app merely named Requests is never adopted.
func isStudioRequestsApp(a *App) bool {
	return a != nil && isManagedXYZ(a) && a.Installation.Slug == "requests" &&
		a.Installation.Fingerprint != "" && appFingerprint(a) == a.Installation.Fingerprint &&
		a.Public && !a.Unlisted && !a.Official && !a.paid() && !a.offersItems() &&
		!auth.IsBanned(a.AuthorID) && !flag.IsHidden("app", a.Slug)
}

// PrepareStudioRequests adopts any installed legacy board's two collections
// into the runtime-owned namespace. With no installed board it is a no-op.
// Keep the registry read lock until relocation finishes, so a reused slug
// cannot be mistaken for the managed installation.
func PrepareStudioRequests() error {
	mutex.RLock()
	defer mutex.RUnlock()
	for _, a := range apps {
		if isStudioRequestsApp(a) {
			if err := userdb.RelocateCollections("apps/"+a.Slug, StudioRequestsNamespace, "posts", "replies"); err != nil {
				return err
			}
		}
	}
	return nil
}

// The old app SDK can continue using the same board after relocation, including
// existing embeds or an app page opened before deployment.
func studioRequestsDB(slug, collection string) (string, error) {
	if collection != "posts" && collection != "replies" {
		return "apps/" + slug, nil
	}
	mutex.RLock()
	defer mutex.RUnlock()
	if !isStudioRequestsApp(apps[slug]) {
		return "apps/" + slug, nil
	}
	if err := userdb.RelocateCollections("apps/"+slug, StudioRequestsNamespace, "posts", "replies"); err != nil {
		return "", err
	}
	return StudioRequestsNamespace, nil
}
