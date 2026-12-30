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
| Home | `home/`, `/home` | Composes personal context, feed, apps, library, shortcuts and recent activity. It is not another inbox, app catalogue or agent roster. |
| Inbox | `inbox/`, `/inbox` | Projects messages and chats. Mail, chat and other source services retain their records; agent conversations remain Agent-owned. |
| Work | UI in `work/`, `/work`; records in `service/tasks/`; execution in `agent/exec/` | The Work page presents task state and outcomes; it does not replace task storage or agent execution. |
| Agents | `agent/`, `/agents` and `/agent/<name>` | Owns agent definitions, execution and agent conversations, using explicitly permitted services. |
| Home → Apps | `home/apps.go`, `/apps`, `service/apps/` | The existing Apps subsystem owns app records, permissions, sandboxing, catalogue and lifecycle. Home connects these capabilities to project conversations and Studio. |
| Studio | `studio/`, `/studio` | Owns creation and management flows for apps, agents and workflows. It uses the existing Apps owner rather than maintaining an app store. |
| Services | `service/` and the registry page at `/services` | Each service owns its domain contracts and records. `internal/api` composes discovery; it does not become another service owner. |
| Account | `account/`, `/account` | Owns private account and security settings. A profile is the outward-facing identity, not a substitute for account access. |
| Profile | `/@name` is dispatched by `internal/server/serve.go` and rendered by `inbox/person.go`; account profile settings use `/account/profile` | The public URL is established and must remain compatible. The public page's current Inbox implementation is a boundary to move, not evidence that Inbox should own Profile. |
| Admin | `admin/`, `/admin` | Owns instance/operator controls and is available only to authorised administrators. |
| Payments | `x402/` | Owns the machine-payment interface and host. It is not a general consumer navigation destination; consumer money actions belong in their product context. |
| Contracts and clients | `proto/` and `client/` | Own shared contracts and client behavior, not additional runtime product destinations. |

`internal/server/routes.go` currently wires handlers and aliases. The shared
shell in `internal/app/console.go` separately declares primary navigation,
active-route matching, More links and account-menu entries. The Micro control in the header opens the conversation drawer. Navigation starts with Home, Inbox, Work and Studio. Services follows on desktop. Work links to the standalone Agents directory for chat, connections and access management. Agents and Services appear in More on mobile.
The Apps tab in Home retains the public /apps URLs.
Administrators see Admin in desktop navigation and mobile More. The account menu is Account, Profile and Logout. These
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
- My work includes tasks a member assigned or received. Selecting an unencrypted
  group in Work shows that group's tasks and history. The group owns its tasks.
  The assignee or an administrator can record a human result. Background agents
  run with the assigning member's group permissions and the group's tool scope.
  Shared tasks are web-only. Personal API tokens cannot select a group.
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
Declare primary destinations once in `workspaceDestinations`. Both desktop navigation and mobile More use that list. A service can supply records and controls to multiple destinations without importing their packages.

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

## Self-managed engineering: implementation map

