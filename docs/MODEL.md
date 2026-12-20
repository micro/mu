# How the personal space fits together

Micro brings mail, apps and assistants into a space you can run yourself. This
document describes the product's parts; configured agent models belong to
`internal/model`.

## The parts

| Part | Role |
| --- | --- |
| Home | A launcher for apps, recent activity and previews of the day. |
| Inbox | A view of correspondence, notifications and agent conversations. |
| App | A focused interface for an activity, with sandboxed code and explicit service access. |
| Service | A capability and its data, such as mail, events, files or app storage. |
| Agent | Instructions, a configured model and permitted tools for responding to requests. |
| Account and group | Identity, membership and the permissions governing resources. |
| Client | A way to use part of the space through the web, mobile, mail or APIs. |
| Thread | Persistent conversation history, with Inbox projections retaining source references. |

Services form the lower layer. Apps and agents use their capabilities; Home and
Inbox compose views above them. Services do not launch agent reasoning or import
one another. Explicit server composition connects the layers while retaining
ownership and authorization. See [Architecture](ARCHITECTURE.md).

Micro is the built-in assistant. A person can ask it for help, but using an app,
reading mail or opening a service does not inherently require a model call.

## Access and sharing

The full web interface offers the broadest experience. Other clients expose
selected capabilities. HTTP APIs and MCP let software and external assistants
use permitted services; MUCP defines typed client/server communication. Existing
SMTP/IMAP and XMPP handlers support their respective clients.

Publishing an app shares its interface. It does not publish the author's saved
data, credentials or credit balance. Groups provide explicit membership for
supported shared resources. Parent-managed profiles and shared app storage
remain separate work; a profile label is not a security boundary.

## Ownership and cost

Running Micro yourself gives you control of the installation and its stored data.
External models and services still receive data for the operations you enable.
Keep backups and test recovery before relying on the installation.

Metered instances charge for model and paid service operations according to
`quota.json`; local-storage operations are free. See [Configuration](CONFIGURATION.md)
for billing settings and [Micro Pay](PAY.md) for paid agent sessions. App sharing is
not a promise of free provider usage or cash payouts.

## Direction

The next priorities are reliable setup and domain configuration, recovery,
discoverable apps, external assistant access and deliberate household sharing.
The [personal space plan](PERSONAL_WORKSPACE.md) distinguishes these goals from
implemented behavior. Federation, complete mailbox migration and comprehensive
export/restore should not be inferred merely from the use of open protocols.
