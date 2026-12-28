# Service review

The 44 built-in specs in `proto/generate/catalogue.go` declare 201 endpoints. All 44 specify a page and resolve to an icon on disk. A page can redirect into a native view. This inventory checks declarations and command matching. It does not exercise providers, verify live routes or measure result quality.

## Standard for a service

1. Give the service a stable page and icon. Put the common action first. Show a useful default when the account has data and an actionable empty state otherwise.
2. Define the endpoint once. Keep the same account scope, costs and write restrictions for the page, chat and tools. Test the empty, denied and unavailable cases.
3. For routine reads, add a short command with an unambiguous example. Check it with the command matcher and a denied account. Never infer permission from a match.
4. Render a result that answers the question on a phone. Include units, source and freshness where relevant. Link to the underlying record so a user can resume from chat.

## Coverage

The command column shows a no-argument example returned by `service.CommandExamples` with one allowed service and private access, or an explicit argument pattern for DNS and Web. A dash means neither was found. Named reads may still use model interpretation in personal chat. The tool column identifies one declared operation per service. The result column specifies what to check during acceptance testing.

Start with common lookups that currently need interpretation. Test a market quote, a flight number and a transit stop. Keep shell execution and messages behind their existing authorisation paths.

| Page | Example command | Example tool | Result to check |
| --- | --- | --- | --- |
| /alerts | `alerts` | `alerts_list` | Unresolved alerts with severity and time |
| /apps | — | `apps_search` | Matching apps with Open and owner-only Edit |
| /archive | `archive` | `archive_search` | Matching records with date and source |
| /audio | `audio` | `audio_list` | Recordings with duration and playback |
| /blog | `blog` | `blog_list` | Latest posts with author and date |
| /bookmarks | `bookmarks` | `bookmarks_list` | Saved links with title and annotation |
| /browser | — | `browser_read` | Extracted page text and original URL |
| /chat | — | `chat_messages` | Messages grouped by conversation |
| /code | — | `code_search` | Repositories with language and last update |
| /contacts | `contacts` | `contacts_list` | People with preferred contact method |
| /dns | `dns lookup example.org MX` | `dns_lookup` | Record type, value and TTL |
| /docs | `docs` | `docs_list` | Documents with last edit and Open |
| /events | `events` | `events_list` | Agenda with local date and time |
| /files | `files` | `files_list` | Files with size and download |
| /flights | — | `flights_status` | Departure, arrival and delay with observation time |
| /food | — | `food_search` | Product matches with ingredients and source |
| /forms | `forms` | `forms_list` | Forms with response counts |
| /groups | `groups` | `groups_list` | Groups with membership summary |
| /hazards | — | `hazards_alerts` | Affected area, severity and expiry |
| /images | `images` | `images_list` | Thumbnails with full-size view |
| /islam | — | `islam_verse` | Verse with chapter, number and translation |
| /mail | — | `mail_inbox` | Threads with sender, subject and unread state |
| /maps | — | `maps_area` | Map centred on the requested location |
| /markets | `markets` | `markets_quote` | Price with currency and quote time |
| /news | `news` | `news_headlines` | Headlines with publisher and publication time |
| /notes | `notes` | `notes_list` | Note excerpts with edit date |
| /notify | — | `notify_devices` | Registered devices and delivery state |
| /places | — | `places_search` | Places with address and map link |
| /prayer | — | `prayer_times` | Local prayer times with date and location |
| /recall | `recall` | `recall_search` | Matching passages linked to their conversations |
| /routes | — | `routes_directions` | Steps, distance and duration |
| /search | — | `search_find` | Results grouped by source with deep links |
| /shell | — | `shell_run` | Authorised execution with exit code and output |
| /sms | — | `sms_history` | Messages with recipient and delivery status |
| /social | `social` | `social_list` | Posts with author and replies |
| /stream | `stream` | `stream_list` | Recent items with source and time |
| /tasks | `tasks` | `tasks_list` | Open tasks with assignee and state |
| /text | — | `text_translate` | Translation with language pair |
| /transit | — | `transit_arrivals` | Arrivals with destination and expected time |
| /users | `users` | `users_find` | Matching public profiles |
| /video | `video` | `video_search` | Videos with duration and playback |
| /wallet | — | `wallet_balance` | Balance with asset and network |
| /weather | `weather` | `weather_forecast` | Forecast with units and local dates |
| /web | `web search go micro` | `web_search` | Titles, excerpts and source links |
