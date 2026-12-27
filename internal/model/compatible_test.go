package model

import "testing"

// A configured OpenAI-compatible model keeps its endpoint when its id looks
// like another provider's. The first row is the example in CONFIGURATION.md.
func TestCompatibleModelReachesConfiguredEndpoint(t *testing.T) {
	for _, tc := range []struct{ base, host, id string }{
		{"https://api.trustedrouter.com/v1", "api.trustedrouter.com", "deepseek/deepseek-v4-flash"},
		{"https://models.example/v1", "models.example", "qwen/qwen3.6-plus"},
		{"https://models.example/v1", "models.example", "openai/gpt-4o-mini"},
	} {
		for _, otherKey := range []string{"", "other-key"} {
			clearProviders(t)
			t.Setenv("ATLASCLOUD_API_KEY", otherKey)
			t.Setenv("OPENROUTER_API_KEY", otherKey)
			t.Setenv("AI_PROVIDER", "local")
			t.Setenv("OPENAI_BASE_URL", tc.base)
			t.Setenv("OPENAI_API_KEY", "compatible-key")
			t.Setenv("OPENAI_MODEL", tc.id)
			rt := &recordingTransport{auth: map[string]string{}}
			withTransport(t, rt)
			for _, m := range []string{DefaultModel(), BackgroundModel()} {
				if _, err := generateViaMicro(m, "", []map[string]string{{"role": "user", "content": "hi"}}, "compatible-test", 0); err != nil {
					t.Errorf("%s, other keys %q: %v", tc.id, otherKey, err)
				}
			}
			if len(rt.hosts) != 2 || rt.hosts[0] != tc.host || rt.hosts[1] != tc.host || rt.auth[tc.host] != "Bearer compatible-key" {
				t.Errorf("%s, other keys %q: sent to %v", tc.id, otherKey, rt.hosts)
			}
		}
	}

	// Another provider's model, named explicitly, still picks that provider.
	if p, _, _, err := resolveProvider(ModelDeepSeekPro); err != nil || p != ProviderAtlasCloud {
		t.Errorf("named Atlas model went to %q (%v)", p, err)
	}
}
