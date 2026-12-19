package server

import (
	"net/http"
	"path"

	"mu/account"
	"mu/internal/auth"
	"mu/internal/origin"
)

// boundedBrowserWriteAllowed installs route-specific request limits before the
// browser write gate asks StrictCSRF for a multipart form value. FormValue may
// parse and spool the complete upload, so setting the limit in the eventual
// handler alone is too late. Keep the handler's own limit as defence in depth
// for direct invocation and tests that do not pass through serve.
func boundedBrowserWriteAllowed(w http.ResponseWriter, r *http.Request) bool {
	return boundedBrowserWriteAllowedAt(w, r, account.MaxImportArchiveBytes+accountImportFormOverhead)
}

func boundedBrowserWriteAllowedAt(w http.ResponseWriter, r *http.Request, max int64) bool {
	// Serve normalizes a trailing slash after this gate, and net/http may also
	// clean dot or repeated-slash variants before dispatch. Match the same
	// canonical route here so none of those spellings can be parsed unbounded.
	if r.Method == http.MethodPost && path.Clean(r.URL.Path) == "/account/import" {
		if r.ContentLength > max {
			return false
		}
		r.Body = http.MaxBytesReader(w, r.Body, max)
	}
	return browserWriteAllowed(r)
}

// Browser cookies are ambient credentials. An Authorization header or an MCP
// path does not exempt a request that actually authenticated with a cookie.
// Older first-party pages without a CSRF token may prove their origin instead.
func browserWriteAllowed(r *http.Request) bool {
	if r.Method == "GET" || r.Method == "HEAD" || r.Method == "OPTIONS" {
		return true
	}
	cookie, err := r.Cookie("session")
	if err != nil {
		return true
	}
	if _, err := auth.ParseToken(cookie.Value); err != nil {
		return true
	}
	if auth.StrictCSRF(r) {
		return true
	}
	if r.Header.Get("Origin") != "" {
		return origin.SameOrigin(r)
	}

	return r.Header.Get("Sec-Fetch-Site") == "same-origin"
}
