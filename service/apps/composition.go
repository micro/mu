package apps

import (
	"fmt"
	"html"
	"mu/internal/service"
	"sort"
	"strings"
)

// Build choices guide generation. Only the sandbox grants runtime access.
type buildConnections struct {
	Method string `json:"method,omitempty"`
	Agent  bool   `json:"agent,omitempty"`
}

func connectionOptions() []string {
	var choices []string
	for _, s := range service.Specs() {
		for m := range s.Endpoints {
			if publicServiceRead(s.Name, m) {
				choices = append(choices, s.Name+"."+m)
			}
		}
	}
	sort.Strings(choices)
	return choices
}
func connectionFields(c buildConnections) string {
	var b strings.Builder
	b.WriteString(`<details><summary>Connect a service or agent</summary><p>Choose a public read operation for the app. You can also let people ask Micro about what they see.</p><label>Service<select name="app_method"><option value="">No service selected</option>`)
	for _, name := range connectionOptions() {
		selected := ""
		if c.Method == name {
			selected = " selected"
		}
		fmt.Fprintf(&b, `<option%s>%s</option>`, selected, html.EscapeString(name))
	}
	b.WriteString(`</select></label><label class="check-label"><input type="checkbox" name="app_agent" value="micro"`)
	if c.Agent {
		b.WriteString(" checked")
	}
	b.WriteString(`> Include Ask Micro</label><p class="text-muted">Agent requests require approval and may use credits. Publishing the app does not share your account.</p></details>`)
	return b.String()
}
func (c buildConnections) instructions() (string, error) {
	var b strings.Builder
	if c.Method != "" {
		name, m, ok := strings.Cut(c.Method, ".")
		s, exists := service.SpecFor(name)
		ep, found := s.Endpoints[m]
		if !ok || !exists || !found || !publicServiceRead(name, m) {
			return "", fmt.Errorf("choose an available public service method")
		}
		s.Endpoints = map[string]service.Endpoint{m: ep}
		fmt.Fprintf(&b, "\nUse await mu.service(%q,%q,args) for this feature. Use the following schema for reference only. Show a useful empty state if unavailable.\n%s", name, m, service.TypeScriptSDK([]service.Spec{s}))
	}
	if c.Agent {
		b.WriteString("\nInclude an Ask Micro button using await mu.agent(prompt) only after the reader reviews and submits the text. Never send personal data automatically. Handle refusal and errors.")
	}
	return b.String(), nil
}
