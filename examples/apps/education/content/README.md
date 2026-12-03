# Learning content

These are versioned content libraries for the existing Arabic Basics and Fact Cards apps.
They do not create a new runtime service or relax app sandbox rules.

## Arabic Basics

600 original vocabulary/phrase entries: 100 each in Food and drink, Animals,
Places and travel, Everyday words, Greetings and conversation, and Everyday phrases.
The pipe-delimited source includes Arabic, a reading guide and English meaning.
Masculine/feminine forms are labelled. This is beginner Standard Arabic; dialects
and grammatical endings vary. Independent Arabic teacher review remains desirable.

`build_arabic_audio.py` generates fixed synthetic pronunciation with Google Arabic
TTS. It caches each phrase locally and builds six MP3 audio sprites, one per category.
`arabic-audio-manifest.json` maps exact Arabic text to file/start/end. Segment timing
is measured from decoded PCM and validated against the final MP3 duration.
A half-second gap prevents a timeupdate callback from spilling into the next phrase.

The live app downloads a public, immutable GitHub audio asset on explicit playback,
not speech synthesis or an account-scoped service. It does not send search text,
children's voices, or account information. Normal and slow modes use the same audio;
slow mode preserves pitch. Navigation, stopping and page exit cancel playback.
`audio-base.txt` pins the source asset commit so future content changes cannot mismatch
existing segment timing. Self-hosters can mirror these assets and change that URL.

## Fact Cards

4,000 source-linked cards, with exactly 1,000 per category: Animals, Earth, Space,
and World history. The generator retains the original 16 starter facts inside
these counts. The larger collection uses fixed question templates over Wikidata's
CC0 structured records. It is a structured knowledge deck, not 4,000 independently
written or editorially reviewed trivia explanations. It includes advanced material
and should be explored with an adult; Starter facts remain available as a subject.

Animal subjects cover conservation categories, endemic ranges, scientific names and
parent taxa. Earth covers rivers, mountain ranges, lakes, islands, volcanoes and
waterfalls. Space covers constellations, asteroid discoverers, exoplanet hosts and
nebulae. World history includes historic/archaeological sites, university foundation
years and historical event years. Dates retain BCE/CE; inadequate date precision,
unresolved entity IDs, duplicate/ambiguous question labels and selected unsuitable
terms are excluded. A simple term filter is not a comprehensive child-safety review.

Each record retains its Wikidata entity URL. Community-edited statements can be wrong,
disputed, outdated, or have multiple valid values. Notes explain those limitations.
The snapshot date is 2026-12-03. No facts are generated or fetched while playing.
The app embeds a compressed snapshot and decompresses it locally; it requires a
browser supporting DecompressionStream (modern Chrome, Firefox and Safari).

`fetch_facts.py --offline` rebuilds from a local query cache. Without `--offline`, it
can fetch missing bounded Wikidata queries, serially; it does not retry HTTP failures.
Raw query responses are temporary, while the compiled library and source manifest
are versioned. The source manifest records query, row count, retrieval date and
response digest. Rebuilding against later Wikidata data may change the selected cards.

## Build and check

From the repository root:

```
python examples/apps/education/expanded.py
python examples/apps/education/content/validate.py
node examples/apps/education/expanded.test.cjs
node examples/apps/education/check.cjs
```

The compiler checks the 256 KiB app limit. Data checks validate category counts,
unique questions and Arabic text, source links, all audio mappings and non-overlapping
playable boundaries. Interaction tests cover search, empty states, topic/subject
filters, review, quiz and all 600 audio selections. These are mock interaction tests;
actual browser playback is checked separately before publication.
