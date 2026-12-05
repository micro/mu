# Install Mu

Run your personal space on Linux or macOS. On Windows, use WSL2.

## 1. Install

Open a terminal and run:

```sh
curl -fsSL https://micro.mu/install.sh | sh
```

## 2. Start

```sh
mu --serve
```

If your terminal does not recognise `mu`, close and reopen it after installation.

## 3. Open your space

Go to <http://localhost:8080> and create the operator account. Skip model setup
if you just want to use apps. Open **Apps → Starter apps**, choose **Shopping
List** or **Pattern Play**, and select **Install private copy**. The app opens and stays
on Home for next time.

Connect a model provider when you want to use the assistant. A hosted provider
needs an API key; a local provider needs a running model. Mail is optional.

Keep the terminal open while using Mu. Press **Ctrl+C** to stop; run the same
start command next time. Your data stays in `~/.mu`.

## When you need more

- [Hosting](HOSTING.md) — keep Mu running, use your own domain, update and back up.
- [Configuration](CONFIGURATION.md) — models, service keys and optional features.
- [Mail and messaging](CHANNELS.md) — connect email and XMPP.
- [Architecture and development](ARCHITECTURE.md) — how it works and how to extend it.

Prefer no installation? [Use Micro online](https://micro.mu).
