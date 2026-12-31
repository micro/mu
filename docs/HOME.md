# Home

Home is the launcher for your personal space at `/home`. It brings apps,
recent activity and a view of the day together. The public `/` page is a useful start page for all installations; signed-in visitors continue to Home.

Home starts with a small collection of existing curated free public apps. The first pin or unpin saves the resulting collection of references on your account, including on another device. Use **Pin** or **Unpin** directly in the Apps tab, All apps or My apps, or inside an app. Unpinning only removes the shortcut, not the app or its data. A customised Home (including an empty one) is never repopulated automatically. Recent is independent. The Apps card heading opens the service at `/apps`. The Apps tab opens discovery at `/?view=apps` for visitors or `/home?view=apps` with personal shortcuts and recent apps when signed in. Kids follows the same Home view pattern. My apps is the collection you own, not your shortcuts.

## Layout

Date and weather provide context. Ask Micro offers an explicit way to request
help. Apps and Recent occupy the main column, with Upcoming and Inbox previews
stacked independently beside them. On phones the columns stack with Apps first. Compact four-column tiles on larger phones keep all shortcuts visible.
Keep previews bounded so they do not push the launcher out of reach or create
empty space beside shorter content.

Overview is the launcher; Feed provides the existing card-based view of updates.
Recent contains labelled rows for apps, services, agents and threads opened on
the device. App categories, installation and creation belong on the Apps page.
Apps open on their own pages.

## Navigation

Home, Inbox, Agents, Apps, Work, Studio and Services share the full web navigation. Use a fixed
left sidebar on desktop/tablet and an edge-attached bottom bar on phones, reserving
space so it cannot cover content. Account and administration live in the account
menu. The focused `/app/` client has separate chat controls.

Inbox holds correspondence and agent conversations. Agents opens assistants. Studio owns workflow schedules. Services remains available for direct use and setup.
Delegated work stays reachable from its conversation and Work history.

## Assistance within the space

Micro is the built-in assistant. Ask Micro opens a dismissible panel across the
signed-in shell, using one stable root conversation per account. The thread
store resolves or creates the root when the panel opens; this performs no model
work. Its identity survives reloads and devices. Existing chats remain separate
and accessible in Inbox; imported history never becomes the root. The panel
uses the existing queued composer, and its thread ID is passed as ordinary
conversation context. Draft and scroll position are kept in the current browser
tab; queued replies continue after dismissal or navigation. Expand the panel
for more room. Apps and service pages remain independently useful: opening one
never sends its contents to a model.

The transcript is durable, but rolling checkpoints, automatic cross-thread
retrieval and linked conversation branches remain future work.

Use shared cards, lists, forms and navigation. Render cached previews; do not add
provider calls or polling to fill Home. Preserve account boundaries, direct links
and honest empty states.

See [the personal space direction](PERSONAL_WORKSPACE.md) for priorities and
[architecture](ARCHITECTURE.md) for package ownership.

Find new apps through **Apps → App catalogue**. The catalogue reads the XYZ index; browsing does not install anything. An administrator can install an app, which appears in My apps and starts private; pin it separately to show it on Home. New catalogue entries do not require a Micro update.

## Public start page

Use the same Home, Feed, Apps, Studio and Kids tabs and card components when signed out. The
Micro heading and personal AI workspace tagline identify the runtime; the
header offers Signup and Login. The assistant is bounded and tool-free when
explicitly enabled (hosted micro.mu defaults to enabled). Show a small curated
free app launcher and shared public updates. Feed contains the cached News, Blog, Social, Video and
Markets previews. On Home, link to public
service pages using the shared service icons (News, Video, Web, Markets,
Social and Islam). Include Weather only when guests can request a forecast
through the existing picker; do not show an empty weather card or infer a
location. Paid actions retain their existing access gates. No private previews or
model calls on page load. Keep marketing and installation links in the footer.
