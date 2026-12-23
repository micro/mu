# Shared app sessions

Design and delivery plan. Only the baseline below is available today. Track implementation in the linked issues in the repository. Keep the product navigation unchanged.

## Baseline and ownership

Reviewed Mu 6e0a7d5 and XYZ b661fca. Follow [architecture](ARCHITECTURE.md) and AGENTS.md.

| Need | Existing implementation | Decision |
| --- | --- | --- |
| Small personal state | service/apps/sandbox.go, XYZ shared/storage.js | Keep mu.store and acknowledged writes for preferences and solo progress. |
| Collections | service/apps/db.go, internal/userdb | Keep mu.db for per-app records. API namespace differs. Public readability and owner writes cannot express private co-editing. |
| Domain records | service/docs, notes, tasks, files | These services retain ownership and enforce their own sharing policy. Never mirror a private document into session state implicitly. |
| Discovery | internal/service/spec.go, service/apps/sdk_service.go, sdk_named.go | Extend registered Specs and the existing permission-filtered bridge. Generated method presence proves neither deployment nor permission. |
| Distribution | service/apps/sharing.go | An app URL opens software. Only an explicit invitation opens shared data. |
| Live changes | internal/event | Reuse durable facts and transient hints internally. service/events handles calendar data and service/stream projects activity. Neither is a private room transport. |
| Communication | service/chat, service/audio | Reuse Chat storage with session-specific access checks. Instance presence does not establish membership. Audio owns recordings. Live calls need separate signalling. |

## Service boundaries

1. **Sessions** owns an app-bound session, participant roles, invitation grants, expiry, removal, closure and short presence leases. Start with signed-in hosts and guests on approved public apps. Bind to a reviewed app revision and stop on withdrawal or incompatible upgrade. A session can outlive a connection. A connection cannot outlive authorization.
2. **State** owns versioned JSON objects for an authorized scope. Start with session objects and a private app scope where needed. Reuse existing persistence and quotas. Keep userdb ownership rules intact. Avoid a second general database until a real query cannot be expressed. Provide snapshot, conditional put and delete with tombstones, bounded changes since a cursor, and explicit reset on expired cursors. No arbitrary SQL or client-selected owner.
3. **Chat** owns session messages. **Calls** owns ephemeral offers, answers and ICE routing for consenting members. Both use the same membership policy. Keep media out of app code. Add no provider dependency to core.
4. **Mu runtime** binds identity, app and grant, hosts the trusted controls and multiplexes updates over one reconnecting connection per active view. Compose services at the server boundary through narrow interfaces. No sideways service imports. Register typed endpoints, grants, quotas and cost metadata. Keep transport and ephemeral connection handling out of the service catalogue.

## Join and permission model

- Host selects Share live and explicitly confirms any initial copy. Start empty by default. Show recipients exactly what is shared. Ordinary Share remains unchanged. Keep solo data separate on exit.
- Issue a high-entropy expiring invitation with a role and use limit. Keep the secret in the URL fragment, clear before loading the app, exchange on explicit Join via the trusted parent, store only a digest, and exclude secrets from logs, analytics and previews. Consume uses atomically. A guest gets a short-lived participant credential independent of account cookies. Never expose it to the frame.
- Viewers read, editors mutate shared objects, hosts manage membership. Chat and voice are separate opt-ins subject to host and family policy. No guest access to host tools, credits, contacts, private data or other sessions. A signed-in visitor in guest mode stays guest-scoped.
- Enforce current membership on reads, writes, replay, subscriptions, chat and signalling. Revoke derived grants on link revocation. Disconnect and clear buffered data on removal or closure. Enforce participant, message, object, bandwidth and retention limits. Provide leave, mute, report and removal. Disable guest communication in child contexts by default.

## SDK contract to implement

Proposed names below are unavailable until shipped. Ordinary service calls keep using mu.service and generated clients. Bind the live context through the trusted sandbox bridge, never through a caller-supplied principal.

- mu.session.current() returns null for solo or a versioned descriptor with role and effective capabilities. The parent supplies Share, Join, Leave, participants, chat and voice. The app chooses the objects and actions that make sense to share.
- mu.state.snapshot() returns objects with individual versions plus a consistent cursor. mu.state.put(key, value, {expectedVersion, requestId}) and del use atomic comparison, durable deduplication scoped to participant and operation, and a monotonic scope cursor. Reject reused IDs with different payloads. Conflicts return current version and require reconciliation.
- mu.session.watch({after}, handler) returns unsubscribe. Replay committed changes after the cursor, then follow without gaps. Deduplicate on cursor, resnapshot on gaps or retention loss. Commit object and change together. Use internal event notifications as wakeups and recover missed notifications from the durable log. Show pending, offline, conflict and revoked states. Never acknowledge before commit.
- mu.session.signal(kind, payload) carries bounded ephemeral hints such as cursors. Derive actors server-side. Coalesce and drop under pressure. Never persist pointer trails or use hints as proof of a move. Render accessible activity from confirmed changes.

## Delivery and proof

1. Ship discovery and a two-browser Shopping List slice first. One object per item, stable IDs, conditional checks and explicit conflict handling. Verify guest joins with zero signups, distinct edits survive, concurrent same-item writes conflict, retries apply once, reload resumes and revocation stops both tabs. Measure invite-to-first-edit time and steps.
2. Extend existing XYZ Whiteboard with one object per completed shape, ephemeral cursors and per-shape undo. Verify simultaneous drawing, dropped packets, late joins and restart. Do not transfer the canvas on every pointer event. Authoritative games need validated server commands. Defer text CRDTs to an actual document integration.
3. Add session Chat in the parent. Then add opt-in two-person WebRTC voice with self-hostable TURN and short-lived credentials. Test relay-only networks, denied microphone, teardown and removal. Peer media can continue independently of signalling, so close tracks in the host UI and use controlled media infrastructure where forced cutoff is required. Defer group media and telephone bridges.

Each release updates service Specs, bridge policy, SDK tests, Studio authoring guidance, and the XYZ builder guide together. Test two accounts plus a guest, cross-app isolation, narrowed grants, desktop and mobile. A feature is ready for catalogue use only after a deployed capability check and an end-to-end test.