This discovery for [#2522](https://github.com/micro/mu/issues/2522) supports
the staged programme [#2521](https://github.com/micro/mu/issues/2521) and
reconciles it with [#2519](https://github.com/micro/mu/issues/2519) and
[#2520](https://github.com/micro/mu/pull/2520). It describes a proposed
control plane, not an implemented autonomous agent.

### Current capabilities and gaps

| Need | Existing owner and evidence | Smallest missing capability |
| --- | --- | --- |
| Durable work and operator view | `service/tasks/run.go` records attempts; `work/public.go` exposes submit, get, list and explicit retry; `work/` presents `/work`. `agent/exec/events.go` reserves execution receipts. | Associate a Work item and attempts with an installation, repository, issue, assignment, PR and evidence; expose engineering state and blockers without a second task store. |
| Agents and execution | `agent/native.go` filters services and enforces scope at dispatch; `agent/exec/` consumes work. | A narrowly authorised engineering action policy and GitHub adapter; ordinary agent tool grants are not authority to change a repository. |
| Apps and Studio | `service/apps/` owns app records, permissions and lifecycle; `studio/workflows.go` authors and runs workflows using `agent/workflows.go`. | Neither Apps nor Studio is a GitHub executor. Reuse Work for engineering runs; do not make a parallel app, workflow engine or catalogue. |
| Scheduling and delivery | `service/events/` owns schedules; `agent/schedule/system.go` validates system schedule identity and occurrence. `internal/event/durable.go` provides recoverable commits and at-least-once consumers. | Authenticate external GitHub arrivals and map delivery IDs to durable, deduplicated facts. Use explicit schedules only for bounded maintenance; do not start a permanent agent loop. |
| Model providers and costs | `internal/model/micro.go`, `providers.go` and `preferred.go` already support AtlasCloud and other providers; `usage.go` and `meter.go` provide usage/metering primitives. `quota.json` and `x402/billing/` govern existing product charges. | Verify provider usage and balance availability; attribute calls and estimates to engineering runs and enforce atomic task/daily budgets, concurrency and a kill switch. Existing product credits and provider telemetry are not these hard limits. |
| GitHub and Copilot | `.github/workflows/cla.yml` and `.github/scripts/cla.py` process PR/comment events for the separate CLA check; `internal/server/download.go` reads public release metadata. | No runtime issue/PR integration, GitHub webhook receiver or Copilot assignment implementation was found. Implement a narrowly scoped adapter and verify GitHub's supported assignment API and installation permissions; an `@copilot` comment is not an assignment. |
| Audit and recovery | Work attempts/steps and execution receipts survive runs; `service/tasks/recovery.go` blocks interrupted work rather than replaying it. `internal/event/durable.go` checkpoints after handling, with possible redelivery. | Correlate external delivery, actor, authorization, intent, attempt, outcome and GitHub evidence in a durable operator-visible action history. Existing receipts are deduplication aids, not a complete engineering audit trail. |

### Minimal Phase 1 flow

```text
GitHub event or authorised operator action
  -> authenticate source, installation/repository and actor; apply opt-in policy
  -> persist minimal event + delivery identity; deduplicate
  -> create/update owned Work item linked to issue
  -> record bounded plan, acceptance criteria and stop conditions
  -> reserve assignment intent -> supported GitHub Copilot assignment
  -> authenticated PR/check/review events -> reconcile GitHub state into Work
  -> operator sees links, status, blockers and evidence; human decides next action
```

GitHub remains authoritative for issues, assignments, PRs, reviews and CI;
Micro owns the correlated work, policy decisions and audit. Track check and
review evidence against the current PR head, not an earlier commit. The
assignment adapter must resolve ambiguous outcomes by reading GitHub before any
retry; an event delivery ID alone cannot make a remote side effect atomic.
When model budgets are unavailable, use an operator-supplied plan rather than
silently starting unbounded paid inference.

### Boundaries, lifecycle and failure handling

- **Admission and tenancy:** An event is untrusted input, not an instruction or
  an authorization grant. Verify the webhook signature over the raw body before
  parsing, enforce size limits, bind installation and repository IDs to an
  explicitly configured owner, and check eligible event types, actor and
  operator-approved policy. A public issue author cannot grant execution.
  Separate each owner's installations, credentials, Work and audit; reject
  unknown, revoked or cross-tenant installations. Explicit operator actions
  require their own authenticated, authorised and CSRF-protected entrypoint.
- **Credentials and external text:** Use installation-scoped, least-privilege
  GitHub credentials held server-side; never pass them to model prompts, app
  sandboxes, issue bodies, URLs or logs. Store webhook secrets separately and
  rotate/revoke them through an operator-controlled path. Treat issue text,
  PR diffs, logs and model output as untrusted data; do not give them authority
  to expand grants, exfiltrate private context or trigger extra actions.
  Sending any private data to GitHub or a model provider needs explicit
  recipient/action authorization, not merely read access.
- **State and retention:** Store identifiers, timestamps, policy decisions,
  state transitions, intent/outcome, bounded error details and links to
  authoritative GitHub evidence; avoid storing raw payloads, secrets, private
  repository contents or full CI logs in the event/audit record. Work retains
  its existing owner-scoped lifecycle. Define retention, deletion and revocation
  handling for the new correlation and audit records before deployment; never
  silently delete GitHub's source records. Preserve enough evidence to resolve
  an uncertain remote action without repeating it.
- **Duplicates, failures and cancellation:** Deduplicate webhook deliveries and
  logical transitions durably, reserve before external actions, and tolerate
  out-of-order events by reconciling current GitHub state. A bad signature,
  missing grant, exhausted budget or disabled switch fails closed. On timeout,
  crash, rate limit, missing PR or inaccessible installation, show blocked or
  uncertain state and require reconciliation; use bounded retries only when
  safe. Cancellation prevents new actions and requests remote cancellation only
  where supported; it must not claim an already dispatched action was undone.
  Existing Work retry explicitly warns that side effects may repeat.
- **Self-modification:** A compromised issue, dependency, generated change or
  CI job could alter the control plane, leak production data or weaken its own
  gates. Copilot runs on GitHub, not in the live Micro process; do not give
  engineering runs production filesystem, customer data or deployment secrets.
  Keep repository writes narrowly scoped and separate from credentials,
  payments, destructive operations, merges, releases and production
  deployment/restarts. Those consequential actions remain human-approved; a PR
  and passing CI alone do not authorize deployment.

### Dependency order and non-goals

1. In [#2523](https://github.com/micro/mu/issues/2523), establish installation
   ownership, authenticated admission, action authorization and durable
   deduplication/audit before enabling assignment. Extend Work and verify the
   supported Copilot assignment flow, then reconcile PR, current-head CI and
   review events. Test two owners, replay, reordered deliveries, revoked
   grants, ambiguous assignment, crash recovery and cancellation end to end.
2. In [#2524](https://github.com/micro/mu/issues/2524), build on the existing
   provider abstraction to add attributable usage and hard budget reservation
   before paid planning or review. Test concurrent exhaustion, absent usage,
   failures and the kill switch; do not infer provider balance from credits.
3. In [#2525](https://github.com/micro/mu/issues/2525), establish explicit
   capability separation and isolated execution before Micro itself runs
   repository code or self-modifies. Bound filesystem, network, CPU, memory
   and time; keep production credentials and other tenants outside the sandbox.

This discovery introduces no automation, new orchestration framework, automatic
merge/release/deployment, unrestricted self-modification, recurring polling
agent, new paid spend or replacement for Copilot. Optional Codex and ChatGPT
product integrations remain unchanged.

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
