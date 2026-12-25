package apps

import (
	"context"
	"fmt"
	"time"

	"mu/internal/service"
)

type VersionSummary struct {
	Number  int       `json:"number"`
	Name    string    `json:"name"`
	SavedAt time.Time `json:"saved_at"`
	Summary string    `json:"summary,omitempty"`
	Size    int       `json:"size"`
}

func summaries(versions []Version) []VersionSummary {
	out := make([]VersionSummary, len(versions))
	for i, v := range versions {
		out[i] = VersionSummary{Number: v.Number, Name: v.Name, SavedAt: v.SavedAt, Summary: v.Summary, Size: len(v.HTML)}
	}
	return out
}

type VersionsResponse struct {
	Versions []VersionSummary `json:"versions"`
}

func (Server) Versions(ctx context.Context, req *AppReadRequest, rsp *VersionsResponse) error {
	mutex.RLock()
	defer mutex.RUnlock()
	a := apps[req.Slug]
	if a == nil || a.AuthorID == "" || a.AuthorID != service.AccountFrom(ctx) {
		return fmt.Errorf("app not found")
	}
	rsp.Versions = summaries(a.Versions)
	return nil
}

type RestoreRequest struct {
	Slug    string `json:"slug" required:"true" description:"App slug"`
	Version int    `json:"version" required:"true" description:"Saved version number from apps_versions"`
	Current int    `json:"current" required:"true" description:"Latest version number when you inspected the app"`
}

type RestoreResponse struct {
	Version int    `json:"version"`
	URL     string `json:"url"`
}

func (Server) Restore(ctx context.Context, req *RestoreRequest, rsp *RestoreResponse) error {
	if req.Current < 1 {
		return fmt.Errorf("provide the current version number from apps_versions")
	}
	n, err := restoreVersion(service.AccountFrom(ctx), req.Slug, req.Version, req.Current)
	if err != nil {
		return err
	}
	rsp.Version = n
	rsp.URL = "/apps/" + req.Slug
	return nil
}

func restoreVersion(owner, slug string, number, current int) (int, error) {
	mutex.Lock()
	var moderation *App
	defer func() {
		mutex.Unlock()
		if moderation != nil {
			publishModerationReference(*moderation)
		}
	}()
	a := apps[slug]
	if owner == "" || a == nil || a.AuthorID != owner {
		return 0, fmt.Errorf("app not found")
	}
	if len(a.Versions) == 0 {
		return 0, fmt.Errorf("no versions to restore")
	}
	last := a.Versions[len(a.Versions)-1].Number
	if current != 0 && current != last {
		return 0, fmt.Errorf("app changed, check versions again")
	}
	for _, v := range a.Versions {
		if v.Number != number {
			continue
		}
		if number == last {
			return last, nil
		}
		if err := checkAppSafety(v.Name, v.HTML, v.Icon); err != nil {
			return 0, err
		}
		next := installedCopy(a)
		if next.Installation != nil {
			next.Installation.Auto = false
		}
		next.HTML, next.Name, next.Spec, next.Icon = v.HTML, v.Name, v.Spec, v.Icon
		next.UpdatedAt = time.Now()
		snapshotVersion(&next, fmt.Sprintf("Restored from v%d", number))
		apps[slug] = &next
		if err := saveLocked(); err != nil {
			apps[slug] = a
			return 0, err
		}
		if next.Public {
			copy := next
			moderation = &copy
		}
		return last + 1, nil
	}
	return 0, fmt.Errorf("version not found")
}

// Source reads by Unicode code point so a page boundary cannot split a character.
type SourceRequest struct {
	Slug    string `json:"slug" required:"true"`
	Offset  int    `json:"offset,omitempty"`
	Version int    `json:"version,omitempty"`
}
type SourceResponse struct {
	HTML    string `json:"html"`
	Version int    `json:"version"`
	Next    int    `json:"next"`
}

func (Server) Source(ctx context.Context, r *SourceRequest, out *SourceResponse) error {
	mutex.RLock()
	defer mutex.RUnlock()
	a := apps[r.Slug]
	if a == nil || a.AuthorID == "" || a.AuthorID != service.AccountFrom(ctx) {
		return fmt.Errorf("app not found")
	}
	version := latestVersion(a)
	if r.Version != 0 && version != r.Version {
		return fmt.Errorf("app changed, start again at offset zero")
	}
	source := []rune(a.RenderHTML())
	if r.Offset < 0 || r.Offset > len(source) {
		return fmt.Errorf("invalid source offset")
	}
	end := min(r.Offset+2048, len(source))
	*out = SourceResponse{Version: version, HTML: string(source[r.Offset:end])}
	if end < len(source) {
		out.Next = end
	}
	return nil
}
