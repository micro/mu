package app

import (
	"mu/internal/auth"
	"strings"
	"testing"
)

func TestHomeWorkspaceUsesDocumentLayout(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"home composer", `<div data-home-workspace><div class="assistant-workspace"></div></div>`, "document-page"},
		{"home without credit", `<div data-home-workspace>Choose a plan</div>`, "document-page"},
		{"legacy overview", `<div data-home-overview></div><div class="assistant-workspace"></div>`, "document-page"},
		{"standalone chat", `<div class="assistant-workspace"></div>`, "command-page"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := shellHTML("Home", tc.body, &auth.Account{ID: "layout-test"}, "/home")
			if !strings.Contains(got, `<body class="`+tc.want+` signed-in">`) {
				t.Fatalf("expected %s layout", tc.want)
			}
		})
	}
}
