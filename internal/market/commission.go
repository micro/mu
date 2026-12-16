package market

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/google/uuid"
)

// Commission is a custom build, not an app licence or a balance top-up.
type Commission struct {
	ID, Buyer, Email, Brief, Stage, Delivery, Feedback string
	Catalogue                                          bool
	Paid                                               int64
	Cents                                              int
}

// The browser submits a fresh form ID. Replaying the same form can only
// resume the identical checkout. Never send the brief to Stripe.
func CommissionCheckout(ctx context.Context, c Commission, base string) (string, error) {
	if !PlatformEnabled() || c.Buyer == "" || c.Brief == "" || c.Email == "" || c.Cents <= 0 {
		return "", errors.New("incomplete studio request")
	}
	if _, err := uuid.Parse(c.ID); err != nil {
		return "", err
	}
	db, err := open()
	if err != nil {
		return "", err
	}
	now := time.Now().Unix()
	_, err = db.Exec("DELETE FROM commissions WHERE stage='pending' AND created < ?", now-30*86400)
	if err != nil {
		return "", err
	}
	_, err = db.Exec(`INSERT INTO commissions(id,buyer,email,brief,amount,catalogue,created) VALUES(?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, c.ID, c.Buyer, c.Email, c.Brief, c.Cents, c.Catalogue, now)
	if err != nil {
		return "", err
	}
	var sid string
	err = db.QueryRow(`SELECT coalesce(session,'') FROM commissions WHERE id=? AND buyer=? AND email=? AND brief=? AND amount=? AND catalogue=? AND stage='pending' AND created>?`, c.ID, c.Buyer, c.Email, c.Brief, c.Cents, c.Catalogue, now-23*3600).Scan(&sid)
	if err != nil {
		return "", errors.New("studio request already submitted or changed")
	}
	var s session
	if sid != "" {
		if err = Stripe(ctx, "GET", "checkout/sessions/"+sid, nil, "", "", &s); err != nil {
			return "", err
		}
		if s.ID != sid || s.Status != "open" || s.URL == "" {
			return "", errors.New("checkout is no longer open")
		}
		return s.URL, nil
	}
	form := url.Values{
		"mode": {"payment"}, "client_reference_id": {c.ID}, "metadata[mu_studio]": {c.ID},
		"success_url":                                   {base + "/studio?view=request&order=" + c.ID},
		"cancel_url":                                    {base + "/studio?view=request&cancelled=1"},
		"customer_email":                                {c.Email},
		"line_items[0][quantity]":                       {"1"},
		"line_items[0][price_data][currency]":           {"usd"},
		"line_items[0][price_data][unit_amount]":        {fmt.Sprint(c.Cents)},
		"line_items[0][price_data][product_data][name]": {"Micro Studio custom web app"},
	}
	if err = Stripe(ctx, "POST", "checkout/sessions", form, "studio-"+c.ID, "", &s); err != nil {
		return "", err
	}
	if s.ID == "" || s.URL == "" {
		return "", errors.New("missing checkout")
	}
	result, err := db.Exec("UPDATE commissions SET session=? WHERE id=? AND stage='pending' AND (session IS NULL OR session=?)", s.ID, c.ID, s.ID)
	if err != nil {
		return "", err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return "", errors.New("checkout changed")
	}
	return s.URL, nil
}

// Only a verified platform event can place a paid job in the queue.
// Redelivery must not put a reviewed or refunded order back into development.
func settleCommission(s session) error {
	if s.Payment != "paid" {
		return nil
	}
	if s.Mode != "payment" || s.Status != "complete" || s.Currency != "usd" || s.ID == "" || s.Intent == "" {
		return errors.New("unexpected studio checkout")
	}
	db, err := open()
	if err != nil {
		return err
	}
	res, err := db.Exec(`UPDATE commissions SET paid=coalesce(paid,?),intent=?,
 stage=CASE WHEN EXISTS(SELECT 1 FROM revoked WHERE account=? AND intent=?) THEN 'revoked'
 WHEN stage='pending' THEN 'queued' ELSE stage END
 WHERE id=? AND session=? AND amount=? AND (intent IS NULL OR intent=?)`, time.Now().Unix(), s.Intent, platform, s.Intent, s.Reference, s.ID, s.Amount, s.Intent)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("unmatched studio checkout")
	}
	return nil
}

// CommissionQueue is the operator inbox of paid briefs. Draft source is
// loaded individually, never into the queue or a customer list.
func CommissionQueue(completed bool) ([]Commission, error) {
	db, err := open()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT id,email,brief,amount,catalogue,paid,stage,feedback FROM commissions WHERE (stage='complete' AND ?=1) OR (stage IN ('queued','building','review','ready','revision') AND ?=0) ORDER BY paid`, completed, completed)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Commission
	for rows.Next() {
		var c Commission
		if err := rows.Scan(&c.ID, &c.Email, &c.Brief, &c.Cents, &c.Catalogue, &c.Paid, &c.Stage, &c.Feedback); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CommissionFor returns the status to the purchaser. The order ID alone
// never unlocks the source. The team must review the exact snapshot first.
func CommissionFor(id, buyer string) (Commission, error) {
	db, err := open()
	if err != nil {
		return Commission{}, err
	}
	var c Commission
	err = db.QueryRow(`SELECT id,stage,feedback,catalogue,CASE WHEN stage IN ('ready','complete') THEN delivery ELSE '' END FROM commissions WHERE id=? AND buyer=? AND buyer!=''`, id, buyer).Scan(&c.ID, &c.Stage, &c.Feedback, &c.Catalogue, &c.Delivery)
	return c, err
}

func ReviewSource(id string) (string, error) {
	db, err := open()
	if err != nil {
		return "", err
	}
	var doc string
	err = db.QueryRow("SELECT delivery FROM commissions WHERE id=? AND (stage='review' OR (stage='complete' AND catalogue=1))", id).Scan(&doc)
	return doc, err
}

// AdvanceCommission is called only from the administrator's queue. A new
// draft must pass through review even for a customer-requested revision.
func AdvanceCommission(id, action, doc string) error {
	db, err := open()
	if err != nil {
		return err
	}
	var query string
	args := []any{id}
	switch action {
	case "start":
		query = "UPDATE commissions SET stage='building' WHERE id=? AND stage IN ('queued','revision')"
	case "draft":
		if doc == "" {
			return errors.New("empty draft")
		}
		query = "UPDATE commissions SET stage='review',delivery=? WHERE id=? AND stage='building'"
		args = []any{doc, id}
	case "changes":
		query = "UPDATE commissions SET stage='building' WHERE id=? AND stage='review'"
	case "approve":
		query = "UPDATE commissions SET stage='ready' WHERE id=? AND stage='review' AND delivery<>'' AND delivery=?"
		args = append(args, doc)
	default:
		return errors.New("unknown action")
	}
	res, err := db.Exec(query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("order changed")
	}
	return nil
}

func RespondToBuild(id, buyer, feedback string) error {
	db, err := open()
	if err != nil {
		return err
	}
	q := "UPDATE commissions SET stage='complete' WHERE id=? AND buyer=? AND stage='ready'"
	args := []any{id, buyer}
	if feedback != "" {
		q = "UPDATE commissions SET stage='revision',feedback=? WHERE id=? AND buyer=? AND stage='ready' AND feedback=''"
		args = []any{feedback, id, buyer}
	}
	if buyer == "" {
		return errors.New("missing buyer")
	}
	res, err := db.Exec(q, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("order changed")
	}
	return nil
}

// RecentCommissions lets a customer return after closing Stripe.
func RecentCommissions(buyer string) ([]Commission, error) {
	db, err := open()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query("SELECT id,stage,paid FROM commissions WHERE buyer=? AND buyer!='' AND paid IS NOT NULL ORDER BY paid DESC LIMIT 30", buyer)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Commission
	for rows.Next() {
		var c Commission
		if err := rows.Scan(&c.ID, &c.Stage, &c.Paid); err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, rows.Err()
}
