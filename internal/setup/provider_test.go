package setup

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/settings"
)

func isolatedSettings(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	for _, p := range Providers() {
		t.Setenv(p.KeySetting, "")
		t.Setenv(p.ModelSetting, "")
	}
	for _, k := range []string{"AI_PROVIDER", "ATLAS_API_KEY", "OPENAI_BASE_URL"} {
		t.Setenv(k, "")
	}
	if err := settings.LoadForBackup(); err != nil {
		t.Fatal(err)
	}
}

func TestProviderSelectionKeepsOtherKeys(t *testing.T) {
	isolatedSettings(t)
	ctx := context.Background()
	if err := SaveConnection(ctx, Connection{Provider: "anthropic", Key: "test-claude"}); err != nil {
		t.Fatal(err)
	}
	if err := SaveConnection(ctx, Connection{Provider: "gemini", Key: "test-gemini", Model: "gemini-flash-latest"}); err != nil {
		t.Fatal(err)
	}
	if settings.Get("AI_PROVIDER") != "gemini" || settings.Get("GEMINI_API_KEY") != "test-gemini" || settings.Get("ANTHROPIC_API_KEY") != "test-claude" || settings.Get("GEMINI_MODEL") != "gemini-flash-latest" {
		t.Fatal("selection or previous credentials lost")
	}
	if err := SaveConnection(ctx, Connection{Provider: "later"}); err != nil || settings.Get("AI_PROVIDER") != "gemini" {
		t.Fatal("skipping setup changed the current provider")
	}
	t.Setenv("AI_PROVIDER", "gemini")
	if err := SaveConnection(ctx, Connection{Provider: "anthropic", Key: "new-claude"}); err == nil {
		t.Fatal("reported success despite environment overriding selection")
	}
	if settings.Get("ANTHROPIC_API_KEY") != "test-claude" {
		t.Fatal("failed save changed credentials")
	}
}

func TestLocalCatalogAndSave(t *testing.T) {
	isolatedSettings(t)
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != "GET" || r.URL.Path != "/v1/models" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer local-test-key" {
			t.Errorf("unexpected model catalog request: %s %s", r.Method, r.URL.Path)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"qwen3:8b"}]}`)
	}))
	defer server.Close()

	c := Connection{Provider: "local", BaseURL: server.URL, Key: "local-test-key"}
	ids, accepted, err := CheckConnection(ctx, c)
	if err != nil || !accepted || len(ids) != 1 || ids[0] != "qwen3:8b" {
		t.Fatalf("catalog: %v %v %v", ids, accepted, err)
	}
	if settings.Get("OPENAI_API_KEY") != "" || settings.Get("AI_PROVIDER") != "" {
		t.Fatal("connection test wrote settings")
	}
	if err := SaveConnection(ctx, c); err != nil {
		t.Fatal(err)
	}
	if settings.Get("AI_PROVIDER") != "local" || settings.Get("OPENAI_MODEL") != "qwen3:8b" || settings.Get("OPENAI_BASE_URL") != server.URL+"/v1" {
		t.Fatal("failed to save the discovered local model")
	}

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("sent the old endpoint credential to a new endpoint")
		}
		fmt.Fprint(w, `{"data":[{"id":"another-model"}]}`)
	}))
	defer other.Close()
	if _, _, err := CheckConnection(ctx, Connection{Provider: "local", BaseURL: other.URL}); err != nil {
		t.Fatal(err)
	}
	if settings.Get("OPENAI_API_KEY") != "local-test-key" {
		t.Fatal("connection test modified the saved key")
	}
}

// Reading a public catalog is not a credential check: only an endpoint that
// refuses the same request without the key has accepted it.
func TestCheckConnectionReportsKeyAcceptance(t *testing.T) {
	isolatedSettings(t)
	for name, tc := range map[string]struct {
		public   bool
		key      string
		accepted bool
	}{
		"public catalog":  {true, "wrong-key", false},
		"private catalog": {false, "right-key", true},
		"no key":          {true, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !tc.public && r.Header.Get("Authorization") != "Bearer right-key" {
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}
				fmt.Fprint(w, `{"data":[{"id":"deepseek/deepseek-v4-flash"}]}`)
			}))
			defer server.Close()
			ids, accepted, err := CheckConnection(context.Background(), Connection{Provider: "local", BaseURL: server.URL, Key: tc.key})
			if err != nil || len(ids) != 1 || accepted != tc.accepted {
				t.Fatalf("ids %v, key accepted %v, %v", ids, accepted, err)
			}
		})
	}
}

func TestLocalCatalogDoesNotFollowRedirects(t *testing.T) {
	isolatedSettings(t)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("followed a model catalog redirect")
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer source.Close()
	if _, _, err := CheckConnection(context.Background(), Connection{Provider: "local", BaseURL: source.URL, Key: "secret"}); err == nil {
		t.Fatal("redirect was reported as a working catalog")
	}
	if _, _, err := CheckConnection(context.Background(), Connection{Provider: "local", BaseURL: "http://secret@example.test/v1"}); err == nil {
		t.Fatal("accepted a URL containing credentials")
	}
}

func TestProviderFormSharesChoicesAndDoesNotRenderSecrets(t *testing.T) {
	isolatedSettings(t)
	c := Connection{Provider: "gemini", Key: "never-render-this-secret"}
	for _, firstRun := range []bool{true, false} {
		form := ConnectionFields(c, firstRun)
		for _, p := range Providers() {
			if !strings.Contains(form, `value="`+p.ID+`"`) {
				t.Errorf("missing %s", p.ID)
			}
		}
		if strings.Contains(form, c.Key) {
			t.Fatal("provider key rendered in form")
		}
		if firstRun && !strings.Contains(form, `value="later"`) {
			t.Fatal("first run requires AI")
		}
	}
}
