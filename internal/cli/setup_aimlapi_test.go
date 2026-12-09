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
	t.Setenv("AIMLAPI_API_KEY", "")
	defer settings.Set("AIMLAPI_API_KEY", "")

	withStdin(t, "5\naiml-test-key\n")
	if code := runSetup(nil); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := settings.Get("AIMLAPI_API_KEY"); got != "aiml-test-key" {
		t.Fatalf("stored %q", got)
	}
}
