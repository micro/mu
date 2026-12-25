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
