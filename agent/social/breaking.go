// Package social owns the editorial agent and optional external network watcher.
package social

import (
	"mu/agent/modbot"
	"mu/internal/app"
	socialsvc "mu/service/social"
	"time"
)

// Start begins native editorial updates and, only if explicitly enabled, the external watcher.
func Start() {
	// Native editorial updates replace automatic headline duplication.
	if err := EnsureSchedule(time.Now()); err != nil {
		app.Log("social", "could not ensure editorial schedule: %v", err)
	}

	// What the agent decides, handed to the service to store. Wired here rather
	// than imported inside the watcher so the filtering and the scoring can be
	// tested without standing up social.
	Surface = func(c *candidate) {
		if modbot.Approved(c.Category, c.Text) {
			socialsvc.SurfaceBreaking(c.Category, c.display(), c.Link)
		}
	}
	go editorialRecoveryLoop()
	go Watch()
}
