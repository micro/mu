# Architecture and development

Micro provides a personal space on a server you control. Home, Inbox, Work and Studio are
the workspace destinations people use; services hold capabilities and data; agents help with
requests using permitted tools. Micro is the built-in general-purpose assistant,
one part of that space.

For the concise ownership map and dependency-ordered module/navigation plan, see
[Product architecture](PRODUCT_ARCHITECTURE.md).

The runtime hosts these parts together with accounts, groups, storage and protocol
handlers. Go Micro is the underlying framework. The same ownership and permission
checks apply whether a request comes from the website, an app, a mail client or
an external assistant.

## From intent to a verified action

A workspace belongs to a person. Its agents can use tools within the authority
that person granted. Services implement the capabilities behind those tools.
The workspace also owns actions that combine several services, such as reviewing
an Inbox. A chat turn, a button and an API call can request the same action.

| Concept | Responsibility | Example |
|---|---|---|
| Intent | Describe the outcome in the user's words | Mark that read |
| Context | Resolve the subject using the signed-in actor, conversation, selected item and review time | The WhatsApp conversation just reviewed |
| Action | Check access, apply the operation and return the observed state | `inbox_mark_read` returns the item state and remaining count for one conversation |
| Services | Own domain behaviour and data | SMS supplies messages, while Inbox owns the user's read state |

Use the actor from the authenticated request or run. Never accept a model-supplied
account as proof of access. An item ID identifies a subject. Check ownership or
membership again on each action. If a follow-up has several plausible targets,
resolve the ambiguity before mutating anything. A successful tool call can still
leave an item unread when a more recent message has arrived.

### One service action across clients

The DNS service declares Lookup. Its page is `/dns`. The tool is `dns_lookup`
and its RPC is `Dns.Lookup`. REST uses `/api/v1/dns/lookup`, deriving the
path from service and method once. Only the go-micro adapter needs the native
receiver name (`Server.Lookup`). A declared RPC does not grant MUCP access. A normal request such
as “dns lookup example.org” can select the same action inside Micro.
Each built-in service owns a protobuf interface in
`proto/service/<name>/v1`. The compiled descriptors supply the methods and
message types. `service.Spec.Actions()` joins those methods to their Go
policies. Registration rejects missing handlers and missing or extra policies.
The typed entry point is `service.Invoke(ctx, "Dns.Lookup", request)`.
Native adapters preserve existing caller identity, charges and request IDs.
The shared MUCP publication list governs both discovery and dispatch.
`internal/tool` builds tools from them. The assistant narrows available services
using its scope and the current context. Discovery never authorises execution.

| Route family | Purpose |
|---|---|
| `/{service}` | Native service page. Mount only declared names. Headless services have no page. |
| `/services/{service}` | Human-readable reference and signed-in playground |
| `GET /api/v1` | Discover service methods |
| `GET /api/v1/{service}` | Discover one service, its page, tools, inputs and write flags |
| `/api/v1/{service}/{method}` | Run an action subject to authentication, cost, scope and method checks. Writes require POST. |
| `/mcp` | Discover and invoke permitted service tools and workspace operations |
| `/workspace` | Discover and invoke authorised workspace actions with a token |
| `/mucp` | Typed client operations over the protocol |

Use one familiar product name per job. Events owns `/events`, including the
calendar. A service owns the data, permissions and actions. Its native page
should handle the common task directly. Extend that page when the richer
experience belongs to everyone using the service.

An independently installed or generated app runs at `/apps/{slug}`. It can
combine services or provide a specialised view. The Apps service manages
those installations, versions and permissions. Its directory is `/apps`,
and Studio is where people create and edit apps. Keep a single destination
for each first-party product. For example, survey analysis belongs in Forms
once integrated. A private prototype can keep its own stable URL during testing.

Keep page composition in the owning product package. Bind service pages in
`internal/server/service_pages.go`. Preserve specific subresources, protocol
callbacks and webhooks where an external client depends on them. Avoid inventing
a new URL for each phrasing of an intent.

Workspace domains declare `api.Operation` values. The server assembles them in
`workspaceOperations`. Micro and MCP share the parameter schema and execution
checks. General Micro, a scoped agent, a guest and an API token can have different
grants. Adding a service or an operation must never silently expand a grant.

### Inbox as a worked example

The page, Home client, workspace tools and MUCP share the local Inbox selection.
Merge personal threads and accessible shared chats before applying limits. Gmail
is a separately authorised read-only addition to the web page. Held items have
a separate review flow. The web bulk action is explicitly limited to personal
conversations, while an explicit whole-Inbox action includes shared rooms.

