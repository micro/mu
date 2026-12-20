# App catalogue

A self-hosted Micro instance starts without automatically installing XYZ apps. Local
apps, Studio and service calls work without a catalogue. To install the shared
collection and check hourly for updates, set `XYZ_AUTO_UPDATES=on`. This is
the default only when the configured public origin is https://micro.mu.
Existing installations keep their data when sync is disabled. A self-hosted
operator who wants to keep receiving automatic updates must opt in.

Managed entries can supply a `placements` array. The supported values are
`home` (starter suggestions), `kids-feature` (preferred eligible Kids activity),
`featured` (initial board entries) and `studio-board` (optional directory link).
Missing placements fall back to local content. Public free apps with their own
stable local slug can offer device installation. No particular app is required.

The server operator can pause automatic XYZ updates in **Admin → App updates**
or set `XYZ_AUTO_UPDATES=off` in the server environment. Pausing leaves the
currently available versions in place and also pauses adding new XYZ apps.

Micro links an identical public copy in place and keeps its existing owner and
address. Private or changed copies keep their links and data. When an existing
copy occupies an XYZ app's address, Micro puts the shared app at a separate
address. Operators can use **Make a copy** to customise a shared app independently.

## Custom catalogues

`APPS_CATALOG_URL` preserves the optional operator-managed catalogue at
`/apps/-/catalog`. A custom catalogue uses explicit installation and the existing
per-app update controls. It does not automatically publish apps to all users.

The index is a JSON array. Each entry has:

- `slug`, `name`, `description`, `tags` and `icon` (SVG).
- `version`: a display version, such as a content hash.
- `package`: an HTTPS JSON package URL, or a path relative to the index URL.
- `sha256`: the lowercase SHA-256 digest of the exact downloaded package bytes.
- `requirements`: optional plain-language dependencies.

Micro checks the downloaded bytes against the checksum and validates the package.
Automatic publication is limited to the built-in Micro XYZ repository.
Packages are fetched without redirects and with size and time limits. A failed
sync leaves previously downloaded apps available.

XYZ's build generates the index and packages from its app directories. Keep
older content-addressed packages available for cached indexes. Some apps use
external media or services declared in the catalogue entry.
