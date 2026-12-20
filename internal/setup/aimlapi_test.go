package setup

import (
	"strings"
	"testing"

	"mu/internal/settings"
)

func TestApplyProviderAIMLAPI(t *testing.T) {
	isolatedSettings(t)
	if err := ApplyProvider("aimlapi", "", ""); err == nil || !strings.Contains(err.Error(), "aimlapi.com/app/keys") {
		t.Fatalf("empty key: %v", err)
	}
	if err := ApplyProvider("aimlapi", "aiml-test-key", ""); err != nil {
		t.Fatal(err)
	}
	defer settings.Set("AIMLAPI_API_KEY", "")
	if got := settings.Get("AIMLAPI_API_KEY"); got != "aiml-test-key" {
		t.Fatalf("stored %q", got)
	}
}

func TestSetupPageOffersAIMLAPI(t *testing.T) {
	page := render("", "", Connection{Provider: "later"})
	if !strings.Contains(page, `value="aimlapi"`) || !strings.Contains(page, "https://aimlapi.com/app/keys") {
		t.Fatal("setup page has no AI/ML API choice")
	}
}

func TestSetupPageListsAIMLAPIFirst(t *testing.T) {
	page := render("", "", Connection{Provider: "later"})
	aiml, claude := strings.Index(page, `value="aimlapi"`), strings.Index(page, `value="anthropic"`)
	if aiml < 0 || claude < 0 || aiml > claude {
		t.Fatal("AI/ML API is not the first provider on the setup page")
	}
	// Choosing a provider stays optional on the first run.
	if !strings.Contains(page, `value="later" selected`) {
		t.Fatal("setup no longer starts without a provider by default")
	}
}

func TestSetupRetainsProviderOnError(t *testing.T) {
	page := render("Enter your API key", "workspace_admin", Connection{Provider: "aimlapi"})
	for _, value := range []string{`role="alert"`, `name="username" value="workspace_admin"`, `data-ai-provider-form`, `value="aimlapi" selected`, `name="key" type="password"`} {
		if !strings.Contains(page, value) {
			t.Fatalf("missing %s", value)
		}
	}
	if strings.Contains(page, `value="later" selected`) {
		t.Fatal("provider reset after error")
	}
}

func TestSetupRetainsCustomOllamaEndpointOnError(t *testing.T) {
	page := render("Choose another username", "workspace_admin", Connection{Provider: "local", BaseURL: "http://model.internal:11434/v1"})
	if !strings.Contains(page, `name="base_url" value="http://model.internal:11434/v1"`) {
		t.Fatal("custom Ollama endpoint was discarded after validation error")
	}
}
