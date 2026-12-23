package agent

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"sort"
	"strings"
)

//go:embed xyz.json
var xyzBundle []byte

// Parse the same immutable definitions as a directory install, agents first.
func bundledCatalogue() (Catalogue, error) {
	var bundle struct {
		Agent    map[string]string
		Workflow map[string]string
	}
	if err := json.Unmarshal(xyzBundle, &bundle); err != nil {
		return nil, err
	}
	out := Catalogue{}
	for _, group := range []struct {
		kind string
		defs map[string]string
	}{{"agent", bundle.Agent}, {"workflow", bundle.Workflow}} {
		for slug, raw := range group.defs {
			if !catalogueSlug.MatchString(slug) || len(raw) > 16384 {
				return nil, fmt.Errorf("invalid bundled %s %q", group.kind, slug)
			}
			item, err := out.parse(group.kind, slug, raw)
			if err != nil {
				return nil, fmt.Errorf("%s/%s: %w", group.kind, slug, err)
			}
			out[group.kind+"/"+slug] = item
		}
	}
	return out, nil
}

func catalogueRows(query string) string {
	c, err := LoadCatalogue()
	if err != nil {
		return "<p>Agents unavailable.</p>"
	}
	var items []*Specialist
	for _, a := range c {
		if a.Kind == "agent" && a.Available() {
			items = append(items, a)
		}
	}
	if len(items) == 0 {
		return ""
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Name == items[j].Name {
			return items[i].Slug < items[j].Slug
		}
		return items[i].Name < items[j].Name
	})
	var b strings.Builder
	b.WriteString(`<section class="record-card" id="available-agents"><h2>Available agents</h2><form action="/agents#available-agents" method="get" class="form-actions"><input type="search" aria-label="Search agents" placeholder="Search agents" name="q" value="` + html.EscapeString(query) + `"><button type="submit">Search</button></form>`)
	filter := strings.ToLower(strings.TrimSpace(query))
	found := false
	for _, a := range items {
		if !strings.Contains(strings.ToLower(a.Name+" "+a.Description+" "+a.Slug), filter) {
			continue
		}
		found = true
		b.WriteString(`<a class="collection-item" href="/studio?view=workflows&amp;workflow=` + url.QueryEscape("agent/"+a.Slug) + `"><span class="collection-title">` + html.EscapeString(a.Name) + `</span><span class="collection-preview">` + html.EscapeString(a.Description) + `</span></a>`)
	}
	if !found {
		b.WriteString(`<p>No matching agents. <a href="/agents#available-agents">Show all</a></p>`)
	}
	return b.String() + "</section>"
}
