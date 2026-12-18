package payment

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
	"mu/internal/app"
	"mu/internal/dir"
	"mu/internal/usage"
)

// Receipt is an incoming settlement, independent of the rolling usage log.
// Never persist the signed payload, request arguments, headers or query string.
type Receipt struct {
	Recorded                                       time.Time
	Kind, Host, Path, Operation                    string
	Tool, ReferrerHost, BazaarStatus               string
	DiscoverySource, DiscoveryVia, DiscoveryMethod string
	Network, Transaction, Payer, Recipient         string
	Asset, Symbol, Atomic                          string
	Decimals                                       int
	ProviderCosts                                  []app.ProviderCost `json:"provider_costs,omitempty"`
}

func openReceipts() (*sql.DB, error) {
	root := dir.Data()
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(root, "x402-receipts.db")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=synchronous(FULL)")
	if err != nil {
		return nil, err
	}
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS receipts(
 id INTEGER PRIMARY KEY, network TEXT NOT NULL, tx TEXT COLLATE NOCASE,
 receipt TEXT NOT NULL, UNIQUE(network,tx))`); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// RecordSettlement runs after money has moved. A storage error must never
// cause a second charge. Keep an operator recovery record on failure.
func RecordSettlement(req *PaymentRequirements, r Receipt) {
	recordSettlement(req, r, usage.Activity{})
}
func recordSettlement(req *PaymentRequirements, r Receipt, meta usage.Activity) {
	if meta.DiscoveryMethod != "" {
		r.DiscoverySource, r.DiscoveryVia, r.DiscoveryMethod = meta.DiscoverySource, meta.DiscoveryVia, meta.DiscoveryMethod
	}
	r.Recorded = time.Now().UTC()
	r.Network = NormalizeNetwork(req.Network)
	r.Transaction = strings.TrimSpace(r.Transaction)
	r.Recipient = req.PayTo
	r.Asset = req.Asset
	r.Atomic = req.AmountAtomic()
	for _, a := range x402AssetsByNetwork[r.Network] {
		if strings.EqualFold(a.Address, r.Asset) {
			r.Symbol = a.Symbol
			r.Decimals = a.Decimals
			break
		}
	}
	data, _ := json.Marshal(r)
	inserted, err := insertReceipt(r.Network, r.Transaction, data)
	if err != nil {
		app.Log("x402", "receipt write failed: %v recovery=%s", err, data)
	}
	if inserted || err != nil {
		meta.Surface, meta.PaymentMethod, meta.Outcome = "payment", "x402", "ok"
		meta.Host, meta.Path, meta.Operation, meta.Tool = r.Host, r.Path, r.Operation, r.Tool
		meta.Account, meta.ReferrerHost, meta.BazaarStatus = r.Payer, r.ReferrerHost, r.BazaarStatus
		meta.DiscoverySource, meta.DiscoveryVia, meta.DiscoveryMethod = r.DiscoverySource, r.DiscoveryVia, r.DiscoveryMethod
		meta.Transaction, meta.AmountAtomic, meta.Asset, meta.Network = r.Transaction, r.Atomic, r.Asset, r.Network
		meta.Price = priceLabel(*req)
		usage.RecordActivity(meta)
	}
}

func insertReceipt(network, tx string, data []byte) (bool, error) {
	db, err := openReceipts()
	if err != nil {
		return false, err
	}
	defer db.Close()
	// A missing facilitator hash is not a shared identity.
	res, err := db.Exec(`INSERT INTO receipts(network,tx,receipt) VALUES(?,NULLIF(?,''),?) ON CONFLICT(network,tx) DO NOTHING`, network, tx, string(data))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// WalkReceipts reads newest first. A zero limit streams the complete export.
func WalkReceipts(before int64, limit int, visit func(int64, Receipt) error) error {
	if before < 0 || limit < 0 {
		return errors.New("invalid receipt range")
	}
	db, err := openReceipts()
	if err != nil {
		return err
	}
	defer db.Close()
	if before == 0 {
		before = 1<<63 - 1
	}
	if limit == 0 {
		limit = -1
	}
	rows, err := db.Query("SELECT id,receipt FROM receipts WHERE id < ? ORDER BY id DESC LIMIT ?", before, limit)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var data []byte
		var r Receipt
		if err := rows.Scan(&id, &data); err != nil {
			return err
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return err
		}
		if err := visit(id, r); err != nil {
			return err
		}
	}
	return rows.Err()
}
