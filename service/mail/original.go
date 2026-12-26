package mail

import (
	"net/http"
	"net/url"
	"strings"
)

// Only the on-disk snapshot includes the encrypted original. Message is also
// serialized for clients and must never carry the extra MIME payload there.
type storedMail struct {
	*Message
	Original string `json:"smtp_original,omitempty"`
}

func SourceLinks(id string) string {
	link := func(action, label string) string {
		return `<a target="_blank" rel="noopener noreferrer" href="/mail?action=` + action + `&amp;id=` + url.QueryEscape(id) + `">` + label + `</a>`
	}
	return `<div class="page-stack">` + link("headers", "Show headers") + link("view_raw", "View raw email") + link("download_eml", "Download .eml") + `</div>`
}

func serveSource(w http.ResponseWriter, owner, id, action string) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	mutex.RLock()
	msg := byID[id]
	if owner == "" || msg == nil || (msg.ToID != owner && (msg.original != "" || msg.RawHeaders != "" || !sentBy(msg, owner))) {
		mutex.RUnlock()
		http.Error(w, "Message not found", 404)
		return
	}
	m := *msg
	mutex.RUnlock()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	var source string
	if m.original != "" {
		raw, err := decrypt(m.original)
		if !encEnabled || err != nil || !strings.HasPrefix(m.original, encPrefix) {
			http.Error(w, "Original message unavailable", 500)
			return
		}
		source = raw
		if action == "headers" {
			source = headerBlock(raw)
		}
	} else if action == "headers" && m.RawHeaders != "" {
		source = headerBlock(m.RawHeaders)
	} else {
		source = "X-Micro-Source: Reconstructed from stored message\r\n" + string(imapRender(&m))
		if action == "headers" {
			source = headerBlock(source)
		}
	}
	if action == "download_eml" {
		w.Header().Set("Content-Type", "message/rfc822")
		w.Header().Set("Content-Disposition", `attachment; filename="message.eml"`)
	}
	w.Write([]byte(source))
}

func headerBlock(s string) string {
	for i := 0; i < len(s); {
		j := strings.IndexByte(s[i:], '\n')
		if j < 0 {
			break
		}
		if strings.TrimSuffix(s[i:i+j], "\r") == "" {
			return s[:i]
		}
		i += j + 1
	}
	return s
}
