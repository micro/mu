# Micro for Android

A focused native client for your Micro account: text conversations, offline
English speech input, local spoken replies, and an optional “Hey Micro” listener
while the app is visible. Tap **Apps** to browse free public apps from the selected server without signing in.
**All apps** and **Studio** open the full directory and builder. Apps run in a
browser tab using the browser’s account and permissions. Check which account is
signed in there before opening private data. Android sign-out does not sign out
your browser. Press Back to return to the conversation. Branded clients keep
their single-agent experience.

## Account and conversation

Tap **Connection**, keep `https://micro.mu` or enter your own HTTPS Micro origin,
and sign in. Your browser handles login, signup and consent. After allowing access, tap **Open app** to return to the app. Existing browser
sessions can be reused. Choose Assistant API / agent access and allow actions.
The app uses S256 PKCE and validates a single-use, expiring state; it never sees
your password. Credentials are encrypted using Android Keystore and excluded
from backups. Debug and release apps have distinct callback schemes.

Your account's existing tools, plan, credits and conversations are used.
Follow-up messages retain the returned thread. **New chat** starts a fresh one.
Switching accounts/server clears the current conversation and draft.
Use **Chats** to browse saved conversations. **Sign out** removes local access; revoke the grant
under Account → Tokens to invalidate it on the server.

The client renews expiring OAuth access tokens using its stored refresh token.
If access is revoked, sign in again. It does not silently resend prompts. If a
request times out, check Chats before retrying.

The server must include support for the Android OAuth callback allowlist.
Older Micro versions reject this registration rather than accepting an unsafe
fallback.

## Voice

Tap **Speak**, dictate, review the transcription and tap **Send**. For direct
voice requests, enable **Hands-free “Hey Micro” while open** and include your
request after the wake phrase. This submits recognised requests automatically,
except during playback as described below. Turning the screen off or leaving
the app stops listening and disables the switch. Nothing starts at boot.

Vosk transcribes locally using the bundled English model. No microphone audio
is uploaded. Only submitted text goes to your Micro server and its configured AI
provider. Spoken replies use an installed offline English Android TTS voice;
if none is installed, text still works. Long replies are spoken in bounded
chunks and remain fully readable on screen. Resuming a paused readout restarts
the current chunk.
Wake recognition is experimental and uses CPU speech recognition, not a
low-power hardware wake detector. It needs real-device accuracy/battery testing.

This is not yet a lock-screen or background “Hey Micro” assistant.
The app advertises Android's assist action so it can be selected on compatible
devices, but does not claim the privileged always-on hotword APIs.

## Build

Use Java 17, Gradle **8.13**, Android SDK 36, and:

```sh
gradle -p client/android testDebugUnitTest lintDebug assembleDebug
```

Open `client/android` in Android Studio if preferred. The first build downloads
the pinned Vosk model and checks SHA-256 before packaging. Android 8+ is required.
Debug APK: `app/build/outputs/apk/debug/mu-android-preview.apk`.

PRs and main builds run Android unit tests, lint and APK compilation separately
from Go builds. Download **mu-android-preview** from the Android Actions run
for a debug-signed installable preview. Debug keys on hosted runners are not
stable; uninstall a previous preview if Android reports a signature conflict.

## Releases and signing

The existing Release workflow also builds Android. APK version/name follows
`VERSION` / the release tag, using `major * 1000000 + minor * 1000 + patch + 1`
for the Android version code (each component 0–999).

Configure these repository Actions secrets once for installable release APKs:

- `ANDROID_KEYSTORE_BASE64`: base64-encoded release keystore.
- `ANDROID_STORE_PASSWORD`
- `ANDROID_KEY_ALIAS`
- `ANDROID_KEY_PASSWORD`

Keep and back up the signing key outside this repository; subsequent upgrades
must use the same key. No key is generated or committed by this project.
With signing configured, releases verify the APK signature before attaching
`mu-android.apk`. Without signing secrets, no Android release APK is published;
CI still builds an installable debug preview.

This does not publish to Google Play or create a new release tag automatically.

## Dependencies and licences

