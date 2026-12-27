# Mu

**Your personal AI workspace**

Manage your inbox, work with agents and build apps in Studio.

Mu is open source and built on [Go Micro](https://go-micro.dev). One Go binary
includes the server, web workspace and command-line client.

[Try Mu at micro.mu](https://micro.mu) · [Install Mu](docs/INSTALL.md) · [Build on Mu](#build-on-mu)

## Try it

Open [micro.mu](https://micro.mu) to use a running instance of Mu.
Micro is the built-in assistant. You can also use the workspace directly
to read mail, keep notes, manage your calendar or [open a public app](https://micro.mu/apps).

To make something of your own, open **Studio → Apps** and try this prompt with a model configured.

> Make a game for my six-year-old to practise pairs of numbers that add up to ten.
> Show one missing number at a time and let them tap the answer.

Test the game in Studio. Ask for a change, like making the target 20.
Keep it private or share a link. Publishing an app shares its interface.
It doesn't give visitors access to your private data or put everyone in the same live session.

## Run locally

```sh
curl -fsSL https://raw.githubusercontent.com/micro/mu/main/install.sh | sh
~/.local/bin/mu --serve --address 127.0.0.1:8080
```

Open [localhost:8080](http://localhost:8080) and create your first account.
You can use notes, calendar and other core services without a model.
For AI features, choose a provider during setup, in **Admin → Config** or with `mu setup`.
See [AI provider configuration](docs/CONFIGURATION.md#ai-provider) for hosted providers
and local servers such as Ollama, llama.cpp and vLLM.

### Use the terminal

With the server running, open another terminal. If `mu` isn't on your path,
use `~/.local/bin/mu`.

```sh
mu login http://localhost:8080
mu tools
mu ask "What's on my calendar today?"
```

`mu tools` lists the tools available on that instance. `mu ask` sends a request
to its assistant. To use your hosted account instead, run `mu login https://micro.mu`.

See [installation](docs/INSTALL.md), [hosting and maintenance](docs/HOSTING.md)
and [clients and protocols](docs/CHANNELS.md). **Account → Clients** shows connection
details for your instance. [Native clients](https://micro.mu/download) use the same account.
Direct CalDAV and CardDAV sync is planned.

## Build an app in your editor

Run `mu apps init weekly-list`, then `cd weekly-list` and `mu apps dev`.
Edit the HTML with your preferred coding assistant and refresh the preview.
After login, `mu apps deploy --new weekly-list` creates a private app.
[Try the coding assistant example and update the same app](docs/APP_DISTRIBUTION.md#build-an-app-in-your-editor).

## How Mu runs agents

Go Micro provides the agent harness and service framework. Mu supplies the
workspace context and limits tools to those an agent has permission to use.
For example, when you ask about today's appointments, the assistant can query the events service for your account.

- **Services** expose capabilities such as mail, events, files and search through
  the workspace and [APIs](https://micro.mu/services).
- **Agents** handle requests and scheduled prompts. Configure your own in Studio.
- **Workflows** describe repeatable steps in Markdown. Run them on demand or on
  a schedule and read the results in Inbox. The initial runner uses supplied text
  and public tools. Private workspace context and built-in daily routines are separate.
- **Apps** put an interface around a task. Build one in Studio or install one
  from the [XYZ catalogue](https://github.com/micro/xyz).

![Mu workspace and Studio share agents, apps, workflows and services](docs/images/ecosystem.svg)

<details>
<summary>App examples</summary>

![Public apps available on Micro](docs/images/apps.png)

![Reading Practice app](docs/images/reading-practice.png)

Examples from micro.mu. Available apps depend on the installation.
Maintained app packages live in [micro/xyz](https://github.com/micro/xyz).

</details>

<a id="build-on-micro"></a>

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
