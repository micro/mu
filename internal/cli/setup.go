package cli

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"mu/internal/model"
	"mu/internal/settings"
	"mu/internal/setup"
)

// runSetup is the `mu setup` wizard: a headless-friendly companion to the web
// /setup page. It writes the AI provider into the shared settings store so the
// next `mu --serve` comes up configured. Admin creation happens on first web
// signup (or via the ADMIN env var), which it explains at the end.
func runSetup(_ []string) int {
	settings.Load() // don't clobber existing settings

	in := bufio.NewReader(os.Stdin)
	fmt.Println("Micro setup — configure an AI provider.")
	fmt.Println()
	fmt.Println("  1) Anthropic Claude")
	fmt.Println("  2) Atlas Cloud / DeepSeek")
	fmt.Println("  3) OpenRouter")
	fmt.Println("  4) Ollama / OpenAI-compatible (local)")
	fmt.Println("  5) AI/ML API (one key, many models)")
	// Enter picks AI/ML API on an instance with no provider yet. On one that
	// already has a provider, Enter keeps it: rerunning setup changes nothing
	// unless a number is typed.
	configured := model.Configured()
	label := "Provider [1-5, Enter for 5]: "
	if configured {
		fmt.Println("A provider is already configured.")
		label = "Provider [1-5, Enter to keep it]: "
	}
	choice := prompt(in, label)
	if choice == "" && configured {
		fmt.Println("No change.")
		return 0
	}

	var provider, key, baseURL string
	switch choice {
	case "1":
		provider = "claude"
		key = prompt(in, "Anthropic API key: ")
	case "2":
		provider = "atlas"
		key = prompt(in, "Atlas Cloud API key: ")
	case "3":
		provider = "openrouter"
		key = prompt(in, "OpenRouter API key: ")
	case "4":
		provider = "ollama"
		baseURL = prompt(in, "Base URL [http://localhost:11434/v1]: ")
	case "5", "":
		provider = "aimlapi"
		fmt.Println("Get a key at https://aimlapi.com/app/keys")
		key = prompt(in, "AI/ML API key: ")
	default:
		return setupErr("pick 1, 2, 3, 4 or 5")
	}
	if err := setup.ApplyProvider(provider, key, baseURL); err != nil {
		return setupErr(err.Error())
	}

	fmt.Println()
	fmt.Println("✓ AI provider saved.")
	fmt.Println()
	fmt.Println("Next:")
	fmt.Println("  mu --serve            # start the server")
	fmt.Println("  open http://localhost:8080")
	fmt.Println()
	fmt.Println("The first account you create becomes admin")
	fmt.Println("(or set ADMIN=you@example.com before starting the server).")
	return 0
}

func prompt(in *bufio.Reader, label string) string {
	fmt.Print(label)
	line, _ := in.ReadString('\n')
	return strings.TrimSpace(line)
}

func setupErr(msg string) int {
	fmt.Fprintln(os.Stderr, "setup:", msg)
	return 2
}
