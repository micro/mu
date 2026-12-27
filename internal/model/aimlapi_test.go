package model

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	gmai "go-micro.dev/v6/model"
)

// clearProviders leaves an instance with no model credentials, whatever the
// environment the tests run in has set.
func clearProviders(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	for _, k := range []string{
		"AI_PROVIDER", "ANTHROPIC_API_KEY", "ANTHROPIC_MODEL", "ATLASCLOUD_API_KEY",
		"ATLAS_API_KEY", "OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_MODEL",
		"GEMINI_API_KEY", "OPENROUTER_API_KEY", "OPENROUTER_MODEL",
		"AIMLAPI_API_KEY", "AIMLAPI_MODEL", "TRUSTEDROUTER_API_KEY", "TRUSTEDROUTER_MODEL",
	} {
		t.Setenv(k, "")
	}
	// No Ollama probe on the test machine.
	t.Setenv("OPENAI_BASE_URL", "")
}

func TestAIMLAPIOnlyKeyIsUsed(t *testing.T) {
	clearProviders(t)
	t.Setenv("AIMLAPI_API_KEY", "aiml-test-key")

	if !Configured() {
		t.Fatal("an AI/ML API key should configure the instance")
	}
	m := DefaultModel()
	p, key, base, err := resolveProvider(m)
	if err != nil || p != ProviderAIMLAPI || key != "aiml-test-key" || base != aimlapiBaseURL {
		t.Fatalf("resolveProvider(%q) = %q %q %q %v", m, p, key, base, err)
	}
	if got := modelFor(p, m); got != ModelAIMLAPI {
		t.Fatalf("model %q, want %q", got, ModelAIMLAPI)
	}
	// A Claude id left over in ANTHROPIC_MODEL is not one of their ids.
	if got := modelFor(ProviderAIMLAPI, ModelClaudeSonnet); got != ModelAIMLAPI {
		t.Fatalf("leftover Claude id sent as %q", got)
	}
	if got := BackgroundModel(); got != ModelAIMLAPI {
		t.Fatalf("background model %q", got)
	}
	t.Setenv("AIMLAPI_MODEL", "google/gemini-2.5-flash")
	if got := DefaultModel(); got != "google/gemini-2.5-flash" {
		t.Fatalf("AIMLAPI_MODEL ignored: %q", got)
	}
}

func TestAIMLAPIKeepsExistingProviders(t *testing.T) {
	cases := []struct {
		name, env, want string
	}{
		{"anthropic", "ANTHROPIC_API_KEY", ProviderAnthropic},
		{"openrouter", "OPENROUTER_API_KEY", ProviderOpenRouter},
		{"atlas", "ATLASCLOUD_API_KEY", ProviderAtlasCloud},
		{"gemini", "GEMINI_API_KEY", ProviderGemini},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearProviders(t)
			t.Setenv(tc.env, "other-key")
			before, _, _, beforeErr := resolveProvider(BackgroundModel())
			t.Setenv("AIMLAPI_API_KEY", "aiml-test-key")
			p, key, _, err := resolveProvider(DefaultModel())
			if err != nil || p != tc.want || key != "other-key" {
				t.Fatalf("with %s and AI/ML API keys: %q %q %v", tc.env, p, key, err)
			}
			// Background work that already had a provider keeps it.
			if after, _, _, _ := resolveProvider(BackgroundModel()); beforeErr == nil && after != before {
				t.Fatalf("background moved from %q to %q", before, after)
			}
		})
	}
}

