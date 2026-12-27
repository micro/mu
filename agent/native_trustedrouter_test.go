package agent

import (
	"testing"

	"mu/internal/model"
)

func TestNativeLLMTrustedRouter(t *testing.T) {
	clearAgentProviders(t)
	t.Setenv("TRUSTEDROUTER_API_KEY", "tr-test-key")
	for _, want := range []string{"", model.ModelTrustedRouter, "anthropic/claude-sonnet-5.6"} {
		t.Setenv("AGENT_MODEL", want)
		if want == "" {
			want = model.ModelTrustedRouter
		}
		if p, key, id, _, ok := nativeLLM(); !ok || p != model.ProviderTrustedRouter || key != "tr-test-key" || id != want {
			t.Fatalf("AGENT_MODEL %q: %q %q %q %v", want, p, key, id, ok)
		}
	}
	t.Setenv("OPENROUTER_API_KEY", "other-key")
	if p, _, _, _, _ := nativeLLM(); p != "openrouter" {
		t.Fatalf("AGENT_MODEL with OpenRouter key went to %q", p)
	}
}
