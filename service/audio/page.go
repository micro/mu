package audio

import (
	"bytes"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/files"
	"mu/internal/service"
)

// Handler is the human door onto the same recordings the API can access.
func Handler(w http.ResponseWriter, r *http.Request) {
	if id, ok := strings.CutPrefix(r.URL.Path, "/audio/play/"); ok {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		play(w, r, id)
		return
	}
	if r.URL.Path != "/audio" && r.URL.Path != "/audio/new" {
		http.NotFound(w, r)
		return
	}
	sess, _, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		auth.SetCSRFCookie(w, r)
		if r.URL.Path == "/audio/new" {
			editor(w, r)
		} else {
			page(w, r, sess.Account)
		}
	case http.MethodPost:
		if r.URL.Path != "/audio" {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		action(w, r, sess.Account)
	default:
		w.Header().Set("Allow", "GET, HEAD, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func play(w http.ResponseWriter, r *http.Request, id string) {
	owner := ""
	if sess, _ := auth.TrySession(r); sess != nil {
		owner = sess.Account
	}
	c, raw, err := read(owner, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", c.Type)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// User-uploaded content must never execute script on the runtime origin.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	http.ServeContent(w, r, "", c.Created, bytes.NewReader(raw))
}

func action(w http.ResponseWriter, r *http.Request, owner string) {
	r.Body = http.MaxBytesReader(w, r.Body, files.MaxBytes+(128<<10))
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(files.MaxBytes + (128 << 10)); err != nil {
			app.RespondError(w, 400, "Could not read the recording. The limit is 10 MB.")
			return
		}
		defer r.MultipartForm.RemoveAll()
	}
	if !auth.StrictCSRF(r) {
		app.Forbidden(w, r, "Invalid CSRF token")
		return
	}
	ctx := service.WithAccount(r.Context(), owner)
	var err error
	action := r.PostFormValue("action")
	switch action {
	case "upload":
		f, header, fileErr := r.FormFile("file")
		if fileErr != nil {
			err = fmt.Errorf("choose a recording to upload")
			break
		}
		defer f.Close()
		var raw []byte
		raw, err = io.ReadAll(io.LimitReader(f, files.MaxBytes+1))
		if err == nil {
			name := strings.TrimSpace(r.PostFormValue("name"))
			if name == "" {
				name = header.Filename
			}
			_, err = save(owner, name, raw)
		}
	case "share":
		err = (Server{}).Share(ctx, &ShareRequest{ID: r.PostFormValue("id"), Public: r.PostFormValue("public") == "1"}, new(ClipResponse))
	case "delete":
		err = (Server{}).Delete(ctx, &GetRequest{ID: r.PostFormValue("id")}, new(DeleteResponse))
	default:
		err = fmt.Errorf("unknown audio action")
	}
	if app.WantsJSON(r) {
		if err != nil {
			app.RespondError(w, 400, err.Error())
		} else {
			app.RespondJSON(w, map[string]bool{"success": true})
		}
		return
	}
	dest := "/audio"
	if action == "upload" && err != nil {
		dest = "/audio/new"
	}
	if err != nil {
		dest += "?error=" + url.QueryEscape(err.Error())
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

func editor(w http.ResponseWriter, r *http.Request) {
	csrf := app.CSRFField(auth.CSRFToken(r))
	var b strings.Builder
	if msg := r.URL.Query().Get("error"); msg != "" {
		b.WriteString(app.Problem(msg))
	}
	b.WriteString(`<section class="form record-editor" data-audio-recorder hidden>
<h2>Record a voice note</h2>
<label class="field-label">Name (optional)<input data-audio-name maxlength="200" placeholder="Voice note"></label>
<div class="form-actions"><button type="button" data-audio-start>Record</button><button type="button" data-audio-stop hidden>Stop</button></div>
<audio data-audio-preview class="audio-player" controls hidden></audio>
<div class="form-actions" data-audio-save-actions hidden><button type="button" data-audio-save>Save recording</button><button type="button" class="btn-secondary" data-audio-discard>Discard</button></div>
<p class="note" role="status" data-audio-status>Microphone access is only requested when you record. Recordings are private until you share them.</p>
</section>
<form class="form record-editor" method="post" action="/audio" enctype="multipart/form-data"><h2>Upload audio</h2>` + csrf + `
<input type="hidden" name="action" value="upload"><label class="field-label">Audio file<input type="file" name="file" accept="audio/*,.webm,.m4a,.ogg,.wav,.mp3" required></label>
<p class="note">Up to 10 MB. WAV, MP3, Ogg, WebM or MP4.</p><div class="form-actions"><button type="submit">Upload</button></div></form>`)
	app.Respond(w, r, app.Response{Title: "New recording", Description: "Record or upload audio", HTML: app.EditorPage("/audio", "All recordings", b.String())})
}

func page(w http.ResponseWriter, r *http.Request, owner string) {
	csrf := app.CSRFField(auth.CSRFToken(r))
	var b strings.Builder
	b.WriteString(`<div class="page-stack">`)
	if msg := r.URL.Query().Get("error"); msg != "" {
		b.WriteString(app.Problem(msg))
	}
	b.WriteString(app.CollectionControls("", app.ActionLink("/audio/new", "New recording"), ""))
	recordings := list(owner)
	if len(recordings) == 0 {
		b.WriteString(`<p class="text-muted">Record or upload your first voice note.</p>`)
	} else {
		b.WriteString(`<div class="collection-list">`)
		for _, c := range recordings {
			name, id := html.EscapeString(c.Name), html.EscapeString(c.ID)
			visibility, shareTo, shareLabel := "Private", "1", "Share link"
			if c.Public {
				visibility, shareTo, shareLabel = "Anyone with the link", "0", "Make private"
			}
			fmt.Fprintf(&b, `<article class="collection-item audio-recording"><div><strong>%s</strong><div class="metadata-row"><span>%s</span><span>%s</span></div></div><audio controls preload="none" src="%s" class="audio-player" aria-label="%s"></audio><div class="form-actions">
<a class="link-button" href="%s">Download</a>`, name, visibility, c.Created.Format("2 Jan 15:04"), html.EscapeString(c.Playback), name, html.EscapeString(c.URL))
			if c.Public {
				fmt.Fprintf(&b, `<a class="link-button" href="%s">Open share link</a>`, html.EscapeString(c.Playback))
			}
			confirm := ""
			if !c.Public {
				confirm = ` data-confirm="Anyone with the link will be able to listen and download. Share this recording?"`
			}
			fmt.Fprintf(&b, `<form class="form-action" method="post" action="/audio"%s>%s<input type="hidden" name="action" value="share"><input type="hidden" name="id" value="%s"><input type="hidden" name="public" value="%s"><button type="submit" class="link-button">%s</button></form>
<form class="form-action" method="post" action="/audio" data-confirm="Permanently delete this recording?">%s<input type="hidden" name="action" value="delete"><input type="hidden" name="id" value="%s"><button type="submit" class="link-button danger">Delete</button></form></div></article>`, confirm, csrf, id, shareTo, shareLabel, csrf, id)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div>`)
	app.Respond(w, r, app.Response{Title: "Audio", Description: "Record and share voice notes", HTML: b.String()})
}
