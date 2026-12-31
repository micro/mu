# Mu

**Run your own AI workspace.**

Mu powers [Micro](https://micro.mu). [Run it locally](#run-locally) or [install it on your server](docs/INSTALL.md) to host accounts, services, apps and agents.

To try an app, [browse Micro](https://micro.mu/apps). To publish one, use [Studio](https://micro.mu/studio) or [your own coding assistant](#build-on-mu). [Micro XYZ](https://github.com/micro/xyz) contains reusable examples and app definitions.

## Overview

Mu is a personal workspace where AI agents do work for you. Press **@** to open a conversation with Micro, the built-in assistant. Describe what you need in plain language, from a morning briefing to an app for practising maths. You can close the conversation while work continues, check progress in Work and pick up the results in your Inbox or Apps. No programming required.

## Features

- **Chat** — Open Micro from any page and pick up the same conversation later.
- **Home** — Open your favourite apps and catch up on news, briefings and updates in Feed.
- **Inbox** — Read mail, messages and results from your agents in one place.
- **Work** — Track tasks, inspect completed runs and see what needs attention.
- **Studio** — Describe an app, try it and ask for changes. Create agents and schedule workflows for recurring tasks.
- **Apps** — Use what you build, share it with others or install apps from [Micro XYZ](https://github.com/micro/xyz).
- **Services** — Give agents access to tools such as calendar, notes and search. Connect other assistants through MCP.
- **Self-hosting** — Run the server, web workspace and CLI from one Go binary with a local or hosted model.

## Try it

Press **@** and ask Micro to make something useful.

> Make a game for my six-year-old to practise pairs of numbers that add up to ten.
> Show one missing number at a time and let them tap the answer.

Open the game in Apps. In Studio, ask for a version that goes up to 20.
Keep it private or share a link.

## Run locally

```sh
curl -fsSL https://raw.githubusercontent.com/micro/mu/main/install.sh | sh
~/.local/bin/mu --serve --address 127.0.0.1:8080
```

Open [localhost:8080](http://localhost:8080), create an account and choose an
[AI provider](docs/CONFIGURATION.md#ai-provider). You can also use `mu setup`.
Notes, calendar and other core services work without a model.

To use the same assistant from a terminal, run these commands in another shell.
Use `~/.local/bin/mu` if `mu` isn't on your path.

```sh
mu login http://localhost:8080
mu ask "What's on my calendar today?"
mu tools
```

<a id="build-on-micro"></a>

## Build on Mu

Mu is built on [Go Micro](https://go-micro.dev). Use your own editor or coding
assistant to [build, preview and deploy a private app](docs/APP_DISTRIBUTION.md#build-an-app-in-your-editor).

```sh
mu apps init weekly-list
cd weekly-list
mu apps dev
```

Your server's `/api` documents the HTTP APIs. See `/tools` to connect an
assistant to `/mcp` with a scoped Services token.

[Developer guide](https://micro.mu/developers) · [Apps SDK](service/apps) · [TypeScript](client/typescript) · [Python](client/python) · [Agent API](docs/AGENT-API.md) · [Workflows](docs/SPECIALISTS.md) · [MUCP](docs/MUCP.md)

## Project

[Architecture](docs/ARCHITECTURE.md) · [Hosting](docs/HOSTING.md) · [Clients](docs/CHANNELS.md) · [Contributing](CONTRIBUTING.md) · [Issues](https://github.com/micro/mu/issues)

Mu is open source under the [GNU AGPL v3](LICENSE), including for commercial use
under its terms. See [commercial licensing and support](COMMERCIAL.md) or
[sponsor the project](https://github.com/sponsors/asim).
