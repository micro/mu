// Package userdb is the shared collections data layer behind mu.db. A record has
// a server-set owner and a private/public flag; reads are owner-scoped and writes
// are owner-checked. A namespace isolates one logical store — the app SDK uses
// "apps/{slug}" so each app's data is separate, while the MCP/REST surface uses
// "api" so a caller's records live alongside everyone's under owner scoping.
//
// Security: the owner is always the authenticated caller, set by the calling
// layer from the session — never taken from untrusted input. There is no query
// language (records are JSON filtered in Go), so no injection surface, and keys
// are confined by internal/data.
package userdb

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"mu/internal/data"
	"mu/internal/event"

	"github.com/google/uuid"
)

const (
	// MaxRecords caps records per owner per collection.
	MaxRecords = 2000
	// MaxRecordSize caps a single record's JSON size.
	MaxRecordSize = 64 * 1024
	// MaxListLimit caps how many records a single list returns.
	MaxListLimit = 200
)

// Errors returned by the store.
var (
	ErrBadCollection = errors.New("invalid collection name")
	ErrBadNamespace  = errors.New("invalid namespace")
	ErrNoData        = errors.New("data is required")
	ErrTooLarge      = errors.New("record exceeds 64KB limit")
	ErrFull          = errors.New("you have too many records in this collection")
	ErrNotFound      = errors.New("not found")
	ErrForbidden     = errors.New("not your record")
	ErrAuth          = errors.New("authentication required")
)

// safeSegment keeps namespace/collection names to a path-free charset.
var safeSegment = regexp.MustCompile(`^[a-z0-9][a-z0-9_/-]{0,79}$`)
var collectionRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

var mu sync.Mutex

// Record is one stored item. Owner and timestamps are managed here; Data is the
// caller's arbitrary JSON payload.
type Record struct {
	ID      string                 `json:"id"`
	Owner   string                 `json:"owner"`
	Public  bool                   `json:"public"`
	Data    map[string]interface{} `json:"data"`
	Created time.Time              `json:"created"`
	Updated time.Time              `json:"updated"`
}

func key(ns, collection string) (string, error) {
	if !safeSegment.MatchString(ns) || strings.Contains(ns, "..") {
		return "", ErrBadNamespace
	}
	if !collectionRe.MatchString(collection) {
		return "", ErrBadCollection
	}
	return ns + "/db/" + collection + ".json", nil
}

// Create stores a new record owned by owner. owner must be non-empty.
func Create(ns, owner, collection string, dataObj map[string]interface{}, public bool, facts ...event.Record) (*Record, error) {
	if owner == "" {
		return nil, ErrAuth
	}
	k, err := key(ns, collection)
	if err != nil {
		return nil, err
	}
	if len(dataObj) == 0 {
		return nil, ErrNoData
	}
	if b, _ := json.Marshal(dataObj); len(b) > MaxRecordSize {
		return nil, ErrTooLarge
	}
	mu.Lock()
	defer mu.Unlock()
	recs := load(k)
	owned := 0
	for i := range recs {
		if recs[i].Owner == owner {
			owned++
		}
	}
	if owned >= MaxRecords {
		return nil, ErrFull
	}
	now := time.Now()
	rec := Record{ID: uuid.New().String(), Owner: owner, Public: public, Data: dataObj, Created: now, Updated: now}
	recs = append(recs, rec)
	if err := data.CommitJSON(k, recs, append(facts, recordEvent(ns, collection, rec, "created"))...); err != nil {
		return nil, err
	}
	return &rec, nil
}

// Get returns a record the caller may see (public, or owned). caller "" is a
// guest and may only see public records.
func Get(ns, caller, collection, id string) (*Record, error) {
	k, err := key(ns, collection)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	recs, err := loadChecked(k)
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	for i := range recs {
		if recs[i].ID == id {
			if recs[i].Public || (caller != "" && recs[i].Owner == caller) {
				r := recs[i]
				return &r, nil
			}
			break
		}
	}
	return nil, ErrNotFound
}

