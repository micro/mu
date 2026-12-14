package model

import (
	"strings"
	"testing"

	gmai "go-micro.dev/v6/model"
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

func TestBuildRetryTimeout(t *testing.T) {
	if generationTimeout("app-build", 16000) != 2*llmTimeout {
		t.Fatal("a larger Studio retry needs a longer deadline")
	}
	if generationTimeout("app-build", 8000) != llmTimeout || generationTimeout("brief", 16000) != llmTimeout {
		t.Fatal("ordinary model calls must keep their deadline")
	}
}

func TestDeepSeekBuildBudget(t *testing.T) {
	const id = "deepseek-ai/deepseek-v4.1-flash-1017"
	limit := appOutputLimit(ProviderAtlasCloud, id, "app-build", 8000)
	if appOutputLimit(ProviderAtlasCloud, id, "app-edit", 8000) != 32000 || generationTimeout("app-edit", 32000) != 4*llmTimeout {
		t.Fatal("full-document edits need the same budget as builds")
	}
	if limit != 32000 || generationTimeout("app-build", limit) != 4*llmTimeout {
		t.Fatal("expected a full first attempt with time for the response")
	}
	if appOutputLimit(ProviderAtlasCloud, id, "brief", 2048) != 2048 ||
		appOutputLimit("openrouter", id, "app-build", 8000) != 8000 ||
		appOutputLimit(ProviderAtlasCloud, "other", "app-build", 8000) != 8000 {
		t.Fatal("unrelated requests must keep their output limits")
	}
	resp := &gmai.Response{Usage: gmai.Usage{OutputTokens: limit}}
	if _, err := generationText(resp, ProviderAtlasCloud, id, "app-build", limit); err == nil || !strings.Contains(err.Error(), "32000") {
		t.Fatal("an exhausted budget should explain the limit instead of retrying")
	}
	resp.Reply = "<!doctype html><html></html>"
	if got, err := generationText(resp, ProviderAtlasCloud, id, "app-build", limit); err != nil || got != resp.Reply {
		t.Fatal("preserve usable HTML for validation")
	}
}
