# Install a local app package

The server operator can open **Apps → Install app** and upload a JSON package.
No model provider or API token is required to install the package through the
website. Installation makes a new private app owned by the operator, free to
open. It never replaces an existing app or imports another person's saved data.

A package is a JSON object with `name` and `html`, and optional `slug`,
`description`, `tags` and SVG `icon`. HTML, CSS and JavaScript must be included in
the document. The HTML limit is 256 KiB. Unknown fields are rejected, except the
existing Apps.Create fields accepted for compatibility. Imported price and
visibility settings are ignored: every installation starts private and free.

The installer does not fetch URLs, extract archives or install separate assets.
Apps with external images/audio still depend on those hosts. Service-dependent
apps need the relevant server configuration and viewer permissions; installing
an app grants no access to an account or credit balance.

The [Micro XYZ collection](https://github.com/micro/xyz) can produce a package:

```sh
python3 scripts/publish.py shopping-list --server https://your-mu.example \
  --output shopping-list.json
```

This preparation command runs from the XYZ repository. Upload the resulting file
on your Micro server. Review and trust its source before installing executable app
code. Apps still run in Micro's existing sandbox.

Use the app's sharing page to publish its interface separately. Public and
unlisted sharing do not make its saved data collaborative. Shopping List remains
a personal list until group-scoped app storage is implemented.

Full repository browsing, asset bundles, group app sharing and restricted child
accounts are tracked in [#2232](https://github.com/micro/mu/issues/2232).

## Updating installed apps

**Apps → App updates** shows the installed and available catalogue versions.
Update replaces code in the existing app: its URL, owner, visibility, price and
per-user saved data stay in place. Previous code is retained in Version history.
An app update can still change how that code interprets saved data; publishers
must keep their storage formats compatible.

Catalogue installs record their source and package checksum. Older copies with
a matching catalogue slug can be linked using **Replace code and link updates**.
This explicitly replaces local code and retains saved data; unrelated apps are
not silently matched or overwritten.

Automatic updates are off by default. Enable them per app to trust its catalogue
source to deliver code updates. Micro checks hourly while running, verifies package
checksums, and skips locally edited apps. Restoring an old version disables
automatic updates. Network/checksum failures leave the existing app working.
Changing the configured catalogue does not transfer existing update consent.

App permissions remain controlled by the host. Non-mutating service reads and
browser video history can be approved for the open app page; writes still ask
individually. Reloading, replacing the app frame, changing sign-in or revoking
access clears those grants. Updating an app does not grant it access to mail or
other account-scoped services.

For publishers, commit the generator/source, rebuilt HTML, catalogue index and
new hashed package together in XYZ. Keep old packages for cached catalogues.
Opted-in installations then receive changes without a manual Apps.Edit call.
Changing Micro's runtime source is separate: it still needs a server deployment or
a released binary.
