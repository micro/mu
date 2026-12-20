package apps

import (
	"fmt"

	"mu/internal/auth"
	"mu/internal/event"
	"mu/internal/flag"
	"mu/internal/model"
)

type appModeration struct{}

var _ flag.PublicReporter = appModeration{}

func (appModeration) Public(id string) bool { return catalogueVisible(GetApp(id)) }
func (appModeration) ReportPublic(id, username string) (int, bool, error) {
	mutex.RLock()
	defer mutex.RUnlock()
	c, ok := moderationPublicationLocked(id)
	// Reader reports are only valid for the revision currently distributed in
	// the catalogue. ModerationPublication intentionally has a broader view so
	// operators and Modbot can review pending submissions; do not expose that
	// boundary to community reporting.
	if !ok || !catalogueVisible(apps[id]) {
		return 0, false, fmt.Errorf("public app not found")
	}
	return flag.AddRevision("app", id, c.Revision, username)
}
func (appModeration) Get(id string) interface{} {
	c, ok := ModerationPublication(id)
	if !ok {
		return nil
	}
	return flag.PostContent{ID: id, Title: c.Title, Content: c.Text, AuthorID: c.Owner}
}
func (appModeration) RefreshCache()          {}
func (appModeration) Delete(id string) error { return DeleteApp(id) }

// Public is the owner's requested visibility. Only an exact reviewed revision
// is distributed publicly on a moderated instance. Built-in and unchanged
// operator-managed XYZ packages are curated by the operator's release process.
func curatedPublication(a *App) bool {
	return a.Official || (a.AuthorID == auth.OperatorID && isManagedXYZ(a) &&
		a.Installation.Fingerprint == appFingerprint(a))
}
func catalogueVisible(a *App) bool {
	return a != nil && a.Public && !a.Unlisted && !flag.IsHidden("app", a.Slug) &&
		!auth.IsBanned(a.AuthorID) && (!model.ModerationEnabled() || curatedPublication(a) ||
		flag.IsReviewedRevision("app", a.Slug, appPublicationRevision(a)))
}

// moderationUnavailable covers canonical and alias HTTP routes. Explicit
// unlisted sharing is unchanged; pending public apps are owner previews.
func moderationUnavailable(a *App) bool {
	return a != nil && (a.Public && !catalogueVisible(a) || a.Unlisted && flag.IsHidden("app", a.Slug))
}

func ModerationApprove(c event.PublicationContent) (bool, error) {
	mutex.RLock()
	defer mutex.RUnlock()
	current, ok := moderationPublicationLocked(c.ID)
	if !ok || current.Owner != c.Owner || current.Revision != c.Revision {
		return false, nil
	}
	return true, flag.MarkReviewed("app", c.ID, c.Revision)
}

// CatalogueVisible is the public projection used by profiles and other services.
func CatalogueVisible(a *App) bool { return catalogueVisible(a) }
