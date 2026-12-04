# Mu

An open runtime for personal assistants.

## Overview

Mu is a personal server for apps, conversations and an assistant. Run it yourself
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
- **Home and Inbox** bring apps, upcoming events and conversations into one workspace.

Mu runs as one Go binary, using Go Micro as its underlying framework. The runtime
web interface provides the full workspace. Android, desktop and the standalone
web client provide assistant access; APIs, MCP and SDKs connect other software.

## Architecture 

```text
      mobile / web / clients
                |
          assistant proto
                |
     MUCP over HTTPS + JSON (*)
                |
         Mu runtime (server)
      +----------------------+
      | Authenticated entry  |
      |          |           |
      | Agent + thread       |
      |          |           |
      | Permitted tools      |
      |          |           |
      | Services             |
      +----------------------+
```

(*) MUCP uses readable JSON over HTTPS at `/`. Proto defines shared Go/Java
message types; binary RPC and generated browser clients are not required.

See [Architecture](docs/ARCHITECTURE.md) for the layers and assistant interaction,
[MUCP](docs/MUCP.md) for the protocol and its specifications, and
[contracts](proto/README.md) for the assistant interface.

## Purpose

Personal computers gave apps and files a home. Cloud services made them accessible
from anywhere, but spread them across separate platforms. Assistants add a way to
work with those tools through conversation.

Mu aims to combine that accessibility with the control of a personal computer:
a system you can host, extend and share selectively. You can use an app directly
or ask an assistant to help. It is a server and workspace, not a replacement for
your device’s operating system.

Self-hosting gives you control of the runtime and its stored data. Model providers
and connected services still receive the data needed for the operations you enable.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/micro/mu/main/install.sh | sh
~/.local/bin/mu --serve --address 127.0.0.1:8080
```

See [Install Mu](docs/INSTALL.md) for the quick start.

Optional [documentation](docs/README.md) covers hosting, configuration, mail and development.

## Clients

Use Mu through the API, CLI, web or mobile apps. See the [client map](client/README.md)
for implementation details.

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
interfaces, with durable personal requests and typed results. Mu is its first
runtime implementation. [Service contracts](proto/service) begin with Contacts;
other services remain available through agent tools.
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
