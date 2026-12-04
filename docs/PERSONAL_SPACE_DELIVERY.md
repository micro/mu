# Personal space: mail, administration and app delivery

Status: implementation plan, not a list of shipped capabilities. Reviewed against
micro/mu main 42713271d59806f9c1518f4e7b7afd12b8850c30 and micro/xyz main
72d495b40cb72248406bfd0e3b41e8d1a4786151. This is a source review, not a live
installation or end-to-end provider test.

## Outcome

A person can keep their existing mailbox, use Mu to read it and ask for help,
add useful apps, and maintain their installation without becoming a mail-server
operator. Moving the mailbox or changing providers is optional and later.
Personal space is the product; services own data and capabilities, apps provide
interfaces, agents assist, and Home and Inbox compose the experience.

## 1. Connected mail before migration

Current implementation:
- service/mail owns local mail, inbound SMTP, IMAP serving and a durable outbox.
- service/mail/relay.go already supports an instance-wide SMTP relay with
  STARTTLS and optional username/password authentication. It does not connect an
  external mailbox or provide per-account sender routing.
- service/mail/google.go and internal/google/content.go provide read-only Gmail
  search and reading, limited to seven days. They do not import, mark read or send.
- inbox/imapbridge.go exposes Mu correspondence to mail clients; it does not
  fetch another provider's IMAP mailbox.

First build: a connected-mail account with an owner, provider, remote account
identity, credential reference, allowed capabilities, sync state and health.
Keep credentials in a protected server-side store, outside agent prompts.
Keep local Mu addresses and external sending identities distinct.

Start with Gmail read-only Inbox integration using the existing connection.
Preserve the current seven-day boundary unless the user explicitly grants a
broader scope in product settings. Headers first; fetch bodies on demand.
Label remote records and preserve provider IDs. Disconnect must stop access and
offer an explicit choice about retained local copies. Imported messages must not
automatically invoke agents.

Next add sending/drafts with a separate grant and explicit send confirmation.
The outbox must retain the chosen connection and verified sender identity;
never silently switch a queued message to a different account or provider.
An ambiguous provider acknowledgement must not trigger blind resend or failover.

Add a general IMAP connector and SMTP submission adapter next. Keep provider
capabilities explicit: folders, labels, drafts and read-state semantics differ.
Do not imply that every provider supports password-based SMTP or IMAP.
Mailbox provider, domain and outbound relay are separate choices. Changing MX
records is not part of connecting an existing mailbox.

Use incremental cursors, bounded backfill and backoff; provider notifications
where supported, with bounded reconciliation. Never poll once per open browser.
Inbox continues to project committed service records above the mail service.

Acceptance: two accounts cannot see each other's records; reconnect does not
duplicate mail; expiry and revoked consent stop access; no implicit mark-read;
restart preserves cursors; replies retain identity and threading; uncertain sends
are recoverable without silent duplication. Test adapters with fixtures, then
explicitly authorized test mailboxes on two providers.

## 2. Setup and administration without an AI dependency

Current CLI setup selects a model provider. Web setup creates the first admin and
allows the model to be configured later. The optional scripts/maintenance helper
has fixed host actions; it is not automatically installed or called by Mu.

Build a deterministic setup flow shared by CLI and web:
1. Inspect OS support, existing installation, data path, proxy, ports and services.
2. Choose local use or public access; explain which steps need host privileges.
3. Create the owner, configure domain/TLS, connect mail and optionally a model.
4. Produce a versioned plan with prerequisites, exact managed resources and checks.
5. Apply authorized steps with durable progress; validate and report the result.

Start with diagnostics and plans. Add one explicitly supported Linux distribution
before general host automation. Preserve existing proxy configuration and other
sites. Nginx is an adapter, not a requirement of Mu. Never overwrite arbitrary
configuration or expose an unclaimed first-admin setup page publicly.

Host mutations go through a separately installed, root-owned helper exposing
fixed operations and validated inputs. No arbitrary shell, paths or package names.
The runtime must not be able to edit the helper. Docker socket access or a shared
privileged OS identity defeats this boundary and must be reported honestly.

Extend the existing helper rather than adding a second privileged runner. Add
configuration validation, staged writes, previous-version retention and health
checks for supported managed resources. App-data backup/restore is separate from
the helper's current /etc archive. Recovery must remain usable when Mu or the
model provider is down. Package upgrades are not always safely reversible;
require a tested snapshot/restore path instead of promising automatic rollback.

