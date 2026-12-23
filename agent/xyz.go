package agent

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html"
	"sort"
	"strings"

	"mu/agent/micro"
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

// A dot cannot occur in a user-reserved slug. Keep portable agents out of
// the built-in registry and resolve only definitions available on this host.
const portablePrefix = "xyz."

func portableAgent(id string) *micro.Agent {
	slug, ok := strings.CutPrefix(id, portablePrefix)
	if !ok || !catalogueSlug.MatchString(slug) {
		return nil
	}
	c, err := LoadCatalogue()
	a := c["agent/"+slug]
	if err != nil || a == nil || !a.Available() {
		return nil
	}
	return &micro.Agent{ID: id, Name: a.Name, Description: a.Description, SystemPrompt: a.instructions,
		Tools: a.Services, NoTools: len(a.Services) == 0, Examples: []string{a.Example}}
}

func portableAgents() ([]*Specialist, error) {
	c, err := LoadCatalogue()
	if err != nil {
		return nil, err
	}
	var items []*Specialist
	for _, a := range c {
		if a.Kind == "agent" && a.Available() {
			items = append(items, a)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Name == items[j].Name {
			return items[i].Slug < items[j].Slug
		}
		return items[i].Name < items[j].Name
	})
	return items, nil
}

func catalogueRows(query string) string {
	items, err := portableAgents()
	if err != nil {
		return "<p>Agents unavailable.</p>"
	}
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	for _, a := range items {
		if !matchesAgent(query, a.Name, a.Description, a.Slug) {
			continue
		}
		id := portablePrefix + a.Slug
		path := "/agent/" + id
		b.WriteString(entryRow(entry{ID: id, Name: a.Name, For: a.Description, Path: path, Chat: path + "?new=1", NoConnect: true}))
	}
	return b.String()
}

func matchesAgent(query, name, description, slug string) bool {
	return strings.Contains(strings.ToLower(name+" "+description+" "+slug), strings.ToLower(strings.TrimSpace(query)))
}

func agentSearch(query string) string {
	return `<form action="/agents" method="get" class="search-bar"><input type="search" aria-label="Search agents" placeholder="Search agents" name="q" value="` + html.EscapeString(query) + `"><button type="submit">Search</button></form>`
}

func publicDirectory(query string) string {
	var b strings.Builder
	for _, a := range Builtins() {
		if matchesAgent(query, a.Name, a.Description, a.ID) {
			path := Path("", a.ID)
			b.WriteString(entryRow(entry{ID: a.ID, Name: a.Name, For: a.Description, Path: path, Chat: path + "?new=1", NoConnect: true}))
		}
	}
	b.WriteString(catalogueRows(query))
	rows := b.String()
	if rows == "" && query == "" {
		return ""
	}
	if rows == "" {
		rows = `<p>No matching agents. <a href="/agents">Show all</a></p>`
	}
	return agentSearch(query) + `<div class="directory-list">` + rows + `</div>`
}
