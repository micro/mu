# Add apps to your server

Start with **Apps → Starter apps**. The operator can install a private copy of
Shopping List or Pattern Play directly from Mu. These bundled XYZ apps need no
upload, model, API token or separate asset host. The installed copy appears
on the operator’s Home.

Installing is not the same as saving a shortcut to a shared app. A future
Home shortcut should let a signed-in family member return to an app they can
already open, without copying its source or data, granting new access, or
needing operator permissions. Until then, people can reopen a shared app from
its link or from Recent on the device where they used it.

## Import a local app package

The server operator can open **Apps → Import app** and upload a JSON package.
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
on your Mu server. Review and trust its source before installing executable app
code. Apps still run in Mu's existing sandbox.

Use the app's sharing page to publish its interface separately. Public and
unlisted sharing do not make its saved data collaborative. Shopping List remains
a personal list until group-scoped app storage is implemented.

Full repository browsing, asset bundles, group app sharing and restricted child
accounts are tracked in [#2232](https://github.com/micro/mu/issues/2232).