// List returns records for scope "mine" (default), "public" or "all", with an
// optional equality/operator filter, sort field and limit. A guest (caller "")
// is forced to "public".
func List(ns, caller, collection, scope string, where map[string]interface{}, sortField, order string, limit int) ([]Record, error) {
	return ListVisible(ns, caller, collection, scope, where, sortField, order, limit, nil)
}

// ListVisible applies a trusted runtime visibility policy before sorting and limiting.
func ListVisible(ns, caller, collection, scope string, where map[string]interface{}, sortField, order string, limit int, visible func(Record) bool) ([]Record, error) {
	k, err := key(ns, collection)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	recs := load(k)
	mu.Unlock()
	if scope == "" {
		scope = "mine"
	}
	if caller == "" {
		scope = "public"
	}
	out := filterVisible(filter(recs, scope, caller, where), visible)
	sortRecords(out, sortField, order)
	if limit <= 0 || limit > MaxListLimit {
		limit = MaxListLimit
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Page returns a bounded page after applying the same ownership filters as List.
func Page(ns, caller, collection, scope string, offset, limit int) ([]Record, bool, error) {
	return PageVisible(ns, caller, collection, scope, nil, offset, limit, nil)
}

// PageVisible filters records by query and trusted runtime policy before paginating,
// newest first with stable ID ties.
func PageVisible(ns, caller, collection, scope string, where map[string]interface{}, offset, limit int, visible func(Record) bool) ([]Record, bool, error) {
	k, err := key(ns, collection)
	if err != nil {
		return nil, false, err
	}
	if offset < 0 {
		return nil, false, errors.New("invalid offset")
	}
	if limit <= 0 || limit > MaxListLimit {
		limit = MaxListLimit
	}
	if scope == "" {
		scope = "mine"
	}
	if caller == "" {
		scope = "public"
	}
	mu.Lock()
	recs := load(k)
	mu.Unlock()
	out := filterVisible(filter(recs, scope, caller, where), visible)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Created.Equal(out[j].Created) {
			return out[i].ID < out[j].ID
		}
		return out[i].Created.After(out[j].Created)
	})
	if offset >= len(out) {
		return []Record{}, false, nil
	}
	end := offset + limit
	more := end < len(out)
	if end > len(out) {
		end = len(out)
	}
	return out[offset:end], more, nil
}

// Apply the runtime policy after the store's ownership filtering. The policy
// runs outside the data lock so account lookups cannot invert lock ordering.
func filterVisible(records []Record, visible func(Record) bool) []Record {
	if visible == nil {
		return records
	}
	out := records[:0]
	for _, rec := range records {
		if visible(rec) {
			out = append(out, rec)
		}
	}
	return out
}

