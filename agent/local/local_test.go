package local

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// recorder answers every request itself, so nothing leaves the test.
type recorder struct{ seen []string }

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	var body struct{ Model string }
	json.NewDecoder(req.Body).Decode(&body) //nolint:errcheck
	r.seen = append(r.seen, req.URL.String()+" "+req.Header.Get("Authorization")+" "+body.Model)
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}]}`)),
		Request:    req,
	}, nil
}

func ask(t *testing.T) (*recorder, error) {
	t.Helper()
	rt := &recorder{}
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = rt
	defer func() { http.DefaultClient.Transport = old }()
	s, err := New(Options{Call: func(context.Context, string, map[string]any) (string, error) { return "", nil }})
	if err != nil {
		return rt, err
	}
	_, err = s.Ask(context.Background(), "hi")
	return rt, err
}

func TestExplicitProviderIsHonoured(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for k, v := range map[string]string{
		"ANTHROPIC_API_KEY": "anthropic-key", "ATLAS_API_KEY": "atlas-key", "ATLASCLOUD_API_KEY": "",
		"OPENROUTER_API_KEY": "openrouter-key", "AIMLAPI_API_KEY": "aiml-key", "GEMINI_API_KEY": "",
		"OPENAI_BASE_URL": "https://models.example/v1", "OPENAI_API_KEY": "compatible-key",
		"OPENAI_MODEL": "deepseek/deepseek-v4-flash", "AIMLAPI_MODEL": "aiml/model",
	} {
		t.Setenv(k, v)
	}
	for provider, want := range map[string]string{
		"local":   "https://models.example/v1/chat/completions Bearer compatible-key deepseek/deepseek-v4-flash",
		"aimlapi": "https://api.aimlapi.com/v1/chat/completions Bearer aiml-key aiml/model",
	} {
		t.Setenv("AI_PROVIDER", provider)
		rt, err := ask(t)
		if err != nil || len(rt.seen) != 1 || rt.seen[0] != want {
			t.Errorf("AI_PROVIDER=%s: sent %q, want %q (%v)", provider, rt.seen, want, err)
		}
	}

	// Selected and not configured: stop, whatever other keys are set.
	t.Setenv("AI_PROVIDER", "aimlapi")
	t.Setenv("AIMLAPI_API_KEY", "")
	rt, err := ask(t)
	if err == nil || len(rt.seen) != 0 {
		t.Errorf("missing selected key: sent %q, error %v", rt.seen, err)
	}
	if got := Describe(); !strings.Contains(got, "aimlapi") {
		t.Errorf("Describe() = %q", got)
	}
}
