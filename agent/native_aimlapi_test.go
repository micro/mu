package agent

import (
	"testing"

	"mu/internal/model"
)

func clearAgentProviders(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	for _, k := range []string{
		"AI_PROVIDER", "AGENT_MODEL", "GUEST_MODEL", "ANTHROPIC_API_KEY", "ATLASCLOUD_API_KEY",
		"ATLAS_API_KEY", "OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_MODEL", "GEMINI_API_KEY",
		"OPENROUTER_API_KEY", "AIMLAPI_API_KEY", "AIMLAPI_MODEL", "TRUSTEDROUTER_API_KEY", "TRUSTEDROUTER_MODEL",
	} {
		t.Setenv(k, "")
	}
}

func TestNativeLLMAIMLAPI(t *testing.T) {
	clearAgentProviders(t)
	t.Setenv("AIMLAPI_API_KEY", "aiml-test-key")
	p, key, id, _, ok := nativeLLM()
	if !ok || p != model.ProviderAIMLAPI || key != "aiml-test-key" || id != model.ModelAIMLAPI {
		t.Fatalf("only an AI/ML API key: %q %q %q %v", p, key, id, ok)
	}
	// A provider/model id names this provider when there is no OpenRouter key.
	t.Setenv("AGENT_MODEL", "anthropic/claude-sonnet-4.5")
	if p, _, id, _, ok := nativeLLM(); !ok || p != model.ProviderAIMLAPI || id != "anthropic/claude-sonnet-4.5" {
		t.Fatalf("AGENT_MODEL: %q %q %v", p, id, ok)
	}
	// With an OpenRouter key, OpenRouter keeps both.
	t.Setenv("OPENROUTER_API_KEY", "other-key")
	if p, _, _, _, _ := nativeLLM(); p != "openrouter" {
		t.Fatalf("AGENT_MODEL with OpenRouter key went to %q", p)
	}
	t.Setenv("AGENT_MODEL", "")
	if p, _, _, _, _ := nativeLLM(); p != "openrouter" {
		t.Fatalf("OpenRouter instance moved to %q", p)
	}
}
