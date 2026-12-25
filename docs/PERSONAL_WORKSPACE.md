# The personal space

Micro is the self-hostable runtime for your own place on the internet: a personal workspace with the tools you need and an assistant that works for you. The target is personal and family use, including people using a business workspace mainly for custom-domain email. This is a direction, not a claim of Google Workspace feature parity.

Micro hosts the apps, agents, services and conversations. The interface connects them into one personal space. Home is the launcher; Micro is an action and creation interface within it.

See [Mail, administration and app delivery](PERSONAL_SPACE_DELIVERY.md) for the
source audit, proposed boundaries, delivery order and acceptance tests. Connecting
an existing mailbox comes before migration or changing domain mail routing.

## Delivery priorities

1. **Install and connect a domain.** A guided account/domain/TLS/mail setup with DNS checks, delivery tests, understandable errors and existing-mail migration guidance. A working HTTP page alone is not a working mail installation.
2. **Make open clients work.** Keep operator configuration separate from the ordinary user's Account → Clients setup. Prove IMAP/SMTP, XMPP, SSH/SFTP and first-party clients against a real release; show the actual public address, protocol security, scoped credential and disabled state. Add CalDAV and CardDAV over the existing Events and Contacts stores, not new calendars and address books. Evaluate WebDAV over Files after the existing SFTP experience is reliable. Installation must work without AI, with optional guided provider setup.
3. **Keep the personal space recoverable.** Inventory data and external stores, provide consistent backups and usable exports, test restoration on another server, and document upgrades and rollback. The optional maintenance helper is not a full backup or self-management system.
4. **Find, add and create apps.** Build on the current JSON importer and generation flow with a browsable catalogue, dependency information, preview/testing and deliberate sharing. Preserve maintained sources and service permissions.
5. **Bring your assistant.** Make MCP setup, token scopes and common app/mail/file tasks easy to discover. Keep HTTP/SDK parity and distinguish tool access from asking Micro's agent. Verify model selection, private context, action approvals and scheduled work across restarts. Never put an admin credential into a normal app or agent flow.
6. **Share with people.** Build on accounts, invitations and groups; define shared data ownership and child restrictions before presenting a household profile switcher as a security boundary.

Each milestone needs an end-to-end test from a fresh installation, plus failure
and recovery cases. Public copy should describe implemented behavior and link to
setup requirements rather than promise automated operations or full office-suite parity.

Use two benchmarks: [Eigen](https://eigen.is/) for conventional workspace
interoperability (mail, calendar, contacts, open file formats, backup and
restore), and [MindRoom](https://docs.mindroom.chat/) for assistant setup,
local or hosted models, scoped memory, approvals and connectors. Prioritise the
daily personal workspace rather than reproducing every office feature. Test
first-party Android onboarding, account/server switching, Home, Inbox, app
discovery, chat and work recovery on actual devices as well as web at narrow
and wide widths. Android can link to existing web service interfaces; it does
not need a native implementation of every service or its own API.

## Shared shell

The same dock remains on Home, Inbox, Agents, Apps and Services. Apps and services open normally, preserving direct links and browser navigation. A fixed left sidebar on desktop/tablet and an edge-attached bottom bar on phones supply a stable return path without covering content. Account and administrative controls remain in the account menu. The focused /app client has its own small assistant header and chat controls; it does not duplicate the full runtime navigation.

## Home

Date and weather provide context. Home is the continuing @Micro conversation, backed by the account's most recently visited personal Micro web thread. The header's @Micro link returns to this same conversation; it does not open a second panel or iframe. Each new message continues the current thread until the person deliberately starts another chat from Agents. The transcript and composer use the full available Home width on phones and larger screens. Upcoming uses local events and the cached calendar snapshot; Inbox previews incoming conversations; Recent provides return links across apps, services, agents and threads. Apps have individual icons and centred names. The shell never generates content or adds polling to fill a widget. Empty states tell the truth.

## Visual system

Warm canvas, forest green actions, sage selection, white rounded surfaces and restrained shadows. Use shared CSS tokens and components; the game or activity inside an app can retain its own layout. Keep icons compact and touch targets generous. Use whitespace between sections, padding within raised surfaces, and flat nested content. Text actions must not acquire button shadows. Focus states must remain visible.

## What remains to connect

- Pinning apps in the dock should be a single account preference, shared by clients, rather than another local favourites implementation.
- Creating an app should lead into a preview, trying it, correcting it and choosing its sharing settings. Static validation alone is insufficient.
- App-to-assistant context needs an explicit action and scoped payload. Merely opening an app must not send its private state to a model.
- Family spaces need real identities, permissions, age-appropriate tools and deliberate sharing. A profile selector alone is not isolation.
- Services stay discoverable for direct use and developer access; app creation should make them easier to compose.
- The generated tablet illustration is a design reference, not proof that every shown interaction exists.

## Verification

Check Home and populated conversations, app directory/editor/share, service search/results, profile/account and settings at phone, tablet and desktop widths. Verify dock clearance, long titles, empty states, keyboard focus and return navigation. Use actual rendered markup and document any mocked data or external services.
