package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"mu/internal/model"
	"mu/internal/settings"
)

// Provider describes a supported connection. The CLI, first-run form and Admin
// use this same list; the provider IDs are the runtime's AI_PROVIDER values.
type Provider struct {
	ID, Name, KeyURL, KeySetting, ModelSetting string
	catalog                                    string
}

func Providers() []Provider {
	return []Provider{
		{"anthropic", "Anthropic Claude", "https://console.anthropic.com/", "ANTHROPIC_API_KEY", "ANTHROPIC_MODEL", "https://api.anthropic.com/v1/models"},
		{"atlascloud", "Atlas Cloud / DeepSeek", "https://www.atlascloud.ai/", "ATLASCLOUD_API_KEY", "ATLAS_MODEL", "https://api.atlascloud.ai/v1/models"},
		{"openrouter", "OpenRouter", "https://openrouter.ai/keys", "OPENROUTER_API_KEY", "OPENROUTER_MODEL", "https://openrouter.ai/api/v1/models"},
		{"local", "Local / OpenAI-compatible", "", "OPENAI_API_KEY", "OPENAI_MODEL", ""},
		{"aimlapi", "AI/ML API", "https://aimlapi.com/app/keys", "AIMLAPI_API_KEY", "AIMLAPI_MODEL", "https://api.aimlapi.com/v1/models"},
		{"gemini", "Google Gemini", "https://aistudio.google.com/app/apikey", "GEMINI_API_KEY", "GEMINI_MODEL", "https://generativelanguage.googleapis.com/v1beta/models"},
	}
}

func providerByID(id string) (Provider, bool) {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "claude":
		id = "anthropic"
	case "atlas", "atlas_cloud", "atlas-cloud":
		id = "atlascloud"
	case "openai", "ollama":
		id = "local"
	case "google":
		id = "gemini"
	case "open_router", "open-router":
		id = "openrouter"
	case "aiml", "aiml_api", "aiml-api":
		id = "aimlapi"
	default:
		id = strings.ToLower(strings.TrimSpace(id))
	}
	for _, p := range Providers() {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// Connection is an operator's proposed configuration. Empty hosted credentials
// retain the existing key. A local key is never reused against a changed origin.
type Connection struct {
	Provider, Key, BaseURL, Model string
}

func localBase(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		raw = "http://localhost:11434/v1"
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errors.New("Enter an HTTP or HTTPS model endpoint without credentials, query or fragment.")
	}
	return model.ProviderBaseURL(u.String()) + "/v1", nil
}

func currentKey(p Provider) string {
	if k := settings.Get(p.KeySetting); k != "" {
		return k
	}
	if p.ID == "atlascloud" {
		return settings.Get("ATLAS_API_KEY")
	}
	return ""
}

// prepare does not mutate settings or make network requests.
func prepare(c Connection) (Provider, Connection, map[string]string, error) {
	p, ok := providerByID(c.Provider)
	if !ok {
		return p, c, nil, errors.New("Choose an AI provider.")
	}
	c.Provider = p.ID
	c.Key = strings.TrimSpace(c.Key)
	c.Model = strings.TrimSpace(c.Model)
	if len(c.Model) > 256 || strings.ContainsAny(c.Model, "\r\n\x00") {
		return p, c, nil, errors.New("Enter a valid model ID.")
	}
	values := map[string]string{"AI_PROVIDER": p.ID}
	if p.ID == "local" {
		old := settings.Get("OPENAI_BASE_URL")
		if strings.TrimSpace(c.BaseURL) == "" {
			c.BaseURL = old
		}
		var err error
		c.BaseURL, err = localBase(c.BaseURL)
		if err != nil {
			return p, c, nil, err
		}
		oldBase, err := localBase(old)
		same := err == nil && c.BaseURL == oldBase
		if !same && settings.Source(p.KeySetting) == "env" && c.Key == "" {
			return p, c, nil, errors.New("The existing local API key is managed by the environment. Change the endpoint and its key together in the environment.")
		}
		if c.Key == "" && same {
			c.Key = currentKey(p)
		}
		if c.Model == "" && same {
			c.Model = settings.Get(p.ModelSetting)
		}
		values["OPENAI_BASE_URL"] = c.BaseURL
		values[p.KeySetting] = c.Key
	} else {
		c.BaseURL = ""
		if c.Key == "" {
			c.Key = currentKey(p)
		} else {
			values[p.KeySetting] = c.Key
		}
		if c.Key == "" {
			return p, c, nil, fmt.Errorf("Enter an API key for %s (%s).", p.Name, p.KeyURL)
		}
	}
	if c.Model != "" {
		values[p.ModelSetting] = c.Model
	}
	for k, v := range values {
		if settings.Source(k) != "env" {
			continue
		}
		effective := settings.Get(k)
		matches := v == effective
		if k == "AI_PROVIDER" {
			existing, ok := providerByID(effective)
			matches = ok && existing.ID == v
		}
		if k == "OPENAI_BASE_URL" {
			existing, err := localBase(effective)
			matches = err == nil && existing == v
		}
		if !matches {
			return p, c, nil, fmt.Errorf("%s is managed by the environment; change it there first.", k)
		}
		delete(values, k)
	}
	return p, c, values, nil
}

