package code

import (
	"strings"
	"testing"
)

func TestGitScope(t *testing.T) {
	for _, r := range []GitRequest{{Project: "../other", Action: "status"}, {Project: "repo", Action: "clone", Repository: "user/token@host"}, {Project: "repo", Action: "branch", Branch: "bad; exit"}, {Project: "repo", Action: "push"}} {
		if _, e := command(&r); e == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
	cmd, e := command(&GitRequest{Project: "my-app", Action: "clone", Repository: "micro/mu"})
	if e != nil || !strings.HasSuffix(cmd, "clone -- https://github.com/micro/mu.git my-app") {
		t.Fatal(cmd, e)
	}
}
