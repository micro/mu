# Micro

> **Agent workflow:** Before changing code, read [docs/AGENT_WORKFLOW.md](docs/AGENT_WORKFLOW.md). It defines the required context-first investigation, shared UX and `app.Module` rules, implementation discipline, verification, and safety boundaries. Copilot also receives repository-wide instructions from `.github/copilot-instructions.md`.

**Mu is a personal AI workspace built on Go Micro.** The open source runtime hosts this space: its apps, agents, services,
accounts and persistent threads. Micro is its general-purpose agent; Android and
the standalone web app are clients. Home is the workspace for using what is created in Studio. Inbox receives correspondence, invitations and mixed chat history; Agents owns execution and agent-specific conversations; Apps is where people use and discover apps; Services are the building blocks accessible through the Services destination. Go Micro provides the agent harness and service framework.

When choosing workspace improvements, test a complete task from a fresh account.
Measure time, steps and failures to create, edit, safely share and resume useful
work across devices. Aim for an order-of-magnitude improvement where possible.
Verify recipient access, isolation and revocation. Distinguish sharing an app
from sharing live state. Keep reusable agent execution in Go Micro.

See docs/ARCHITECTURE.md for ownership and interaction diagrams, and docs/MUCP.md
for the external protocol. Proto defines shared contracts/types; the
client binding is human-readable JSON over HTTPS, not mandatory binary
RPC. Generated Go/Java types and handwritten JSON clients must interoperate.
Android uses generated Java types over `/`; the focused web client in client/web uses JSON for the assistant composition operations
and renders content locally.
The assistant implementation stays in agent/, with
server composition registering the boundary; do not add service/assistant or
allow bottom-layer services to invoke agent execution. Use the existing `thread`
identifier rather than introducing a separate conversation ID.

## What is in the binary

The runtime service contract is `/api/v1/<service>/<method>` and `/mcp`.
Both hosts expose the same service tools; x402 adds payment handling.
`/mcp/assistant` is the focused ChatGPT/plugin carrier for the assistant and Inbox
MUCP contracts. It never exposes raw service tools. The adapter stays under
`internal/mucp`, assembled by `internal/server`, with the same product scopes,
account ownership, credits and durable request deduplication as other clients.
Tokens
restrict permissions, never select a different catalogue.

Product clients use `/agent`, `/agent/<name>`, `/inbox`, `/chats` and `/work` with content
negotiation, not separate API routes. `/developers` documents those requests;
`/api` and `/tools` document the runtime service contract.

| Door | Where | For |
|---|---|---|
| Web app | `/` | a person, signed in |
| Standalone web client | React/TypeScript in `client/web`, also served at `/app/` | independently runnable MUCP client |
| Full web PWA | `/home`, root `manifest.webmanifest`, `mu.js` | complete runtime web experience |
| API | `/api/v1/<service>/<method>` | a program somebody wrote |
| MCP | `/mcp` | somebody else's agent, holding a token |
| CLI | `mu <service> <method>`, `mu ask` | a terminal, a script, a cron job |

And it speaks protocols people already have clients for, served here rather than
proxied: SMTP and submission (`service/mail/smtp.go`, `submission.go`), IMAP
(`service/mail/imap.go`), XMPP (`service/chat/xmpp.go`), SSH
(`service/shell/ssh.go`), HTTP. An address is the smallest interface there is —
no SDK, no OAuth, nothing to adopt — so a person, another agent, a form or a
cron job can all reach the same account.

## Parts of the personal space

**Apps** are focused interfaces people open and share. They use sandboxed code and permitted service capabilities; they need not invoke an agent. Publishing an app does not share the owner's data or credentials. On moderated instances Public is a request for catalogue distribution: a new or edited revision remains an owner preview until Modbot or the operator approves that exact revision. Private and unlisted apps stay out of catalogue review. Built-in and unchanged operator-managed XYZ packages are release-curated. Wallet publications remain unlisted.

**Services** are the building blocks, one directory each, each with
an API surface and a set of tools derived from the same Spec. A dedicated
page is optional: services are capabilities, not a requirement for more screens. Some run a
protocol here — mail, chat, files, shell. Others hold an account with an upstream
provider so the caller does not have to: news, markets, video, weather, places,
maps, web search. Both are legitimate and the test is the same — whether the
caller is spared a signup, not whether we wrote the backend.

**Agents** are defined one way: a name, a prompt, and a scoped set of those
tools. Talk to one interactively on the web, by mail, over XMPP or from the CLI;
or POST JSON to `/agent/<name>` with a product token, where Micro runs the
agent and manages its tools. Built-in agents also run without anybody present: the
digest, the brief, moderation and work.

**Inbox** owns the local view of incoming correspondence, invitations and mixed chat history.
Mail, chat and SMS retain their own service records. Inbox projects committed
service events into `internal/thread`, caching content, previews and source
references alongside local read state. Recording arrivals does not depend on an
agent deciding to answer. Agent conversations are written directly by Agent.

**Home** is the signed-in personal workspace: Overview, Feed, Apps, Kids and Library; date/weather, Ask Micro, recent and pinned shortcuts. Kids is a Home view. Opening an app gives it the canvas.

## Where this goes

Direction, not description — none of this paragraph is a claim about today.

The services become the building blocks for infrastructure, tools and external
services. MCP is how agents reach them. The agents are what turn reach into
intelligence: summarising, contextualising and acting on what is there, rather
than fetching it again each time somebody asks. Home connects apps, correspondence and daily activity. Conversations are one way to request help, with agents using services and showing their results in place. Work tracks delegated goals and outcomes; agent/exec owns execution;
Inbox owns the messages and updates about them. A conversation alone is not
a work item. `/work` retains delegated task details; the assistant starts work
and delivers outcomes back to the conversation.
It composes those records without renaming the tasks or apps services.

**Removing the barrier is the product.** An agent wanting news, mail, search,
weather, markets, places and somewhere to keep records otherwise needs six
providers: six signups, six cards, six tokens to rotate. Micro is one balance and
one protocol. An earlier line said *real tools, not wrappers*, which made "did
we build it" the measure and capped breadth at what one team can operate.
Breadth behind one account is the value.

