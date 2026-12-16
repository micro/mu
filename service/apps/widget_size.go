package apps

import (
	"strings"

	"golang.org/x/net/html"
)

// widgetSize only accepts a fixed presentation vocabulary from the document
// head. The trusted outer frame emits the parsed value; never relay markup.
func widgetSize(doc string) string {
	z := html.NewTokenizer(strings.NewReader(doc))
	for {
		switch z.Next() {
		case html.ErrorToken, html.EndTagToken:
			if z.Err() != nil || z.Token().Data == "head" {
				return "standard"
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			if t.Data == "body" {
				return "standard"
			}
			if t.Data != "meta" {
				continue
			}
			var name, content string
			for _, a := range t.Attr {
				switch a.Key {
				case "name":
					name = a.Val
				case "content":
					content = a.Val
				}
			}
			if strings.EqualFold(name, "mu-widget-size") {
				switch content {
				case "compact", "large":
					return content
				default:
					return "standard"
				}
			}
		}
	}
}
