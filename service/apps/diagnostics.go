package apps

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"mu/internal/auth"
	"mu/internal/service"
)

// Keep only bounded, short-lived metadata from the owner's own app frame.
// Never accept arbitrary error text, URLs, service data or stack traces.
type Diagnostic struct {
	Kind   string    `json:"kind"`
	Line   int       `json:"line,omitempty"`
	Column int       `json:"column,omitempty"`
	At     time.Time `json:"at"`
}

type DiagnosticsResponse struct {
	Version int          `json:"version"`
	Errors  []Diagnostic `json:"errors"`
}

type diagnosticRecord struct {
	owner, id, slug string
	version         int
	event           Diagnostic
}

// Protected by the apps mutex. A restart also clears diagnostics.
var recentErrors []diagnosticRecord

func latestVersion(a *App) int {
	if len(a.Versions) == 0 {
		return 0
	}
	return a.Versions[len(a.Versions)-1].Number
}

func (Server) Diagnostics(ctx context.Context, req *AppReadRequest, rsp *DiagnosticsResponse) error {
	mutex.RLock()
	defer mutex.RUnlock()
	a := apps[req.Slug]
	if a == nil || a.AuthorID == "" || a.AuthorID != service.AccountFrom(ctx) {
		return fmt.Errorf("app not found")
	}
	rsp.Version = latestVersion(a)
	rsp.Errors = []Diagnostic{}
	cutoff := time.Now().Add(-time.Hour)
	for i := len(recentErrors) - 1; i >= 0 && len(rsp.Errors) < 20; i-- {
		r := recentErrors[i]
		if r.owner == a.AuthorID && r.slug == a.Slug && r.id == a.ID && r.version == rsp.Version && r.event.At.After(cutoff) {
			rsp.Errors = append(rsp.Errors, r.event)
		}
	}
	return nil
}

func handleDiagnostic(w http.ResponseWriter, r *http.Request, slug string) {
	w.Header().Set("Cache-Control", "private, no-store")
	r.Body = http.MaxBytesReader(w, r.Body, 512)
	_, acc := auth.TrySession(r)
	if r.Method != http.MethodPost || acc == nil || !auth.StrictCSRF(r) {
		http.NotFound(w, r)
		return
	}
	var report struct {
		Version int    `json:"version"`
		Kind    string `json:"kind"`
		Line    int    `json:"line"`
		Column  int    `json:"column"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(&report) != nil || report.Line < 0 || report.Line > 1000000 || report.Column < 0 || report.Column > 1000000 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	switch report.Kind {
	case "Error", "SyntaxError", "ReferenceError", "TypeError", "RangeError", "UnhandledRejection":
	default:
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	mutex.Lock()
	defer mutex.Unlock()
	a := apps[slug]
	if a == nil || a.AuthorID != acc.ID || latestVersion(a) != report.Version {
		http.NotFound(w, r)
		return
	}
	if len(recentErrors) >= 256 {
		recentErrors = recentErrors[1:]
	}
	event := Diagnostic{Kind: report.Kind, Line: report.Line, Column: report.Column, At: time.Now()}
	recentErrors = append(recentErrors, diagnosticRecord{a.AuthorID, a.ID, a.Slug, report.Version, event})
	w.WriteHeader(http.StatusNoContent)
}
