package apps

import (
	"fmt"
	"html"
	"mu/internal/service"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Build choices guide generation. Only the sandbox grants runtime access.
type buildConnections struct {
	Services string `json:"services,omitempty"`
	Method   string `json:"method,omitempty"`
	Agent    bool   `json:"agent,omitempty"`
}

func buildServices() []service.Spec {
	var choices []service.Spec
	for _, s := range service.Specs() {
		reads := make(map[string]service.Endpoint)
		for m, ep := range s.Endpoints {
			if publicServiceRead(s.Name, m) {
				reads[m] = ep
			}
		}
		if len(reads) > 0 {
			s.Endpoints = reads
			choices = append(choices, s)
		}
	}
	sort.Slice(choices, func(i, j int) bool { return choices[i].Name < choices[j].Name })
	return choices
}

func connectionFields(c buildConnections) string {
	var b strings.Builder
	legacy, _, _ := strings.Cut(c.Method, ".")
	b.WriteString(`<details class="app-connections"`)
	if c.Services != "" || c.Method != "" || c.Agent {
		b.WriteString(" open")
	}
	b.WriteString(`><summary>Services and Ask Micro (optional)</summary><div class="page-stack"><p class="text-muted">You can generate an app without connecting anything.</p>`)
	if choices := buildServices(); len(choices) > 0 {
		b.WriteString(`<p>Choose services for live public data.</p><label class="check-label" hidden><input type="checkbox" data-all-services> Select all services</label><div class="choices">`)
		for _, s := range choices {
			checked := ""
			if legacy == s.Name || strings.Contains(","+c.Services+",", ","+s.Name+",") {
				checked = " checked"
			}
			fmt.Fprintf(&b, `<label class="check-label"><input type="checkbox" name="app_service" value="%[1]s"%[2]s> %[1]s</label>`, html.EscapeString(s.Name), checked)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`<div class="form-group"><label class="check-label"><input type="checkbox" name="app_agent" value="micro"`)
	if c.Agent {
		b.WriteString(" checked")
	}
	b.WriteString(`> Add an Ask Micro button to the app</label><p class="text-muted">People can ask questions about what they see in the app. They review each request before sending it and may spend credits.</p></div></div></details>`)
	return b.String()
}

func (c buildConnections) instructions() (string, error) {
	var b strings.Builder
	if c.Services != "" {
		names := strings.Split(c.Services, ",")
		var selected []service.Spec
		for _, s := range buildServices() {
			if len(selected) < len(names) && names[len(selected)] == s.Name {
				selected = append(selected, s)
			}
		}
		if len(selected) != len(names) || c.Method != "" {
			return "", fmt.Errorf("choose available public services")
		}
		b.WriteString("\nUse await mu.service(serviceName, methodName, args) only for relevant public reads. Handle unavailable data. Schema for reference only:\n")
		for _, s := range selected {
			var methods []string
			for m := range s.Endpoints {
				methods = append(methods, m)
			}
			sort.Strings(methods)
			fmt.Fprintf(&b, "Use exact method names for %s: %s\n", s.Name, strings.Join(methods, ", "))
		}
		b.WriteString(service.TypeScriptSDK(selected))
	} else if c.Method != "" {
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

// Validate generated literal calls without running model-authored code.
// This is feedback for the repair loop. Runtime permissions still belong to
// the host, including for computed names that cannot be checked here.
var connectedCall = regexp.MustCompile(`\bmu\s*\.\s*service\s*\(\s*["']([a-zA-Z0-9_-]+)["']\s*,\s*["']([a-zA-Z0-9_-]+)["']`)

func (c buildConnections) problems(doc string) []string {
	if c.Services == "" && c.Method == "" {
		return nil
	}
	allowed := strings.Split(c.Services, ",")
	legacy, method, _ := strings.Cut(c.Method, ".")
	if legacy != "" {
		allowed = []string{legacy}
	}
	var issues []string
	for _, script := range scriptBody.FindAllStringSubmatch(doc, -1) {
		for _, match := range connectedCall.FindAllStringSubmatch(script[1], -1) {
			name, m := match[1], match[2]
			if !slices.Contains(allowed, name) || (method != "" && !strings.EqualFold(method, m)) || !publicServiceRead(name, m) {
				issues = append(issues, fmt.Sprintf("Use a selected public read from the provided schema instead of %s.%s.", name, m))
				if len(issues) == 4 {
					return issues
				}
			}
		}
	}
	return issues
}