Only then add an admin agent, above the same operations. It explains diagnostics,
asks for missing settings and proposes changes. It cannot bypass authorization
or turn text from logs, mail or websites into administrative instructions.
Separate administrative sessions/tools from ordinary assistant conversations.
Secrets are entered through dedicated forms. Scheduled checks are deterministic;
models are used on request or to explain actionable failures, not for polling.

Acceptance: fresh supported VM, existing Nginx with another site, occupied port,
invalid DNS, expired certificate, unsupported OS, interrupted setup, unavailable
model, failed update and restore on a separate VM. Repeated setup must not
duplicate resources. Verify that a normal account and an ordinary agent cannot
invoke administrative mutations.

## 3. App audit

The maintained XYZ catalogue is weighted toward learning and exploration:
Arabic, phonics, patterns, science, space, facts, stories, world exploration,
weather and quiet activities. Shopping List provides a practical personal list.
Mu also includes Notes and Video Playlists examples. This inventory is source
availability, not a claim that every installation has these apps.

| Need | Existing foundation | Gap and next decision |
| --- | --- | --- |
| Mail and help | Inbox, mail service, Gmail reading, agents | Connect existing accounts; retain Inbox rather than creating a second mail app. |
| My day | Home previews, Events, Tasks | A planner app over existing records, after app consent; distinguish personal reminders from delegated agent work. |
| Capture and remember | Notes example, notes/files capabilities | Notes example uses app-local storage; decide migration and explicit access before promising assistant-visible notes. |
| Household list | Shopping List | Real group-owned records, invitations, concurrent edits and removal; public URL sharing is not collaboration. |
| Documents and attachments | Files and mail services; external Drive reading | A small document/attachment interface with explicit permissions; defer a collaborative office suite. |
| Learning | Existing learning apps and SDK | Durable per-child progress, adult/child separation, scoped assistant access and predictable guest behavior. |
| Media | Video service and playlists | Carry the existing player/history into apps; test logged-out dependencies and cross-device persistence. |
| Find and install | XYZ sources, JSON importer, generation | Browsable catalogue, dependency/permission disclosure, version provenance and safe upgrades. |

The blocking SDK fact is in service/apps/sdk_service.go: account-scoped services
are rejected by sdkServiceAllowed. Logging in alone does not let a hosted app read
mail, files, events or tasks. Keep this default until consent is implemented.

Build grants for app identity/version, account, service and allowed operations.
Enforce them at dispatch, support revocation, and separate read access from
writes and external effects. Updating an app must not silently widen a grant.
Generated or imported code must not inherit all viewer permissions. Any change
to the current destructive-operation prohibition needs its own explicit design.

App-private data remains app-private. Shared lists need explicit group ownership,
membership enforcement and conflict handling, not a public flag on personal
records. Guest storage, signed-in storage and shared storage must be distinguishable
in the UI. Export and backup must include app data as well as source.

An assistant should see app context only through a deliberate action with a
bounded payload or a separately authorized service call. It should not scrape
all app state merely because the app is open.

## Delivery sequence

1. Connected Gmail read-only Inbox experience, with explicit consent and no migration.
2. Setup diagnostics and a reproducible configuration plan; no automatic host mutation.
3. App permission grants and a thin My Day planner using existing services.
4. Explicit external-mail send capability and a second provider adapter.
5. Shared Shopping List backed by group-owned app data; verify with two adults.
6. Recoverable deployment operations, then the admin agent.
7. Child identities/progress and a restricted learning companion.
8. Catalogue/versioned app installation; expand documents only after real usage.

App discovery can improve incrementally alongside these steps. Avoid launching
another large batch of apps before the permission, persistence and sharing paths
are proven.

## End-to-end proof

Use a fresh server and two ordinary adult accounts. Connect a test mailbox,
read a message in Inbox, explicitly turn a commitment into an event, see it in
My Day, and share a shopping list without sharing the mailbox. Restart, reconnect
from another device, revoke a grant, remove a group member, and restore the data
on a second server. Each action needs an observable outcome and failure state.
Add child tests only with a real isolation boundary. Run phone/tablet/desktop
checks and logged-out tests for every shareable app.

This plan does not authorize production host changes, domain changes, mailbox
migration or reading private message bodies during development.
