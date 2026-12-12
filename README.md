# Mu

Mu is a self-hosted AI personal workspace

## Overview

Mu is an AI based workspace which includes apps, agents and services with summarisation and management over mail, calendar, tasks, docs,
files, news, chat and more. Use the tools directly, add apps for everyday activities, or ask **Micro**, the built-in assistant, for help.

It is for people who want their everyday tools on a server they control,
with their own domain and a choice of model providers.

[**Try Micro**](https://micro.mu) · [**Install Mu**](docs/INSTALL.md) · [**Documentation**](docs/README.md)

## What you get

The web interface has five main areas, available on phones, tablets and computers.

| Area | What you can do |
| --- | --- |
| Home | Check the news, return to recent activity and see an overview of your day. |
| Inbox | Read mail, including connected Gmail, and follow agent conversations. |
| Apps | Open, create or install focused web tools for everyday activities. |
| Agents | Talk to Micro or configure your own agents with the services they can use. |
| Services | Use mail, calendar, tasks, docs, files, chat and other capabilities directly. |

[Explore services](https://micro.mu/services) · [Explore apps](https://micro.mu/apps)

## Get started

Use the hosted version at [micro.mu](https://micro.mu), or run your own server:

```sh
curl -fsSL https://raw.githubusercontent.com/micro/mu/main/install.sh | sh
~/.local/bin/mu --serve --address 127.0.0.1:8080
```

Open **http://localhost:8080** and create your account. Start with the built-in
tools, connect external accounts when needed, and add a model provider when you
want to use the assistant. Reading mail and using the core tools do not require
an AI model.

See [installation](docs/INSTALL.md) for setup,
[hosting and maintenance](docs/HOSTING.md) for an internet-facing server,
and [mail and messaging](docs/CHANNELS.md) for mail configuration.

## How it fits together

Mu runs as one Go binary, hosting accounts, data and a shared web interface.

- **Services** provide capabilities and data, including the core workspace tools,
  search and weather. Use them through their web pages or APIs.
- **Apps** provide focused experiences, such as meal planning, reading practice
  or a focus timer. Create, import or install them from the catalogue in Apps.
- **Agents** use instructions and permitted service tools to help with requests.
  Micro is the default assistant; you can configure others.

You do not need to install an app to use the core services. Apps and agents can
use the services you permit. Publishing an app shares its interface, not your
private data or credentials; it does not automatically make its data collaborative.

<details>
<summary>App examples</summary>

![Public apps available on Micro](docs/images/apps.png)

![Reading Practice app](docs/images/reading-practice.png)

Examples from micro.mu. Available apps depend on the installation.
Maintained app packages live in [micro/xyz](https://github.com/micro/xyz).

</details>

## What works today

The full web interface provides the broadest experience. It includes the core
tools above, app creation and installation, agents, and service APIs. Android,
desktop and standalone web clients cover selected features; see the
[client map](client/README.md).

Connected Gmail supports browsing and reading the last seven days in Inbox.
Sending, attachments and older mail open in Gmail. Viewing messages does not
send them to AI; the mail service also supports assistant access to recent Gmail.
Hosting your own mailbox requires DNS, TLS and delivery configuration.

Mu is not yet a complete Google Workspace replacement. Guided mailbox migration,
comprehensive export and restore, child profiles and collaborative office editing
remain gaps. See the [product direction](docs/PERSONAL_WORKSPACE.md).
Self-hosting means managing updates, backups and recovery; external providers
receive the data needed for the operations you enable.

## Build on Mu

Services are available through HTTP APIs and MCP, with account permissions
applied to calls. Connect external assistants to `/mcp` using a Services token
restricted to the capabilities they need. Your server's `/tools` page provides
connection instructions and `/api` documents service contracts.

- [Developer guide](https://micro.mu/developers) — API usage and client commands.
- [TypeScript](client/typescript) and [Python](client/python) SDKs — call Mu from your software.
- [Apps SDK](service/apps) — build interfaces hosted within Mu.
- [Agent integration](docs/AGENT-API.md) — embed or communicate with an agent.
- [Architecture](docs/ARCHITECTURE.md) and [MUCP](docs/MUCP.md) — runtime design and protocol.

## Contribute

See [CONTRIBUTING.md](CONTRIBUTING.md) for development and contribution guidance.
Report bugs and discuss changes in [GitHub issues](https://github.com/micro/mu/issues).

## Licence and support

Mu is available under the [GNU AGPL v3](LICENSE), including for commercial use
under its terms. See [commercial licensing and support](COMMERCIAL.md) for
alternative licensing and support options, or [sponsor the project](https://github.com/sponsors/asim).