// LatestBy returns the newest private record per group, applying the limit
// after grouping. A busy conversation must not crowd every other one out of
// a conversation list. Missing grouping fields have their string zero value.
func LatestBy(ns, caller, collection string, fields []string, sortField string, limit int) ([]Record, error) {
	if caller == "" {
		return nil, ErrAuth
	}
	k, err := key(ns, collection)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	recs := load(k)
	mu.Unlock()
	recs = filter(recs, "mine", caller, nil)
	sort.SliceStable(recs, func(i, j int) bool {
		comparison := cmpValue(recs[i].Data[sortField], recs[j].Data[sortField])
		if comparison == 0 {
			return recs[i].Created.After(recs[j].Created)
		}
		return comparison > 0
	})
	if limit <= 0 || limit > MaxListLimit {
		limit = MaxListLimit
	}
	seen := map[string]bool{}
	var out []Record
	for _, rec := range recs {
		values := make([]interface{}, len(fields))
		for i, field := range fields {
			values[i] = rec.Data[field]
			if values[i] == nil {
				values[i] = ""
			}
		}
		encoded, err := json.Marshal(values)
		if err != nil {
			return nil, err
		}
		group := string(encoded)
		if seen[group] {
			continue
		}
		seen[group] = true
		out = append(out, rec)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// Update replaces a record's data (and public flag). Owner only.
func Update(ns, caller, collection, id string, dataObj map[string]interface{}, public bool, facts ...event.Record) (*Record, error) {
	if caller == "" {
		return nil, ErrAuth
	}
	k, err := key(ns, collection)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	defer mu.Unlock()
	recs := load(k)
	for i := range recs {
		if recs[i].ID != id {
			continue
		}
		if recs[i].Owner != caller {
			return nil, ErrForbidden
		}
		if len(dataObj) > 0 {
			if b, _ := json.Marshal(dataObj); len(b) > MaxRecordSize {
				return nil, ErrTooLarge
			}
			recs[i].Data = dataObj
		}
		recs[i].Public = public
		recs[i].Updated = time.Now()
		if err := data.CommitJSON(k, recs, append(facts, recordEvent(ns, collection, recs[i], "updated"))...); err != nil {
			return nil, err
		}
		r := recs[i]
		return &r, nil
	}
	return nil, ErrNotFound
}

// Delete removes a record. Owner only.
func Delete(ns, caller, collection, id string) error {
	if caller == "" {
		return ErrAuth
	}
	k, err := key(ns, collection)
	if err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	recs := load(k)
	for i := range recs {
		if recs[i].ID == id {
			if recs[i].Owner != caller {
				return ErrForbidden
			}
			deleted := recs[i]
			recs = append(recs[:i], recs[i+1:]...)
			return data.CommitJSON(k, recs, recordEvent(ns, collection, deleted, "deleted"))
		}
	}
	return ErrNotFound
}

// Clear removes the caller's records from one collection in a single commit.
func Clear(ns, caller, collection string) error {
	if caller == "" {
		return ErrAuth
	}
	k, err := key(ns, collection)
	if err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	recs, err := loadChecked(k)
	if err != nil {
		return err
	}
	kept := make([]Record, 0, len(recs))
	var facts []event.Record
	for _, rec := range recs {
		if rec.Owner == caller {
			facts = append(facts, recordEvent(ns, collection, rec, "deleted"))
		} else {
			kept = append(kept, rec)
		}
	}
	if len(facts) == 0 {
		return nil
	}
	return data.CommitJSON(k, kept, facts...)
}

func load(k string) []Record {
	recs, _ := loadChecked(k)
	return recs
}

func loadChecked(k string) ([]Record, error) {
	b, err := data.LoadFile(k)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var recs []Record
	if err := json.Unmarshal(b, &recs); err != nil {
		return nil, err
	}
	return recs, nil
}

func filter(recs []Record, scope, caller string, where map[string]interface{}) []Record {
	out := make([]Record, 0, len(recs))
	for _, rec := range recs {
		switch scope {
		case "public":
			if !rec.Public {
				continue
			}
		case "all":
			if !rec.Public && rec.Owner != caller {
				continue
			}
		default: // "mine"
			if rec.Owner != caller {
				continue
			}
		}
		if !matchesWhere(rec, where) {
			continue
		}
		out = append(out, rec)
	}
	return out
}

// matchesWhere reports whether a record satisfies every field condition. A
// condition is either a scalar (equality) or an operator object, e.g.
// {"age":{"gte":18},"title":{"contains":"note"}}.
func matchesWhere(rec Record, where map[string]interface{}) bool {
	for field, cond := range where {
		got, present := rec.Data[field]
		if !matchField(got, present, cond) {
			return false
		}
	}
	return true
}

var whereOps = map[string]bool{
	"eq": true, "ne": true, "gt": true, "gte": true, "lt": true,
	"lte": true, "contains": true, "in": true, "exists": true,
}

func opMap(cond interface{}) (map[string]interface{}, bool) {
	m, ok := cond.(map[string]interface{})
	if !ok || len(m) == 0 {
		return nil, false
	}
	for k := range m {
		if !whereOps[k] {
			return nil, false
		}
	}
	return m, true
}

func matchField(got interface{}, present bool, cond interface{}) bool {
	ops, isOps := opMap(cond)
	if !isOps {
		return present && jsonEqual(got, cond)
	}
	for op, val := range ops {
		if !applyOp(got, present, op, val) {
			return false
		}
	}
	return true
}

func applyOp(got interface{}, present bool, op string, val interface{}) bool {
	switch op {
	case "exists":
		want, _ := val.(bool)
		return present == want
	case "eq":
		return present && jsonEqual(got, val)
	case "ne":
		return !present || !jsonEqual(got, val)
	case "gt":
		return present && cmpValue(got, val) > 0
	case "gte":
		return present && cmpValue(got, val) >= 0
	case "lt":
		return present && cmpValue(got, val) < 0
	case "lte":
		return present && cmpValue(got, val) <= 0
	case "contains":
		if !present {
			return false
		}
		if arr, ok := got.([]interface{}); ok {
			for _, e := range arr {
				if jsonEqual(e, val) {
					return true
				}
			}
			return false
		}
		return strings.Contains(strings.ToLower(toStr(got)), strings.ToLower(toStr(val)))
	case "in":
		if !present {
			return false
		}
		arr, ok := val.([]interface{})
		if !ok {
			return false
		}
		for _, e := range arr {
			if jsonEqual(got, e) {
				return true
			}
		}
		return false
	}
	return false
}

func cmpValue(a, b interface{}) int {
	if af, ok := a.(float64); ok {
		if bf, ok := b.(float64); ok {
			switch {
			case af < bf:
				return -1
			case af > bf:
				return 1
			default:
				return 0
			}
		}
	}
	return strings.Compare(toStr(a), toStr(b))
}

func jsonEqual(a, b interface{}) bool {
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return string(ab) == string(bb)
}

func sortRecords(recs []Record, field, order string) {
	desc := order != "asc"
	sort.SliceStable(recs, func(i, j int) bool {
		var less bool
		if field == "" {
			less = recs[i].Updated.Before(recs[j].Updated)
		} else {
			less = cmpValue(recs[i].Data[field], recs[j].Data[field]) < 0
		}
		if desc {
			return !less
		}
		return less
	})
}

func toStr(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// Collections lists the collections a caller has records in, with how many of
// them are theirs.
//
// There is no index of collections: a collection is a file, made on first write
// and named by the caller, which is what lets an agent invent one without
// declaring a schema. So this reads the directory. That is fine for a page
// showing somebody their own data and wrong for anything on a hot path — there
// is deliberately no tool for it, because an agent that knows what it stored
// does not need to ask.
func Collections(ns, caller string) ([]Collection, error) {
	if caller == "" {
		return nil, ErrAuth
	}
	if !safeSegment.MatchString(ns) || strings.Contains(ns, "..") {
		return nil, ErrBadNamespace
	}

	names, err := data.ListKeys(ns + "/db")
	if err != nil {
		return nil, err
	}

	out := make([]Collection, 0, len(names))
	for _, name := range names {
		name = strings.TrimSuffix(name, ".json")
		if !collectionRe.MatchString(name) {
			continue
		}
		recs, err := List(ns, caller, name, "mine", nil, "", "", MaxListLimit)
		if err != nil || len(recs) == 0 {
			continue
		}
		newest := recs[0].Updated
		for _, r := range recs {
			if r.Updated.After(newest) {
				newest = r.Updated
			}
		}
		out = append(out, Collection{Name: name, Records: len(recs), Updated: newest})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out, nil
}

// Collection is one named collection and what the caller has in it.
type Collection struct {
	Name    string    `json:"name"`
	Records int       `json:"records"`
	Updated time.Time `json:"updated"`
}

// ExportCollection is one account-owned collection in a portable workspace
// export. Namespace remains explicit because app SDK records deliberately use
// dynamic namespaces such as apps/<slug>.
type ExportCollection struct {
	Namespace  string   `json:"namespace"`
	Collection string   `json:"collection"`
	Records    []Record `json:"records"`
}

// ExportOwner returns every userdb record owned by owner across every
// namespace. This is a cold-path account portability operation, not a client
// query: dynamic app namespaces mean the only complete inventory is the data
// tree itself. Records belonging to other accounts are never returned, even
// when they share the same collection file.
func ExportOwner(owner string) ([]ExportCollection, error) {
	var out []ExportCollection
	err := ExportOwnerEach(owner, func(collection ExportCollection) error {
		out = append(out, collection)
		return nil
	})
	return out, err
}

// ExportOwnerEach visits one owned collection at a time. Account export uses
// this form so a workspace with many dynamic app collections is serialized
// against its cumulative byte budget without first accumulating all records in
// a second aggregate slice.
func ExportOwnerEach(owner string, visit func(ExportCollection) error) error {
	if owner == "" {
		return ErrAuth
	}
	keys, err := data.WalkKeys("")
	if err != nil {
		return err
	}
	for _, k := range keys {
		parts := strings.Split(k, "/")
		if len(parts) < 3 || parts[len(parts)-2] != "db" || !strings.HasSuffix(parts[len(parts)-1], ".json") {
			continue
		}
		ns := strings.Join(parts[:len(parts)-2], "/")
		collection := strings.TrimSuffix(parts[len(parts)-1], ".json")
		if !safeSegment.MatchString(ns) || strings.Contains(ns, "..") || !collectionRe.MatchString(collection) {
			continue
		}

		mu.Lock()
		records, readErr := loadChecked(k)
		mu.Unlock()
		if readErr != nil {
			return readErr
		}
		owned := make([]Record, 0)
		for _, record := range records {
			if record.Owner == owner {
				owned = append(owned, record)
			}
		}
		if len(owned) > 0 {
			if err := visit(ExportCollection{Namespace: ns, Collection: collection, Records: owned}); err != nil {
				return err
			}
		}
	}
	return nil
}

// DeleteOwner removes every record an owner has in a namespace, across all
// collections, and reports how many went.
//
// Deleting an account has to delete what the account stored. Every service
// built on this store — files, contacts, tasks, events, images, db — kept its
// records after its owner was gone, because there was no way to ask for them
// all: Delete takes one id, and the account-deletion hooks in
// internal/server/hooks.go had nothing to call. Somebody's address book and
// uploaded files outlived their account.
//
// Unlike Delete, this takes no caller to authorise against. It is not a caller
// operation: it runs from account deletion, where the account is already gone
// and there is nobody left to check against. Its safety comes from being
// owner-exact — it never touches a record belonging to anyone else.
func DeleteOwner(ns, owner string) (int, error) {
	if owner == "" {
		return 0, ErrAuth
	}
	if !safeSegment.MatchString(ns) || strings.Contains(ns, "..") {
		return 0, ErrBadNamespace
	}

	names, err := data.ListKeys(ns + "/db")
	if err != nil {
		return 0, err
	}

	mu.Lock()
	defer mu.Unlock()

	removed := 0
	for _, name := range names {
		name = strings.TrimSuffix(name, ".json")
		if !collectionRe.MatchString(name) {
			continue
		}
		k, err := key(ns, name)
		if err != nil {
			continue
		}
		recs := load(k)
		kept := make([]Record, 0, len(recs))
		for _, rec := range recs {
			if rec.Owner == owner {
				removed++
				continue
			}
			kept = append(kept, rec)
		}
		if len(kept) != len(recs) {
			if err := data.SaveJSON(k, kept); err != nil {
				return removed, err
			}
		}
	}
	return removed, nil
}

// recordEvent describes storage facts without including private record bodies.
func recordEvent(ns, collection string, r Record, change string) event.Record {
	serviceName := strings.Split(ns, "/")[0]
	return event.Record{Type: serviceName + "." + change, Service: serviceName, Account: r.Owner, Resource: r.ID, Version: r.Updated.UTC().Format(time.RFC3339Nano), Data: map[string]interface{}{"namespace": ns, "collection": collection}}
}

// OwnersMatching is for service startup maintenance, not a user-facing query.
// Read the collection once to avoid decoding it for every registered account.
func OwnersMatching(ns, collection string, where map[string]interface{}) ([]string, error) {
	k, err := key(ns, collection)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	records, err := loadChecked(k)
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, rec := range records {
		if rec.Owner != "" && matchesWhere(rec, where) {
			seen[rec.Owner] = true
		}
	}
	owners := make([]string, 0, len(seen))
	for owner := range seen {
		owners = append(owners, owner)
	}
	sort.Strings(owners)
	return owners, nil
}

// Snapshot returns all records for an internal runtime migration or index.
// It bypasses owner filtering and must never be exposed through a client API.
func Snapshot(ns, collection string) ([]Record, error) {
	k, err := key(ns, collection)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	defer mu.Unlock()
	return loadChecked(k)
}