When acting on one reviewed row, pass its `updated` timestamp as `through` to
`inbox_mark_read`. A new message after that timestamp remains unread. Without a
timestamp, a direct mark-read command applies through the time of the request.
Verify against the same Inbox view. Do not substitute a mail provider's count.

### Retired routes

Use `/agents/data`, `/bookmarks`, `/bookmarks/search`, `/services/{service}`,
`/account/usage`, `/account/billing` and `/account/convert` in place of the older
agent picker, saved, singular service, usage, billing and wallet conversion paths.
Use `/admin/flagged`, `/admin/spam` and `/admin/log?view=mail` for moderation,
blocklists and mail logs. Device operations use `/notify/{action}`. Installed
service workers can still report delivery to `/push/received`. The obsolete
`/command` handshake has no replacement. Submit a conversation turn to `/agent`.

## Client, protocol and server

For the proposed MuCI, MuCL and MUCP package boundaries, see [Mu as a personal computer](MU.md).

```mermaid
flowchart TD
  Web["Full web and hosted apps"] --> Boundary
  External["External software and assistants"] --> APIs["HTTP APIs and MCP"]
  APIs --> Boundary
  Clients["Android, Web and Desktop"] --> MUCP["MUCP headers + typed JSON"]
  Bridges["Email, WhatsApp and XMPP bridges"] --> Composition
  MUCP --> Boundary["Identity, scopes and request validation"]
  Boundary --> Composition["Home · Inbox · Agents · Services"]
  Composition --> Services
  Composition --> Execution["Agent execution and durable replies"]
  Composition --> Projections["Cached views and owned history"]
  Execution --> Services["Permitted service tools"]
  Services --> Infrastructure["Go Micro · models · storage"]
```

Android and the focused client in `client/web` use the MUCP HTTPS/JSON
binding for Home, Inbox, agents, service discovery and durable replies. The React/TypeScript web client runs independently and connects to a selected
runtime using OAuth/PKCE and explicit tokens. Micro also serves the build at `/app/`,
where it reuses same-origin session cookies with CSRF protection. Desktop installers
bundle the React app with Electron and use system-browser OAuth.
The PWA belongs to the full runtime web experience, not the standalone client.
The server uses go-micro with an in-memory transport internally.
The web console is server-rendered composition, not currently an independent MUCP
client. It provides the full personal space, including apps, mail, overview, direct
service use and account management. These activities do not require a model call.

### Open client protocols

The user's connection experience and the operator's server configuration are
separate. Account → Clients is the single discovery and setup page for external
clients, using the same endpoint information and credential management already
owned by each service. Operator settings describe actual listeners, public
endpoints, TLS and upstream providers. See [Clients and protocols](CHANNELS.md).
Do not imply a protocol works merely because a listener is configured.

IMAP, SMTP submission, experimental JMAP, XMPP, SSH/SFTP, HTTP, MCP and MUCP
are existing doors to the runtime. CalDAV and CardDAV are planned client
protocols over Events and Contacts, not new stores or duplicated product pages.
Stable resource identity, scoped revocable credentials, conditional writes,
sync correctness and two-account isolation must be tested before advertising
them. The account's data and quota remain owned by the corresponding service.
First-party Android, web and desktop clients use the shared MUCP contract;
test client releases against the current runtime instead of building alternate
private APIs to compensate for UI drift.

## Layers and ownership

### Views and service data

Each destination owns its view list and handlers. Use a Go file per view, with helpers as needed. Home declares public and personal links in `home/views.go`. The shared shell renders them. Guest visits to `/studio` redirect to the public preview at `/?view=studio`. The footer links to reference pages, each with one title and introduction. Signed-in visitors continue to `/studio`. Keep authorisation in the handlers, including POST requests.

Keep service operations independent of the pages that compose them. Use the existing service contracts for actions. Share typed data before rendering cards, serialising client responses or generating AI summaries. For example, Events combines scoped calendar records in `events.Agenda`. Home uses cached provider data and reports freshness. Scheduled briefs request their own window. Guest Home uses public records only.

Apps owns the canonical directory and personal collection. Its category picker filters tagged apps. Kids remains a Home view.

