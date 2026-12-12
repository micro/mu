package setup

import (
	"strings"
	"testing"

	"mu/internal/settings"
)

func TestApplyProviderAIMLAPI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AIMLAPI_API_KEY", "")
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
	page := render("")
	if !strings.Contains(page, `value="aimlapi"`) || !strings.Contains(page, "https://aimlapi.com/app/keys") {
		t.Fatal("setup page has no AI/ML API choice")
	}
}

func TestSetupPageListsAIMLAPIFirst(t *testing.T) {
	page := render("")
	aiml, claude := strings.Index(page, `value="aimlapi"`), strings.Index(page, `value="claude"`)
	if aiml < 0 || claude < 0 || aiml > claude {
		t.Fatal("AI/ML API is not the first provider on the setup page")
	}
	// Choosing a provider stays optional on the first run.
	if !strings.Contains(page, `value="later" checked`) {
		t.Fatal("setup no longer starts without a provider by default")
	}
}
