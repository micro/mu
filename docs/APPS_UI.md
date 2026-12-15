# App UI kit

Hosted apps receive a shared `calm` theme through the SDK, based on the learning apps: warm background, green accents, rounded touch controls and visible keyboard focus. Activity-specific colours and layout remain app-owned. No network requests or account permissions are introduced by the theme.

Use `mu-page` for a page, `mu-panel` for a section, `mu-stack` for vertical spacing, `mu-row` for wrapping control rows, and `mu-primary` for a primary action. Use labels on inputs; keep adjacent forms and select rows in a stack. `mu.ui.theme('plain')` opts out; `mu.ui.theme('calm')` restores the theme.

## Media in hosted apps

`await mu.media.play(videoID, {audio: false})` opens the existing Mu video player in a host-owned dialog. Use `{audio: true}` to start in its audio-only mode. The app stays sandboxed; only a validated video ID is accepted, never an arbitrary URL. Pass `title` and `queue: [{id: videoID, title: "Video title"}, ...]` in the options to show the current title with Previous and Next controls (up to 200 videos). Legacy `queue: [videoID, ...]` calls remain supported, with a position label when a title is unavailable. Titles are displayed as plain text. Closing the dialog unloads the player. Playback availability remains subject to the video provider. Audio-only uses the existing player and does not promise background playback or audio extraction.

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
