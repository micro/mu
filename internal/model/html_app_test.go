package model

import (
	"strings"
	"testing"

	"mu/internal/auth"
)

func TestHTMLAppCodexRequiresHostCheck(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "html-app-codex-admin"
	auth.SetAccountForTest(&auth.Account{ID: owner, Admin: true, CodexPreview: true})
	defer auth.RemoveAccountForTest(owner)
	for _, caller := range []string{"app-build", "app-edit"} {
		_, err := AskHTMLApp(owner, &Prompt{System: "Return HTML", Question: "Build a clock", Caller: caller, MaxTokens: 8000})
		if err == nil || !strings.Contains(err.Error(), "mu codex check") {
			t.Fatalf("%s should require Codex without falling back, got %v", caller, err)
		}
	}
}
