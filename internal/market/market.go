// Package market keeps cash purchases separate from the spendable credit ledger.
package market

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
	"mu/internal/auth"
	"mu/internal/dir"
	"mu/internal/settings"
)

type Request func(context.Context, string, string, url.Values, string, string, any) error

var Stripe Request

// platform is an internal order namespace, never a Stripe-Account header.
const platform = "platform"

func PlatformOwner(owner string) bool {
	if owner == auth.OperatorID {
		return true
	}
	a, err := auth.GetAccount(owner)
	return err == nil && a.Admin
}
func PlatformEnabled() bool {
	return Stripe != nil && settings.Get("STRIPE_SECRET_KEY") != "" && settings.Get("STRIPE_WEBHOOK_SECRET") != ""
}
func Available(owner string) bool {
	if PlatformOwner(owner) {
		return PlatformEnabled()
	}
	return Enabled()
}
func header(acct string) string {
	if acct == platform {
		return ""
	}
	return acct
}
func Enabled() bool {
	return Stripe != nil && settings.Get("STRIPE_SECRET_KEY") != "" && settings.Get("STRIPE_CONNECT_WEBHOOK_SECRET") != ""
}
func USD(n int) string { return fmt.Sprintf("$%d.%02d", n/100, n%100) }
func Fee(n int) int    { return (n + 5) / 10 }

var open = sync.OnceValues(func() (*sql.DB, error) {
	path := filepath.Join(dir.Data(), "market.db")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	f.Close()
	return database(path)
})

