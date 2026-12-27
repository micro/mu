package agent

import (
	"testing"

	"mu/internal/model"
)

func TestNativeLLMCompatibleModel(t *testing.T) {
	clearAgentProviders(t)
	t.Setenv("ATLASCLOUD_API_KEY", "other-key")
	t.Setenv("AI_PROVIDER", "local")
	t.Setenv("OPENAI_BASE_URL", "https://models.example/v1")
	t.Setenv("OPENAI_API_KEY", "compatible-key")
	for _, id := range []string{"deepseek/deepseek-v4-flash", "qwen/qwen3.6-plus"} {
		t.Setenv("OPENAI_MODEL", id)
		for _, named := range []string{"", id} {
			t.Setenv("AGENT_MODEL", named)
			if p, key, got, base, ok := nativeLLM(); !ok || p != model.ProviderLocal || key != "compatible-key" || got != id || base != "https://models.example" {
				t.Errorf("AGENT_MODEL=%q: %q %q %q %q %v", named, p, key, got, base, ok)
			}
		}
	}
	t.Setenv("AGENT_MODEL", model.ModelDeepSeekPro)
	if p, _, _, _, _ := nativeLLM(); p != model.ProviderAtlasCloud {
		t.Errorf("named Atlas model went to %q", p)
	}
}