| Layer / package | Responsibility |
| --- | --- |
| `client/` and standalone web client | Input, voice capture, playback and safe result rendering |
| `proto/` | Shared interface/type definitions; not runtime implementation |
| `internal/server` | Bootstrap services, bind routes, enforce request boundaries and dispatch protocols. Delegate page rendering to the owning package. |
| `home` | Public and personal Home, Feed, Apps discovery, Kids and Library. Keep public data separate from account data. Home tabs open views (`/?view=apps` or `/home?view=apps`). Card headings link to the canonical service (`/apps`, `/events`) or directory (`/services`). Individual apps stay at `/apps/{slug}`. |
| `internal/app` | Shared shell, navigation rendering and UI components |
| `internal/site` | Public information, installation, downloads and service introductions |
| `service/groups` | Group operations and invitations. The page subpackage composes membership with chat, events and agents. The core must remain usable without agent execution. |
| `agent/` | Assistant operations, agent selection and execution; uses permitted services |
| `service/` | Bottom-layer capabilities and their data; independently callable through authorised interfaces |
| `internal/` | Shared substrate including identity, threads, quota and storage |
| Hosted apps and Apps SDK | Sandboxed interfaces and permission-checked access to services |
| Home / Inbox / Agents / Apps / Work / Studio / Services views | Compose the personal space over those capabilities |

The assistant is the client-facing interface to agents, not an additional service
beneath them. There is no `service/assistant` wrapper calling upward into `agent/`.
A protobuf `service Assistant` is an RPC declaration, not a package-layer rule.
Services do not call each other or launch agent reasoning; they publish facts and
higher-level subscribers decide what work to run. Server composition may reach
both layers; that does not authorise upward dependencies from services.

`proto/assistant/v1` owns the composition contract. `proto/service/<name>/v1` owns the public service contracts. Contacts, Chat,
Groups, Notes and Tasks have direct bindings through the existing gateway. Other
services migrate incrementally, with typed adapters and permission tests. The
existing Specs remain authoritative for current APIs and agent tools.

## Account and service authorization

The account is the data boundary, regardless of entry point. Authentication establishes the account; the request cannot choose an account ID for a private read. The session or explicit bearer credential establishes the maximum grant, and an agent's selected services further narrow it. Scope selection is checked at tool dispatch, not only in the model prompt or catalogue. Empty grants select nothing. External framework delegation is disabled until it can propagate the same identity, grant and destination policy.

The Search service composes source-owned local projections and explicitly public archive records. It requires a full-account grant: a token or specialist restricted to Search cannot use it to read Mail, Contacts or Docs indirectly. A separate group identity owns shared group records; public agent apps and guests have no personal tool identity. Public archives do not infer publication from an empty owner field alone. Legacy blog entries need an explicit public flag.

Reading private data is not permission to distribute it. The desired boundary for every outbound channel is explicit owner authorization of the content and recipient; account-scoped reads alone do not implement a universal outbound confirmation system. Provider connections must be bound to the authenticated owner and never reused for public, shared or unrelated runs.

## Workspace information architecture

Navigation is a projection of the runtime's ownership model, not an independent
taxonomy of features. The full server-rendered console has these destinations:

| Destination | Canonical web entry | Ownership and subordinate views |
| --- | --- | --- |
| Home | `/home` | `home/`: Overview, Feed, Apps, Kids, Library. Compose personal context, recent activity, pinned apps and service shortcuts. |
| Inbox | `/inbox` | `inbox/`: Messages (All, Unread, Saved, Sent, Junk filters), Chats. Projections over existing correspondence and conversation records. |
| Agents | `/agents` | `agent/`: One searchable directory opens conversations at `/agent/<name>`. No task or scheduling tabs. |
| Work | `/work` | `work/` opens Tasks by default. New task assigns to Micro by default, a ready agent or Me. Scheduled owns recurring updates and workflow runs. Find finished runs in History (`/work?view=history`). The Tasks service owns personal and delegated task records. |
| Apps service | `/apps` | All apps and My apps. Home composes discovery, shortcuts, recent apps and Kids. Studio manages projects. |
| Studio | `/studio` | `studio/`: Projects (Apps, Agents, Workflows), Templates, Requests. Generate app, Builds and Publish are actions or subordinate views of Studio's Apps collection. |
| Services | `/services` | Registry-backed discovery in `internal/api/`, sorted alphabetically by display name. Each service owns its own API and optional page. |

The Micro control in the header opens the conversation drawer. Navigation starts with Home, Inbox, Work and Studio. Agents and Services follow on desktop and appear in More on mobile. App links keep Home selected. The avatar menu
is exclusively Account, Profile and Logout. Administrators see Admin in desktop navigation and mobile More.
Public discovery and the focused MUCP client have their own intentionally scoped
navigation. They do not define the hierarchy of the full runtime.

### Ownership rules

- A service owns its capabilities and canonical data. A composition reads,
  links and acts on the same records with their existing permission checks;
  it must not introduce a duplicate store or a second implementation. Compose
  across services through their APIs, record projections or contextual links;
  do not turn a service directory into a tab of an unrelated product view.
