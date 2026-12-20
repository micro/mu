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
mu --serve
```

If your terminal does not recognise `mu`, close and reopen it after installation.

## 3. Open your space

Go to <http://localhost:8080> and create your account. Open **Apps → App catalogue**, choose an app and select **Install**. It appears on Home and starts private. You can share it when you choose.

Choose an AI provider when you want to use the assistant.
You can skip the provider for now; the assistant needs one to answer questions.
A hosted provider needs an API key; a local provider needs a running model.

Keep the terminal open while using Micro. Press **Ctrl+C** to stop; run the same
start command next time. Your data stays in `~/.mu`.

## 4. Usage and credits

Open **Account → Usage** (`/account/usage`) to see your own calls, what you spent
credits on and your transaction history. **Account → Balance** shows your balance
and links to top-up and transfers.

A credit is charged when an operation costs the server something to run: a model
call or a paid third-party tool. Reading, listing and storing your own data are
free. On a self-hosted instance with no payments configured, there are no usage
charges. See [Configuration](CONFIGURATION.md) for plans, quotas and credit
settings.

## When you need more

- [Hosting](HOSTING.md) — keep Micro running, use your own domain, update and back up.
- [Configuration](CONFIGURATION.md) — models, service keys and optional features.
- [Clients and protocols](CHANNELS.md) — optional server setup for external clients. Once running, Account → Clients gives people their connection details and credentials.
- [Architecture and development](ARCHITECTURE.md) — how it works and how to extend it.

Prefer no installation? [Use Micro online](https://micro.mu).
