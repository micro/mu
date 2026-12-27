package cli

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strconv"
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
	providers := setup.Providers()
	for i, p := range providers {
		fmt.Printf("  %d) %s\n", i+1, p.Name)
	}
	fmt.Println("  0) Set up later")
	configured := model.Configured()
	label := fmt.Sprintf("Provider [0-%d, Enter for 5]: ", len(providers))
	if configured {
		fmt.Println("A provider is already configured.")
		label = fmt.Sprintf("Provider [0-%d, Enter to keep it]: ", len(providers))
	}
	choice := prompt(in, label)
	if choice == "0" || (choice == "" && configured) {
		fmt.Println("No change. You can configure AI in Admin → Config later.")
		return 0
	}
	if choice == "" {
		choice = "5" // preserve the existing AI/ML API default for explicit CLI setup
	}
	n, err := strconv.Atoi(choice)
	if err != nil || n < 1 || n > len(providers) {
		return setupErr("choose a provider number")
	}
	p := providers[n-1]
	connection := setup.Connection{Provider: p.ID}
	if p.ID == "local" {
		connection.BaseURL = prompt(in, "Model server URL [existing or http://localhost:11434/v1]: ")
		connection.Key = prompt(in, "API key (optional for local servers; Enter to keep): ")
	} else {
		fmt.Println("Get an API key at " + p.KeyURL)
		connection.Key = prompt(in, "API key (Enter to keep an existing key): ")
	}
	if strings.ToLower(prompt(in, "Test connection and list models? [y/N]: ")) == "y" {
		models, keyAccepted, err := setup.CheckConnection(context.Background(), connection)
		if err != nil {
			return setupErr(err.Error() + " You can retry or skip the test if configuring an offline server.")
		}
		if keyAccepted {
			fmt.Println("API key accepted by the model catalog.")
		} else {
			fmt.Println("API key not verified: only the model catalog was reached.")
		}
		fmt.Println("Catalog reachable. Advertised models (not an inference test):")
		for i, id := range models {
			if i == 20 {
				fmt.Println("  … enter any advertised model ID if not shown.")
				break
			}
			fmt.Println("  " + id)
		}
		if p.ID == "local" && len(models) == 1 {
			connection.Model = models[0]
		}
	}
	if connection.Model == "" {
		connection.Model = prompt(in, "Model ID (Enter for existing/provider default): ")
	}
	if err := setup.SaveConnection(context.Background(), connection); err != nil {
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
