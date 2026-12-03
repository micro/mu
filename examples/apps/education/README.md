# Small learning apps

Standalone learning apps created for Asim's Micro account. The initial five make no API/model calls, request no account information and retain no personal data. Network access in later apps is documented below.

- Pattern Play: repeating shapes, arithmetic sequences and free pattern building.
- Phonics Play: 24 words in three cumulative practice sets and 16 bundled recordings. This is supplementary practice, not a complete phonics programme. A grown-up should model continuous blending; playing separate clips is segmenting.
- Science Lab: idealised balance, point-light shadows and a simple circuit.
- Space Explorer: eight planets, rounded comparisons and five questions. Source: https://science.nasa.gov/solar-system/planets/ . Not a live sky map.
- Quiet Time: optional 1/3/5-minute adult breathing, noticing and reflection sessions. No therapeutic claims or recorded journal.

Run `python examples/apps/education/build.py` to regenerate HTML and the local connector payload. Shared appearance and helper functions live in this builder; the output stays self-contained for the Apps service sandbox. This is not yet a runtime-wide SDK component.

Run `node examples/apps/education/check.cjs` for interaction checks in a minimal DOM. This verifies challenge answers, circuit state, shadow calculation, planet selection, timer controls and every phonics word/audio mapping. It does not verify layout, browser playback or teaching quality.

Audio: `audio.json` contains converted mono MP3 clips from Buzzphonics at commit f51eeb71cba61334328a37e6eda9733a89ffcb82. See AUDIO-LICENSE.txt. Leading silence was trimmed with ffmpeg and files converted to 22.05kHz/32kbit mono. Keep the licence both here and in the generated app. The upstream project labels its phonics sounds MIT licensed. Listening review with a UK phonics educator remains outstanding; do not describe the pack as certified.

The apps can be published through Apps.Share. Publication and browser checks are separate from static validation.

## Discovery apps

Run `python examples/apps/education/discovery.py` to build Fact Cards and Wiki Explorer using the same presentation helpers. Fact Cards includes 16 original starter questions backed by NASA, NOAA, NWF, BBC Earth, NHM and Australian Antarctic Programme links (checked 3 December 2026), within the expanded 4,000-card library. `facts.json` holds those starter questions; `content/fact-library.json` holds the larger structured-data collection. Review selections stay in memory; there is no tracking or AI generation.

Wiki Explorer is a separate general-reader app, not tagged Kids. It explicitly discloses unfiltered content, Wikimedia query transmission, sign-in and web-fetch credits. It uses the existing `mu.web.fetch` proxy with a fixed HTTPS Wikipedia endpoint, one request per explicit search, a six-result limit, no retries/polling, and an in-memory cache. Extracts are displayed as text, never HTML, with contributor attribution, CC BY-SA notice and canonical page-ID links. Saved articles last for the current visit only.

The minimal-DOM checks exercise Wikipedia search/selection/save/cache/failure recovery; expanded library validation is described below. These checks do not establish teaching quality or live SDK integration.

### Expanded libraries

Arabic Basics has 600 entries with fixed pronunciation audio, and Fact Cards has
4,000 source-linked cards across four categories. See [content/README.md](content/README.md)
for data sources, generation, audio hosting, age-appropriateness limits and checks.
Build both with `python examples/apps/education/expanded.py`.
