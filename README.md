# Mu

A self-hosted personal space for mail, apps and assistants.

## Overview

Your personal space, on a server you control. Run Mu yourself
and access it from your phone, tablet or computer, or try the hosted service at
[micro.mu](https://micro.mu).

Open an app, catch up on your day, return to a conversation or ask **Micro**, the
built-in assistant, for help. Share a public app by link so your family can use it
without signing up. Private conversations and account data stay separate.

- **Apps** are interfaces for learning, creating and everyday tasks. Generate one
  from a description, import your own, or adapt an app from [micro/xyz](https://github.com/micro/xyz).
  Review generated apps before sharing them.
- **Services** supply capabilities such as mail, calendar, search, video and storage.
  Apps and agents use them through permission-checked APIs.
- **Agents** combine instructions and permitted tools. Micro is the general-purpose
  agent; others can serve a particular task.
- **Home and Inbox** bring apps, upcoming events and conversations into one space.

Mu runs as one Go binary, using Go Micro as its underlying framework. The runtime
web interface provides the full experience. Android, desktop and the standalone
web client provide assistant access; APIs, MCP and SDKs connect other software.

## Get started

```sh
curl -fsSL https://raw.githubusercontent.com/micro/mu/main/install.sh | sh
~/.local/bin/mu --serve --address 127.0.0.1:8080
```

Open **http://localhost:8080** to create your account and configure your provider.
See [Install Mu](docs/INSTALL.md), then [hosting and maintenance](docs/HOSTING.md)
and [mail and custom domains](docs/CHANNELS.md) for an internet-facing installation.

## Why a personal space?

A personal domain should not make your mail, files and everyday tools dependent
on one provider's account. Mu aims to bring them together on infrastructure you
control, with access from anywhere and assistants that use the tools you choose.
It is for people who want a personal or family space they can run themselves,
including those using a business workspace primarily for custom-domain email.

Self-hosting is one part of ownership. Backups, export and tested recovery are
also necessary. External model providers and connected services still receive
the data needed for the operations you enable.

## What works today

Mu provides a web interface, accounts, mail with SMTP/IMAP, apps, agents and
service APIs. Custom-domain mail requires operator configuration of DNS, TLS,
sender authentication and delivery; inbound filtering also affects which mail
is accepted. See [mail and messaging](docs/CHANNELS.md) before moving a mailbox.

Apps can be generated, manually authored or imported as JSON packages. Maintained
examples live in [micro/xyz](https://github.com/micro/xyz). Public apps can be
shared without a login; connected services keep their own access requirements.

Mu is not yet a complete Google Workspace replacement. Guided mailbox migration,
a browsable installable app catalogue, comprehensive export/restore workflows,
child profiles and collaborative office editing are not promised here. The
[product direction](docs/PERSONAL_WORKSPACE.md) records the next priorities.

## Build on your space

Connect an external assistant to **`https://YOUR_SERVER/mcp`** with a Services
token restricted to the capabilities it needs. The server's `/tools` page lists
its MCP tools and connection instructions. For app creation, discover
`apps_create`, `apps_read`, `apps_edit`, `apps_build` and `apps_share`:
Create saves supplied HTML, Build generates it, and Share explicitly publishes
an app you own. Read returns source for owned apps so another assistant can edit it.

MCP exposes tools to assistants. HTTP APIs and the
[TypeScript](client/typescript) and [Python](client/python) SDKs let applications
use the same services and permissions. Use the [Apps SDK](service/apps) for
interfaces hosted within Mu. Service calls use `/api/v1/<service>/<method>`;
`/api` on your server documents their contracts.

To talk to Mu's assistant instead of calling services, use `/agent` or
`/agent/NAME`. The focused `/mcp/assistant` endpoint carries assistant and Inbox
operations; it does not expose the service catalogue or app-authoring tools.

## Architecture

The personal space is assembled in layers. Services own capabilities and data,
including mail, events, files and app storage. Apps give people focused ways to
use those capabilities. Agents add reasoning and actions through permitted
service tools; Micro is the default assistant.

Home brings together apps, recent activity and previews of the day. Inbox brings
together correspondence and agent conversations. Accounts and groups determine
who can access each resource. The server composes these interfaces and enforces
their boundaries. Services do not depend on agents, and opening an app or reading
mail does not require an assistant interaction.

The runtime is the software that keeps this space running: its accounts,
storage, services, agents and protocol handlers. Go Micro supplies the underlying
framework; Mu supplies the personal space and its product contracts.

MUCP (Micro Communication Protocol) defines the client/runtime contracts, with
readable JSON over HTTPS. MCP is a separate interface for external assistants to
call tools. See [Architecture](docs/ARCHITECTURE.md), [MUCP](docs/MUCP.md) and the
[proto contracts](proto/README.md) for implementation details.

## Clients

Choose an interface for the part of your space you need. The full web interface
provides Home, Inbox, Apps, Agents and Services. The Android, desktop and standalone
web clients currently focus on assistant interactions and selected views; they do
not yet reproduce every part of the full web interface. Mail clients connect
through IMAP and SMTP. APIs and the CLI support scripts and integrations.

See the [client map](client/README.md) for implementation details.

### API

```bash
curl "$MU_URL/agent" \
  -H "Authorization: Bearer $MU_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"prompt":"What needs my attention?"}'
```

The response includes `text` and `thread`; send the thread identifier
back to continue. Requests and credentials belong in request bodies and headers.
To embed an agent in your app and supply surrounding conversation messages, see
[Agent integration](docs/AGENT-API.md).
The [Mu runtime contracts](docs/MUCP-RUNTIME.md) provide Home, Inbox, agent and service discovery
interfaces, with durable personal requests and typed results. These are Mu's product contracts, separate from the general MUCP transport.
[Service contracts](proto/service) describe individual capabilities; the
[runtime profile](docs/MUCP-RUNTIME.md) identifies which direct MUCP bindings
are implemented. Service HTTP APIs and MCP tools remain separately available.
A separately configured x402 host provides paid service calls.

### CLI

The binary acts as a client. It defaults to the hosted instance; set
`MU_URL` or use `mu login https://your.host` for your own server.

```bash
mu ask "What needs my attention?"
mu inbox list
mu help
```

Use the [TypeScript SDK](client/typescript) or [Python SDK](client/python) to call
Mu from your own applications and agents.

The standalone [Mu CLI](client/cli/README.md) connects to a remote runtime with
`mu-cli login`, `mu-cli ask` and `mu-cli chat`, without installing the server.

### Web

Open **http://localhost:8080** to create your account and choose an AI provider.

The full web experience at `/home` installs as the **Mu PWA**.
The separate [React/TypeScript client](client/web/README.md) runs independently
with `npm run dev` or from the `mu-web.zip` release using `node serve.mjs`.
Mu also serves its production build at `/app/`, reusing your website sign-in.
[Desktop apps](client/desktop/README.md) package this client for Windows, Mac and Linux.

### Mobile

The [Android app](client/android/README.md) provides voice and text interaction
with your agents. It connects to micro.mu by default; choose your own server in Settings.
Use the web client on iPhone and iPad, or install the runtime PWA for the full web experience.
Find available apps on the [downloads page](https://micro.mu/download).

## Commercial

Mu’s runtime and client applications are available under the [GNU AGPL v3](LICENSE),
which permits personal and commercial use, including charging for a hosted service. No commercial licence
is required when you comply with the AGPL.

The AGPL includes source-sharing obligations:

- When distributing Mu or a covered derivative, provide the corresponding source
  to recipients as required by the licence.
- When running a modified version over a network, prominently offer its
  corresponding source to the users interacting with it.

For a proprietary product based on Mu, a written commercial agreement can provide
alternative terms for rights Micro is authorised to license. The
[commercial licence tier](https://github.com/sponsors/micro/sponsorships?tier_id=680807)
is **US$10,000/month**. The separate
[support tier](https://github.com/sponsors/micro/sponsorships?tier_id=248798) is
**US$1,000/month** and grants no additional licensing rights. Payment alone does
not replace a commercial agreement or promise unlimited support.

See [commercial licensing and support](COMMERCIAL.md) for scope and the proposed
future runtime licensing boundary. That proposal is not yet in effect; the AGPL
permissions above continue to apply.

An independently written client connecting through MUCP or the API does not need
a commercial licence merely to connect. The
[protocol contracts and generated types](proto/README.md#licence), and the
[MUCP specification](docs/MUCP.md), are Apache-2.0 licensed so independent clients
and runtimes can reuse them, including in proprietary products. `proto/generate`
remains AGPL. The reusable [TypeScript](client/typescript) and [Python](client/python) SDKs are also Apache-2.0. See [LICENSING.md](LICENSING.md) for the directory-level terms.
This section summarises
the options; the [licence](LICENSE) or your commercial agreement governs use.