// catalogRequest is deliberately a bounded, read-only request. No prompts,
// private account data or inference charges; do not follow redirects carrying
// a credential to another origin. Some provider catalogs are public, so this
// does not prove that an API key has inference access or remaining credit.
func catalogRequest(ctx context.Context, p Provider, c Connection) (*http.Response, error) {
	endpoint := p.catalog
	if p.ID == "local" {
		endpoint = c.BaseURL + "/models"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("Invalid model catalog endpoint.")
	}
	switch p.ID {
	case "anthropic":
		req.Header.Set("x-api-key", c.Key)
		req.Header.Set("anthropic-version", "2023-06-01")
	case "gemini":
		req.Header.Set("x-goog-api-key", c.Key)
	default:
		if c.Key != "" {
			req.Header.Set("Authorization", "Bearer "+c.Key)
		}
	}
	client := &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Could not connect to the model catalog. Check the endpoint and network.")
	}
	return resp, nil
}

func catalogModels(ctx context.Context, p Provider, c Connection) ([]string, error) {
	resp, err := catalogRequest(ctx, p, c)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Model catalog returned HTTP %d. Check the endpoint and credentials.", resp.StatusCode)
	}
	var result struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Models []struct {
			Name    string   `json:"name"`
			Methods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&result); err != nil {
		return nil, errors.New("The endpoint did not return a readable model catalog.")
	}
	seen := make(map[string]bool)
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id != "" && len(id) <= 256 && !strings.ContainsAny(id, "\r\n\x00") {
			seen[id] = true
		}
	}
	for _, m := range result.Data {
		add(m.ID)
	}
	if p.ID == "gemini" {
		for _, m := range result.Models {
			for _, method := range m.Methods {
				if method == "generateContent" {
					add(strings.TrimPrefix(m.Name, "models/"))
					break
				}
			}
		}
	}
	models := make([]string, 0, len(seen))
	for id := range seen {
		models = append(models, id)
	}
	sort.Strings(models)
	if len(models) == 0 {
		return nil, errors.New("No models advertised. Start or download a chat model first, or check your provider.")
	}
	return models, nil
}

// CheckConnection lists advertised model IDs without changing configuration.
//
// keyAccepted is true only when the catalog refuses the same request without
// the key. A public catalog answers whatever key it is sent, so reading it
// shows the endpoint is reachable and nothing about the credential.
func CheckConnection(ctx context.Context, c Connection) (models []string, keyAccepted bool, err error) {
	p, c, _, err := prepare(c)
	if err != nil {
		return nil, false, err
	}
	models, err = catalogModels(ctx, p, c)
	if err != nil || c.Key == "" {
		return models, false, err
	}
	c.Key = ""
	resp, err := catalogRequest(ctx, p, c)
	if err != nil {
		return models, false, nil
	}
	resp.Body.Close()
	return models, resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden, nil
}

// SaveConnection selects the provider explicitly and writes all settings in one
// transaction. It does not remove credentials for other providers. The model
// remains optional for hosted providers, which have documented defaults.
func SaveConnection(ctx context.Context, c Connection) error {
	if c.Provider == "" || c.Provider == "later" || c.Provider == "none" {
		return nil
	}
	p, c, values, err := prepare(c)
	if err != nil {
		return err
	}
	if p.ID == "local" && c.Model == "" {
		models, err := catalogModels(ctx, p, c)
		if err != nil {
			return err
		}
		if len(models) != 1 {
			if len(models) > 6 {
				models = models[:6]
			}
			return fmt.Errorf("Choose a local chat model (for example: %s).", strings.Join(models, ", "))
		}
		if settings.Source(p.ModelSetting) == "env" {
			if settings.Get(p.ModelSetting) != models[0] {
				return fmt.Errorf("%s is managed by the environment; choose the model there first.", p.ModelSetting)
			}
		} else {
			values[p.ModelSetting] = models[0]
		}
	}
	return settings.StoreMany(values)
}

// ApplyProvider preserves the existing setup entry point.
func ApplyProvider(provider, key, baseURL string) error {
	return SaveConnection(context.Background(), Connection{Provider: provider, Key: key, BaseURL: baseURL})
}