- Communication is not execution. Mixed chat history is an Inbox view at
  `/inbox?view=chats`; the existing renderer composes chat and agent threads
  with work status. Contacts and Groups are canonical service pages at
  `/contacts` and `/groups`, under Services, not Inbox tabs. Compose consumes
  the address book in its recipient picker and contacts can open the Inbox
  editor; New chat selects a group through its existing membership service.
  Group invitations and chat history are Inbox activity, not group management.
  The Messages reader stays in Inbox for local mail and conversation previews.
  Its paging retains the collection/filter, and Open chat explicitly hands
  an assistant conversation off to the canonical Agent composer.
  Tabs select views of one page in its owning package. Use ordinary links
  for navigation across pages. Agents owns conversations. Scheduled updates open within Studio Workflows. Keep `/agents?view=scheduled` for old links and API clients.
  Work separates open tasks and builds from completed, failed and canceled runs. The legacy task list opens Work.
  Studio owns workflow management. A workflow is a Markdown instruction document assigned to an assistant.
  A schedule determines when it runs. Show run status alongside its definition and deliver results to Inbox.
  Installed agents use scoped chat directly. They do not require users to create or schedule a workflow.
- Apps owns app records, ownership, presentation and the manual HTML editor,
  using the existing authoring permissions. My apps shows owned records (manual,
  imported or generated); Explore shows discoverable public apps. The package
  catalogue imports a private app into My apps, not a Home shortcut. Studio
  orchestrates AI generation, builds and publishing through the same Apps service.
  Micro can also build or revise an app through a conversation. Kids is a curated
  Apps experience, not a separate identity or app store.
- Home is a launcher and context view, not another Inbox, agent roster,
  calendar or app catalogue. Apps and service shortcuts are references, not copies.
  Uncustomised Home offers a small selection of eligible existing curated public
  apps. The first pin/unpin persists the result, including an empty list, and
  Explore and My apps allow direct changes. Recent is independent of shortcuts.
  Library composes owned notes, documents, apps and files, not build jobs; All
  avoids duplicate actions and each filter links directly to its owning service.
  Listing records does not start an inactive workspace.
- Personal instances direct signed-out visitors to login after first setup.
  Password registration requires an invitation and Google sign-in can only
  resume an existing account. Public Home is an operator choice, independent
  of the incoming Host header and the separately configured x402 site.
  The compact public page shows the cached daily image and current public
  Brief when available, plus the assistant or a login link.
  The full public dashboard remains available with `MU_PUBLIC_HOME=full`:
  Home, Feed, Apps, Studio and Kids tabs above a short introduction for each view. Home shows Micro and its tagline, an optional bounded
  assistant, Recent above Apps, and public activity. Use local browser time for the greeting. Feed owns the public Brief card and its sources. Public information
  services open directly; private resources and paid calls retain their gates.
  The demo is enabled by default on the configured micro.mu origin only.
  `MU_PUBLIC_DEMO=true` explicitly enables it elsewhere; false disables it.
  Service shortcuts on Home link to existing public pages. Weather
  has no guest preview; offer its location picker as a shortcut only when a
  signed-out forecast is allowed. Never guess locations. Social previews at most two
  native updates; publishing goes through Social, and the editorial agent
  reads only public cached content.
- Use a view tab for a sibling view within a product area, a filter for a
  subset of its records, and an action for creation or mutation. Detail pages
  must link back to their parent. No new top-level item without a demonstrated
  user journey that cannot fit an existing area.
- A visible label, route, owning package, page title and active navigation
  state must describe the same concept. Legacy route paths (including /chats and /chats/new), API methods,
  identifiers, permissions, JSON and public links remain compatible. Existing
  `/agent?view=chats`, `/home?view=apps`, `/home?view=library`, `/home?view=kids`, `/work`,
  `/apps/<slug>` and service pages are not data migrations.
- Directory ownership does not require every service to be a global navigation
  item. For example, calendar is a human-friendly label for `service/events`;
  the canonical service page stays `/events`.

### Primary actions and advanced controls

Use the same package for a destination and its subordinate pages. The server wires
routes and aliases. Each service retains its data, authorization checks and API.
Use the shared collection controls, filter picker and action menus in `internal/app`.
Keep an everyday action visible and reveal bulk actions on selection. Place optional
record actions in the record menu. Account owns personal configuration. Admin
owns server controls and diagnostics.

- Inbox reads conversations. Inbox filters include Mail, Assistant, Chat, SMS, WhatsApp and Calendar. The Mail service opens its own reader and composer at `/mail`. Mail
  retains folder, transport, settings and protocol handlers.
- Apps opens and pins items. New app goes to Studio. Continue resolves the
  owner's app conversation through the Apps collection, including for older
  app records. Studio lists projects, with versions and editing on each project.
