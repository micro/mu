# The personal workspace

Mu hosts the apps, agents, services and conversations. The interface connects them into one personal workspace. Home is the launcher; Micro is an action and creation interface within it.

## Shared shell

The same dock remains on Home, Inbox, Agents, Apps and Services. Apps and services open normally, preserving direct links and browser navigation. A floating dock supplies a stable return path without a full-width navigation bar. Account and administrative controls remain in the account menu. The focused /app client has its own small assistant header and chat controls; it does not duplicate the full runtime navigation.

## Home

Date and weather provide context. Ask Micro is the command bar. Upcoming uses local events and the cached calendar snapshot; Inbox previews incoming conversations; Recent provides return links across apps, services, agents and threads. Apps have individual icons and centred names. The shell never generates content or adds polling to fill a widget. Empty states tell the truth.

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
