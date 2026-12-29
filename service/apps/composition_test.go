package apps

import (
	"mu/internal/service"
	"strings"
	"testing"
)

func TestBuildConnections(t *testing.T) {
	if _, ok := service.SpecFor("apps"); !ok {
		if err := service.Register(Spec); err != nil {
			t.Fatal(err)
		}
	}
	c := buildConnections{Method: "apps.Showcase", Agent: true}
	prompt := buildPrompt(&BuildJob{Connections: c})
	for _, want := range []string{`mu.service("apps","Showcase",args)`, "Ask Micro", "export interface Client"} {
		if !strings.Contains(prompt.System, want) {
			t.Fatal(want)
		}
	}
	if !strings.Contains(connectionFields(c), `value="apps" checked`) {
		t.Fatal("missing retry choice")
	}
	selected := buildConnections{Services: "apps"}
	if schema, err := selected.instructions(); err != nil || !strings.Contains(schema, `"showcase"(`) || strings.Contains(schema, `"submit"(`) {
		t.Fatal("expected only public reads", err)
	}
	if _, err := (buildConnections{Services: "apps,unknown-service"}).instructions(); err == nil {
		t.Fatal("accepted an unavailable service")
	}
	for _, name := range []string{"apps.Submit", "apps.Delete", "no-such.Read"} {
		c.Method = name
		if _, err := c.instructions(); err == nil {
			t.Fatal(name)
		}
	}
}

func TestConnectedBuildRequest(t *testing.T) {
	if _, ok := service.SpecFor("apps"); !ok {
		if err := service.Register(Spec); err != nil {
			t.Fatal(err)
		}
	}
	c, err := (BuildRequest{Services: []string{"apps"}, AskMicro: true}).connections()
	if err != nil || !c.Agent || c.Services != "apps" {
		t.Fatal(c, err)
	}
	if _, err = c.instructions(); err != nil {
		t.Fatal(err)
	}
	for _, services := range [][]string{{"apps,news"}, {"apps", "apps"}, {""}} {
		if _, err := (BuildRequest{Services: services}).connections(); err == nil {
			t.Fatal(services)
		}
	}
	if bad := c.problems(`<script>mu.service("apps","Showcase",{})</script>`); len(bad) > 0 {
		t.Fatal(bad)
	}
	for _, call := range []string{"'apps','Delete'", "'shell','Run'", "'apps', 'Missing'"} {
		if len(c.problems("<script>mu.service("+call+",{})</script>")) == 0 {
			t.Fatal(call)
		}
	}
}
