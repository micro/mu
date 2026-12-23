# Product architecture

This document records the current product ownership model and the incremental
direction for aligning packages, routes and navigation. The directory map below
describes the code today; proposed module declarations and package moves are not
implemented until their acceptance tests pass. See [Architecture and
development](ARCHITECTURE.md) for runtime layers, protocols and detailed UI
constraints.

## Current ownership

| Product concept | Current owner and entry | Boundary |
| --- | --- | --- |
| Home | `home/`, `/home` | Composes personal context, feed, library, shortcuts and recent activity. It is not another inbox, app catalogue or agent roster. |
| Inbox | `inbox/`, `/inbox` | Projects messages and chats. Mail, chat and other source services retain their records; agent conversations remain Agent-owned. |
| Work | UI in `agent/work/`, `/work`; records in `service/tasks/`; execution in `agent/exec/` | These are separate current owners, not a top-level `work/` package. The Work page presents task state and outcomes; it does not replace task storage or agent execution. |
| Agents | `agent/`, `/agents` and `/agent/<name>` | Owns agent definitions, execution and agent conversations, using explicitly permitted services. |
| Apps | `service/apps/`, `/apps` | The existing Apps subsystem owns app records, permissions, sandboxing, catalogue and lifecycle. There is no top-level `apps/` package or second Apps store. |
| Studio | `studio/`, `/studio` | Owns creation and management flows for apps, agents and workflows. It uses the existing Apps owner rather than maintaining an app store. |
| Services | `service/` and the registry page at `/services` | Each service owns its domain contracts and records. `internal/api` composes discovery; it does not become another service owner. |
| Account | `account/`, `/account` | Owns private account and security settings. A profile is the outward-facing identity, not a substitute for account access. |
| Profile | `/@name` is dispatched by `internal/server/serve.go` and rendered by `inbox/person.go`; account profile settings use `/account/profile` | The public URL is established and must remain compatible. The public page's current Inbox implementation is a boundary to move, not evidence that Inbox should own Profile. |
| Admin | `admin/`, `/admin` | Owns instance/operator controls and is available only to authorised administrators. |
| Payments | `x402/` | Owns the machine-payment interface and host. It is not a general consumer navigation destination; consumer money actions belong in their product context. |
| Contracts and clients | `proto/` and `client/` | Own shared contracts and client behavior, not additional runtime product destinations. |

`internal/server/routes.go` currently wires handlers and aliases. The shared
shell in `internal/app/console.go` separately declares primary navigation,
active-route matching, More links and account-menu entries. The six full-console
destinations are Home, Inbox, Agents, Apps, Studio and Services. Desktop shows
all six; mobile shows Home, Inbox, Agents, Apps and More (Studio and Services).
The account menu is Account, Profile, authorised Admin and Logout. These
responsive rules are implemented behavior, not generated from package
declarations.

## Ownership rules

- One product concept has one canonical owner, data source, route family and
  destination. Compose existing records through their owning APIs or projections;
  do not create a shadow store or competing editor.
- Services own reusable capabilities and canonical service records. Apps and
  agents consume permitted service capabilities; neither creates a duplicate
  service for app-specific access.
- Inbox owns its correspondence projection, not mail/chat source records or
  agent execution. Messages and Chats are sibling Inbox views. Contacts and
  Groups remain service destinations; links and recipient pickers do not change
  their ownership.
- Work is the user-facing place for task lifecycle and outcomes. Studio is
  where workflow definitions are created and maintained; Work is where work is
  run, scheduled and followed. Task records, execution receipts and workflow
  definitions keep their current distinct owners until an evidenced migration
  says otherwise.
- Account owns private settings and security. Profile owns outward-facing
  identity and published work. Preserve `/@name` and all existing account URLs
  while moving public-profile implementation out of Inbox.
- Apps remains one subsystem even though its current implementation is
  `service/apps/`. Studio may build and publish through it; Home may link to
  apps; neither is a second Apps owner. Do not introduce a separate Apps service
  or duplicate catalogue, package, permission or lifecycle logic.
- Tabs are views of one destination; filters select a subset; actions create or
  mutate. Moving to another product is a link, never a tab. An active item,
  page heading, path and owning concept must agree.
- Module metadata describes product placement and route/view identity; it is
  not authorization. Authentication, account ownership, service scopes and
  admin checks remain enforced by the existing handlers and dispatch paths.
