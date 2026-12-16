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
	if !strings.Contains(connectionFields(c), "selected>apps.Showcase") {
		t.Fatal("missing retry choice")
	}
	for _, name := range []string{"apps.Submit", "apps.Delete", "no-such.Read"} {
		c.Method = name
		if _, err := c.instructions(); err == nil {
			t.Fatal(name)
		}
	}
}