- Agents opens conversations. Studio uses the existing agent builder and its
  access checks. Work shows execution history and task status. Workflow
  definitions and schedules remain in Studio.

### Shared page presentation

The page heading is followed by the shared `ViewNavigation` tabs, with a
single neutral underline for the active sibling view. Filters have separate
compact controls; creation and mutation are actions, never tabs. Use
`PageControls` for page-level controls, with the primary action in a separate
left-aligned row and search/filter controls below. Do not repeat destinations
already present in the local or global navigation unless the link provides a
contextual return path or a distinct journey. Keep detail actions local to the
record and use the common editor return and form actions.

The shell uses a neutral white canvas, white content surfaces, black text and
primary actions, grey borders and flat controls. Reserve saturated colour for meaningful
status, data visualisations and app content; no decorative page tint or
elevated navigation. Maintain keyboard focus and touch targets.

#### Interaction ownership and UX audit

The current shell and its route wiring remain authoritative while the
[module-driven composition](PRODUCT_ARCHITECTURE.md#module-driven-composition-target-not-current-behavior)
migration is pending: `app.Module` and package declarations do not yet exist.
When introduced, modules declare identity, routes, views and placement; they do
not implement their own shell or grant permissions. Domain packages own their
records, actions and views. `internal/app` owns shared navigation, page controls,
search, list and form presentation; Agent owns the conversation and composer.
Reuse these implementations with explicit context rather than forking them for
Home, Studio or apps. The same applies to dialogs, menus and loading, empty and
error states: extend an existing shared implementation when it fits, rather than
creating a second interaction for the same job.

The current code review found two material gaps:

- Inbox had a separate search renderer without the persistent accessible name
  provided by the shared search bar. Private search remains a CSRF-protected
  POST, with filter-preserving Clear and no search terms in the URL.
- Ask Micro opens Agent's queued composer in a dismissible shell panel. Its
  dedicated account-scoped thread is created on first submission, not selected
  from existing chats. Draft and scroll state are tab-local; a queued response
  survives dismissal and navigation. Checkpoints, automatic cross-thread
  retrieval and linked branches remain outstanding in
  [#2532](https://github.com/micro/mu/issues/2532), as does module migration.

Use the following journey checks when changing shared controls:

| Journey | Canonical path and interaction |
|---|---|
| Home and Ask Micro | The shell resolves the account's stable root conversation in `internal/thread`; the panel submits its existing thread ID through Agent's queued composer. This does not adopt or merge another chat. |
| Inbox and conversations | Inbox lists messages and chats; Agent owns the chat composer. Search is labelled and private; detail actions stay with the record. |
| Apps | Explore or My apps opens an app on its own page; pinning is a separate shortcut action and does not share state. |
| Studio | Create and manage apps, agents and workflows in Studio; use Apps for the resulting app. |
| Work | Follow delegated work and outcomes at `/work`, returning to the originating conversation when available. |
| Services and account | Services exposes capabilities under their own permissions; Account and Profile retain their own settings and identity. |

Reference patterns are principles, not visual templates: Apple's
[alert guidance](https://developer.apple.com/design/human-interface-guidelines/alerts)
reserves confirmations for consequential actions; Gmail's
[archive](https://support.google.com/mail/answer/6576?hl=en) keeps mail
findable without cluttering the inbox; ChatGPT distinguishes
[archiving from irreversible deletion](https://help.openai.com/en/articles/8809935-deleting-and-archiving-chats-in-chatgpt);
Claude places [rename and delete in a conversation menu](https://support.claude.com/en/articles/8230524-delete-or-rename-a-conversation).
Do not assume these products have identical recovery semantics. These references
were reviewed through indexed documentation, not a live comparative interface
audit. A complete fresh-account journey audit and mobile/desktop screenshots
across all destinations remain follow-up work; targeted browser tests do not
establish that every journey is complete.

### Screen review

Count user tasks separately from test states. Inbox filters, selected records,
Studio settings and payments can share a shell while retaining direct links.
Keep one entry for each task. Open conversations in the shared panel, route app
creation through Studio, and keep HTML import as an advanced action. Keep setup
and operator tools out of everyday navigation. Check existing links and back
navigation before retiring a route.

Run the expanded browser matrix with Chromium installed. Set UI_SCREENSHOTS to
a private directory for visual review. The matrix covers both sides of the 700,
760 and 800 pixel breakpoints. Check keyboard open, rotation, close and focus
restoration on a phone separately. Cap expanding chat fields at half the visible
viewport and let the field scroll after that.

    UI_LAYOUT_AUDIT=1 go test ./internal/server -run TestWorkspaceLayoutBrowser -count=1 -timeout=5m

See [Studio projects and distribution](APP_DISTRIBUTION.md) for the boundary
between source control, execution and publishing.

### Website and runtime boundary

`heymicro.org` is the public product website; `micro.mu` is a working
runtime. The guest Home on every runtime is a useful start page, not a second
product landing page. Home and the public launcher reuse view navigation,
launcher tiles, and the same section-card and preview components. Signup and Login belong
in the shared header. Runtime navigation must never link to heymicro.org.
The shared footer contains only About (/about), Privacy (/privacy) and Status (/status).
Keep local pricing, installation, API and client setup information
available on self-hosted instances; do not replace machine-readable interfaces
or account-specific actions with marketing pages.

Account client/token setup and informational/reference pages use the shared
reading-width shell, page stack, and content cards. Page titles and cards
share the same content edge. Do not place a separate public hub shell inside
an informational page, or invent a different footer for a particular public
route.

### Navigation change gate

`internal/app/console.go` owns the shared signed-in shell and active destination
mapping. `internal/app/page_controls.go`, `form.go` and `inbox_controls.go`
own reusable local navigation; `internal/server/routes.go` composes route
handlers. Do not create isolated navigation copies. On any change, review
desktop/mobile visibility, avatar/More menu, primary and local links,
active states on detail/legacy paths, page headings, direct links and
authorisation. Update this table and AGENTS.md together when changing the
product model; test the actual journeys at phone and desktop widths, including
empty/populated states and keyboard dismissal. Keep the architecture and
tests aligned before merging. A label-only change that leaves routing or
ownership inconsistent is not an acceptable navigation refactor.

## Workspace UI

The workspace shell and service pages share [mu.css](../internal/app/html/mu.css).
Start with the components in `internal/app`. A service owns its content and layout.
For embedded apps, see [App UI kit](APPS_UI.md).

| Element | Shared rules |
| --- | --- |
| Layout | Use `.page-col`, `--page-gutter` and `--section-padding`. The spacing scale is 4, 8, 12, 16, 24 and 32px. Mobile pages use a 16px gutter. |
| Text | Use `--reading-size` (16px) for content and fields, `--secondary-size` (14px) for controls and `--meta-size` (13px) for timestamps. |
| Controls | Native fields and buttons inherit the shared defaults. Use `--touch-target` for mobile hit areas. Keep keyboard focus visible. Text fields and compound inputs use a single `--field-focus` border. |
| Messages | Reuse the agent composer. Its outer padding, nested button radius and multiline alignment are defined together. |
| Surfaces | Use `.card`, `.record-card`, `dialog.modal` and `.action-menu`. Raised surfaces share `--card-radius` and `--card-border`. |
| Navigation | Use the shell navigation and `.view-tabs` for views within a destination. |

Check shared changes with `CHROME_PATH=/path/to/chromium go test ./internal/app ./internal/server -run 'TestResponsiveRuntimeNavigation|TestWorkspaceLayoutBrowser|TestConversationSurfacesBrowser' -count=1`. Set `UI_LAYOUT_AUDIT=1` to include breakpoint boundaries.

## One assistant interaction

```text
 Client                 Assistant / agent                  Services
   |                            |                              |
   | list agents, list threads  |                              |
   |--------------------------->|                              |
   | descriptors, thread IDs    |                              |
   |<---------------------------|                              |
   | ask(agent, thread, prompt) |                              |
   |--------------------------->| authenticate / check scope   |
   |                            | resolve agent + history      |
   |                            | reason / choose tools        |
   |                            | permitted capability call    |
   |                            |----------------------------->|
   |                            | tool result                  |
   |                            |<-----------------------------|
   |                            | finish answer, retain turn   |
   | text + content + thread    |                              |
   |<---------------------------|                              |
   | render / speak             |                              |
```

The `/` adapter implements the composition contracts, personal thread reads,
Ask, durable Submit and ReadOperation. Existing execution
already resolves agents, checks permissions, uses tools and retains personal
threads. `thread` is the existing identifier for what the UI calls a conversation;
there is no second conversation-ID namespace. A request ID identifies an exchange,
not the persistent thread. Listing and reading must project authorised personal
assistant threads, not dump mail, other users' records or internal execution logs.

Clients render typed content as data. A video reference is not proof of playback
and does not override provider restrictions. Stopping speech is local and immediate;
cancelling server work is separate, best effort and not yet defined in the draft.

## Cross-cutting guarantees

Authentication establishes account identity at the boundary; caller-supplied IDs
or metadata cannot establish it. Agent instructions and tool permissions are
resolved on the server. Quotas, billing and service authorisation remain enforced
when requests arrive through another client or encoding. Public-question mode is
explicitly restricted and must never silently become a personal request.

`internal/thread` stores conversation history. Inbox projects incoming messages
and notifications; it is not a second execution engine. `agent/exec` owns delegated
execution and `work` its product view; `service/tasks` retains task records.
Agents use the same authorised service capabilities as people and MCP clients.
A built-in public writer acts as Micro; an agent acting for an account has
only that account's granted scope. A schedule is a standing instruction, not
an administrator credential. The reserved Blog opinion, Social and Modbot
schedules share the Events clock and work receipt handling in `agent/exec`;
`agent/schedule` verifies the fixed owner, kind, ID and revision before dispatch.
Their role-specific gathering, validation and effects remain in their agent
packages. Blog checks at half past UTC each hour and skips when no topic is
due; its durable check/attempt prevents backlog or restart-driven extra calls.
Other existing brief/digest and moderation paths are still being converged.

Transport retries do not imply idempotency, and a lost connection does not prove
that an action failed. Clients must not automatically repeat ambiguous mutations.

Self-hosting controls the runtime but does not make external model calls local.
Data boundaries must hold when tools access private sources and when information
is sent to configured model providers. MUCP does not itself promise federation,
end-to-end encryption, offline execution or portability of stored account data.

See [MUCP](MUCP.md) for the contract/transport distinction and implementation status.
Deployment belongs in [Hosting](HOSTING.md); settings in [Configuration](CONFIGURATION.md).

## Build from source

You need Git and Go 1.26 or later:

```sh
git clone https://github.com/micro/mu.git
cd mu
go build -o mu .
./mu --serve --address 127.0.0.1:8080
```

Open <http://localhost:8080> to complete setup.

## Extending a running instance

You can add interfaces, configure assistants or connect other software to your
space. These paths have different deployment and permission requirements.

### Apps hosted by Micro

Apps provide focused interfaces for activities such as learning, shopping lists
or video playlists. Create or generate one through Apps, or import a reviewed
[app package](APP_INSTALLATION.md). The Apps SDK supplies shared UI, storage and
access to supported services. Publishing an app shares its interface, not the
owner's account data or credentials. Service calls retain the visitor's access
requirements. See [App UI](APPS_UI.md) and [family sharing](FAMILY_APPS.md).

### Agents hosted by Micro

Open `/agents` while signed in and create an agent with a name, instructions,
and the services it may use. This is stored configuration: you do not fork,
recompile or restart Micro to create an agent. Micro runs its loop using the instance's
configured model providers. Talk to it from its agent page or use:

```sh
mu ask --agent research "Summarise the latest news"
```

The CLI must be logged into the intended instance. Creating an agent does not
install arbitrary executable code or start a separate operating-system process.

### Programs using Micro

Programs reach the assistant through the MUCP contracts at `/`, or use the
product JSON interfaces at `/agent`, `/inbox` and `/work` documented in
`/developers`. Agent owns execution; clients send prompts and recover responses.
Home and Inbox compose existing records. Chats, groups and contacts remain
services beneath that composition, with their own contracts and permissions.

Create a token at `/account/tokens`, or use OAuth with the scopes advertised by
`/.well-known/oauth-authorization-server`. Assistant capabilities apply across
the token owner's account; they do not isolate an application's conversations
or disable memory. Service scopes do not grant agent execution, and assistant
capabilities do not grant direct service calls.

### Workspace operations

A service owns a capability. A workspace page combines capabilities into a
view a person recognises. For example, Mail can count email while Inbox also
shows local conversations and group rooms. Asking Mail for the Inbox count
loses information.

Keep each workspace query or command in its owning package. The server
assembles these operations in `workspaceOperations`. A reviewed operation
with `Workspace: true` supplies its name, parameters, read/write classification
and handler to three clients.

- A token client can discover permitted operations with `GET /workspace`
  and call one with `POST /workspace` using the same bearer token. For example,
  send `{"name":"inbox_unread","arguments":{}}` with JSON content type.
- MCP clients use `tools/list` and `tools/call` on `/mcp`. Workspace tools
  require an explicit API credential. The dedicated assistant plugin at
  `/mcp/assistant` retains its own typed contract.
- Personal Micro installs the operations as tools on unrestricted interactive
  requests. An open Inbox item can contribute an ID through the current area
  control. The server resolves ownership before mentioning it to the model.
  Turning the control off omits that selection.

The account comes from the authenticated caller. A scoped token needs the
matching `api:<area>` grant plus read or write authority. Service-only tokens
cannot list or invoke workspace operations. Discovery filters never grant
access. Each call checks its own authority. Writes use the account rate limit.
Never add recursive agent execution, work retries or payment approval as
automatic tools.

| Area | Operations | Coverage boundary |
| --- | --- | --- |
| Home | `home_brief`, `home_overview`, `home_activity`, `home_apps`, `home_feed`, `home_library` | Feed returns card configuration and topics. Services supply live content. Recent app use stays on the device. |
| Inbox | `inbox_list`, `inbox_unread`, `inbox_read`, `inbox_mark_read`, `inbox_mark_unread` | Unread includes shared rooms. List, message history and mark-unread address personal threads. |
| Work | `work_brief`, `work_list`, `work_get`, `work_schedules` | Delegated work and scheduled runs. Existing submission and retry routes remain separate. |
| Studio | `studio_apps`, `studio_builds` | Project and build metadata. Editing and publishing stay in the app tools and Studio. |
| Agents | `agent_list` | Execution uses the assistant endpoints. |
| Services | `services_list`, `services_pin` | Directory and Home pins. Calling a service requires its own authorization. |
| Account | `account_profile` | Name, status and timezone. Excludes credentials, billing details and device permissions. |

A request for the latest brief reads the same current world edition as
`/brief`. A request for a morning brief reads the owner's most recent
completed scheduled edition and labels its date. Neither substitutes live
headlines for a missing edition. Personal Micro handles an unambiguous
lookup after access, quota and safety checks, before model preparation.
Questions about an edition use the normal agent loop and the same readers.

For SMS and WhatsApp, compare `message_answer` (the full Ask call) with
`message_submit` (submission to the gateway). The latter excludes carrier
delivery. `direct_read` records a local lookup instead of a model call.
These durations overlap. Do not add the lookup to the total.

The service interface at `/api/v1/<service>/<method>` and direct MUCP
service bindings keep the service permission boundary. A separately configured x402 host retains its
existing payment contract.

### Services running outside Micro

External mDNS discovery is disabled. Micro uses in-process service transport even
when `MU_REGISTRY=mdns` is set, and logs that the setting was refused. The old
network RPC mode accepted unauthenticated account metadata. External services
need authenticated, account-scoped transport before discovery can be restored.

## Contract ownership

`proto/assistant/v1` describes product composition; `proto/service/<name>/v1`
describes individual services. Contracts do not import runtime implementation.
The HTTPS binding (`internal/mucp`) imports no product packages. Explicit server
composition selects supported adapters, rather than exposing every internal RPC.
Contacts, Chat, Groups, Notes, Tasks, Bookmarks, Alerts and Notify are independently callable typed services.
Public contracts are maintained in proto; Go handlers implement generated types.
Other services remain discoverable without claiming direct protocol support.

Durable submission reuses the agent reply queue and existing thread store. Home
and Inbox are projections; they never implement an agent loop. Account identity,
permissions, provider keys and spending policy remain runtime concerns. Clients
render typed results and recover operations; bridges translate their channels into
the same agent layer without making internal HTTP calls.

### Workspace navigation

Sibling tabs keep their owning path. The default view uses the bare path and other tabs use `?view=`. Use `?type=` for project and library filters. Home composes Overview, Feed, Apps, Kids and Library. Home owns discovery. The Apps service owns the directory and individual app URLs. Link to another area as an action instead of nesting its tabs. Keep old URLs working for bookmarks, clients and form submissions.

### On-demand apps and data access

XYZ keeps the catalogue packages and separate Markdown definitions. Regenerate
the reviewed discovery index with `python3 scripts/index-apps.py ../xyz` from
the Mu root. Only managed XYZ installations inherit the indexed phrases.
Ask Micro uses Apps.Search followed by Apps.Embed. Opening a widget does not
complete a conversion or grant it a file. Studio fetches the pinned Expense
Tracker definition only when selected. Reviewing it is free. Generating a
private copy uses the usual build flow. Existing copies retain their source.

Apps.Read accepts `cursor=start` for owner-only HTML pages. Append each HTML
fragment and pass back next_cursor until absent. Restart if the source changes.
Generation, review and validation log elapsed milliseconds by build and attempt.
Build completion includes a typed preview in Inbox. The device notification
includes the app title and opens the saved app.

Banking is a GBP CSV snapshot reader. A validated import creates a private
`Statement-<label>.csv` in Files. Each import stands alone, even for overlapping
dates. Remove a snapshot by deleting its file. A balance is available only
when supplied. Banking.Summary reads the most recently imported private
statement on request and returns only dates, count, currency and gross inflows
and outflows. It is the only Banking operation exposed to sandboxed apps,
with page-scoped consent. No app needs to run in the background. No bank
login, payment initiation, recurring sync or external transfer is implemented.
