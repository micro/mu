package apps

import (
	"crypto/sha256"
	"fmt"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/service"
	"mu/service/mail"
	"net/http"
)

// Pin the reviewed XYZ package HTML, including its licence header. A fork,
// edit or replacement at the same slug must not inherit mailbox access.
const inboxDigest = "82b1bc52800e7ed90e45f300fa626b80ef6a3fb901fa3a0f471da9512d732ee9"

func inboxAllowed(slug string) bool {
	if !slugRe.MatchString(slug) {
		return false
	}
	mutex.RLock()
	defer mutex.RUnlock()
	a := apps[slug]
	return a != nil && isManagedXYZ(a) && a.Installation.Slug == "inbox-zero" && fmt.Sprintf("%x", sha256.Sum256([]byte(a.RenderHTML()))) == inboxDigest
}

func handleSDKInbox(w http.ResponseWriter, r *http.Request, slug string, mark bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodPost {
		app.MethodNotAllowed(w, r)
		return
	}
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RespondError(w, 401, "Sign in to Micro to review mail.")
		return
	}
	if !auth.StrictCSRF(r) || !inboxAllowed(slug) {
		app.RespondError(w, 403, "Mail requires the approved Inbox Zero package and a valid session.")
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := app.DecodeJSON(r, &req); err != nil {
		app.RespondError(w, 400, "Invalid request")
		return
	}
	if !mark {
		app.RespondJSON(w, mail.UnreadPreview(acc.ID, req.ID))
		return
	}
	ctx := service.WithAccount(r.Context(), acc.ID)
	var result mail.MarkReadResponse
	if req.ID == "" || (mail.Server{}).MarkRead(ctx, &mail.MarkReadRequest{IDs: []string{req.ID}}, &result) != nil {
		app.RespondError(w, 400, "Unable to mark message read.")
		return
	}
	app.RespondJSON(w, map[string]int{"updated": result.Updated})
}
