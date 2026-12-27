package model

import (
	"context"
	"net/http"
	"testing"

	gmai "go-micro.dev/v6/model"
)

func TestTrustedRouterOnlyKeyIsUsed(t *testing.T) {
	clearProviders(t)
	t.Setenv("TRUSTEDROUTER_API_KEY", "tr-test-key")
	if !Configured() {
		t.Fatal("a TrustedRouter key should configure the instance")
	}
	// deepseek/… and qwen/… look like Atlas ids and must still be served here.
	for _, want := range []string{ModelTrustedRouter, "qwen/qwen4-max", "anthropic/claude-sonnet-5.6"} {
		t.Setenv("TRUSTEDROUTER_MODEL", want)
		for _, m := range []string{DefaultModel(), BackgroundModel()} {
			p, key, base, err := resolveProvider(m)
			if err != nil || p != ProviderTrustedRouter || key != "tr-test-key" || base != trustedRouterBaseURL {
				t.Fatalf("resolveProvider(%q) = %q %q %q %v", m, p, key, base, err)
			}
			if got := modelFor(p, m); got != want {
				t.Fatalf("model %q, want %q", got, want)
			}
			if got := providerName(m); got != ProviderTrustedRouter {
				t.Fatalf("usage for %q filed under %q", m, got)
			}
		}
	}
	// A Claude id left over in ANTHROPIC_MODEL is not one of its ids.
	if got := modelFor(ProviderTrustedRouter, ModelClaudeSonnet); got != TrustedRouterModel() {
		t.Fatalf("leftover Claude id sent as %q", got)
	}
}

func TestTrustedRouterKeepsExistingProviders(t *testing.T) {
	for env, want := range map[string]string{
		"ANTHROPIC_API_KEY":  ProviderAnthropic,
		"OPENROUTER_API_KEY": ProviderOpenRouter,
		"ATLASCLOUD_API_KEY": ProviderAtlasCloud,
		"GEMINI_API_KEY":     ProviderGemini,
		"AIMLAPI_API_KEY":    ProviderAIMLAPI,
	} {
		t.Run(want, func(t *testing.T) {
			clearProviders(t)
			t.Setenv(env, "other-key")
			before, _, _, beforeErr := resolveProvider(BackgroundModel())
			t.Setenv("TRUSTEDROUTER_API_KEY", "tr-test-key")
			p, key, _, err := resolveProvider(DefaultModel())
			if err != nil || p != want || key != "other-key" {
				t.Fatalf("with both keys: %q %q %v", p, key, err)
			}
			if after, _, _, _ := resolveProvider(BackgroundModel()); beforeErr == nil && after != before {
				t.Fatalf("background moved from %q to %q", before, after)
			}
		})
	}
}

func TestTrustedRouterPreferredProvider(t *testing.T) {
	clearProviders(t)
	t.Setenv("ATLASCLOUD_API_KEY", "other-key")
	t.Setenv("TRUSTEDROUTER_API_KEY", "tr-test-key")
	for _, name := range []string{"trustedrouter", "Trusted-Router"} {
		t.Setenv("AI_PROVIDER", name)
		// The default is a deepseek/… id; an Atlas key must not claim it here.
		p, key, _, err := resolveProvider(DefaultModel())
		if err != nil || p != ProviderTrustedRouter || key != "tr-test-key" {
			t.Fatalf("AI_PROVIDER=%q: %q %q %v", name, p, key, err)
		}
	}
	// A named Atlas model still names Atlas.
	if p, _, _, _ := resolveProvider(ModelDeepSeekPro); p != ProviderAtlasCloud {
		t.Fatalf("Atlas model went to %q", p)
	}
	provider, key, id, base, err := ResolveLLM(LLM{Provider: "trustedrouter"}, false)
	if err != nil || provider != ProviderTrustedRouter || key != "tr-test-key" || id != ModelTrustedRouter || base != trustedRouterBaseURL {
		t.Fatalf("ResolveLLM: %q %q %q %q %v", provider, key, id, base, err)
	}
	if got := completionEndpoint(ProviderTrustedRouter, ""); got != "https://api.trustedrouter.com/v1/chat/completions" {
		t.Fatalf("metered endpoint %q", got)
	}
}

type titleRecorder struct {
	recordingTransport
	titles map[string]string
}

func (r *titleRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.titles[req.URL.Host] = req.Header.Get("X-Title")
	return r.recordingTransport.RoundTrip(req)
}

func TestTrustedRouterRequest(t *testing.T) {
	clearProviders(t)
	rt := &titleRecorder{recordingTransport{auth: map[string]string{}}, map[string]string{}}
	withTransport(t, titleTransport{rt})
	for _, name := range []string{ProviderTrustedRouter, ProviderAIMLAPI} {
		m := gmai.New(name, gmai.WithAPIKey(name+"-key"), gmai.WithModel("m"), gmai.WithBaseURL("https://other.example"))
		if _, err := m.Generate(context.Background(), &gmai.Request{Prompt: "hi"}); err != nil {
			t.Fatal(err)
		}
	}
	// A caller's base URL cannot move the key, and only TrustedRouter gets the title.
	if rt.auth["api.trustedrouter.com"] != "Bearer trustedrouter-key" || rt.titles["api.trustedrouter.com"] != "Micro" {
		t.Fatalf("hosts %v auth %v titles %v", rt.hosts, rt.auth, rt.titles)
	}
	if len(rt.hosts) != 2 || rt.titles["api.aimlapi.com"] != "" {
		t.Fatalf("hosts %v titles %v", rt.hosts, rt.titles)
	}
}
