# Small learning apps

Five standalone apps created for Asim's Micro account. They make no API/model calls, request no account information and retain no personal data. Wiki/open-web lookup is deliberately deferred.

- Pattern Play: repeating shapes, arithmetic sequences and free pattern building.
- Phonics Play: 24 words in three cumulative practice sets and 16 bundled recordings. This is supplementary practice, not a complete phonics programme. A grown-up should model continuous blending; playing separate clips is segmenting.
- Science Lab: idealised balance, point-light shadows and a simple circuit.
- Space Explorer: eight planets, rounded comparisons and five questions. Source: https://science.nasa.gov/solar-system/planets/ . Not a live sky map.
- Quiet Time: optional 1/3/5-minute adult breathing, noticing and reflection sessions. No therapeutic claims or recorded journal.

Run `python examples/apps/education/build.py` to regenerate HTML and the local connector payload. Shared appearance and helper functions live in this builder; the output stays self-contained for the Apps service sandbox. This is not yet a runtime-wide SDK component.

Run `node examples/apps/education/check.cjs` for interaction checks in a minimal DOM. This verifies challenge answers, circuit state, shadow calculation, planet selection, timer controls and every phonics word/audio mapping. It does not verify layout, browser playback or teaching quality.

Audio: `audio.json` contains converted mono MP3 clips from Buzzphonics at commit f51eeb71cba61334328a37e6eda9733a89ffcb82. See AUDIO-LICENSE.txt. Leading silence was trimmed with ffmpeg and files converted to 22.05kHz/32kbit mono. Keep the licence both here and in the generated app. The upstream project labels its phonics sounds MIT licensed. Listening review with a UK phonics educator remains outstanding; do not describe the pack as certified.

Mu static checks passed for all five initial apps. Interactive browser verification was blocked by their private visibility: anonymous access returned 404. The connector did not expose Apps.Share. Publishing these owned apps and checking their phone/tablet layouts remain outstanding. An earlier server-side Phonics Play build was queued but was not returned by Apps.Search; this checked source was created directly instead.

## Discovery apps

Run `python examples/apps/education/discovery.py` to build Fact Cards and Wiki Explorer using the same presentation helpers. Fact Cards contains 16 original question/answer summaries backed by NASA, NOAA, NWF, BBC Earth, NHM and Australian Antarctic Programme source links (checked 3 December 2026). `facts.json` is the generated catalogue. Review selections stay in memory; there is no tracking or AI generation.

Wiki Explorer is a separate general-reader app, not tagged Kids. It explicitly discloses unfiltered content, Wikimedia query transmission, sign-in and web-fetch credits. It uses the existing `mu.web.fetch` proxy with a fixed HTTPS Wikipedia endpoint, one request per explicit search, a six-result limit, no retries/polling, and an in-memory cache. Extracts are displayed as text, never HTML, with contributor attribution, CC BY-SA notice and canonical page-ID links. Saved articles last for the current visit only.

Validation: static checks pass for both saved apps. Minimal-DOM interaction tests exercise card reveal/filter/review (including empty piles), Wikipedia search/selection/save/cache/failure recovery. A live Wikipedia query through Micro Web.Fetch returned valid page IDs and plain extracts. This does not establish browser SDK integration: real browser layout, playback, signed-in fetch and anonymous sharing remain unverified. Apps.Create defaults to private, and the connector does not expose Apps.Share.