**Micro is the public product name, including the self-hosted runtime and all clients.** The shared runtime web header uses the compact visible wordmark **Mu**; its accessible name remains Micro home. Use Micro in titles, metadata, app labels, marketing and other product copy. Use Micro for the built-in general-purpose assistant as well. Keep `mu`, `micro/mu`, SDK class names, package IDs, file paths, protocol identifiers, and existing data formats unchanged; they are technical identifiers, not alternative brands. Use Studio in navigation and Micro Studio when referring to it as a standalone product. Conversations show the selected agent’s name and saved description. The full web console follows the product hierarchy in [docs/ARCHITECTURE.md#workspace-information-architecture](docs/ARCHITECTURE.md#workspace-information-architecture). The Micro control in the header opens the conversation drawer. Navigation starts with Home, Inbox, Work and Studio. Agents and Services follow on desktop and appear in More on mobile. Inbox contains Messages and Chats; Contacts and Groups are service destinations, not Inbox tabs; message folders/filters are not peer product destinations. Agents is a searchable directory that opens chats. Keep scheduled updates accessible from Studio workflows and background tasks from recent activity. Workflows belong to Studio. Never use tabs to switch between packages or pages. Mixed chat history belongs to Inbox. The Home Apps tab contains Explore (discoverable public apps), My apps (`/apps?view=mine`, owned records including imported and generated apps) and Kids. Explore and My apps can pin and unpin eligible apps directly using one shared shortcut mutation; keep one flat action menu per listing. Explore and My apps share a New app action. New app opens Studio for everyone. Operators can also access the HTML editor from there. Keep catalogue management in Admin → Apps. The Apps service owns the manual New app editor at `/apps/new` with its existing operator-only authoring permissions, and its package import/catalogue. Studio opens owned app projects with Continue and Publish actions; it retains build history and publishing, uses the Apps service rather than a separate app store, presents owned agents with scoped creation, supports private workflows, installed templates, ordered public-scoped agent steps, on-demand and scheduled runs with Inbox delivery; private account tools remain separate from this runner, and includes the native public Requests board without depending on XYZ or introducing a payment flow. Rich agent editing and publishing retain operator controls. Keep scheduled prompts distinct from reusable multi-step workflows. Navigation has no floating pill container or outer shadow. Reserve space for navigation and device safe areas so it never covers content or chat composers. The focused assistant client keeps its separate compact header.
Only Account, Profile and Logout stay in the account menu. Admin appears for administrators in desktop navigation and mobile More. Keep the styling sparse.

Home has Overview, Feed, Apps, Kids and Library tabs and shows its page title. Apps and Kids are Home views. The Apps tab opens discovery. The Apps card heading opens the canonical service at `/apps`, just as the Upcoming heading opens `/events`. Keep Home tabs on `/home?view=…` and preserve old links. Home shows date/weather, an Ask Micro launcher, Recent and Apps. The header conversation control and Home launcher open the same closable dialog over the current page. Keep the account’s root conversation inside that dialog. Keep the header and navigation available around the chat. On desktop the panel opens on the right. Kids shares public catalogue activities and limits Continue playing to current free Kids tiles from that account’s device history. Home is a launcher: its Apps grid shows account shortcuts with icons and labels. Until the first customisation, show a small curated set of eligible existing operator/XYZ public apps, without installing or copying anything. The first pin or unpin saves the resulting list; respect an intentionally empty list and never repopulate a customised Home. Do not mix in owned or recently used apps. Recent is independent mixed activity, and ordinary links open apps on their own pages. Reach Services from More and Home shortcuts at all widths. Do not restore Inbox/Agents/Scheduled dashboard cards or a permanent chat column. Legacy overview JSON and client contracts remain compatible. Feed composes blog, news, markets, video and additional
service cards, including Images, account-scoped Prayer and at most two native public Social updates. Social owns the public composer and posting tool; the hosted opt-out (self-hosted opt-in) editorial agent may publish one grounded, reviewed update per hour from recent public cache records with a bounded six-hour initial/catch-up window, or skip. Do not enable the external firehose or duplicate breaking headlines. Pins are compact service shortcuts on Overview. Home Library
composes owned notes, documents, apps and files; it is not saved messages or an app build log. All has no duplicate links; each type filter links directly to its owning service and permitted creation action. Do not duplicate editors, wake a workspace for a listing, or advertise its inactive status on the general Library view.
Inbox owns messages. Opening or paging between local messages stays in its reader, including read-only previews of assistant conversations; Open chat explicitly enters the Agent composer. Show one timestamp per mail message, compact sender and expandable address details, with paging separate from the action menu. All, Unread, Saved and Sent filter conversations; Saved
is an explicit per-account bookmark, independent of read state. Notes and files
remain in Library. Scheduled lists link to individual event settings pages. Home’s short brief uses the cached generated world
summary from agent/brief; it does not repeat the full scheduled daily brief. Agent owns the conversation UI and explicit new/resume
controls. Services are directly usable by people as well as callable by agents;
the directory is not admin-only. Each service retains its permissions. Apps are small tools that can be opened or embedded and have a direct dock destination.
Signed-out Home is the same useful public start page on hosted and self-hosted runtimes: Micro and its tagline above shared Home, Feed, Apps, Studio and Kids tabs, an optional bounded tool-free assistant, a compact curated launcher of substantial free operator apps (with useful older apps as fallbacks), public Services shortcuts and public activity. Feed owns the cached News, Blog, Social, Video and Markets previews. No empty weather card: link to the existing location picker only if guest forecasts are allowed; never infer a guest's location or fetch weather on page load. Select recent, topic- and publisher-diverse cached headlines; omit empty optional cards. Keep Signup and Login in the shared header and only local About (/about), Privacy (/privacy) and Status (/status) links in the shared footer. Never link runtime navigation to heymicro.org. The anonymous assistant is enabled by default only on the configured micro.mu origin; set MU_PUBLIC_DEMO=true to enable it on another installation or false to disable it. Enforce the setting on POST as well as rendering; keep the existing tool-free limits. Do not add refresh jobs, loosen account or paid-tool permissions, or generate AI content on GET. The standalone React/TypeScript client lives in `client/web`, defaults to its hosted runtime (micro.mu when independent), keeps server selection in Settings, and renders MUCP JSON locally. Hosted same-origin use reuses the website session with strict CSRF; independent apps use OAuth/PKCE. Micro also serves its production build at `/app/`. It has no PWA manifest: the PWA belongs to the full runtime web experience. Desktop packages in `client/desktop` bundle the same React app with sandboxed Electron, system-browser OAuth, verified loopback callbacks and OS-encrypted token storage. Do not publish macOS consumer downloads without Developer ID signing and notarization. The original Micro PWA retains identity `/` and starts at `/home`. Published single-agent apps use independent manifests and workers scoped to `/agent/NAME/app/`; their customer facade lives in agent/app.go, with customer-owned threads, public tools without account context, and creator-funded usage. Micro Pay receipts are bound to the authenticated customer. See docs/AGENT_APPS.md. Do not restore `/assistant` aliases. The runtime console remains at `/home`; account management and agent creation remain there. Browser speech is optional, explicit and capability-detected; do not promise background wake words. Android download links must only offer the signed release APK, never unsigned or debug builds. Personal assistant usage is paid on metered instances: no new signup or daily grants. Existing balances and paid subscriptions are preserved. Personal brief generation requires a paid plan.
Public Home belongs to `home/` and informational pages to `internal/site/`. Keep page rendering out of `internal/server/`; `/` redirects
signed-in visitors to `/home`. Preserve protocols, API responses, authorisation,
mutations and shared links.

**Extend through stable patterns.** Compose existing service interfaces and
card renderers. Refresh external context in bounded background work and render
cached views instantly. Personal previews stay account-scoped. Only the short Home summary is generated automatically, once per hour for the
instance from public sources. It is read from cache, never generated during page
rendering, and does not send notifications. Other automatic content stays disabled.

## What is true today, and what is not

The line above this file used to open with was "a network for humans, agents and
services", and one word in it is still ahead of the code. Kept here because a
promise that can be false is worth more than a category that cannot.

*Humans and agents* is true: an agent account is a user here like any other,
holds an address, and can be written to. *Services* is true: the registry is
what both reach through. *Network* is true of the code and not yet proved on the
wire — S2S with dialback is built in both directions (`service/chat/xmpp_s2s.go`)
and has never completed a handshake with somebody else's server. Mail federated
all along, because SMTP is SMTP and `service/mail` looks up MX records like
anything else; chat was the protocol that did not. The claim stands when a
message from here lands on a Prosody account and one comes back.

Background work now has a dedicated public surface.
`service/tasks`, `agent/exec` and durable `tasks.started` events run work nobody is
present for; `/work` and the public Work operations expose its state and outcome. Outbound is the same gap from the other
side — mail leaving, an x402 payment to another server — and `X402_SERVERS` is
read by a client no tool exposes. Inbound has three good rungs; outbound has
none.

## Shared groups

The UI calls web conversations Chats; internal conversation/thread identifiers remain unchanged. `/inbox?view=chats` lists personal web chats, direct rooms and accessible group chats. `/chats` and legacy `/agent?view=chats` remain compatible; `/chats/new` creates conversations and filtered agent history stays in Agents; ordinary agent links resume the most recently visited chat. Home links to recent conversations and shows Inbox and Calendar previews. Do not display static Groups or Users directories as Home cards. Groups remain usable through Chats and Services; any future overview activity must represent actual activity. The activity history composes chats, incoming messages and delegated work. Work is folded into its originating conversation rather than listed twice. An activity row opens that conversation, with work details as a fallback for jobs without a conversation. A shared live work projection appears in chats and Inbox; final outputs arrive in the original transcript.

Groups is a service, not a primary navigation destination. Home and Inbox compose personal and shared chats; New chat chooses a person, agent or group context. Agents exposes assistants available through current group membership. Group management is reached from Services, the New chat context picker and the group-name link in chat; Inbox projects invitations and chat history. Contacts is an address book under Services, used by the Inbox recipient picker and linking into its compose editor. The account menu contains account actions only; there is no global personal/group mode switch. The global workspace navigation never changes when a group is opened. Group-specific
navigation stays within the group page. XMPP protocol addresses are not exposed
as everyday group identities. Invitation links use `/join#token` with 128-bit
random URL-safe secrets; legacy invitation URLs remain accepted.

Groups are destinations in the signed-in shell. The group product page is
assembled in `service/groups/page.go` over Groups, Chat, Events, Agent and
Billing. `internal/group` owns membership, invitations, conversation settings and
per-member read/notification preferences. Group room IDs remain opaque; the
existing XMPP group address is the protocol address, not an email alias.

Shared resources and credit ledgers use `group:<id>`, an internal owner that cannot
sign in. Never substitute the creator's account for this owner. Group agents use
only `agent.GroupTools`; membership and schedule permissions are checked again at
tool dispatch. A person must be invited and accept before reading group history.
New members can read earlier messages; removal revokes future reads and sends.
Invitation secrets travel in fragments then POST bodies and are stored hashed.

Group plans reuse PAYG, Starter and Pro with one shared allowance, no per-member
subscription and no signup credits. Billing reserves against a persistent monthly
spending cap. Billing holds the ledger lock across group deletion checks and the
membership commit; funded balances and pending usage block deletion. Account deletion
retires group membership synchronously before removing credentials; cleanup failure
keeps the account accessible. Events retires
schedules whose group owner no longer exists before firing or rescheduling them.
Group briefs are generated once and delivered to the shared chat and
members' mailboxes. Existing encrypted XMPP groups remain assistant-free.

## Generated publication review

Agents are authenticated actors, not privileged background processes. Built-in
public editorial jobs publish via the same service operations as people and MCP
callers under the reserved Micro agent account; account-owned agents use only
their authorised owner's scoped capabilities. Never derive identity from model
arguments or grant blanket administrator access. Blog opinions, Social and
Modbot use the existing Events clock, system schedule identity checks and
agent/exec work receipts. Blog checks hourly at half past UTC, retains its
existing topic rotation and publication caps, and reserves a durable hourly
attempt before model work. Do not add a separate polling loop for it. The
cached world Brief, digest and moderation effects still have distinct paths;
converge incrementally rather than bypassing scope or removing deterministic
review/output validation.

Automatic opinions and world digests must pass structural validation and a separate
source-grounded model review before publication. Reviewer errors, malformed verdicts
and rejection fail closed. Do not strip model protocol from a draft and publish the
remainder. Keep rejected output in private diagnostic storage, outside blog/index.
The blog write boundary independently rejects malformed system-generated articles.
On load, system opinion/digest posts with leaked protocol markup become private;
preserve their original contents and withdraw them from the public index.

## Mail delivery and daily reminders

Unfamiliar senders to personal mailboxes are rejected at SMTP before storage,
unless admitted by the instance whitelist, existing correspondence, a verified
account address or an authenticated personal allow entry. All recipients must
qualify before any delivery. Personal allowed senders live in `service/mail` and apply to one recipient; they only bypass
heuristic filtering when the visible sender is authenticated. SMTP blocks and
shared-assistant ownership checks remain independent. Junk never publishes
`mail.accepted`; releasing it publishes only `mail.received` for Inbox projection.
Inbox exposes Junk and sender settings using the mail service's handlers.

Scheduled morning briefs use `/api/daily/YYYY-MM-DD` for the schedule's local
date. They quote only the daily verse, with a dated `/prayer` link; the
hadith, name and reflection remain available on that same dated page. Never replace
a missing daily reminder with the hourly `/api/latest` response. The morning brief uses Brief, Upcoming, Headlines,
Markets, Blog, Image and Video in that order. Keep weather and the dated verse
in Brief. Do not fetch travel or prayer times. Append available Feed items
after the model call using the owner's visibility and channel preferences. Treat the brief as a finite reading edition: include a substantive Brief overview whenever meaningful current facts are available, with a factual same-edition fallback if the model omits it. Make section headings visibly larger than individual headline titles; link headline titles without resting underlines, give each a separate grounded context paragraph (including on model fallback), and keep the latest blog preview dated with a useful excerpt. Use the same reading hierarchy in the web inbox and email. No invented sources or context.

## The access model

Four layers. They are not different capabilities — it is one catalogue all the
way down. What changes is how much the consumer already knows, and therefore
how much we supply.

| We supply | They supply | Layer | Consumer |
|---|---|---|---|
| state | the exact call | **services** | a program somebody wrote |
| a described menu | the goal and the reasoning | **tools** | somebody else's agent |
| the reasoning too | the goal | **an agent** | a person, or anything that can send a message |
| the occasion too | a policy, once | **initiative** | nobody — it acts |

**A layer is what you reach. A carrier is how you get there, and it is a
detail.** Product JSON and HTML share the owning resource URL; the agent also
answers through the web app, CLI, mail, XMPP and `POST /agent/<name>`. Listing carriers beside layers is what makes the model
read as inconsistent when it is a gradient with an uneven fan-out. Which
protocol carries you is the caller's business, which is the only way "an address
is the smallest interface" means anything.

Product resource handlers serve both people and programs. Every workspace view
or action needs a programmatic equivalent. Keep the query or command in the
owning package and use it from the page and its api.Operation. Register it in
workspaceOperations. Set Workspace only after checking permissions, output
fields, side effects and suitability for personal Micro and MCP. Document
exceptions such as device-local state or an interactive consent step.

Test a representative account through the page and the operation. Check
that the same IDs, filters, order and read positions survive a round trip.
Exercise a second account, a read-only token and a service-scoped token.
Keep the service registry separate. See docs/ARCHITECTURE.md, Workspace operations.

## What may travel in a URL

**A URL may carry what a thing is called. Never what a person said.**

| Where | What belongs there | Examples |
|---|---|---|
| **path** | public nouns | `/chat/finance`, `/@asim`, `/news/…` |
| **query** | view state from a vocabulary we already published | `?page=2`, `?tab=sent`, `?view=grid`, `?id=` |
| **body** | anything typed, and every credential | search terms, agent prompts, tokens |

The query string is *inside* TLS — a middlebox sees the SNI hostname and nothing
else — so this is not about the wire. It is about the four places a URL comes to
rest, two of which we have closed and two of which we cannot:

- our own access log records `r.URL.Path`, not `RequestURI` (`internal/server/serve.go`), so a query never reaches it;
- every page carries `<meta name="referrer" content="no-referrer">`, so nothing leaves in a `Referer`;
- browser history syncs to an account, and pasted links go wherever links go;
- **whatever terminates TLS in front of us logs the full URI.** Caddy and nginx
  both do by default. This is a self-hosted product, so the normal install has
  a reverse proxy in front of it, and every inbox search would land in plaintext
  in `/var/log` on a box whose whole premise is that the data is the owner's. We
  cannot fix that from in here. We can decline to put the words there.

So a search over anything private is `POST /<thing>/search`, not `GET ?q=`. A
search over something public — news, images, the docs — may stay a GET, because
the query discloses nothing the reader did not bring, and a searchable public
page that cannot be linked to is worse.

### A name in the path is not a hole; an id that talks is

Guessable URLs are a feature: `/chat/finance` is how somebody tells somebody
else where to go. The mistake is never that the name is in the URL — it is
letting the URL *be* the authorisation. `service/chat/private.go` is the shape:
the id is public, and `Member` decides.

The separate problem is an id that is itself a disclosure. `dm_asim_henrik`
names two people and says they talk, and no amount of POST helps, because that
id is in the page, in an `href`, and in whatever gets pasted into a bug report.
An id may be derived (cheap, no lookup, both sides compute the same one) or it
may be opaque (says nothing, needs a stored mapping). It cannot be both, and for
anything private, opaque is the one that holds.

`TestNothingPrivateTravelsInAURL` holds this line. Its allowlist is the record
of every surface we decided is public enough to keep a GET.

## Development

```bash
go build ./...          # build
go test ./... -short    # test
go vet ./...            # vet
gofmt -l .              # formatting — CI gates on this and nothing above catches it
```

CI runs `gofmt -l .` and fails on any output. None of build, test or vet look at
formatting, so a change can pass everything run by hand and fail the first thing
CI does.

The main branch is `main`.

## What a service is

**Services are the fundamental building block. Tools are derived from services.
Agents use tools.**

A service answers a question about state: request in, response out,
deterministic given the data, callable by anything. That shape is exactly what
makes a tool derivable from it. An agent takes a goal and decides which
questions to ask — it consumes service tools. It declares no service Spec; the public API may
expose agent operations without turning the agent into a service.

- Every `service.Spec` lives under `service/`. One exception would be one too
  many: the moment a Spec lives elsewhere, "what is a service" stops being
  checkable and starts being something you have to remember.
- Nothing that consumes tools declares a Spec — not `agent/`, not `account/`,
  not `home/` or `admin/`.
- Internal service tools are derived from Specs. Public outcome operations are
  assembled in internal/server from agent, work and inbox, and adapted
  through one HTTP/MCP dispatcher in internal/api. Keep those registries separate.
- Public capability scopes (`api:agent`, `api:work`, `api:inbox`) never grant raw
  service access. Service scopes never grant broader agent execution. Account
  identity comes from the credential, never request arguments.
- One directory per service, named for the service. `internal/service` is the
  runtime that hosts them, not a service.
- Every service is discoverable through the generated Services API/SDK reference.
  Go handlers own their HTML pages and use the shared `internal/app` shell.
  Existing service URLs remain available without requiring primary navigation.
- A service is named for a **domain** (a noun), never an action. Tool names are
  `service_method`, so an action-named service leaves its main method nothing to
  be called but the same word — which is how `search.Search` produced
  `search_search`. Methods returning the current set of something are `List`.

Enforced by `TestEverySpecLivesUnderService`, `TestNothingThatUsesToolsIsAService`,
`TestEveryDirectoryUnderServiceIsAService`, `TestAServicePageIsAtItsOwnName`,
`TestNoMethodRepeatsItsService`.

**A balance is not a service.** How an account pays is the same shelf as
changing your email or rotating a token, so its shared implementation lives in `x402/billing/` with no Spec
and no tools. What a service needs to know about money is `internal/quota`,
which holds prices and deliberately does not know what a balance is.

`service/wallet` *is* a service by the definition above — a key on Base that
answers questions about state. The ledger you top up with a card is the
account's. Those were one word writing one file and destroying each other's
data.

**The agent is not a service**, for the same reason stated backwards: it is the
thing that reads the catalogue. `agent_ask` and `agent_list` were tools; an MCP
client calling `agent_ask` already holds every tool this agent holds.

*(That reasoning is sound for a client that connects directly and weaker for one
that does not — another instance wanting an answer from your agent, with your
memory and your account, is not asking for your tools. Worth revisiting.)*

## Clients, and the record between them

Three ways in — the web page, the CLI, and mail — plus XMPP, and the agent is
the same one behind all of them. What differs is protocol and nothing else, so a
client's whole job is to translate: parse what arrived, hand it over, render
what comes back, name an agent where the address or the command already chose
one (`agent+news@`, a slash command).

**Everything else belongs to `agent.Ask`.** Finding the conversation a message
continues, handing the agent what was already said, running it, writing the turn
down, noticing anything worth remembering. Every client wrote that for itself
once and it drifted five ways — history in a map in memory, lost on restart;
runs unrecorded; memory extracted on the web alone, so an agent remembered what
you typed in a browser and forgot everything you said anywhere else.

**There is one agent loop, and no fallback behind it.** `runNative` in
`agent/native.go` is the whole of it: the model does native tool-calling over
the registered services, and a run that fails returns an error. It used to fall
through to a hand-rolled plan/execute/synthesize pipeline — one model asked for
a JSON array of tool calls, another asked to write prose around the results —
kept as a safety net after go-micro's agent replaced it.

A fallback that behaves differently from the thing it replaces does not make
failure softer, it makes it quieter. That one had its own tool catalogue
maintained by hand, its own system prompts, no conversation history and no
user-defined agent applied; when a run errored the person got an answer from a
different agent and no way to tell. It hurt most where nobody was watching — a
scheduled task whose model call timed out came back composed as the generalist,
from a list of tools that had drifted from the registry.

So: a new door calls `agent.Ask` or `agent.QueryWithOpts`, and when the agent
cannot answer it says so. Three copies of that pipeline existed at the end, one
per door, which is the other half of the argument. `test/destructive_test.go`
holds the safety property that moved with it — the model is handed a filtered
tool list *and* every dispatched call is checked again, both in `native.go`.

Three words that are not the same thing:

- **History** — the messages of one conversation. Per thread, persisted.
- **Memory** — durable facts about an account, across every client. `notes`.
- **Context** — what is assembled for one run out of both, plus live tool data.
  Assembled fresh each time, never stored.

### Conversations and service-owned records

Agent owns persistent conversations; `internal/thread` supplies their storage.
It also holds Inbox's derived correspondence view. Mail, chat and SMS own their
original messages and expose them through service interfaces. Cached copies
carry source references and are updated or invalidated by the Inbox consumer.
The cache is not an alternative source of truth for those services.

Pages read this local view. Never synchronously fetch source records, external
services or models when rendering Inbox or switching conversations. Build and
refresh views in the background; retain usable cached content while doing so.
The same instant-load requirement applies to Home and other product pages.
Start the HTTP listener before restoring stores and registering services. During
restoration, return a fast, retryable loading response; never run mutations on
partially loaded stores or show missing history as an empty account. Publish
readiness only after storage and hooks are initialized. Secondary projections
and reindexing continue in the background after that. Shutdown during loading
must not flush uninitialized stores over saved data.


`internal/event.Commit` persists a service mutation and its factual event in
one recoverable commit. Named consumers checkpoint only after saving their
results. Delivery is at least once; consumers must deduplicate by event or
source identity. Mail, SMS/WhatsApp and chat response consumers live under
`agent/`, read source messages through `service.Call`, and reserve durable
execution receipts before starting Agent. Trust is captured by authenticated
transport entry points and checked again by the consumer. Importing a record or
posting through a tool must not recursively start an agent. Work uses the same
reserve-before-execution rule; neither path blindly repeats model/tool actions
after a crash. Inbox's historical reconciliation runs independently of its live
consumer; source reads and projection writes are serialized to prevent stale
backfill from resurrecting a deleted message. External notification attempts are reserved before sending;
a crash during delivery may require manual review rather than automatic replay.
`Publish` remains the transient broker for existing integrations and hints;
not all older publications have migrated to the durable outbox. Platform-owned timed jobs reuse the persisted Events scheduler and Work receipts; do not restart a relative timer on boot. The optional Social editorial job has one stable Micro-owned hourly schedule and a saved last check, last attempt, last publication and bounded input fingerprints. It scans cached public content since its last check with a short overlap, bounds downtime catch-up, and skips unchanged inputs before model inference. Stream is a bounded display projection, not a reliable queue or audit log. For public moderation use durable publication/report events with resource identity and revision, not Stream or a periodic scan of private workspaces; the scheduler may drain pending review work but must never rescan unchanged items.

Events carry resource identity, version and necessary arrival facts, rather
than becoming a second store of private message bodies. Background consumers
resolve contents via the service API. Home commands still call Agent directly.
`service/recall` provides optional search over conversations; removing recall
does not stop the Agent or Inbox from recording and displaying messages.
Stored conversation history is retained until explicitly deleted; bounded
model context must not silently evict it.

### A thread is not a workflow

`agent.Flow` is a **workflow** record: the steps a task took, the tools it
called, whether it failed. That is *how an answer was produced*.
`internal/thread` is *what was said*.

They were one struct for a while, which is how a workflow record came to stand
in as conversation history — and they have different lifetimes. A workflow
record is debugging and may expire; a message is memory and should not. One
eviction limit governed both, which is why it was wrong for each.

## Native clients

Separately built user clients live in `client/`, beginning with `client/android`.
This source directory is not a new sidebar destination or runtime service.
Clients use MUCP through explicit adapters composed by `internal/server`.
`proto/assistant/v1` covers Home, Inbox, agents and service discovery;
`proto/service/<name>/v1` covers all service schemas; Chat and Groups use generated types directly,
and have MUCP bindings through the service gateway alongside Contacts.
Published service schemas are authoritative; edit proto and regenerate Go types.
Chat, Groups, Notes, Tasks, Bookmarks, Alerts and Notify handlers use generated request/response types directly.
Do not add a second set of Go RPC structs or derive published contracts from Go.
Other service schemas are derived with `go run ./proto/generate`; preserve the field
ledger. A schema declaration does not expose a service or bypass its gateway. Shared binding
code in `internal/mucp` must not import product packages. Discovery grants no
permissions. Product scopes and direct service scopes remain separate.
The runtime owns agent
execution, permissions, credits and conversation history. Native Android uses
browser OAuth with S256 PKCE, not embedded password forms. Protocol servers
remain with their services; the client map is in `client/README.md`.

## Layering

The fixed product packages are `account/`, `admin/`, `home/`, `agent/`,
`inbox/`, `service/` and `x402/`. They evolve deliberately and slowly; do not
add top-level packages or navigation for implementation infrastructure.
`main.go` is the front door; `internal/server` assembles the product.
Internal event delivery and persistence belong under `internal/`.

`internal/model` owns model composition, the shared foundation, prompt building,
provider selection and inference. Agents own execution and service orchestration.
Knowledge and service references in a model never grant permissions; retrieval
and service authorization remain in their existing runtime paths.

`x402/` owns the configured developer host, including its router, browser
account flow and presentation. `x402/billing` owns the shared credit ledger and
payment providers; `x402/payment` owns the wire protocol; `x402/gateway` owns
API payment enforcement. Consumer pages reuse these implementations. Keep host
branches out of consumer handlers and never duplicate payment implementations.

**The product may import `internal/`. `internal/` may never import the
product.** The two exceptions are the programs: `internal/server` and
`internal/cli` assemble everything. Enforced by
`TestInternalNeverImportsTheProduct`. The reusable `x402/payment` protocol
leaf is also available to API documentation and the wallet client; it has no
dependency on the x402 host router or billing store.

The top level is the sidebar, and that is the test for whether something belongs
there — a user can name it and click it. It is why `tool/` is 280 lines sitting
beside packages twenty times its size: small is what a good derivation looks
like, not evidence it belongs in `internal/`. A nav item can be a *view* rather
than a directory; what decides is ownership. `tool/` owns the derivation from
`service.Spec` to `api.Tool`, so it is a directory. Usage owns nothing, so it is
not.

**Services never import each other.** A sideways import makes two services one
unit — read together, changed together, moved together — and the catalogue stops
being a list of independent things. Whatever they share goes in `internal/`,
never in a non-service directory under `service/`, because "one directory per
service" is only checkable while it is true. Enforced by
`TestServicesDoNotImportEachOther`, whose allowlist is empty and should stay
that way.

Both that test and `TestInternalNeverImportsTheProduct` once stopped at the
first directory level — a glob ending at the closing quote — so a package one
level deeper was invisible to the rule about it, for a year. Both walk the
subtree now. **A rule you can get out of by making a subdirectory is not a
rule.**

**An agent may import a service; a service may never import an agent.** This one
has a reason rather than a convention behind it: a service answers a question
about state, an agent decides which question to ask, and a service calling an
agent is asking the model what its own answer should be. Enforced by
`TestNoNewServiceCallsAnAgent`, which asserts zero.

That test reads import paths, and `internal/model` is not one of them — it is
substrate, and a service is entitled to know about the runtime. So the
forbidden act can be performed through a permitted import, and the rule passes.
**The line is whether the model is producing the answer the caller asked for,
or deciding what the answer should be.** Generating an image is the first: the
caller asked for an image, and the model is the implementation the way an HTTP
call to a provider would be. Composing a message in a chat room is the second —
nobody asked for those words, so the service decided both that there should be
a message and what it says. The first is a service using a tool. The second is
a service being an agent, and belongs in one: publish the fact on
`internal/event` and let an agent subscribe, as `service/mail` and `agent/mail`
do.

Counted rather than forbidden, in `test/service_models_test.go`, for the reason
`test/service_hooks_test.go` gives about hooks: a test that failed on all of
them would be deleted within a week, and the tool-shaped ones would be "fixed"
into something worse. The ledger records which are which so the judgement is
not re-derived from each call site, and pins the count so it cannot go up
quietly. Two are debt today — `service/blog` and `service/chat` — tracked in
#1469, and chat in #89 where moving it out also unblocks serving XMPP.

Services publish facts; subscribers own response policy. Mail and chat do not
invoke the agent. Tasks publish `tasks.started` and schedules publish
`events.due`; `agent/exec` reads their current state through service APIs,
executes the requested instruction and delivers the outcome. Schedule invites
and device notifications have their own subscriber in the server composition.

**A function variable is an import the compiler cannot see.** Every rule above
is checked by reading import statements, and every edge they forbid has been
made anyway, as an exported `func` variable a service declares and
`internal/server/hooks.go` fills in at boot. The import is gone; the dependency
is not; the test passes.

So the hooks are counted, classified and pinned by `test/service_hooks_test.go`.
Not forbidden — some are the cheapest honest answer today, and a test failing on
the whole list would be deleted within a week. What is asserted is that the
number does not go up quietly, and that the ledger matches the tree in both
directions. It did not: the doc said four hooks, there were nine, and one of the
four it named had already been deleted. Prefer a plain downward import; when you
cannot have one, add the hook and know it cost something.

**What a service may know is the runtime, not the product.** A service is a
building block and it also runs inside something, so it knows the platform:
`internal/data` to store, `internal/auth` for who is calling, `internal/quota`
for what an operation costs, `internal/event` to say something happened.

What it may not know is a *product requirement* — that agents exist, that there
is a roster, that an inbox has a switcher, that an app's author gets paid. Those
are decisions made above it, and a building block that encodes one stops being
reusable by anything that decides differently. Metering is the useful edge case:
what something costs is a fact a service declares (`Cost` on its Endpoint); who
may afford it is a judgement made at the door.

A service never imports `account/`. `x402/billing/` fills in the half quota cannot
answer, from its own `init`, because quota sits underneath it. Enforced by
`TestNoServiceImportsTheAccount`. This does not touch `service/wallet`, which
holds a key rather than a balance — and a sideways import from it would be
caught like any other.

## Naming what a package exports

**The package is the first word.** `markets.Prices()`, not
`markets.GetMarketPrices()`. The call site is where the name is read and the
import path already said the noun. Never repeat the package: `x402.Enabled()`,
not `x402.X402Enabled()`.

**A question is an adjective, a participle, or a noun phrase describing its
argument. Never a bare verb.** `ai.Configured()`, `quota.Metered()`,
`sms.OptedOut()`, `mail.Reachable()`, `setup.Needed()`; the noun-phrase form
classifies what was passed in — `service.DestructiveTool(name)`,
`api.ToolDispatch(path)`. `Is`/`Has`/`Can` are fine and not required, because an
adjective already reads as a question. What breaks it is a verb, because a verb
is an instruction and the caller is asking rather than telling: `usage.Skip(path)`
looked like a command and was a question, so it is `usage.Skipped`. Third person
is the other way to say a question — `app.SendsJSON(r)`, `app.WantsJSON(r)`.

**An action is a verb**, and says what it changes: `blog.CreatePost`,
`billing.ChargeAppUse`, `mail.SendMessageTo`.

**An HTTP handler ends in `Handler`.** A service's own page is just `Handler`;
anything more specific says which page — `blog.PostHandler`.

**Drop `Get` where the bare noun is free.** `mail.ConfiguredDomain()`,
`auth.OnlineCount()`, `quota.OperationCost(op)`, `data.ByID(id)`.

It stays where **`X` is the type**: `auth.Account` is a struct, so
`auth.Account(id)` would not compile and would read like a conversion. Same for
`news.GetFeed`, `apps.GetApp`. Inventing `AccountByID` to avoid three letters is
a worse name. `Get` alone — `settings.Get("KEY")`, `blob.Get(id)` — is
idiomatic Go and was never the same thing.

A name may still stutter at the end — `quota.CheckQuota`, `agent.CreateAgent`.
Nineteen do, and the fix is the same fix; some are not stutters at all
(`social.TruthSocial` is a proper noun) and each needs looking at. A method on a
type may repeat nothing and say everything: `(*Verified).Settle()` reads off its
receiver, and these rules are about package-level names.

Enforced by `TestExportedNamesDoNotStutter` and `TestAPredicateIsNotAnInstruction`.

## The go-micro relationship

go-micro is the substrate Micro is built on, and it has three roles that must stay
separate.

**One-way dependency.** Micro depends on go-micro. go-micro must never depend on
Micro. It changes when *framework users* need something, never because Micro does. If
Micro needs a capability go-micro lacks, it goes in Micro's own code, or Micro vendors or
forks. A PR to `micro/go-micro` whose justification is "Micro needs this" is the
failure mode.

This is a policy, not an architecture. It is cheap to hold and it targets a
specific failure already lived through: a business built *depending on*
go-micro gave the framework two masters — a library wants stability and
generality, a runtime wants opinionated constraints — and the engineering budget
went on reconciling them instead of shipping either. Micro pins a released version;
forking is permitted and expected.

**Not in the product surface.** A user should never meet the words *go-micro*,
*microservice* or *framework* in the UI, in onboarding, in marketing copy, or in
anything the agent says about itself — including system prompts and the public
status page. If a user-visible string mentions them, that is a bug. The word
*service* is fine; it is ordinary English. What is banned is implementation
vocabulary, not the concept. The README and developer docs are exempt: they are
the funnel, and they are facts. Developer-facing, say it; customer-facing,
don't.

## Pricing

A credit is charged when an operation costs us something to run: a model call,
or a paid third party. Operations that only touch this instance's own storage
are free. `quota.json` at the top of the repo is the one price list — the gate
reads it and every cost table renders from it, and it carries the reasoning for
each price in the note beside it. `main.go` embeds it and calls `quota.Load`, so
the package that answers what something costs does not decide where the answer
comes from. A service says *which* operation it charges (`Cost:
quota.OpWebSearch`); what that costs is an operator's decision, so it is data.

Abuse control is `auth.CheckPostRate`, not the credit charge. Credits price real
cost; rate limits stop bots.

## Conventions

- No external dependencies for crypto — secp256k1, RLP and ECDSA are pure Go in
  `service/wallet/evm.go`
- Settings via `internal/settings/` — env vars first, stored values after
- Background loops are goroutines started in `Load()` or `main.go`
- **An embedded file lives with the package that owns it**, never in a shared
  `embed/` or `assets/` directory: `service/news/feeds.json`,
  `service/flights/airports.json`, `internal/app/html/*`, `quota.json` beside
  `main.go`. Same rule as one directory per service — a central pile separates
  an asset from the only code that reads it, and nothing then says which of the
  two to delete. The `//go:embed` sits in the file that uses the bytes
- Keep `docs/INSTALL.md`, served at `/install`, limited to the minimal local
  setup: install, start, open Micro. Optional hosting, configuration, messaging
  and architecture guides live separately under `/help`, indexed by
  `docs/README.md`. Do not copy service registries or price catalogues into docs;
  `/services`, `/tools`, `quota.json` and layering tests remain authoritative.

## UI composition

The signed-in front door is Home. Ask Micro opens the shared dismissible shell
panel for the account's stable root conversation, while
service pages and small apps remain independently usable. Share navigation,
renderers and controls across the product; keep one stylesheet and one browser
script. Preserve backend APIs, protocols, account isolation, CSRF checks,
payments and stored conversations. Requests and credentials belong in POST
bodies, never URLs. Only opaque conversation IDs may be used to resume a session.
Public pages retain the shared website footer. Signed-in app pages omit it.
Keep mobile content near the top: a title, a compact search row and the content;
group secondary actions separately and collapse infrequent filters.

Personal daily brief schedules and the cached short Home summary remain available.
Shared blog digests and the daily image are enabled. Evening Digest delivers shared
blog content, optionally filtered by topic. Other automatic model content generation
(summaries, tagging, topic suggestions, greetings and arrival triage) remains disabled.
User-requested jobs remain explicit.

Remove obsolete page renderers when separating them from backend handlers.
The command shell has one stylesheet; service results share one renderer.
Backend tests and the browser layout gate must pass before merge. Inspect real
desktop and mobile screenshots of populated/empty command results, login,
signup and footer destinations alongside browser assertions.


### Shared service layout contract

Keep the product and its code Spartan: one clear home for each capability,
shared renderers and layout primitives, and no parallel implementations of the
same flow. Services has its own directory accessible from the desktop navigation and mobile More menu; do not duplicate it
in Admin. Service destinations such as Apps belong in that directory. Prefer removing
obsolete code to adding another abstraction. Preserve authorisation and existing
URLs when consolidating implementations.

Service pages use `/mu.css` and `/mu.js` through the shared shell. Add shared
component rules there; do not introduce a second stylesheet, executable inline
scripts, or page-local spacing fixes. Bind behaviour with data attributes; use
inert JSON for server-provided state.

Use `collection-list` / `collection-item` for linked records, `record-card` for
vertical content, `metadata-row` for secondary labels and timestamps, and
`form-actions` for groups of controls. A `reading-row` is a horizontal media row,
not a wrapper for an article's title, metadata and paragraphs. Wrap separate
metadata values in elements so layout gaps can separate them. Use `search-bar`
and labelled fields for forms; never depend on whitespace between inline links.

The shared app canvas fills the space beside navigation on every page. Do not
add route-specific width fixes or constrain whole app pages to reading width.
Services, agents and app collections use the shared responsive card grid;
messages and tables use rows. Sections share borders, padding and spacing.
Use a generous responsive outer gutter. Align chat turns with their composer,
and article headings and controls with the shared page origin; never center an
isolated inner column while its surrounding controls span the canvas. The empty new-chat welcome and composer use a centered reading-width form;
active chats retain the full canvas. Otherwise only prose
and ordinary forms retain a reading measure; editors and maps use the canvas.
Mixed dashboard previews use two independently flowing columns, not the directory
grid: a long Inbox card must not create empty space beneath its neighbours.
The Mu wordmark link to / (accessible name Micro home) is centered in the shared header on desktop and mobile, with a divider beneath it and the account menu on the right. All grid/flex children must shrink and long content must wrap.
Mobile forms wrap, tables scroll or stack, previews fit their container, and
conversation composers remain reachable. Bound images and give SVG shapes
explicit fills and strokes. Keep optional references in a collapsed disclosure.

When changing a shared primitive, inspect its populated and empty uses across
services at narrow and wide widths, including long titles and action groups.
Record any unavailable browser verification explicitly; a successful build does
not establish that a page renders correctly.

Work UI lives under `work`. The `agent/exec` package executes tasks. The top-level `apps` package owns launcher and conversation handoffs, and `service/apps` owns app records and permissions. Independent task storage remains in `service/tasks`. Existing `/work` URLs and stored data paths remain compatible.

### Service page patterns

Use `app.CollectionControls(search, actions, filters)` for collection headers and
`app.EditorPage(backURL, backLabel, form)` for dedicated create/import/edit pages.
Keep create forms out of collection results and use ordinary links to open them.
Forms use `form record-editor`, visible field labels and a final `form-actions`
row. Short forms keep the shared form width; document/code editors opt into
`document-editor`. Lookup tools use `lookup-form`; results retain the right
visualisation for their content. Do not turn every list, search or form into a
card. Use the shared spacing scale and component gaps instead of adding local
margin utilities. Search bars and prompt composers share one bordered input/action row,
with the submit button inside. Standard buttons and single-line inputs use the
shared compact control tokens on desktop and touch screens. Keep cosmetic styles
in mu.css; use semantic classes and hidden for state, not inline style attributes. Mobile compacts spacing while coarse-pointer controls retain
comfortable touch targets. Home shortcuts sort by their displayed labels.

### Agent URL names

Agent URL names are reserved server-wide in agent/names.go, independently of
display names and owner-scoped mail tags. Keep reservations after deletion.
Resolve the reserved identity before checking the caller's execution permission;
never fall back to another account's agent with the same display name.
Public profiles are opt-in projections of name, description, owner-selected HTTPS
website/booking links and enabled Micro Pay price/duration. Keep the underlying
userdb agent record private, including its prompt, credentials, checkout return
URL, callback URL and notification signing secret.

Use the shared flat visual system throughout the runtime: neutral white canvas, white surfaces, black text and primary actions, subtle grey borders and no decorative shadows or saturated colour tints. Keep colours for meaningful status feedback, artwork and data only. Do not add outlined cards within cards. Use ViewNavigation for sibling tabs (one underline for the current view), compact view filters for subsets, and PageControls for tabs followed by contextual page actions and search. Do not repeat global navigation as local links or put action buttons inside tab rows.

The canonical person address `/@name` projects recent authored public Social updates, Blog posts and discoverable Apps. Public author names link there; the public projection appears only when the account has visible public work. Include the author's explicitly published status on existing public profiles; legacy statuses remain signed-in only until the owner saves in the inline Public status editor. A status alone does not make a profile public. Never expose private drafts/readings, unlisted apps, account photos, unpublished status, presence, mail addresses or conversations to signed-out visitors. Signed-in viewers retain the private relationship and owner actions; publication lists are filtered by stable author ID and preserve public visibility rules.

The personal space direction and outstanding connectivity work are documented in docs/PERSONAL_WORKSPACE.md. Home combines Ask Micro, Upcoming and Inbox previews, Recent and the app launcher. Do not add background generation or polling to populate these surfaces.

Home is a bounded launcher: shared Feed section cards, Apps then Recent in the main column and Upcoming/Inbox stacked independently beside them. On phones these columns stack with Apps first; use four compact columns where width permits without hiding explicit pins. Categories, manual app creation and generation live outside Home; the Apps heading links to discovery.

The Apps catalogue reads a configurable live HTTPS index (XYZ by default), caches metadata and downloads a checksummed JSON package only after explicit installation. Do not bundle selected XYZ apps into Micro or seed them at first boot. Installing reuses Apps creation, ownership and sandbox rules and adds a private record to My apps; it does not pin the app to Home. Refreshing the catalogue must not edit installed apps.

Platform moderation is owned by `agent/modbot` (a registered no-tools
platform identity for policy questions). Public publication references and
reports feed its durable queue; a stable Micro-owned Events/Work schedule
drains it hourly, with at most eight contextual calls per UTC hour. A
boot-only public-reference reconciliation covers the legacy source-save/outbox
handoff. Serve reports and new public submissions before historical backfill;
legacy pending rows have unknown provenance and count as backlog except reports
and apps awaiting approval. Review context: factual reporting, legitimate
quotations and source-code strings are not automatic violations. Never scan private/unlisted content, do not place source text in
the event or review journal, and revalidate owner/revision under the owning
service lock before a reversible hide. Empty queues and unchanged revisions
cost no inference. Unknown or oversized submissions and interrupted/exhausted
reviews remain for a human operator. Modbot never deletes a publication.

**Search** is the signed-in local workspace search service at /search (search_find). It composes the public Archive, private Recall/thread history, owned notes, docs, file metadata, contacts, events, discoverable apps and the service registry. Archive and Recall remain separate services and keep their existing contracts. Search is read-only, does not call AI or send private queries upstream, and never exposes another account’s private records. The browser submits terms in a CSRF-protected POST, not the URL. Web is still the separate external search service; old public GET /search?q= links go to /web. Home links directly to Search even when AI is unconfigured.


**Account boundaries are an authorization invariant, not an agent instruction.** Authenticated account metadata is minted by the entrypoint, never by request arguments or the model. An explicit credential must not fall back to a cookie. Private records, connected credentials, history and previews are scoped to that account. Group, guest, public agent-app and editorial runs must never inherit a human owner's private tools or memory. Every tool dispatch intersects the agent's actual allowed services; an empty grant must never discover all tools. Framework delegation is disabled until it can preserve the same grants and audience. The universal Search service requires a full-account grant; a service-scoped credential/agent uses its existing permitted source tools instead. Source services supply local read-only projections in their Specs; no sideways imports or upstream calls. Public index reads fail closed on missing ownership or publication evidence. Never treat a private result as authorized for publication or delivery to a third party merely because the agent was allowed to read it. New external-delivery features require explicit recipient/action authorization and regression tests covering at least two accounts and narrower grants.

Public publishing uses the owning service’s public projection for sitemap, RSS, canonical metadata and free `blog_search`; the account-scoped Search service is never a public search backend. Author-defined paid content is a future explicit opt-in, separate from x402 tool usage pricing; see docs/PUBLIC_CONTENT.md. Do not expose paid bodies through secondary public surfaces or infer seller payouts from gateway receipts.