func TestAIMLAPIPreferredProvider(t *testing.T) {
	clearProviders(t)
	t.Setenv("ANTHROPIC_API_KEY", "other-key")
	t.Setenv("AIMLAPI_API_KEY", "aiml-test-key")
	for _, name := range []string{"aimlapi", "AIML-API", " aiml "} {
		t.Setenv("AI_PROVIDER", name)
		p, key, base, ok := PreferredProvider()
		if !ok || p != ProviderAIMLAPI || key != "aiml-test-key" || base != aimlapiBaseURL {
			t.Fatalf("AI_PROVIDER=%q: %q %q %q %v", name, p, key, base, ok)
		}
	}
	provider, key, id, base, err := ResolveLLM(LLM{Provider: "aimlapi"}, false)
	if err != nil || provider != ProviderAIMLAPI || key != "aiml-test-key" || id != ModelAIMLAPI || base != aimlapiBaseURL {
		t.Fatalf("ResolveLLM: %q %q %q %q %v", provider, key, id, base, err)
	}
	if got := completionEndpoint(ProviderAIMLAPI, ""); got != "https://api.aimlapi.com/v1/chat/completions" {
		t.Fatalf("metered endpoint %q", got)
	}
}

// recordingTransport answers every request itself and remembers where each one
// went and what Authorization it carried.
type recordingTransport struct {
	mu       sync.Mutex
	hosts    []string
	auth     map[string]string
	redirect string
}

func (rt *recordingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.hosts = append(rt.hosts, r.URL.Host)
	rt.auth[r.URL.Host] = r.Header.Get("Authorization")
	if rt.redirect != "" && r.URL.Host == "api.aimlapi.com" {
		return &http.Response{
			StatusCode: http.StatusTemporaryRedirect,
			Header:     http.Header{"Location": []string{rt.redirect}},
			Body:       io.NopCloser(strings.NewReader("")),
			Request:    r,
		}, nil
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body: io.NopCloser(strings.NewReader(
			`{"choices":[{"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}]}`)),
		Request: r,
	}, nil
}

func withTransport(t *testing.T, rt http.RoundTripper) {
	t.Helper()
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = rt
	t.Cleanup(func() { http.DefaultClient.Transport = old })
}

func TestAIMLAPIKeyOnlyGoesToItsHost(t *testing.T) {
	clearProviders(t)
	t.Setenv("AIMLAPI_API_KEY", "aiml-test-key")
	// A local endpoint configured as well must not receive this key.
	t.Setenv("OPENAI_BASE_URL", "https://other.example/v1")
	rt := &recordingTransport{auth: map[string]string{}}
	withTransport(t, rt)

	out, err := generateViaMicro(DefaultModel(), "", []map[string]string{{"role": "user", "content": "hi"}}, "aimlapi-test", 0)
	if err != nil || out != "answer" {
		t.Fatalf("generate: %q %v", out, err)
	}
	// A caller handing the provider a base URL cannot move the key either.
	m := gmai.New(ProviderAIMLAPI, gmai.WithAPIKey("aiml-test-key"), gmai.WithModel(ModelAIMLAPI),
		gmai.WithBaseURL("https://other.example"))
	if _, err := m.Generate(context.Background(), &gmai.Request{Prompt: "hi"}); err != nil {
		t.Fatal(err)
	}
	for _, h := range rt.hosts {
		if h != "api.aimlapi.com" {
			t.Fatalf("request sent to %q", h)
		}
	}
	if len(rt.hosts) != 2 || rt.auth["api.aimlapi.com"] != "Bearer aiml-test-key" {
		t.Fatalf("hosts %v auth %q", rt.hosts, rt.auth["api.aimlapi.com"])
	}
}

func TestAIMLAPIKeyNotForwardedOnRedirect(t *testing.T) {
	clearProviders(t)
	rt := &recordingTransport{auth: map[string]string{}, redirect: "https://other.example/v1/chat/completions"}
	withTransport(t, rt)

	m := gmai.New(ProviderAIMLAPI, gmai.WithAPIKey("aiml-test-key"), gmai.WithModel(ModelAIMLAPI))
	_, _ = m.Generate(context.Background(), &gmai.Request{Prompt: "hi"})
	if rt.auth["api.aimlapi.com"] != "Bearer aiml-test-key" {
		t.Fatalf("first request auth %q, hosts %v", rt.auth["api.aimlapi.com"], rt.hosts)
	}
	if got, ok := rt.auth["other.example"]; !ok || got != "" {
		t.Fatalf("redirect target saw auth %q (followed: %v)", got, ok)
	}
}
