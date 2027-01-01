package apps

import (
	"fmt"
	"mu/internal/auth"
	"mu/internal/event"
	"mu/internal/flag"
	"regexp"
	"strings"
)

// Bind the decision to both the reviewed content and its commercial terms.
func releaseToken(a *App) string {
	return event.PublicationRevision(appPublicationRevision(a), fmt.Sprint(a.Price), fmt.Sprint(a.Cents), a.UpdatedAt.UTC().String())
}

// PublishFromStudio is only for the signed-in administrator's own releases.
// Paid onboarding, reported apps and other creators retain their normal review flow.
func PublishFromStudio(owner, slug, version string) error {
	acc, err := auth.GetAccount(owner)
	if err != nil || acc == nil || !acc.Admin || auth.IsBanned(owner) || version == "" {
		return fmt.Errorf("administrator required")
	}
	return publishVersion(owner, slug, "public", -1, -1, version)
}

func releaseAllowed(a *App) bool {
	if a.Unlisted || (!a.Public && (a.Official || a.Installation != nil || a.ForkedFrom != "" || a.paid())) {
		return false
	}
	if f := flag.Item("app", a.Slug); f != nil && (f.Flagged || f.FlagCount > 0) {
		return false
	}
	return !a.Public || a.visibilityLabel() == "Pending review"
}

func WithdrawFromStudio(owner, slug, version string) error {
	acc, err := auth.GetAccount(owner)
	if err != nil || acc == nil || !acc.Admin || version == "" {
		return fmt.Errorf("administrator required")
	}
	return publishVersion(owner, slug, "private", -1, -1, version)
}

var aiAssignment = regexp.MustCompile(`\b(?:let|const|var)\s+(\w+)\s*=\s*await\s+mu\.ai\s*\(`)

func directAIText(doc string) bool {
	for _, match := range aiAssignment.FindAllStringSubmatch(doc, 16) {
		if regexp.MustCompile(`\.textContent\s*=\s*(?:typeof\s+)?` + match[1] + `\b`).MatchString(doc) {
			return true
		}
	}
	return false
}

// StudioReview is read-only. Never run a submitted app or call a paid SDK
// method while collecting diagnostics for the review page.
func StudioReview(owner, slug string) (SavedApp, []string, bool) {
	mutex.RLock()
	defer mutex.RUnlock()
	a := apps[slug]
	if a == nil || owner == "" || a.AuthorID != owner {
		return SavedApp{}, nil, false
	}
	item := SavedApp{ProjectID: a.ID, Launches: a.Installs, Earnings: a.Earnings, XYZ: isManagedXYZ(a), Slug: a.Slug, Name: a.Name, Description: a.Description, Visibility: a.visibilityLabel(), Pricing: a.priceLabel(), ListingGaps: listingGaps(a)}
	if item.Visibility == "Pending review" {
		item.DraftToken = releaseToken(a)
	}
	if releaseAllowed(a) {
		item.ReleaseToken = releaseToken(a)
	}
	doc := a.RenderHTML()
	issues := runtimeIssues(doc)
	if err := checkAppSafety(a.Name, a.Description, a.Tags, doc, a.Icon); err != nil {
		issues = append(issues, err.Error())
	}
	if directAIText(doc) {
		issues = append(issues, "AI output appears to go straight into textContent. Check for visible Markdown markers. Format safely or request plain text.")
	} else if strings.Contains(doc, "mu.ai(") {
		issues = append(issues, "Test an AI response with headings, bullets, bold text and a link. Check that Markdown renders and HTML remains inert.")
	}
	return item, issues, true
}
