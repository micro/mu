package apps

import (
	"context"
	"fmt"
	"strings"

	"mu/internal/auth"
	"mu/internal/service"
)

// DeleteRequest identifies the exact saved app to remove. ID is deliberately
// separate from the public slug: a stale instruction must not delete a newer
// app that later reused the same address.
type DeleteRequest struct {
	Slug    string `json:"slug" required:"true" description:"Current app slug returned by apps_read"`
	ID      string `json:"id" required:"true" description:"Exact stable app id returned by apps_read"`
	Confirm bool   `json:"confirm" required:"true" description:"Set true only after the owner explicitly confirms permanent deletion"`
}

// DeleteResponse records the exact app that was removed.
type DeleteResponse struct {
	ID      string `json:"id"`
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	Deleted bool   `json:"deleted"`
}

// Delete permanently removes one eligible app. It intentionally has no app
// sandbox permission and no x402 route: only an authenticated account or a
// real administrator acting on a managed XYZ copy can reach it.
func (Server) Delete(ctx context.Context, req *DeleteRequest, rsp *DeleteResponse) error {
	account := strings.TrimSpace(service.AccountFrom(ctx))
	if account == "" {
		return fmt.Errorf("authentication required to delete an app")
	}
	if req == nil || !req.Confirm {
		return fmt.Errorf("explicit confirmation is required to delete an app")
	}
	slug, id := strings.TrimSpace(req.Slug), strings.TrimSpace(req.ID)
	if slug == "" || id == "" {
		return fmt.Errorf("slug and exact app id are required")
	}

	a, err := deleteServiceApp(account, slug, id)
	if err != nil {
		return err
	}
	rsp.ID, rsp.Slug, rsp.Name, rsp.Deleted = a.ID, a.Slug, a.Name, true
	return nil
}

// deleteServiceApp keeps identity, authorization, commerce protection and the
// persisted mutation under one lock. An edit racing a delete therefore cannot
// turn a checked free app into an unchecked paid app before it is removed.
func deleteServiceApp(account, slug, id string) (*App, error) {
	mutex.Lock()
	var withdrawal *App
	defer func() {
		mutex.Unlock()
		if withdrawal != nil {
			publishModerationReference(*withdrawal)
		}
	}()
	a := apps[slug]
	if a == nil || a.ID != id {
		return nil, fmt.Errorf("app identity changed; read it again before deleting")
	}
	if !authorizedToDeleteApp(account, a) {
		return nil, fmt.Errorf("you cannot delete this app")
	}
	protected, err := protectedFromServiceDelete(a)
	if err != nil {
		return nil, fmt.Errorf("verify app commerce before deletion: %w", err)
	}
	if protected {
		return nil, fmt.Errorf("paid, wallet-published and commerce-enabled apps cannot be deleted through this operation")
	}
	deleted := *a
	delete(apps, slug)
	if err := saveLocked(); err != nil {
		apps[slug] = a
		return nil, fmt.Errorf("save app deletion: %w", err)
	}
	if deleted.Public {
		copy := deleted
		withdrawal = &copy
	}
	return &deleted, nil
}

func mayDeleteApp(account string, a *App) bool {
	if !authorizedToDeleteApp(account, a) {
		return false
	}
	protected, err := protectedFromServiceDelete(a)
	return err == nil && !protected
}

func authorizedToDeleteApp(account string, a *App) bool {
	if a == nil || account == "" || account == auth.OperatorID {
		return false
	}
	if a.AuthorID == account {
		return true
	}
	acc, err := auth.GetAccount(account)
	return err == nil && acc.Admin && !acc.System && a.AuthorID == auth.OperatorID && isManagedXYZ(a)
}

func protectedFromServiceDelete(a *App) (bool, error) {
	if a == nil || a.paid() || a.Earnings > 0 || strings.HasPrefix(a.AuthorID, "x402:") || strings.HasPrefix(a.ID, "publish-") {
		return true, nil
	}
	// offersItems is only a public-listing hint. It deliberately ignores
	// private apps and paused items, but deletion must preserve every saved
	// commerce configuration. Serialize with itemEditor and inspect the store.
	itemMu.Lock()
	defer itemMu.Unlock()
	items, err := loadItems(a)
	if err != nil {
		return true, err
	}
	return len(items) > 0, nil
}

// deleteExactApp removes and persists under one lock. If persistence fails the
// in-memory catalogue is restored, so a failed delete cannot reappear only
// after restart. A blank id is reserved for existing internal cleanup paths.
func deleteExactApp(slug, id string, persist func() error) error {
	mutex.Lock()
	var withdrawal *App
	defer func() {
		mutex.Unlock()
		if withdrawal != nil {
			publishModerationReference(*withdrawal)
		}
	}()
	a := apps[slug]
	if a == nil {
		return fmt.Errorf("app not found: %s", slug)
	}
	if id != "" && a.ID != id {
		return fmt.Errorf("app identity changed; read it again before deleting")
	}
	delete(apps, slug)
	if err := persist(); err != nil {
		apps[slug] = a
		return fmt.Errorf("save app deletion: %w", err)
	}
	if a.Public {
		copy := *a
		withdrawal = &copy
	}
	return nil
}
