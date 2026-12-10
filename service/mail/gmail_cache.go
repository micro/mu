package mail

import (
	"context"
	"errors"
	"sync"
	"time"

	"mu/internal/google"
)

var errGmailLoading = errors.New("Gmail view is loading")
var gmailViews = newGmailCache()

// GmailInbox reads the first page of connected inbox headers using the Gmail viewer's cache.
func GmailInbox(ctx context.Context, owner string) (google.GmailPage, error) {
	return gmailViews.search(ctx, owner, gmailInboxQuery, "", 20)
}

const gmailInboxQuery = "in:inbox"

func GmailLoading(err error) bool { return errors.Is(err, errGmailLoading) }

type gmailViewKey struct {
	owner, query, page, message string
	grant                       time.Time
}

type gmailView struct {
	page               google.GmailPage
	message            google.GmailMessage
	err                error
	attempted, expires time.Time
}

// Private views expire after ten minutes and are held only in memory. No polling, model calls,
// disk copies or unbounded queues: visits trigger at most one refresh per owner.
type gmailCache struct {
	mu           sync.Mutex
	views        map[gmailViewKey]gmailView
	busy         map[string]bool
	searchSource func(context.Context, string, string, string, int) (google.GmailPage, error)
	readSource   func(context.Context, string, string) (google.GmailMessage, error)
}

func newGmailCache() *gmailCache {
	return &gmailCache{views: make(map[gmailViewKey]gmailView), busy: make(map[string]bool), searchSource: google.SearchGmail, readSource: google.ReadGmail}
}

func (c *gmailCache) search(_ context.Context, owner, query, page string, _ int) (google.GmailPage, error) {
	v := c.view(gmailViewKey{owner: owner, query: query, page: page, grant: google.ConnectionVersion(owner)})
	return v.page, v.err
}

func (c *gmailCache) read(_ context.Context, owner, id string) (google.GmailMessage, error) {
	v := c.view(gmailViewKey{owner: owner, message: id, grant: google.ConnectionVersion(owner)})
	return v.message, v.err
}

func (c *gmailCache) view(key gmailViewKey) gmailView {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, v := range c.views {
		if now.After(v.expires) || (k.owner == key.owner && k.grant != key.grant) {
			delete(c.views, k)
		}
	}
	if key.grant.IsZero() || !google.HasScope(key.owner, google.GmailScope) {
		return gmailView{err: errors.New("Gmail disconnected")}
	}
	v, exists := c.views[key]
	if !exists {
		v.err = errGmailLoading
	}
	interval := time.Minute
	if key.query == gmailInboxQuery && v.err == nil {
		interval = 5 * time.Minute
	}
	if c.busy[key.owner] || (exists && now.Sub(v.attempted) < interval) || len(c.busy) >= 8 {
		return v
	}
	if len(c.views) >= 256 && !exists {
		var oldest gmailViewKey
		var expiry time.Time
		for k, entry := range c.views {
			if expiry.IsZero() || entry.expires.Before(expiry) {
				oldest, expiry = k, entry.expires
			}
		}
		delete(c.views, oldest)
	}
	v.attempted = now
	if !exists {
		v.expires = now.Add(10 * time.Minute)
	}
	c.views[key] = v
	c.busy[key.owner] = true
	go c.refresh(key)
	return v
}

func (c *gmailCache) refresh(key gmailViewKey) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var fresh gmailView
	if key.message != "" {
		fresh.message, fresh.err = c.readSource(ctx, key.owner, key.message)
	} else {
		fresh.page, fresh.err = c.searchSource(ctx, key.owner, key.query, key.page, 20)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.busy, key.owner)
	old, exists := c.views[key]
	if !exists {
		return
	}
	if google.ConnectionVersion(key.owner) != key.grant || !google.HasScope(key.owner, google.GmailScope) {
		delete(c.views, key)
		return
	}
	// A failed refresh does not replace usable content or extend its lifetime.
	if fresh.err != nil && old.err == nil {
		return
	}
	fresh.attempted = old.attempted
	fresh.expires = old.expires
	if fresh.err == nil {
		fresh.expires = time.Now().Add(10 * time.Minute)
	}
	c.views[key] = fresh
}
