<!-- SPDX-License-Identifier: Apache-2.0 -->

# Studio projects and distribution

The Apps service owns the runnable version and permissions. Studio owns creation
and revision. Code operates on repositories in the caller's Shell workspace.
A connector grants remote API access. The shell provides a filesystem and tools.
Neither implies the other. Keep private repository credentials outside generated
code, command arguments and build logs.

## Build an app in your editor

Use your existing coding assistant and Git repository. The CLI takes a single
self-contained HTML file. Start in an empty parent directory or skip init if
your project already produces one.

```sh
mu apps init weekly-list
cd weekly-list
mu apps dev
```

Open the loopback address printed by the CLI. Give your coding assistant this task
in the project directory.

> Edit index.html to make a weekly shopping list. Include a labelled item
> field, Add button, checkboxes and a remaining count. Support Enter and
> a 320px phone screen. Keep CSS and JavaScript inline, use no remote resources,
> and render user input as text. Test adding two items and checking one.
> Keep the list in memory for this prototype. Leave deployment to me.

To try a working result first, copy [weekly-list.html](../examples/apps/weekly-list.html)
over the starter index.html.

Refresh the browser after edits. The preview reads only that file. It runs
inline scripts in a sandbox without network requests, Micro services or saved
state. Test any service calls in a private app on your instance.

After reviewing the changes, open a second terminal in the project directory
and use the same login as other CLI commands.

```sh
mu login https://micro.mu
mu apps deploy --new weekly-list
```

Use your own server origin for self-hosting. The first deployment creates a
private app and prints its URL. If the address is taken, the server adds a
suffix. Use the assigned slug for all subsequent edits. For example, if the
printed URL ends in /apps/weekly-list-2, ask your assistant to add a Clear
completed action, test again and run

```sh
mu apps deploy --update weekly-list-2
```

An update immediately replaces the live HTML and preserves the existing
visibility and pricing. Check Studio Versions for intervening edits first.
Use --new only when you want another app. Sharing is a separate action in Micro.

For a repository with a build step, use the same artifact for preview and
deployment, for example `mu apps dev dist.html` and
`mu apps deploy --update weekly-list-2 dist.html`. Inline assets and stay
within 256 KiB. CI can set MU_URL and an Apps-scoped write token in MU_TOKEN.
Keep the token out of project files, prompts and logs. Deploy only reviewed
code from a protected branch.

## Studio and Git

- In Studio, open Apps, Versions, Download project. Review inline source for
  secrets before sharing. Follow the [project README](https://github.com/micro/mu/tree/main/service/apps/project)
  to build locally or deploy from a protected GitHub branch. Choose a single
  source of truth to avoid overwriting newer Studio edits.
- Code.Git uses Git installed in Shell for public GitHub clones and local Git
  operations. Use Shell for tests. A private GitHub App installation with
  repository-scoped grants and PR review remains future work.
- With STUDIO_BROWSER_CHECKS=true and sandbox-capable Chromium installed
  (CHROME_PATH can specify the executable), eligible scene builds can be checked
  for blank output, startup errors and horizontal overflow. A passing preview
  does not establish that a game is playable. Next, test one complete interaction,
  capture before and after frames and verify restart and touch controls.

## Studio agent pilot

Micro Studio follows the [XYZ operating brief](https://github.com/micro/xyz/blob/main/STUDIO.md).
The pilot is off by default. Set `STUDIO_AGENT=pilot` and `STUDIO_OWNER` to
the administrator's account ID and restart. Without an owner no new build
will run. Disable by unsetting the flag and restarting.

The hourly check sends at most one proposal per ISO week (UTC) to that
administrator's Inbox. Review it in Studio. Pass or approve one private
build. Approval uses the server's model and requires local sandboxed
Chromium (`CHROME_PATH`). Cancel before the hourly check to withdraw approval.
Download a successful draft before closing it. Closing discards the source.
Only one proposal can be outstanding. Previously considered ideas are skipped.
Once the shortlist is exhausted, proposals pause.

The Studio overview counts launches and credits for the operator's saved apps.
Sales and payouts reports cash separately. Retention and costs require manual
review. The operating brief is documentation, not executable configuration.

At 45 minutes past the hour the agent compares Leave Now, Currency Converter
and Household Budget with public app names and up to 100 open public requests.
It skips existing matches, ranks the rest by keyword matches and breaks ties
in roadmap order. Only a predefined brief goes to the builder.

The server reserves one attempt before generation. A failure or interruption
uses that attempt, including across restarts. The pilot requests up to 8,192
output tokens for generation and 1,024 for safety review. These limits do
not cap provider charges.

Administrators can check **Studio → Builds**. A draft that passes review and
offline calculation checks at 360 and 1280 pixels is available as text.
Inspect the source before trying it locally with `mu apps dev`. Keep credentials
out of the draft. The pilot never installs or publishes it.

## Freenet experiment, proposed

The [Freenet whitepaper](https://freenet.org/pdf/freenet-whitepaper.pdf) describes
stable contract identity derived from code and parameters (§3), mergeable state
and subscription-driven replication (§4). An installed app can follow a release
channel without polling every publisher. The small network observations (§5)
do not establish reliable delivery for rarely used apps. Application validation
and cold availability remain our responsibility (§§6–7).

Start with one explicitly public, free, self-contained app. Keep a durable origin
copy. Pin the publisher key and app ID in the channel parameters. Publish only
the reviewed runtime bundle and a signed manifest containing app ID, sequence,
byte length, digest and required capabilities. Keep drafts, Git history, private
data, paid content, tokens and signing keys off the network.

Validate signatures before merging. Merge by highest valid sequence and retain
conflicting digests at that sequence as a set. Stop installation on conflict
until a higher signed sequence resolves it. Cache the last trusted sequence
locally to reject rollback. Fetch bytes by digest, verify size and digest,
request consent for new capabilities and run in the existing app sandbox.
Use the origin if peers cannot provide the bundle. Roll back by signing a
higher sequence referencing the old digest. Assume public bytes can persist.

Measure cold and warm fetch time, origin fallback rate and update latency on
two independent nodes. Test an offline publisher, zero subscribers, partition
and rejoin, invalid signatures, conflicting releases and a permission increase.
Keep publication disabled until these tests pass. Use the existing server for
access revocation, purchases and other operations requiring a single ordering.