- Keep public paths, API contracts, permissions and stored data compatible.
  Add aliases or redirects only with tests for the old and canonical journeys.

## Module-driven composition: target, not current behavior

Product packages should eventually declare their user-facing module metadata;
the runtime should compose the shared destination list, tabs, active state,
route/discovery metadata and conditional account-menu entries from the
registered declarations. Adapt the declaration to existing code rather than
adding a parallel navigation framework. A declaration may identify a module's
name, label, canonical path, navigation group, sibling views, route matching
and visibility requirements. It must not grant access or replace handler-owned
authorization.

`internal/server` remains the composition boundary that connects a declared
route to its package handler. `internal/app` renders the shared shell from the
registered metadata. Aliases stay explicit and tested; they must not create
duplicate navigation entries. Until declarations are implemented and covered
by tests, the current central route wiring and shared shell remain authoritative.
Do not move `agent/work/` or `service/apps/` simply to match an illustrative
directory tree.

## Copilot-first execution

Use GitHub issues, pull requests, tests and Actions as the durable record.
Copilot handles scoped implementation, routine tests and maintenance; reserve
founder input for product decisions and consequential trade-offs. Do not create
recurring ChatGPT/Codex development loops. The Go Micro assignment adapter is a
separate follow-up tracked at
[micro/go-micro#5159](https://github.com/micro/go-micro/issues/5159), not a
string substitution in this repository. Preserve optional in-product Codex
provider support and ChatGPT-facing client/MUCP integrations; they are product
interfaces, not development-agent dependencies.

## Dependency-ordered implementation checklist

1. **Pin the route contract before refactoring.** Inventory canonical paths,
   handler owners, authorization and legacy aliases. Add table-driven route
   ownership and compatibility tests. Acceptance: each product route has one
   documented owner; `/@name`, `/work`, `/apps`, `/inbox`, `/chats` and existing
   account paths continue to reach the intended handler; aliases do not add
   competing destinations.
2. **Add package-owned module metadata and compose from it.** First settle the
   current ownership questions below; then add only the metadata needed to
   generate the shared destination list, route/view matching and discovery
   entries. Keep handler registration and authorization in server composition.
   Acceptance: tests prove registered module metadata drives navigation and
   active state, duplicate paths/destinations fail validation, and an empty or
   unauthorized module cannot grant access. No package move is implied.
3. **Align desktop/mobile navigation and local views.** Replace duplicate
   hand-maintained destination/menu lists with the shared composition, retaining
   the established desktop order and mobile More behavior. Acceptance: browser
   tests at desktop and phone widths verify the same destinations, active state
   on detail and legacy paths, Admin visibility, keyboard access, and that
   tabs contain sibling views only.
4. **Separate Account and Profile ownership.** Move the public `/@name` page
   implementation out of Inbox while preserving the address and account
   settings URLs. Acceptance: tests with at least two accounts prove private
   settings, drafts, contact details and conversations never appear publicly;
   published profile data is filtered by stable owner identity; an unpublished
   status alone does not publish a profile.
5. **Lock Inbox and Work/Studio boundaries.** Keep Inbox Messages and Chats as
   sibling views over service-owned correspondence and agent-owned history.
   Keep task storage, execution receipts, workflow definitions and schedules
   with their respective owners; Studio authors workflows, Work presents their
   runs and outcomes. Acceptance: route and lifecycle tests prove no duplicated
   source records or execution path, correct owner isolation, Inbox handoff,
   existing `/chats` compatibility and durable Work outcomes.
6. **Lock Apps and Services ownership.** Preserve `service/apps/` as the sole
   Apps implementation unless a separately reviewed migration proves otherwise;
   Studio, Home and the Services directory link to or compose it without
   duplicate app records or capabilities. Acceptance: catalogue, import,
   permission, ownership, install/update and pinning tests prove one app owner,
   no implicit install/pin, and service calls retain their existing scopes.
7. **Verify the complete journeys before merge.** Run focused Go and browser
   tests for all changed boundaries, then the documented build/test/vet and
   formatting checks as appropriate. Review populated and empty states on phone
   and desktop; require passing CI and review evidence before merging.

The open implementation stream for this documentation is issue
[#2519](https://github.com/micro/mu/issues/2519) and PR
[#2520](https://github.com/micro/mu/pull/2520). No broad package rename or
runtime behavior change is part of this documentation step.
