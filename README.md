# Mu

Mu is an open source AI studio and self-hosted runtime for apps, agents and workflows.

## Overview

Build on your terms. **Home** is your personal workspace for using apps, asking agents and keeping up with your day. **Studio** is the composer for creating and managing what runs in that workspace. Mu hosts apps, agents, workflows and the services they use together. [Micro.mu](https://micro.mu) is the hosted experience, with Micro as the built-in assistant. [XYZ](https://github.com/micro/xyz) is the open catalogue of apps and other installable packages. Start with everyday tools, then compose richer experiences in Studio.

## One ecosystem, not a collection of products

```mermaid
flowchart TB
    accTitle: One ecosystem, not a collection of products
    accDescr: Home is for using apps, agents and workflows; Studio is for creating them. Both share services and platform capabilities in the Mu open source runtime.
    subgraph Experience["Your space"]
        direction LR
        Home["Home<br/>Use and discover"]
        Studio["Studio<br/>Create and publish"]
    end
    subgraph Creations["What you create and use"]
        direction LR
        Apps["Apps"]
        Agents["Agents"]
        Workflows["Workflows"]
    end
    Services["Services<br/>Mail · Calendar · News · Search · Weather · Notifications"]
    Platform["Platform<br/>Identity · App data · Storage · Execution · Permissions"]
    Mu["Mu<br/>Open source runtime"]
    Experience --> Creations --> Services --> Platform --> Mu
```

## What you get

The web interface has five primary destinations, with Kids and Studio also available in the desktop sidebar or mobile account menu.

| Area | What you can do |
| --- | --- |
| Home | Check the news, return to recent activity and see an overview of your day. |
| Apps | Discover, open or install focused web tools for everyday activities. |
| Agents | Talk to Micro or configure your own agents with the services they can use. |
| Inbox | Read mail, including connected Gmail, and follow agent conversations. |
| Services | Use mail, calendar, tasks, docs, files, chat and other capabilities directly. |
| Kids | Discover activities for learning and play. |
| Studio | Build, test and publish apps, create focused agents, explore workflow templates and schedules, and request new apps on the built-in Requests board. |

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
- **Agents** use instructions and permitted service tools to help with requests.
  Micro is the default assistant; you can configure others.
- **Apps** provide focused experiences, such as meal planning, reading practice
  or a focus timer. Create them in Studio or install them from the catalogue.
- **Workflows** describe reusable steps for agents to execute, defined in portable Markdown.
  In Studio, create a private workflow or customize an installed template, then run it
  on demand or on a schedule. Results arrive in Inbox. The initial runner uses supplied
  text and public tools; private workspace context and built-in daily routines remain separate.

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

## Build on Mu

Services are available through HTTP APIs and MCP, with account permissions
applied to calls. Connect external assistants to `/mcp` using a Services token
restricted to the capabilities they need. Your server's `/tools` page provides
connection instructions and `/api` documents service contracts. [M3O](https://m3o.com)
is the dedicated, wallet-facing public tool catalogue on the hosted deployment.
Both hosts use the same runtime; supported metered calls on Micro can also
return an x402 payment challenge.

- [Developer guide](https://micro.mu/developers) — API usage and client commands.
- [TypeScript](client/typescript) and [Python](client/python) SDKs — call Mu from your software.
- [Apps SDK](service/apps) — build interfaces hosted within Mu.
- [Agent integration](docs/AGENT-API.md) — embed or communicate with an agent.
- [Agents and workflows](docs/SPECIALISTS.md) — portable agent and workflow templates.
- [Architecture](docs/ARCHITECTURE.md) and [MUCP](docs/MUCP.md) — runtime design and protocol.

## Contribute

See [CONTRIBUTING.md](CONTRIBUTING.md) for development and contribution guidance.
Report bugs and discuss changes in [GitHub issues](https://github.com/micro/mu/issues).

## Licence and support

Mu is available under the [GNU AGPL v3](LICENSE), including for commercial use
under its terms. See [commercial licensing and support](COMMERCIAL.md) for
alternative licensing and support options, or [sponsor the project](https://github.com/sponsors/asim).
