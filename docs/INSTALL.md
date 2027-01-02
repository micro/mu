# Install Micro

Run your personal space on Linux or macOS. On Windows, use WSL2.

## 1. Install

Open a terminal and run:

```sh
curl -fsSL https://micro.mu/install.sh | sh
```

The installer downloads the latest published release, including when Go is installed.

## 2. Start

```sh
mu --serve --address 127.0.0.1:8080
```

If your terminal does not recognise `mu`, close and reopen it after installation.

## 3. Open your space

Go to <http://localhost:8080> and create the administrator account. On subsequent visits, sign in or go straight to Home. Open **Apps → App catalogue**, choose an app and select **Install**. It appears on Home and starts private. You can share it when you choose.

Choose an AI provider when you want to use the assistant. Select one in first-run
setup or later in **Admin → Config → AI provider**. The same choices are available
interactively with `mu setup`. A hosted provider needs an API key; a local
provider such as Ollama, llama.cpp or vLLM needs a running chat model.
You can skip AI setup and still use the core workspace. See
[AI provider configuration](CONFIGURATION.md#ai-provider) for the options.

Keep the terminal open while using Micro. Press **Ctrl+C** to stop; run the same
start command next time. Your data stays in `~/.mu`.

## When you need more

- [Private access from another device](HOSTING.md#private-access-from-another-device) — use Tailscale without a public web listener.
- [Hosting](HOSTING.md) — keep Micro running, use your own domain, update and back up.
- [Configuration](CONFIGURATION.md) — models, service keys and optional features.
- [Clients and protocols](CHANNELS.md) — optional server setup for external clients. Once running, Account → Clients gives people their connection details and credentials.
- [Architecture and development](ARCHITECTURE.md) — how it works and how to extend it.

Prefer no installation? [Use Micro online](https://micro.mu).
