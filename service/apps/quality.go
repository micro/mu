package apps

import (
	"context"
	"mu/internal/app"
	"mu/internal/settings"
	"mu/service/browser"
	"regexp"
	"strings"
)

var interactiveScene = regexp.MustCompile(`(?i)\b(game|platformer|racing|shooter|arcade|simulation|simulator|3d|rpg|open.world|puzzle|driving|grand theft auto|doom)\b`)

const sceneBrief = `
Design an original playable experience. Identify the requested perspective, core mechanics, controls, goals and consequences. For a known reference, use original names, characters, art and levels. Keep the defining interaction central. A driving or exploration game needs meaningful choices beyond one repetitive delivery errand. A requested 3D view needs actual spatial depth, consistent scale and occlusion.
Use the available frame. Keep the world readable on a small phone. Include usable touch controls alongside keyboard controls where applicable, and handle simultaneous input, release, resize and focus loss. Use elapsed time for motion. Make collisions, success and failure legible. Include restart and progression for repeatable games. Give scenes coherent lighting, materials and original procedural detail. For a non-game simulation preserve the requested exploration and omit irrelevant score systems.
Before returning, trace a complete session from first input through the main interaction, edge cases and replay. Fix missing links. Do not describe a control or feature that does not work.
`

func generationProfile(description string) (string, int) {
	if interactiveScene.MatchString(description) {
		return sceneBrief, 2 * buildTokens
	}
	return "", buildTokens
}

func candidateProblems(doc, owner, description string) []string {
	issues := buildProblems(doc, owner)
	if len(issues) > 0 || !interactiveScene.MatchString(description) {
		return issues
	}
	// The offline preview has no account or SDK. Apps relying on host calls
	// need an integrated test instead of a false failure and paid retry.
	if settings.Get("STUDIO_BROWSER_CHECKS") != "true" || !browser.Configured() || strings.Contains(doc, "mu.") || strings.Contains(doc, "fetch(") {
		return issues
	}
	checks, err := browser.CheckPreview(context.Background(), doc)
	if err != nil {
		app.Log("apps", "offline preview unavailable: %v", err)
		return issues
	}
	return checks
}
