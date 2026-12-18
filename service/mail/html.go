package mail

import (
	"html"
	"io"
	"mime"
	"net/mail"
	"net/url"
	"strconv"
	"strings"

	nethtml "golang.org/x/net/html"
)

// looksLikeHTML recognises documents and fragments after a BOM, XML
// declaration or mailer comments, before Markdown can interpret their source.
func looksLikeHTML(body string) bool {
	body = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(body), "\ufeff"))
	z := nethtml.NewTokenizer(strings.NewReader(body))
	for {
		switch z.Next() {
		case nethtml.CommentToken:
			continue
		case nethtml.TextToken:
			if strings.TrimSpace(string(z.Text())) == "" {
				continue
			}
			return false
		case nethtml.DoctypeToken:
			fields := strings.Fields(string(z.Text()))
			return len(fields) > 0 && strings.EqualFold(fields[0], "html")
		case nethtml.StartTagToken, nethtml.SelfClosingTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "html", "head", "body", "div", "p", "table", "span", "a", "br", "h1", "h2", "h3", "ul", "ol", "blockquote", "pre", "img", "style":
				return true
			}
			return false
		default:
			return false
		}
	}
}

// A top-level text/html MIME part is authoritative, even when the sender
// includes a non-markup preamble. Multipart messages still use the selected
// body heuristic, since their outer Content-Type describes the container.
func declaredHTML(headers string) bool {
	message, err := mail.ReadMessage(strings.NewReader(strings.TrimRight(headers, "\r\n") + "\r\n\r\n"))
	if err != nil {
		return false
	}
	kind, _, err := mime.ParseMediaType(message.Header.Get("Content-Type"))
	return err == nil && kind == "text/html"
}

// NeedsHTMLRepair identifies older cached full mail documents and documents
// accidentally escaped/rendered as Markdown. Rebuild them from the stored
// source, never by interpreting decoded text as trusted markup.
func NeedsHTMLRepair(cached string) bool {
	s := strings.ToLower(html.UnescapeString(cached))
	return strings.Contains(s, "<!doctype html") || strings.Contains(s, "<html") ||
		(strings.Contains(s, "xmlns") && strings.Contains(s, "http://www.w3.org/1999/xhtml"))
}

// SafeEmailHTML renders a body fragment, not a second document inside Mu.
// The sender controls the input; discard active content, page-wide styling,
// remote images and app-specific attributes. Keep readable mail structure and
// links as well as the presentation classes of Mu's generated mail reports.
func SafeEmailHTML(input string) string {
	if input == "" {
		return ""
	}
	doc, err := nethtml.Parse(strings.NewReader(strings.TrimPrefix(input, "\ufeff")))
	if err != nil {
		return html.EscapeString(input)
	}
	var out strings.Builder
	for n := doc.FirstChild; n != nil; n = n.NextSibling {
		if n.Type == nethtml.ElementNode && n.Data == "html" {
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == nethtml.ElementNode && child.Data == "body" {
					writeSafeEmailChildren(&out, child)
				}
			}
		}
	}
	return strings.TrimSpace(out.String())
}

func writeSafeEmailChildren(w io.StringWriter, n *nethtml.Node) {
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		writeSafeEmailNode(w, child)
	}
}

func writeSafeEmailNode(w io.StringWriter, n *nethtml.Node) {
	if n.Type == nethtml.TextNode {
		w.WriteString(html.EscapeString(n.Data))
		return
	}
	if n.Type != nethtml.ElementNode || n.Namespace != "" {
		return
	}
	switch n.Data {
	case "head", "script", "style", "iframe", "object", "embed", "template", "noscript", "textarea", "select", "button":
		return
	case "img":
		// Email trackers can use any image URL. Display its description
		// instead of requesting it when the Inbox is opened.
		for _, a := range n.Attr {
			if a.Namespace == "" && a.Key == "alt" {
				w.WriteString(html.EscapeString(a.Val))
			}
		}
		return
	case "a", "abbr", "b", "blockquote", "br", "caption", "code", "col", "colgroup", "dd", "del", "details", "div", "dl", "dt", "em", "h1", "h2", "h3", "h4", "h5", "h6", "hr", "i", "li", "ol", "p", "pre", "s", "small", "span", "strong", "sub", "summary", "sup", "table", "tbody", "td", "tfoot", "th", "thead", "tr", "u", "ul":
		w.WriteString("<" + n.Data)
		for _, a := range n.Attr {
			if a.Namespace != "" {
				continue
			}
			switch a.Key {
			case "href":
				if n.Data == "a" && safeEmailLink(a.Val) {
					w.WriteString(` href="` + html.EscapeString(a.Val) + `" target="_blank" rel="noopener noreferrer"`)
				}
			case "title":
				w.WriteString(` title="` + html.EscapeString(a.Val) + `"`)
			case "colspan", "rowspan":
				if count, err := strconv.Atoi(a.Val); err == nil && count >= 1 && count <= 100 && (n.Data == "td" || n.Data == "th") {
					w.WriteString(" " + a.Key + `="` + strconv.Itoa(count) + `"`)
				}
			case "class":
				var classes []string
				for _, class := range strings.Fields(a.Val) {
					switch class {
					case "grid-table", "tight", "table-nowrap", "bg-soft", "cell-pass", "cell-fail", "mb-5", "m-0", "mb-3", "text-muted", "text-sm", "code-block-sm", "warn-block", "pre-block", "underlined":
						classes = append(classes, class)
					}
				}
				if len(classes) > 0 {
					w.WriteString(` class="` + strings.Join(classes, " ") + `"`)
				}
			}
		}
		w.WriteString(">")
		switch n.Data {
		case "br", "hr", "col":
			return
		}
		writeSafeEmailChildren(w, n)
		w.WriteString("</" + n.Data + ">")
	default:
		writeSafeEmailChildren(w, n)
	}
}

func safeEmailLink(value string) bool {
	// Do not allow control characters or browser URL normalisation to turn
	// otherwise innocuous URLs into executable or protocol-relative ones.
	if value == "" || strings.ContainsAny(value, "\\") || strings.ContainsFunc(value, func(r rune) bool { return r <= 0x20 || r == 0x7f }) {
		return false
	}
	u, err := url.Parse(value)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != "" && u.User == nil
	case "mailto":
		return true
	case "":
		return (strings.HasPrefix(value, "/") && !strings.HasPrefix(value, "//")) || strings.HasPrefix(value, "#")
	}
	return false
}
