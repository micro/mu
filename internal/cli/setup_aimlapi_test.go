package cli

import (
	"os"
	"testing"

	"mu/internal/settings"
)

// withStdin feeds the wizard its answers.
func withStdin(t *testing.T, input string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	w.WriteString(input)
	w.Close()
	old := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = old; r.Close() })
}

func TestSetupAIMLAPI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := settings.LoadForBackup(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AI_PROVIDER", "")
	t.Setenv("AIMLAPI_API_KEY", "")
	defer settings.Set("AIMLAPI_API_KEY", "")

	withStdin(t, "5\naiml-test-key\nn\n\n")
	if code := runSetup(nil); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := settings.Get("AIMLAPI_API_KEY"); got != "aiml-test-key" {
		t.Fatalf("stored %q", got)
	}
}

func TestSetupEnterPicksAIMLAPIOnFreshInstance(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := settings.LoadForBackup(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AI_PROVIDER", "")
	for _, k := range []string{"ANTHROPIC_API_KEY", "ATLASCLOUD_API_KEY", "ATLAS_API_KEY", "GEMINI_API_KEY",
		"OPENROUTER_API_KEY", "AIMLAPI_API_KEY", "TRUSTEDROUTER_API_KEY", "OPENAI_API_KEY"} {
		t.Setenv(k, "")
	}
	t.Setenv("OPENAI_BASE_URL", "")
	defer settings.Set("AIMLAPI_API_KEY", "")

	withStdin(t, "\naiml-test-key\nn\n\n")
	if code := runSetup(nil); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := settings.Get("AIMLAPI_API_KEY"); got != "aiml-test-key" {
		t.Fatalf("Enter did not pick AI/ML API: stored %q", got)
	}
}

func TestSetupEnterKeepsConfiguredProvider(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := settings.LoadForBackup(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AI_PROVIDER", "")
	t.Setenv("AIMLAPI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "other-key")
	defer settings.Set("AIMLAPI_API_KEY", "")

	withStdin(t, "\naiml-test-key\nn\n\n")
	if code := runSetup(nil); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := settings.Get("AIMLAPI_API_KEY"); got != "" {
		t.Fatalf("rerun changed the provider: stored %q", got)
	}
}

func TestSetupCanSkipOnFreshInstance(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := settings.LoadForBackup(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AI_PROVIDER", "")
	withStdin(t, "0\n")
	if code := runSetup(nil); code != 0 || settings.Get("AI_PROVIDER") != "" {
		t.Fatalf("skip changed provider: exit %d", code)
	}
}
