# App UI kit

Studio and imported apps supply their own CSS. The SDK provides storage and services independently of visual styling. Managed XYZ installations use Micro’s Calm theme by default. The installation source determines this default, even when the app has a different local slug.

To choose Calm, use `<html data-mu-theme="calm">` or call `mu.ui.theme("calm")` after the SDK loads. To opt out, including in XYZ, use `<html data-mu-theme="plain">` or call `mu.ui.theme("plain")`. An explicit stylesheet link such as `/apps/sdk.css` remains under the app’s control.

Calm provides a warm background, rounded controls and visible keyboard focus. Use `mu-page` for a page, `mu-panel` for a section, `mu-stack` for vertical spacing, `mu-row` for wrapping controls and `mu-primary` for a primary action.

## Apps in conversations

Micro searches both your own apps and the public directory before creating a new one. It can embed a free app in a conversation without installing, publishing or changing its permissions. An answer remains readable in text for clients that cannot render the interactive view.

Apps default to a 420px-high conversation frame. Authors may add one of these HTML head declarations to request a preset:

```html
<meta name="mu-widget-size" content="compact">
```

Compact uses a 280px-high frame up to 540px wide; large uses 560px, and both respect the surrounding viewport. Use `@media (max-height: 320px)` and narrow-width queries to prioritise the primary result or control. Keep secondary controls reachable by scrolling or opening the full app. Standalone launch is unchanged. Unrecognised declarations fall back to the standard size. This is a presentation hint, not an SDK permission, and the app cannot assign arbitrary height or inject styles into Micro.

## Media in hosted apps

`await mu.media.play(videoID, {audio: false})` opens the existing Micro video player in a host-owned dialog. Use `{audio: true}` to start in its audio-only mode. The app stays sandboxed; only a validated video ID is accepted, never an arbitrary URL. Pass `title` and `queue: [{id: videoID, title: "Video title"}, ...]` in the options to show the current title with Previous and Next controls (up to 200 videos). Legacy `queue: [videoID, ...]` calls remain supported, with a position label when a title is unavailable. Titles are displayed as plain text. Closing the dialog unloads the player. Playback availability remains subject to the video provider. Audio-only uses the existing player and does not promise background playback or audio extraction.

`await mu.media.recent()` asks the person before sharing browser-local history. It returns `{videos, searches}`. Videos use the current account's history (or guest history when signed out). Search history is shared on that browser, so the consent message explicitly warns that other people's searches may be included. No history is fetched until consent, and no polling is added.

Use `/video/thumb?id=VIDEO_ID` for a thumbnail and `mu.service('video', 'Search', {query})` for search. A result can be saved using app-scoped `mu.store`; playlists do not require another copy of the player. Native video searches and recently opened videos can be imported explicitly, then added to a playlist. A direct Add to playlist control on the native video page is not currently provided.

These media methods require the hosted app bridge. They are not available in a raw HTML download or an independently embedded app without that host.

## Account services

Use `await mu.services()` to discover the methods available to this visitor.
Request access in response to a user action and handle a declined request.
For example, Inbox Zero reads one message and asks separately before marking it read.

```js
const page = await mu.service('mail', 'Unread', {})
// Pass {id: page.next} to skip without changing read status.
if (page.message) {
  markButton.onclick = () => mu.service('mail', 'MarkRead', {ids: [page.message.id]})
}
```

Account services default to private. A service owner opts a method in through
its Endpoint.AppPermission description. Set Writes for mutations and use
AppArgs to restrict the arguments a hosted app may supply. Destructive methods
remain blocked. The trusted host prompts once per read method per open page,
and again for every write. Revoking access stops subsequent reads and discards
pending responses. It cannot recall data already received by an app.

## Optional app links

Use the sandbox SDK to discover a free, public app on the same Micro server.
A lookup does not start, install or buy an app. Private, unlisted, paid and
missing destinations all return `null`. Detect the SDK on older hosts.

```js
const params = {app: 'weekend-planner'}
const link = await window.mu?.apps?.resolve('feedback', params)
if (link) {
  button.hidden = false
  button.onclick = async () => {
    if (!await mu.apps.open('feedback', params)) button.hidden = true
  }
}
```

Resolution returns the canonical `{slug, url}`. Open rechecks the destination
and navigates in the current tab from a user gesture. Back returns to the
previous app. Handle failed lookups without blocking the rest of your app.
The receiving app reads `mu.apps.params.app` from
`/apps/feedback?mu.app=weekend-planner`. These are untrusted, shareable URL
values. Never pass secrets or use them to authorise an action. Keys start with
a lowercase letter and use lowercase letters, digits and underscores (32
characters maximum). Values are strings up to 256 characters, with a combined
encoded query limit of 1024 characters.

## Studio composition

In **Build an app**, expand **Connect a service or agent**. Select a registered
public read and optionally Ask Micro. Studio includes the method's generated
request and result types in the build instructions and retains the selections
on retry. The generated app uses the existing sandbox bridge, with user approval
for agent calls. Test the generated controls in preview before publishing.
Publishing shares the UI only. Services and agents retain their own access
rules and deployment lifecycle. No new API routes are generated.

## Save a file

On a user click, call `await mu.saveFile('result.png', blob)`. The host
displays the filename and size for confirmation. The result is false on
cancellation. File bytes stay in the browser. Prepare the Blob before the
click. The maximum is 32 MiB. Use a simple filename and one of pdf, txt,
json, csv, png, jpg, webp, wav, ics, vtt, srt or md. This grants no filesystem
access to the app.
