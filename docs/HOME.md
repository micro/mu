# Home

Home is the launcher for your personal space at `/home`. It brings apps,
recent activity and a view of the day together. The public `/` page introduces
Micro; signed-in visitors continue to Home.

Open a free public app and choose **Add to Home** to keep it on your account.
It appears before the usual app tiles, including on another device. **Remove
from Home** only removes the shortcut; it does not delete the app or its data.
Home displays up to eight apps (six on phones), with saved apps first. The Apps link opens the full directory.

## Layout

Date and weather provide context. Ask Micro offers an explicit way to request
help. Apps and Recent occupy the main column, with Upcoming and Inbox previews
stacked independently beside them. On phones the columns stack with Apps first.
Keep previews bounded so they do not push the launcher out of reach or create
empty space beside shorter content.

Overview is the launcher; Feed provides the existing card-based view of updates.
Recent contains labelled rows for apps, services, agents and threads opened on
the device. App categories, installation and creation belong on the Apps page.
Apps open on their own pages.

## Navigation

Home, Inbox, Agents, Apps and Services share the full web navigation. Use a fixed
left sidebar on desktop/tablet and an edge-attached bottom bar on phones, reserving
space so it cannot cover content. Account and administration live in the account
menu. The focused `/app/` client has separate chat controls.

Inbox holds correspondence and agent conversations. Agents provides access to
assistants and schedules. Services remains available for direct use and setup.
Delegated work stays reachable from its conversation and Work history.

## Assistance within the space

Micro is the built-in assistant. Ask Micro calls the existing agent layer; it
does not replace Home or require every activity to become a conversation. Apps
and service pages remain independently useful. Reading mail or opening a learning
activity must not silently send its contents to a model.

Use shared cards, lists, forms and navigation. Render cached previews; do not add
provider calls or polling to fill Home. Preserve account boundaries, direct links
and honest empty states.

See [the personal space direction](PERSONAL_WORKSPACE.md) for priorities and
[architecture](ARCHITECTURE.md) for package ownership.

Find new apps through **Apps → App catalogue**. The catalogue reads the XYZ index; browsing does not install anything. An administrator can install an app, which appears on their Home and starts private. New catalogue entries do not require a Micro update.