Vosk Android 0.3.75 and the small US English 0.15 model: Apache 2.0,
[Alpha Cephei](https://alphacephei.com/vosk/models).
JNA 5.18.1: LGPL 2.1 or Apache 2.0.
Markwon 4.6.2: Apache 2.0.
Model attribution/README is packaged with the model.

## Hands-free service use

With **Hands-free “Hey [agent name]” while open** enabled, say the selected agent’s name and
your request together (for Micro, for example “Hey Micro read the headlines” or “Hey Micro
play K-pop demon hunters”). Selecting Malten changes both the label and recognition
to “Hey Malten”. Recognition depends on the bundled English voice model
recognizing the name. In Account → Wake aliases, add spellings the recognizer hears
for the selected agent (for Malten, try `molten, maltin`). Aliases are stored on this
device, per agent; they do not rename the agent or activate other agents. Include
only the name, without “Hey”. Tap Speak if the name is still not recognized. The text is submitted to your existing agent, using
its normal tools and permissions. Turning the switch off restores review-before-
send voice input. Leaving the app still disables the microphone.

The agent API now returns its existing typed result objects as well as text.
Android displays those results and opens selected YouTube videos in a visible
player. Explicit play/watch requests may start the selected video automatically;
provider restrictions can still require tapping Play. The player provides
Play, Pause, Speak, Close and Open in YouTube controls.

Say “Hey Micro pause”, “resume”, “next”, “previous”, “read first”, “read that”,
or “back”. Include the wake phrase for each command when not already dictating.
Next/previous moves through returned results or through a long spoken response.
Long briefs are spoken in chunks instead of being cut off.

Recognizing the wake phrase immediately pauses playback, including spoken replies,
while continuing to capture your words. Say the wake phrase, wait for “Listening”,
then ask your next question. Requests captured in the same utterance as playing
audio still require review; this prevents an article or video issuing account actions.
While audio is playing, only local playback controls are executed automatically.
Other recognised requests are shown for confirmation, so a video or spoken
article cannot issue account actions through the microphone. Say the wake phrase on its own to stop playback and start a fresh hands-free request. General service requests still go through
the agent: this is not a second tool runner or a native screen for every service.

YouTube requires a visible player: “audio only” explains that restriction rather
than hiding its video. Headlines, briefs and other text answers can be spoken
without video. No YouTube downloads, extracted audio or background playback.


Agent entry: tap the agent name to choose from the account-scoped catalogue. The saved name and description are shown directly; instructions are never downloaded by the client. The last selection and separate thread IDs are encrypted alongside account state. Manual server/agent entry is under Account → Advanced.

Android visitors can use “Open in Android” on an agent chat page. Links use `micro-agent://open?server=<HTTPS origin>&agent=<agent ID>`. Links never contain credentials, names, descriptions, instructions or messages, and do not grant access to private agents. A different server requires confirmation and a new sign-in. Shared private-agent links identify the agent by ID rather than selecting a same-named agent in another account.

Account → Add agent to home screen requests a launcher shortcut; Account → Share agent link shares an explicit app link. These require the app to be installed. Normal HTTPS agent links remain web links; verified Android App Links require a release signing certificate and domain association and are not configured here.

The installed app is named Micro; APK filenames and package IDs remain unchanged for compatibility. Micro is also the built-in general-purpose agent. Choose an agent → Create agent opens the existing web builder for instructions, permissions and tools.

### Phone assistant

After signing in and allowing microphone access, choose **Account → Use Micro as
phone assistant**, then select Micro in Android's assistant settings. Invoke the
phone's supported assistant button/gesture to speak directly to the selected
agent. The exact shortcut and lock-screen availability depend on the device.
This does not enable background wake-word detection.

A locked phone opens a distinct **Public questions** mode. It can answer public
questions and look up weather for a named town/city. It does not use saved
location, personal agent instructions, conversation history, memory or private
tools. Personal requests require unlocking. Public requests still use the
signed-in account's credits, use the configured model provider, and require
connectivity. No screen contents or screenshots are requested by the assistant.

Unlock opens the full app; an unlocked invocation resumes the selected agent's
conversation. Closing or stopping silences playback and stops listening; an
already submitted request may still complete on the server. Agent-to-agent
messaging, shared-agent participation and screen-off wake words are separate
features, not part of this integration.

Spoken replies select a high-quality installed offline English voice, preferring the
device locale. Available quality depends on the Android speech engine and installed
voice data; this does not download voices or send reply text to a cloud speech service.

## A native app for one agent

Use the same Android client with a fixed published agent and server. Customers
sign in with their own accounts; chats and paid sessions use the customer API
shared with the agent's PWA. The app has no agent/server picker or creator token.
Publish the agent under **Edit agent → Configure app** first.

Create a local `app.json` alongside a square PNG icon (192–2048px):

```json
{
  "packageId": "mu.micro.agent.malten",
  "name": "Malten",
  "server": "https://micro.mu",
  "agent": "malten",
  "icon": "icon.png"
}
```

`agent` is the reserved URL name, not the display name. `packageId` must use
`mu.micro.agent.` followed by a lowercase letter and up to 63 lowercase letters
or digits. Each distributed app needs a distinct package ID. Keep its server,
agent and package identity stable across upgrades.

```sh
gradle -p client/android -PagentApp=/absolute/path/app.json \
  -PreleaseVersion=1.0.0 testDebugUnitTest lintDebug assembleDebug
```

For signed distribution, set `ANDROID_KEYSTORE`, `ANDROID_STORE_PASSWORD`,
`ANDROID_KEY_ALIAS` and `ANDROID_KEY_PASSWORD`, then build `assembleRelease`
for an APK or `bundleRelease` for an Android App Bundle. Preserve the signing key
and increase `releaseVersion` for updates. Release APKs are named after the
package ID; unsigned outputs are explicitly labelled. Debug installs append
`.debug` to the package ID and use a separate OAuth callback and account storage.
No signing secrets or creator credentials belong in `app.json` or the repository.

The runtime must include branded Android OAuth callbacks and the customer API.
The system browser handles customer sign-in with S256 PKCE. The callback is
bound to the exact app package; credentials stay in Android Keystore storage.
Locked-phone public questions are disabled for branded apps.

**Private sessions** lists that customer's paid or active sessions for this
agent. Starting a paid session requires confirmation; resuming one does not
extend its time. Its saved chat is restored. Expiry is enforced on the server.
This release consumes existing purchases only: it has no in-app checkout,
external purchase link, Google Play Billing, automated store submission or
creator build/download hosting. Store distribution and purchasing need their
own release work. Ordinary Micro builds remain unchanged when `agentApp` is absent.
