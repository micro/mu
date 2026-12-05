# App catalogue

Open **Apps → App catalogue** to browse XYZ apps. An administrator selects
**Install** to download one onto this server. Installation uses the existing
JSON package format, ownership rules and app sandbox. Apps start private and
free, appear on the installer's Home, and can be shared using the normal Share
page. Existing apps and their data are never overwritten.

Mu reads `https://raw.githubusercontent.com/micro/xyz/main/catalog.json` by default.
Set `APPS_CATALOG_URL` to use another HTTPS catalogue. The index is refreshed in the background when the catalogue is opened, cached
for an hour and saved locally. Cached entries render immediately; an initial
loading state makes one completion request, without polling. **Refresh** checks for new
entries immediately; failed downloads retain the previous valid index with a
notice. Failures have a one-minute retry backoff. No startup installs, background
polling or runtime release is needed to discover new apps.

The index is a JSON array. Each entry has:

- `slug`, `name`, `description`, `tags` and `icon` (SVG).
- `version`: a display version, such as a content hash.
- `package`: an HTTPS JSON package URL, or a path relative to the index URL.
- `sha256`: the lowercase SHA-256 digest of the exact downloaded package bytes.
- `requirements`: optional plain-language dependencies shown before installation.

Mu binds Install to the checksum shown in the catalogue, checks the downloaded
bytes and validates the package before calling Apps' existing creation boundary.
Package URLs are fetched through the SSRF-guarded client, without redirects,
with size and time limits. The checksum detects changed/corrupt downloads; the
configured catalogue remains the trusted publisher. It is not a code audit.

An index is metadata only. Packages are fetched only on explicit installation.
Neither refreshed metadata nor a newer package automatically edits an installed
app. Update management is separate future work. A repeated install creates a
new app rather than replacing one or its data.

XYZ's build generates the index and packages from its app directories. Publish
both together, preserving older content-addressed package files for cached
indexes. Code is installed locally; some apps use external media or services,
which are declared in their catalogue entry. A fork can serve these assets
itself when generating the packages.
