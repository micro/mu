package apps

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"mu/internal/origin"
	"mu/internal/service"

	"github.com/google/uuid"
	"go-micro.dev/v6/metadata"
)

type PublishRequest struct {
	Name        string `json:"name" required:"true" description:"Public app name"`
	HTML        string `json:"html" required:"true" description:"Complete self-contained HTML up to 256 KiB"`
	Description string `json:"description" description:"Short description"`
}
type PublishResponse struct {
	Slug string `json:"slug"`
	URL  string `json:"url"`
}

// Only a short-lived single-use reference crosses the local RPC boundary.
// A caller cannot supply payment evidence as an app argument.
var payments sync.Map

const grantKey = "Mu-App-Publish-Grant"

func WithPublishPayment(ctx context.Context, settle func() (string, string, error)) (context.Context, func()) {
	id := uuid.NewString()
	payments.Store(id, settle)
	return metadata.Set(ctx, grantKey, id), func() { payments.Delete(id) }
}
func (Server) Publish(ctx context.Context, req *PublishRequest, rsp *PublishResponse) error {
	key, _ := metadata.Get(ctx, grantKey)
	v, ok := payments.LoadAndDelete(key)
	if !ok || !strings.HasPrefix(service.AccountFrom(ctx), "x402:") {
		return errors.New("use the x402 host and a wallet payment, or apps_create with an account")
	}
	slug, err := publishWalletApp(req.Name, req.Description, req.HTML, v.(func() (string, string, error)))
	if err != nil {
		return err
	}
	rsp.Slug = slug
	rsp.URL = origin.Self() + "/apps/" + slug
	return nil
}

// publishWalletApp is the paid gateway's commit boundary. Validate before
// charging and derive ownership exclusively from the settled receipt.
func publishWalletApp(name, description, doc string, settle func() (string, string, error)) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 || len(description) > 512 || strings.TrimSpace(doc) == "" || len(doc) > MaxHTMLSize {
		return "", errors.New("provide a name (100 bytes), optional description (512 bytes) and self-contained HTML (256 KiB maximum)")
	}
	if err := checkAppSafety(name, description, doc); err != nil {
		return "", err
	}
	if issues := append(ScanApp(doc), runtimeIssues(doc)...); len(issues) > 0 {
		return "", errors.New(strings.Join(issues, ". "))
	}
	payer, tx, err := settle()
	if err != nil {
		return "", err
	}
	if payer == "" || tx == "" {
		return "", errors.New("missing payment receipt")
	}
	owner := "x402:" + strings.ToLower(payer)
	ref := fmt.Sprintf("publish-%x", sha256.Sum256([]byte(tx)))
	mutex.Lock()
	defer mutex.Unlock()
	for _, a := range apps {
		if a.ID == ref {
			if a.AuthorID != owner || a.HTML != doc || a.Name != name || a.Description != description {
				return "", errors.New("receipt already used")
			}
			return a.Slug, nil
		}
	}
	slug := "app-" + uuid.NewString()
	for slugTaken(slug) {
		slug = "app-" + uuid.NewString()
	}
	now := time.Now()
	a := &App{ID: ref, Slug: slug, Name: name, AuthorID: owner, Author: "Wallet publisher", Description: description, HTML: doc, Public: true, CreatedAt: now, UpdatedAt: now}
	snapshotVersion(a, "Published via x402")
	apps[slug] = a
	if err := saveLocked(); err != nil {
		delete(apps, slug)
		return "", fmt.Errorf("payment received but save failed, contact support with receipt %s", tx)
	}
	return slug, nil
}

// unlistPublishChecks retires only known x402 smoke tests. Keep their public
// links and payment receipts intact. Names alone are not unique.
func unlistPublishChecks(a *App) {
	if !a.Public || !strings.HasPrefix(a.AuthorID, "x402:") || !strings.HasPrefix(a.ID, "publish-") {
		return
	}
	var name string
	switch a.Slug {
	case "app-9ab9d6ad-43aa-4173-b9a0-4d8fab2f8c70", "app-1adb557a-6a15-4ab8-b2e8-ab6700529a23", "app-33f98ff9-c170-449c-9141-cb28b99b4e72":
		name = "Hello"
	case "app-07843a56-fc9a-4791-9b1a-76163b2dbc38":
		name = "x402 Discovery Canary 2026-12-17"
	default:
		return
	}
	if a.Name == name {
		a.Public = false
		a.Unlisted = true
	}
}
