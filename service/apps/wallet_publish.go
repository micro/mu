package apps

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"strings"
	"time"
)

// PublishWalletApp is the paid gateway's commit boundary. Validate before
// charging and derive ownership exclusively from the settled receipt.
func PublishWalletApp(name, description, doc string, settle func() (string, string, error)) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 || len(description) > 512 || strings.TrimSpace(doc) == "" || len(doc) > MaxHTMLSize {
		return "", errors.New("provide a name (100 bytes), optional description (512 bytes) and self-contained HTML (256 KiB maximum)")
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