func database(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS sellers(owner TEXT PRIMARY KEY, account TEXT UNIQUE NOT NULL);
CREATE TABLE IF NOT EXISTS orders(id TEXT PRIMARY KEY, app TEXT NOT NULL, owner TEXT NOT NULL, buyer TEXT NOT NULL, title TEXT NOT NULL, snapshot TEXT NOT NULL, account TEXT NOT NULL, amount INTEGER NOT NULL, session TEXT UNIQUE, intent TEXT, status TEXT NOT NULL, created INTEGER NOT NULL, paid INTEGER);
CREATE UNIQUE INDEX IF NOT EXISTS active ON orders(app,owner,buyer) WHERE status IN ('pending','paid');
CREATE INDEX IF NOT EXISTS history ON orders(owner,paid);
CREATE TABLE IF NOT EXISTS commissions(
 id TEXT PRIMARY KEY, buyer TEXT NOT NULL, email TEXT NOT NULL, brief TEXT NOT NULL,
 amount INTEGER NOT NULL, catalogue INTEGER NOT NULL, created INTEGER NOT NULL,
 session TEXT UNIQUE, intent TEXT UNIQUE, paid INTEGER, stage TEXT NOT NULL DEFAULT 'pending',
 delivery TEXT NOT NULL DEFAULT '', feedback TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS commission_queue ON commissions(stage,paid);
CREATE TABLE IF NOT EXISTS revoked(account TEXT,intent TEXT,PRIMARY KEY(account,intent));`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
func Seller(owner string) (string, error) {
	db, e := open()
	if e != nil {
		return "", e
	}
	var id string
	e = db.QueryRow("SELECT account FROM sellers WHERE owner=?", owner).Scan(&id)
	if errors.Is(e, sql.ErrNoRows) {
		return "", nil
	}
	return id, e
}
func Ready(ctx context.Context, owner string) bool {
	if PlatformOwner(owner) {
		return PlatformEnabled()
	}
	if !Enabled() {
		return false
	}
	id, e := Seller(owner)
	if e != nil || id == "" {
		return false
	}
	var a struct {
		Charges bool `json:"charges_enabled"`
		Payouts bool `json:"payouts_enabled"`
	}
	return Stripe(ctx, "GET", "accounts/"+id, nil, "", "", &a) == nil && a.Charges && a.Payouts
}
func Connect(ctx context.Context, owner, base string) (string, error) {
	if !Enabled() || owner == "" || PlatformOwner(owner) {
		return "", errors.New("seller onboarding unavailable")
	}
	id, e := Seller(owner)
	if e != nil {
		return "", e
	}
	if id == "" {
		var a struct{ ID string }
		if e = Stripe(ctx, "POST", "accounts", url.Values{"type": {"standard"}}, "seller-"+owner, "", &a); e != nil {
			return "", e
		}
		if a.ID == "" {
			return "", errors.New("missing account")
		}
		db, _ := open()
		if _, e = db.Exec("INSERT INTO sellers VALUES(?,?)", owner, a.ID); e != nil {
			return "", e
		}
		id = a.ID
	}
	back := base + "/studio?view=sales"
	var link struct{ URL string }
	e = Stripe(ctx, "POST", "account_links", url.Values{"account": {id}, "type": {"account_onboarding"}, "return_url": {back}, "refresh_url": {back}}, "", "", &link)
	return link.URL, e
}

func Owns(app, owner, buyer string) bool {
	if buyer == "" || app == "" {
		return false
	}
	db, e := open()
	if e != nil {
		return false
	}
	var n int
	return db.QueryRow("SELECT 1 FROM orders WHERE app=? AND owner=? AND buyer=? AND status='paid'", app, owner, buyer).Scan(&n) == nil
}

type Item struct {
	ID, Owner, Title, URL, HTML string
	Cents                       int
}
type session struct {
	ID, URL, Mode, Currency, Status string
	Payment                         string `json:"payment_status"`
	Intent                          string `json:"payment_intent"`
	Amount                          int    `json:"amount_total"`
	Reference                       string `json:"client_reference_id"`
}

func Checkout(ctx context.Context, item Item, buyer string) (string, error) {
	if item.HTML == "" || buyer == "" || buyer == item.Owner || item.ID == "" || item.Cents < 100 || item.Cents > 9999 || !Ready(ctx, item.Owner) {
		return "", errors.New("checkout unavailable")
	}
	acct := platform
	if !PlatformOwner(item.Owner) {
		var e error
		acct, e = Seller(item.Owner)
		if e != nil || acct == "" {
			return "", errors.New("missing seller")
		}
	}
	db, e := open()
	if e != nil {
		return "", e
	}
	_, e = db.Exec(`INSERT OR IGNORE INTO orders(id,app,owner,buyer,title,snapshot,account,amount,status,created) VALUES(?,?,?,?,?,?,?,?,'pending',?)`, uuid.NewString(), item.ID, item.Owner, buyer, item.Title, item.HTML, acct, item.Cents, time.Now().Unix())
	if e != nil {
		return "", e
	}
	var id, title, sid string
	var amount, created int
	e = db.QueryRow(`SELECT id,title,amount,coalesce(session,''),created FROM orders WHERE app=? AND owner=? AND buyer=? AND account=? AND status='pending'`, item.ID, item.Owner, buyer, acct).Scan(&id, &title, &amount, &sid, &created)
	if e != nil {
		return "", e
	}
	var s session
	if sid != "" {
		if e = Stripe(ctx, "GET", "checkout/sessions/"+sid, nil, "", header(acct), &s); e != nil {
			return "", e
		}
		if s.Status == "expired" {
			_, e = db.Exec("UPDATE orders SET status='expired',snapshot='' WHERE id=? AND status='pending'", id)
			if e != nil {
				return "", e
			}
			return Checkout(ctx, item, buyer)
		}
		if s.Payment == "paid" {
			return item.URL, settle(acct, sid, s)
		}
		if amount != item.Cents && s.Status == "open" {
			var expired session
			if e = Stripe(ctx, "POST", "checkout/sessions/"+sid+"/expire", url.Values{}, "expire-"+id, header(acct), &expired); e != nil || expired.Status != "expired" {
				return "", errors.New("cannot retire old price")
			}
			if _, e = db.Exec("UPDATE orders SET status='expired',snapshot='' WHERE id=? AND status='pending'", id); e != nil {
				return "", e
			}
			return Checkout(ctx, item, buyer)
		}
		if amount != item.Cents || s.Status != "open" {
			return "", errors.New("pending checkout")
		}
		return s.URL, nil
	}
	if time.Now().Unix()-int64(created) > 23*3600 {
		// A checkout URL is only returned after its session ID is durable.
		res, err := db.Exec("UPDATE orders SET status='expired',snapshot='' WHERE id=? AND session IS NULL AND status='pending'", id)
		if err != nil {
			return "", err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			return Checkout(ctx, item, buyer)
		}
		return "", errors.New("checkout changed")
	}
	if amount != item.Cents {
		return "", errors.New("unconfirmed checkout needs review")
	}
	form := url.Values{
		"mode":                                          {"payment"},
		"payment_method_types[0]":                       {"card"},
		"client_reference_id":                           {id},
		"success_url":                                   {item.URL + "?purchase=" + id},
		"cancel_url":                                    {item.URL},
		"metadata[mu_app]":                              {id},
		"line_items[0][quantity]":                       {"1"},
		"line_items[0][price_data][currency]":           {"usd"},
		"line_items[0][price_data][unit_amount]":        {fmt.Sprint(amount)},
		"line_items[0][price_data][product_data][name]": {title}}
	if acct != platform {
		form.Set("payment_intent_data[application_fee_amount]", fmt.Sprint(Fee(amount)))
	}
	if e = Stripe(ctx, "POST", "checkout/sessions", form, "app-"+id, header(acct), &s); e != nil {
		return "", e
	}
	if s.ID == "" || s.URL == "" {
		return "", errors.New("incomplete checkout")
	}
	res, e := db.Exec("UPDATE orders SET session=? WHERE id=? AND status='pending' AND (session IS NULL OR session=?)", s.ID, id, s.ID)
	if e == nil {
		if n, _ := res.RowsAffected(); n != 1 {
			return "", errors.New("checkout changed")
		}
	}
	return s.URL, e
}

func settle(acct, sid string, s session) error {
	if s.Payment != "paid" || s.Status != "complete" || s.Mode != "payment" || s.Currency != "usd" || s.Intent == "" || sid == "" || s.ID != sid || acct == "" {
		return errors.New("unexpected checkout")
	}
	db, e := open()
	if e != nil {
		return e
	}
	res, e := db.Exec(`UPDATE orders SET status=CASE WHEN EXISTS(SELECT 1 FROM revoked WHERE account=? AND intent=?) THEN 'revoked' ELSE 'paid' END,paid=coalesce(paid,?),intent=? WHERE id=? AND account=? AND session=? AND amount=? AND status IN ('pending','paid','revoked')`, acct, s.Intent, time.Now().Unix(), s.Intent, s.Reference, acct, sid, s.Amount)
	if e != nil {
		return e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("unmatched checkout")
	}
	return nil
}

func Revoke(acct, intent string) error {
	if acct == "" || intent == "" {
		return nil
	}
	db, e := open()
	if e != nil {
		return e
	}
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("INSERT OR IGNORE INTO revoked VALUES(?,?)", acct, intent); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE orders SET status='revoked' WHERE account=? AND intent=?", acct, intent); e != nil {
		return e
	}
	if acct == platform {
		if _, e = tx.Exec("UPDATE commissions SET stage='revoked' WHERE intent=?", intent); e != nil {
			return e
		}
	}
	return tx.Commit()
}

type Sale struct {
	Title, Status string
	Amount        int
	Date          time.Time
}
type Report struct {
	Count, Gross, Fees int
	Recent             []Sale
}

func Sales(owner string) (Report, error) {
	var r Report
	db, e := open()
	if e != nil {
		return r, e
	}
	e = db.QueryRow(`SELECT count(*),coalesce(sum(amount),0),coalesce(sum(CASE WHEN account='platform' THEN 0 ELSE (amount+5)/10 END),0) FROM orders WHERE owner=? AND status='paid'`, owner).Scan(&r.Count, &r.Gross, &r.Fees)
	if e != nil {
		return r, e
	}
	rows, e := db.Query("SELECT title,status,amount,paid FROM orders WHERE owner=? AND paid IS NOT NULL ORDER BY paid DESC LIMIT 50", owner)
	if e != nil {
		return r, e
	}
	defer rows.Close()
	for rows.Next() {
		var s Sale
		var t int64
		if e = rows.Scan(&s.Title, &s.Status, &s.Amount, &t); e != nil {
			return r, e
		}
		s.Date = time.Unix(t, 0).UTC()
		r.Recent = append(r.Recent, s)
	}
	return r, rows.Err()
}

// PlatformEvent receives only verified events from the existing billing webhook.
func PlatformEvent(kind string, raw []byte) (bool, error) {
	switch kind {
	case "checkout.session.completed", "checkout.session.async_payment_succeeded":
		var s struct {
			Metadata  map[string]string
			Reference string `json:"client_reference_id"`
		}
		if e := json.Unmarshal(raw, &s); e != nil {
			return true, e
		}
		if id := s.Metadata["mu_studio"]; id != "" {
			if id != s.Reference {
				return true, errors.New("studio reference mismatch")
			}
			var checkout session
			if err := json.Unmarshal(raw, &checkout); err != nil {
				return true, err
			}
			return true, settleCommission(checkout)
		}
		if s.Metadata["mu_app"] == "" {
			return false, nil
		}
		if s.Metadata["mu_app"] != s.Reference {
			return true, errors.New("app reference mismatch")
		}
		return true, event(kind, platform, raw)
	case "charge.refunded", "charge.dispute.created":
		return false, event(kind, platform, raw)
	}
	return false, nil
}

// Event runs only after verification with the connected-account signing secret.
// A seller can also have unrelated Checkout sessions on the same account.
func Event(kind, acct string, raw []byte) error {
	if acct == "" || acct == platform {
		return nil
	}
	return event(kind, acct, raw)
}
func event(kind, acct string, raw []byte) error {
	switch kind {
	case "checkout.session.completed", "checkout.session.async_payment_succeeded":
		var s session
		if e := json.Unmarshal(raw, &s); e != nil {
			return e
		}
		if s.Reference == "" || s.Payment != "paid" {
			return nil
		}
		db, e := open()
		if e != nil {
			return e
		}
		var n int
		e = db.QueryRow("SELECT 1 FROM orders WHERE account=? AND id=?", acct, s.Reference).Scan(&n)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		return settle(acct, s.ID, s)
	case "charge.refunded", "charge.dispute.created":
		var c struct {
			Intent   string `json:"payment_intent"`
			Refunded bool
		}
		if e := json.Unmarshal(raw, &c); e != nil {
			return e
		}
		if c.Refunded || kind == "charge.dispute.created" {
			return Revoke(acct, c.Intent)
		}
	}
	return nil
}

type Purchase struct{ ID, App, Owner, Title string }

func Purchases(buyer string) ([]Purchase, error) {
	db, e := open()
	if e != nil {
		return nil, e
	}
	rows, e := db.Query("SELECT id,app,owner,title FROM orders WHERE buyer=? AND status='paid' ORDER BY paid DESC", buyer)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var list []Purchase
	for rows.Next() {
		var p Purchase
		if e = rows.Scan(&p.ID, &p.App, &p.Owner, &p.Title); e != nil {
			return nil, e
		}
		list = append(list, p)
	}
	return list, rows.Err()
}
func Original(buyer, id string) (string, error) {
	db, e := open()
	if e != nil {
		return "", e
	}
	var doc string
	e = db.QueryRow("SELECT snapshot FROM orders WHERE id=? AND buyer=? AND status='paid'", id, buyer).Scan(&doc)
	return doc, e
}

// ConfirmReturn checks a pending order with Stripe if the browser beats the webhook.
// Browser parameters never supply the seller, payment status or Checkout session.
func ConfirmReturn(ctx context.Context, id, app, owner, buyer string) {
	if Stripe == nil || id == "" || buyer == "" {
		return
	}
	db, e := open()
	if e != nil {
		return
	}
	var acct, sid string
	if db.QueryRow("SELECT account,session FROM orders WHERE id=? AND app=? AND owner=? AND buyer=? AND status='pending'", id, app, owner, buyer).Scan(&acct, &sid) != nil {
		return
	}
	var s session
	if Stripe(ctx, "GET", "checkout/sessions/"+sid, nil, "", header(acct), &s) == nil && s.Reference == id && s.Payment == "paid" {
		_ = settle(acct, sid, s)
	}
}
