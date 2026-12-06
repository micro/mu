package mail

import (
	"context"
	"errors"
	"testing"
	"time"

	"mu/internal/google"
)

func waitGmailRefresh(t *testing.T, c *gmailCache) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		idle := len(c.busy) == 0
		c.mu.Unlock()
		if idle {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("refresh did not finish")
}

func TestGmailCacheNonblockingAndPrivate(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "gmail-cache-owner"
	google.Store(owner, "a@example.com", "fake", []string{google.GmailScope})
	defer google.Store(owner, "a@example.com", "fake", nil)
	c := newGmailCache()
	started, release := make(chan struct{}), make(chan struct{})
	c.searchSource = func(ctx context.Context, account, query, page string, limit int) (google.GmailPage, error) {
		close(started)
		<-release
		return google.GmailPage{Messages: []google.GmailMessage{{Subject: "private"}}}, nil
	}
	// The first visit returns before the provider is released.
	_, err := c.search(context.Background(), owner, "", "", 20)
	if !errors.Is(err, errGmailLoading) {
		t.Fatal(err)
	}
	<-started
	_, err = c.search(context.Background(), owner, "", "", 20)
	if !errors.Is(err, errGmailLoading) {
		t.Fatal(err)
	}
	close(release)
	waitGmailRefresh(t, c)
	page, err := c.search(context.Background(), owner, "", "", 20)
	if err != nil || len(page.Messages) != 1 {
		t.Fatal("missing cached page")
	}
	page, _ = c.search(context.Background(), "another-owner", "", "", 20)
	if len(page.Messages) != 0 {
		t.Fatal("cross-account leak")
	}
	// A failed background refresh retains the successful cached page.
	c.searchSource = func(context.Context, string, string, string, int) (google.GmailPage, error) {
		return google.GmailPage{}, errors.New("offline")
	}
	c.mu.Lock()
	for k, v := range c.views {
		v.attempted = time.Now().Add(-2 * time.Minute)
		c.views[k] = v
	}
	c.mu.Unlock()
	page, err = c.search(context.Background(), owner, "", "", 20)
	if err != nil || len(page.Messages) != 1 {
		t.Fatal("stale content unavailable")
	}
	waitGmailRefresh(t, c)
	page, err = c.search(context.Background(), owner, "", "", 20)
	if err != nil || len(page.Messages) != 1 {
		t.Fatal("failure discarded cached content")
	}
	// A new Google grant cannot see the previous grant's cached messages.
	google.Store(owner, "b@example.com", "new-token", []string{google.GmailScope})
	page, _ = c.search(context.Background(), owner, "", "", 20)
	if len(page.Messages) != 0 {
		t.Fatal("old grant content exposed")
	}
	waitGmailRefresh(t, c)
}

func TestGmailCacheDiscardsRevokedInflightRead(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "gmail-cache-read"
	google.Store(owner, "a@example.com", "fake", []string{google.GmailScope})
	defer google.Store(owner, "a@example.com", "fake", nil)
	c := newGmailCache()
	release := make(chan struct{})
	c.readSource = func(context.Context, string, string) (google.GmailMessage, error) {
		<-release
		return google.GmailMessage{Text: "secret"}, nil
	}
	_, err := c.read(context.Background(), owner, "id")
	if !errors.Is(err, errGmailLoading) {
		t.Fatal(err)
	}
	google.Store(owner, "a@example.com", "fake", nil)
	close(release)
	waitGmailRefresh(t, c)
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.views) != 0 {
		t.Fatal("revoked response cached")
	}
}
