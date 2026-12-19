// Package social owns the editorial agent and optional external network watcher.
package social

import (
	"mu/agent/flagged"
	"mu/internal/app"
	"mu/internal/flag"
	socialsvc "mu/service/social"
	"time"
)

// Start begins native editorial updates and, only if explicitly enabled, the external watcher.
func Start() {
	// Migrate explicit abuse in cached social posts into moderation state.
	// Only the deterministic rule is applied here; no model calls at boot.
	for _, m := range socialsvc.Threads() {
		if flag.Profane(m.Content) {
			flagged.Check("social", m.ID, "", m.Content)
		}
	}
	// Native editorial updates replace automatic headline duplication.
	if err := EnsureSchedule(time.Now()); err != nil {
		app.Log("social", "could not ensure editorial schedule: %v", err)
	}

	// What the agent decides, handed to the service to store. Wired here rather
	// than imported inside the watcher so the filtering and the scoring can be
	// tested without standing up social.
	Surface = func(c *candidate) {
		if flagged.Approved(c.Category, c.Text) {
			socialsvc.SurfaceBreaking(c.Category, c.display(), c.Link)
		}
	}
	go Watch()
}
