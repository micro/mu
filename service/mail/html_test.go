package mail

import (
	"context"
	"strings"
	"testing"

	"mu/internal/service"
)

const htmlFixture = "\ufeff\n<!-- Mailer preamble -->\n" + `<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:v="urn:schemas-microsoft-com:vml" xmlns:o="urn:schemas-microsoft-com:office:office">
<head><title>Sender title</title><style>body { display:none; }</style></head>
<body><table width="700"><tr><td><h2>Security notification</h2><p>Review the <strong>new activity</strong>.</p>
<a href="https://example.test/account?a=1&amp;b=2">Review activity</a>
<!-- [if mso]><p>Outlook only</p><![endif] -->
<img src="https://tracker.invalid/pixel" alt="Company logo" onerror="alert(1)">
<script>alert(1)</script><svg onload="alert(1)"><text>evil</text></svg>
<iframe src="https://tracker.invalid/frame"></iframe>
<a href="java&#x09;script:alert(1)">Unsafe link</a>
<div style="position:fixed" onclick="alert(1)" data-action="delete">Thank you</div></td></tr></table></body></html>`

func TestHTMLMailDocumentRenderedAsSafeFragment(t *testing.T) {
	m := &Message{Body: htmlFixture}
	original, kind := imapTextBody(m)
	if kind != "HTML" || !strings.Contains(original, "xmlns:v") {
		t.Fatalf("IMAP body changed: %s", kind)
	}
	got := Rendered(m)
	for _, want := range []string{"<table>", "<h2>Security notification</h2>", "<strong>new activity</strong>", `href="https://example.test/account?a=1&amp;b=2"`, "Company logo", "Thank you"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q: %s", want, got)
		}
	}
	for _, bad := range []string{"DOCTYPE", "xmlns", "Sender title", "display:none", "Outlook only", "tracker.invalid", "alert(1)", "position:fixed", "data-action", "<svg", "<iframe"} {
		if strings.Contains(got, bad) {
			t.Errorf("unexpected %q: %s", bad, got)
		}
	}
	if Rendered(m) != got || m.Body != htmlFixture {
		t.Fatal("render changed original message")
	}
}

func TestHTMLDetectionAndLiteralPlainText(t *testing.T) {
	for _, body := range []string{
		`<?xml version="1.0"?><html><body><p>Content</p></body></html>`,
		`<!-- mailer --><table><tr><td>Content</td></tr></table>`,
		`<!DOCTYPE HTML PUBLIC "-//W3C//DTD XHTML 1.0 Transitional//EN"><html><body>Content</body></html>`,
	} {
		if got := Rendered(&Message{Body: body}); !strings.Contains(got, "Content") || strings.Contains(got, "&lt;") {
			t.Fatalf("not rendered: %s", got)
		}
	}
	for _, body := range []string{"This is literal <p>text</p>.", "<!DOCTYPE>", "2 < 3"} {
		if looksLikeHTML(body) {
			t.Fatalf("misidentified plain text: %q", body)
		}
	}
	if got := Rendered(&Message{Body: "This is literal <p>text</p>."}); !strings.Contains(got, "&lt;p&gt;") {
		t.Fatal(got)
	}
}

func TestHTMLMailSourcePreview(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "html-source-owner"
	const ref = "<html-source@example.test>"
	if err := SendMessageTo(Delivery{ToID: owner, FromID: "sender@example.test", MessageID: ref, Body: htmlFixture}); err != nil {
		t.Fatal(err)
	}
	stored := FindMessageByMessageID(ref)
	if stored == nil {
		t.Fatal("missing stored message")
	}
	var rsp service.SourceResponse
	if err := (Server{}).Source(service.WithAccount(context.Background(), owner), &service.SourceRequest{ID: stored.ID}, &rsp); err != nil || rsp.Item == nil {
		t.Fatalf("source unavailable: %v", err)
	}
	if !strings.Contains(rsp.Item.Text, "Security notification") || strings.Contains(rsp.Item.Text, "display:none") || strings.Contains(rsp.Item.Text, "xmlns") || !strings.Contains(rsp.Item.HTML, "<h2>") {
		t.Fatalf("not cleaned: %+v", rsp.Item)
	}
	if stored.Body != htmlFixture {
		t.Fatal("original data changed")
	}
}

func TestDeclaredHTMLMimeWithPreamble(t *testing.T) {
	m := &Message{RawHeaders: "Content-Type: text/html; charset=UTF-8\r\n", Body: "Mailer preamble\n<!doctype html><html><body><p>Actual body</p></body></html>"}
	if got := Rendered(m); !strings.Contains(got, "<p>Actual body</p>") || strings.Contains(got, "DOCTYPE") {
		t.Fatalf("declared HTML was not rendered: %s", got)
	}
}
