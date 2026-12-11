# App catalogue

Open **Apps** to use the Micro XYZ catalogue. Mu syncs the built-in XYZ
catalogue in the background at startup and checks for changes hourly. Apps are
shared on the instance; a signed-in user's saved app data is private to their
account. **Build an app** opens the app builder.

The server operator can pause automatic XYZ updates in **Admin → App updates**
or set `XYZ_AUTO_UPDATES=off` in the server environment. Pausing leaves the
currently available versions in place and also pauses adding new XYZ apps.

Mu links an identical public copy in place and keeps its existing owner and
address. Private or changed copies keep their links and data. When an existing
copy occupies an XYZ app's address, Mu puts the shared app at a separate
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

Mu checks the downloaded bytes against the checksum and validates the package.
Automatic publication is limited to the built-in Micro XYZ repository.
Packages are fetched without redirects and with size and time limits. A failed
sync leaves previously downloaded apps available.

XYZ's build generates the index and packages from its app directories. Keep
older content-addressed packages available for cached indexes. Some apps use
external media or services declared in the catalogue entry.
