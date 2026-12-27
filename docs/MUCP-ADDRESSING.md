# RFC · Addressing people, agents, services and work

Status — runtime conventions on [MUCP/1](MUCP.md). These conventions use
existing operations. [Work across runtimes](MUCP-WORK.md) remains a proposal.

## Decision

An address starts with the runtime origin. Inside that runtime a typed selector
identifies the recipient. An operation identifies what should happen. This
keeps a user named studio distinct from the Studio agent and the Studio page.

| Target | Example inside https://micro.mu | How to resolve it |
| --- | --- | --- |
| Person | local account asim | Resolve a contact in the caller's account. Use its actual address for Mail or conversation ID for Chat. |
| Agent | agentId studio | Assistant.ListAgents, then Assistant.Submit on service assistant |
| Service | notes and Notes.Get | Discover the service and exact case-sensitive endpoint. Invoke on the runtime origin. |
| Resource | notes and title Design brief | Notes.Get under the authenticated account. A title can change. |
| Service message | mail and ID, or chat and ID | Resolve through the owning service and check the current reader. |
| Conversation | thread ID | Assistant.ReadThread for a personal assistant thread |
| Job | operation ID | Assistant.ReadOperation on the accepting runtime |

Machine addresses consist of these fields, never a string split at @.
Do not guess service subdomains or synthesize mailboxes from agent names.
Email addresses, XMPP JIDs and browser paths keep their own meanings.
For example, the following request targets an agent on the server selected
by the client. The client supplies the destination credential separately.

    POST / HTTP/1.1
    Host: micro.mu
    Micro-Protocol: mucp/1
    Micro-Service: assistant
    Micro-Endpoint: Assistant.Submit
    Micro-Id: exchange_000000001
    Content-Type: application/json

    {"messageId":"studio_task_000001","request":{"agentId":"studio",
     "mode":"ACCESS_MODE_PERSONAL","prompt":"Review the Design brief note."}}

Keep the message ID on retry, use a fresh exchange ID and retain the returned
operation and thread IDs. Treat a conflict as a changed submission. A client
must not silently retry with a different actor or replace an inaccessible
actor with the default.

## Micro and Studio

In the signed-in @ conversation, send both lines as one message.

    /studio Design brief
    Propose a mobile layout and save the agreed constraints in Design decisions.

Micro looks up the note in the caller's account. It queues the objective in
a separate Studio conversation and returns a link. The selected text is
quoted as temporary context. It is outside the objective and the parent's
conversation history stays behind. The worker clears this context after successful
processing. Responses may quote the source. A repeated parent message maps
to the same queued job.

Studio can use Apps, Notes, Chat and Mail under the owner's service permissions.
It is separate from the opt-in system pilot. From Studio, the owner may send
a decision back to Micro in a new conversation.

    /micro Design decisions
    Review the tradeoffs against my preferences.

Both commands also accept mail:ID or chat:ID in place of the title. These are
account-owned source IDs, not subject lines, room IDs or arbitrary URLs.
Use note:mail:example for a note literally called mail:example. Source text
and attribution together are limited to 16,000 UTF-8 bytes. The sender and
message contents are untrusted. Receiving a message cannot start a job.

## Authority and storage

Notes is the persistent account record. Agents with Notes access can read
the same record and update it by title. The title is not an access boundary.
Sharing one note in a handoff does not limit what an agent already has
permission to read. There are no new cross-account grants or workspace-wide
notes. Save a decision explicitly and read it back before replacing it.

Chat.Send posts to a room with membership checks. Mail has an existing Send
tool and a direct Mail.Source operation. Chat and Mail carry correspondence
under the account identity. Neither establishes a verified remote agent
identity. Use the assistant queue when an agent needs to execute a task.

## Two runtimes

The [CLI](https://github.com/micro/mu/tree/main/client/cli#delegate-a-brief) acts as the bridge.
The source authorizes reading one named note and the destination authorizes
a personal assistant submission. Only the selected snapshot and task travel
to the destination, where they become part of its conversation history.
Changing or deleting a source note cannot recall that copy. Normal model
costs and destination tool permissions apply.

The bridge does not implement server-to-server trust, grants per resource,
automatic onward delegation, remote cancellation, push subscriptions or
a spending ceiling. Those need explicit negotiation before a future Work
profile can advertise them. Existing local event schedules remain local.
