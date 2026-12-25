<!-- SPDX-License-Identifier: Apache-2.0 -->

# Studio projects and distribution

The Apps service owns the runnable version and permissions. Studio owns creation
and revision. Code operates on repositories in the caller's Shell workspace.
A connector grants remote API access. The shell provides a filesystem and tools.
Neither implies the other. Keep private repository credentials outside generated
code, command arguments and build logs.

## Available today

- In Studio, open Apps, Versions, Download project. Review inline source for
  secrets before sharing. Follow the [project README](../service/apps/project/README.md)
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
