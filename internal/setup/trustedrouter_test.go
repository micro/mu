package setup

import (
	"strings"
	"testing"

	"mu/internal/settings"
)

func TestApplyProviderTrustedRouter(t *testing.T) {
	isolatedSettings(t)
	if err := ApplyProvider("trustedrouter", "", ""); err == nil || !strings.Contains(err.Error(), "trustedrouter.com/console/api-keys") {
		t.Fatalf("empty key: %v", err)
	}
	if err := ApplyProvider("trusted-router", "tr-test-key", ""); err != nil {
		t.Fatal(err)
	}
	if settings.Get("TRUSTEDROUTER_API_KEY") != "tr-test-key" || settings.Get("AI_PROVIDER") != "trustedrouter" {
		t.Fatal("provider or key not stored")
	}
}
