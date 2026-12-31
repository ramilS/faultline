# Faultline

**Self-hosted, Sentry-compatible error tracking in one Go binary.** A lightweight
Sentry alternative: keep your Sentry SDKs, point their `dsn` at Faultline, and
get issues, stack traces and alerts without running Sentry's stack. Your team
can sign in with Google Workspace, Zitadel or any OpenID Connect provider, and AI
assistants read errors over MCP.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/issues-dark.png">
  <img alt="All issues across projects, with 14-day trends" src="docs/screenshots/issues-light.png">
</picture>

Faultline speaks the Sentry ingestion protocol, so any Sentry SDK — browser,
Python, Go, Ruby, PHP, Rust, Java, Scala, Android — reports to it unchanged.
It groups events into issues, and an embedded dashboard lets you search, triage,
and drill down to individual events with full stack traces.

The whole deployment is one Go binary plus TimescaleDB. The dashboard is compiled
into the binary; there is no separate service, queue, or worker to run.

## What you get

- **Sentry-protocol-compatible ingestion** — a gzip-capable envelope endpoint
  plus the legacy `store` endpoint for SDKs older than envelopes and a `security`
  endpoint for browser CSP violation reports (see
  [CSP reports](#csp-reports)), reachable from
  any browser origin or only from a project's allowed domains, per-key and
  per-project rate limits, spike protection (see [Spike protection](#spike-protection)),
  and optional durable ack-before-write. `sentry-cli` and the `@sentry/*` bundler plugins upload source
  maps directly, authenticated with a per-project artifact token; Faultline's own
  upload endpoint keeps working alongside them. `sentry-cli upload-proguard` and
  the Sentry Android Gradle plugin upload ProGuard/R8 mappings the same way (see
  [Android](#android-readable-stack-traces)). Apple dSYMs upload through the
  current `sentry-cli debug-files upload` flow (see
  [Apple native symbols](#apple-native-symbols)). Commit association
  (`setCommits`) is accepted and discarded — Faultline tracks no repositories.
- **Deterministic grouping** — events fingerprint into issues across releases, with
  per-project rules when the default grouping is wrong, plus manual issue merge.
- **Data scrubbing** — on by default: passwords, tokens, card numbers and user IPs
  are replaced with `[Filtered]` before an event is stored, plus per-project and
  regex rules for all projects (see [Data scrubbing](#data-scrubbing)).
- **Inbound filters** — drop browser noise (cross-origin `Script error.`,
  extension frames, crawlers and headless browsers) and events matching your own
  rules before they are stored, with a drop count per filter (see
  [Inbound filters](#inbound-filters)).
- **Triage** — resolve, ignore, reopen, assign, rename, and merge, with automatic
  reopen when a resolved issue recurs. *Resolve in a version* names the one with the fix:
  events of older versions are counted but keep the issue resolved, and one from that
  version or a newer one reopens it. Build numbers are not compared, a pre-release is
  older than its version, and an event whose release holds no version reopens the issue.
  An open issue you have read becomes unread again on its next event. A renamed issue
  shows its new title in the list, on its page, in notifications and over MCP until you
  reset it; search matches both the new and the computed title.
  *History* on the issue's page lists every change of status, title and assignee and
  every merge, with the value before and after, who made it, and whether it came through
  the dashboard, MCP or a Telegram button. `GET /api/v1/issues/<id>/changes` returns the
  same, 50 changes at a time (`before` takes the answer's `next_before`), with the id of
  the API token or the connected app behind a change over MCP. A merged issue brings its
  history along and takes no more changes of its own. What Faultline does on its
  own, such as reopening a resolved issue, is not listed, nor are changes made before the
  upgrade.
  The issue list refreshes itself every 30 seconds while its tab is visible:
  loaded rows update in place, and issues that rose to the top appear behind an
  *N new* button rather than reordering the list under the cursor. The
  *Auto-refresh* toggle is remembered per browser.
  `filename:cart.js` in the search box (or `filename=` on
  `GET /api/v1/projects/{slug}/issues` and `/api/v1/issues`) keeps issues whose
  culprit or a stack frame's file name contains it, case-insensitively; `*` is a
  wildcard within one file name and `filename:!vendor/` excludes. The file names
  are those the SDK sent, so minified JavaScript matches its bundle names; an
  issue created before the upgrade matches by file name from its next event on.
  *Filters* above the list unfolds the level, *Only unseen*, environment, release,
  *Device* and *OS* filters and a *More filters* menu with the other fields the
  project's events carry, so a mobile project sees many and a backend one
  few: from the event's contexts the device family, manufacturer, architecture,
  simulator, orientation, connection type, online and low-memory state, locale,
  OS name and whether it is rooted, app version, build, identifier, build type and
  foreground state, runtime and browser, plus your own tags. Context fields act
  as ordinary tags (`tag=app.version:2.4.0` on the same endpoints) in channel tag
  filters and grouping rules too; a tag the SDK sets under the same name wins,
  and data scrubbing applies to them. Fields other than the device model and OS
  are read from events received after the upgrade; earlier events are not
  backfilled.
  *Saved filters* name the list's current filters for a project or for *All
  issues*; a project's saved filter can be shared with everyone who can read the
  project, and only its author can delete it. *All projects* in the project
  switcher opens *All issues*, one stream of every project you can access;
  environment, release, and tag pickers stay per project, because tag values
  belong to a project. *Projects* shows for each project the unresolved issues seen in
  14 days and how many of them are new in 24 hours (`GET /api/v1/issues/counts`). Owners can delete issues one at a time, by selection, or every
  issue matching the list's filters; deletion takes the issue's events with it (they
  disappear at once and are purged from storage in the background) and cannot be
  undone. A later event with the same fingerprint opens a new issue.
- **Notifications** — Telegram, Slack, Discord, Teams, Google Chat, ntfy, Gotify
  or Zulip messages, or a webhook call, when an issue first appears, a resolved
  one recurs, or one receives N events in M minutes (see
  [Notifications](#notifications)), with Resolve and Ignore buttons in Telegram
  and personal Telegram messages when an issue is assigned to you (see
  [Telegram buttons and personal messages](#telegram-buttons-and-personal-messages)).
- **Issue trackers** — create a task from an issue in Linear, GitHub, GitLab, Jira,
  YouTrack or any tracker with an HTTP API, or attach one that exists (see
  [Issue trackers](#issue-trackers)).
- **Issue detail** — occurrence charts, tag facets, event paging, request timelines,
  http(s) links in event messages and exception values opening in a new tab,
  browser stack traces symbolicated from uploaded source maps, and Android stack
  traces retraced from uploaded ProGuard/R8 mappings, and Apple native frames
  symbolicated from uploaded dSYMs.
- **User feedback** — what users send through the SDKs' feedback widget or API
  shows on the issue of the error it names (see [User feedback](#user-feedback)).
- **MCP for AI assistants** — Claude Code, Cursor and other MCP clients search and
  read issues through `/mcp`, with the same project access as the signed-in user,
  and resolve, ignore, assign, rename or merge them when you give the connection
  write access; an agent that works unattended gets an account of its own, read-only by default; over a separate admin connection, an owner's assistant creates
  projects and sets up filters, scrubbing and alerts
  (see [MCP](#mcp)). A copyable prompt sets up the SDK with a coding assistant
  (see [AI assistant prompts](#ai-assistant-prompts)).
- **Single sign-on** — any OpenID Connect provider, with Google Workspace and
  Zitadel presets and several providers at once, next to password accounts (see
  [Single sign-on](#single-sign-on-openid-connect)).
- **Two-factor authentication** — authenticator-app codes and recovery codes for
  password accounts (see [Two-factor authentication](#two-factor-authentication)).
- **Explicit operations** — no implicit migrations, no implicit accounts.
- **Prometheus metrics** — ingest, spill, notification and pool metrics on a
  separate, opt-in listener (see [Metrics](#metrics)).

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/issue-detail-dark.png">
  <img alt="Issue detail: stack trace, breadcrumbs, events over time and affected users" src="docs/screenshots/issue-detail-light.png">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/project-keys-dark.png">
  <img alt="Project ingest key with its DSN and the SDK snippet" src="docs/screenshots/project-keys-light.png">
</picture>

## How Faultline compares

Faultline covers error tracking and nothing else. Choose it when you want:

- Sentry SDKs reporting to something you run yourself, with one container and a
  PostgreSQL/TimescaleDB database instead of self-hosted Sentry's Kafka,
  ClickHouse, Redis and a dozen services.
- Readable mobile and browser stack traces from the standard Sentry tooling:
  source maps, ProGuard/R8 mappings and Apple dSYMs uploaded with `sentry-cli` or
  the Sentry Gradle and bundler plugins.
- AI assistants reading production errors through MCP, limited to the projects
  the signed-in user can see.
- Team sign-in through Google Workspace, Zitadel, Okta, Keycloak or any other
  OIDC provider, with access limited to the domains or groups you allow.

It does not do, and a broader tool such as Sentry or GlitchTip may suit you better
if you need:

- **Performance monitoring.** Transactions are kept only as spans for the request
  timeline on an issue; there are no performance dashboards.
- **Uptime and cron monitoring.** GlitchTip, for one, includes uptime checks.
- **Session replay, profiling, release health.** These envelope items are
  accepted and discarded.
- **Email notifications.** Alerts go to chat and push services or a webhook.
- **A hosted plan.** Faultline is self-hosted only.

## Quickstart

Needs only Docker. Five minutes to a first issue in the dashboard.

```sh
cp .env.example .env
docker compose up --build -d
```

Create the schema and the first account. Neither happens automatically:

```sh
docker compose exec faultline faultline migrate up
docker compose exec faultline faultline migrate version   # must end with "clean"
docker compose exec faultline faultline user create --email admin@example.com --name "Administrator"
```

The last command prompts for a password (12 characters minimum) without echoing
it. This account is an **owner**, so it reaches every project unconditionally.
Now sign in at **http://localhost:8080**, create a project, and create an
ingest key under its **Settings → SDK setup & keys** — the dashboard shows that key's DSN
right next to it.

A **member** account is different: it reaches a project only through a group
that has been granted it, and there is no seed group, so a member with no
group sees no projects. `faultline user create` only ever produces an owner —
create a member from the dashboard's **Administration → Users** screen (or
[invite one by link](#inviting-users-by-link)), then grant it a project:

```sh
docker compose exec faultline faultline group create --name backend
docker compose exec faultline faultline group members --name backend --add member@example.com
docker compose exec faultline faultline group projects --name backend --add web
```

Send an event with that key's DSN and watch it appear in the project's stream:

```sh
curl -i "http://localhost:8080/api/1/envelope/?sentry_key=$FAULTLINE_KEY" \
  --data-binary $'{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc"}\n{"type":"event"}\n{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc","level":"error","message":"hello from curl","exception":{"values":[{"type":"DemoError","value":"hello from curl"}]}}\n'
```

Replace `1` with your project's numeric id (the last segment of the DSN) and
`$FAULTLINE_KEY` with the key's public value. A `200` with `{"id":"…"}` means it
was accepted. This same DSN is what you paste into any Sentry SDK's `init` call.

The key is read from the `X-Sentry-Auth` header first, then from the
`sentry_key` query parameter. A request with neither, which is what an SDK
configured with the `tunnel` option sends once your own endpoint forwards the
envelope unchanged to `/api/<project id>/envelope/`, is authenticated by the
`dsn` in the envelope header: its public key is used, and its project id must
match the one in the path, otherwise the request is rejected with `401`. The
DSN's host is not compared, so the tunnel may forward through any proxy.

SDKs released before envelopes post one JSON event to the legacy
`POST /api/<project id>/store/` instead. Faultline accepts it as a one-event
envelope: the same key authentication (`X-Sentry-Auth` or `sentry_key`; a store
body has no `dsn`, so a request with neither gets `401`), allowed domains, rate
limits, inbound filters, durable ingestion and metrics, and the same `200`
`{"id":"…"}`. The body may be sent plain or with `Content-Encoding: gzip` or
`deflate` (zlib); any other encoding gets `415`, and the base64-wrapped bodies of
very old raven clients are not read. An event without an `event_id` is given
one, and an event with `"type":"transaction"` is stored as a transaction.

## CSP reports

Browsers report Content Security Policy violations to
`POST /api/<project id>/security/?sentry_key=<public key>`, the endpoint
Sentry's *Security Headers* setup points them at. Point the policy at it with
either directive, or both while browsers move from one to the other:

```http
Content-Security-Policy: default-src 'self'; report-uri https://faultline.example.com/api/1/security/?sentry_key=<public key>; report-to csp-endpoint
Reporting-Endpoints: csp-endpoint="https://faultline.example.com/api/1/security/?sentry_key=<public key>"
```

Use `Content-Security-Policy-Report-Only` to collect violations without
blocking anything. `report-uri` posts one `application/csp-report` body
(`{"csp-report": {…}}`); `report-to` posts an `application/reports+json` batch
of Reporting API reports, of which those with `"type":"csp-violation"` are read
and the rest skipped. `application/json` is accepted too; any other content type
gets `415`. Add `&sentry_environment=<name>` and `&sentry_release=<version>` to
the URL to tag every report from that page.

Each violation becomes an event titled as Sentry titles it (`Blocked 'script'
from 'cdn.example.com'`, `Blocked inline 'style'`), tagged `effective-directive`,
`blocked-uri` (without its query string) and `blocked-host`, with the page in
`request.url` and the report under `csp`. Events group on the directive and the
blocked host (or scheme, or `'self'` for inline code), so a third-party script
that a policy blocks on every page is one issue, not one per page or per file.
The issue page shows the effective directive, the blocked and document URIs, the
source file and line, the disposition and the policy.

Violations caused by browser extensions and browser-internal pages are dropped
before anything else: a report whose blocked URI, source file or document URI
uses an extension or browser scheme (`chrome-extension`, `moz-extension`,
`safari-extension`, `safari-web-extension`, `ms-browser-extension`,
`edge-extension`, `chrome`, `about`, `resource` and the others in Sentry's
default CSP filter list) is never stored and costs no rate-limit unit; a
request that holds nothing else still costs the one unit every request does.
Everything else goes
through the same admission as an SDK event: key authentication, allowed
domains, the key's and the project's rate limits (one unit per violation),
inbound filters, data scrubbing and durable ingestion. The body is capped at
1 MiB, as in Sentry; a larger one gets `413`, a body that is not JSON or not a
security report gets `400`, and a report naming no known directive is refused
when sent alone and skipped inside a batch. The CORS preflight a `report-to`
batch needs is answered like the envelope endpoint's.

## SDK setup

The dashboard's project setup screen offers a snippet per platform: browser and
JavaScript frameworks, Android, Python (Django, FastAPI, Flask), Go, Ruby (Rails),
PHP (Laravel, Symfony), Rust, and Scala (through the Java SDK). Python, Go, Ruby,
PHP, Rust and Scala were verified with events captured from the real SDKs, replayed
in the Go tests; see
[internal/ingest/testdata/sdk/README.md](internal/ingest/testdata/sdk/README.md)
for how that works and what it does not cover, notably framework-specific payloads.

## Data scrubbing

Scrubbing is on by default for every project: before an event is stored, values
under keys such as `password`, `token`, `api_key`, `auth` or `cookie`, card
numbers, and the event's `user.ip_address` (unless the project stores user IPs)
are replaced with `[Filtered]`. Owners add sensitive fields, safe fields, or turn
it off per project under *Data scrubbing*.

Owners can also add regex rules that replace matches in any string (a bot token
in a URL, an account number in a message), from a preset gallery or as a custom
pattern, previewed through the server's own scrubber: per project under *Data
scrubbing*, or for every project under *For all projects →
Data scrubbing*. Rules for all projects still apply to a project that turns scrubbing off.

Rules added in the dashboard run before the built-in scrubbing, so they see the
original text. A rule an assistant adds over an [admin MCP connection](#admin-connection)
runs after both, on the same text as other rules added that way, so it cannot uncover a
card number, a `password=` pair or anything another rule redacts; where two such rules
overlap, the whole span becomes `[Filtered]`. The dashboard says so on the rule. In the
API such a rule has `"after_built_ins": true`: send the field back when you save the
rules, or the rule moves before the built-in scrubbing.

Events stored earlier are not rewritten, and with durable ingestion the raw
envelope stays in the spill log until it is persisted. A stored rule that no
longer validates (for example a hand-edited row) makes ingest fall back to the
built-in scrubbing and report an error for each envelope until the rule is fixed.

## Data retention

Events and user feedback are kept for 30 days and request spans for 7, then
TimescaleDB drops them a whole chunk at a time. Set
`FAULTLINE_EVENT_RETENTION_DAYS` and `FAULTLINE_SPAN_RETENTION_DAYS` (1 to 3650)
to change that (user feedback follows the event setting), and apply the change
explicitly, like a schema change:

```sh
docker compose exec faultline faultline migrate up
```

`migrate up` replaces only a policy whose interval differs from the setting and
prints each one it changed (`events retention: 30 days -> 14 days`). Restarting
the server does not touch the policies; while one differs from the setting, the
server says so at startup. Shortening retention drops the older events on the
policy's next run.

An issue outlives its events. Its status, assignee, tag counts and event total
stay, and the occurrence charts keep their hourly counts for the full 90 days
even when events expire sooner. Once every event of an issue has expired, its
page says it has no stored events.
## Allowed domains

Owners can list the sites a project accepts browser events from, under
*Allowed domains* on the project's **Filters & limits** page or with
`PUT /api/v1/projects/<slug>/allowed-domains` (`{"allowed_domains": [...]}`), so
another site that copied the DSN from your page source cannot send events with
it. Each entry is a
host (`app.example.com`, `localhost`, an IPv4 address) or `*.example.com` for
every subdomain of example.com — but not example.com itself; ports are ignored,
and a pasted URL is reduced to its host. An empty list, the default, accepts
every site.

A request's `Origin` header is checked, or its `Referer` when it has no
`Origin`; one from an unlisted site, or with `Origin: null`, gets `403`
`{"detail":"origin not allowed"}` before its body is read. A request with
neither header, which is what server SDKs send, is always accepted: the list
keeps other websites out, not a client that can set any header it likes. A CORS
preflight that carries the `sentry_key` query parameter is refused the same way.
A tunnelled envelope authenticated only by the `dsn` in its header is checked
after it is decoded, once its key is known. Changes apply within about 30
seconds.

## Project rate limit

Each ingest key has its own rate limit, set when the key is created. An owner
can also cap the whole project, across all of its keys, under *Project rate
limit* on the project's **Filters & limits** page or with
`PUT /api/v1/projects/<slug>/rate-limit`
(`{"event_rate_limit_per_minute": 600}`, or `null` for no cap, the default; 1 to
1,000,000). The cap is a token bucket that refills at the set number of events a
minute and holds at most that many, so after a quiet minute that many can arrive
at once. A request must fit both the key's bucket and the project's; when the
project's is short, nothing is charged to the key, and the SDK gets the same
`429` with `Retry-After` and `X-Sentry-Rate-Limits` as for a key limit, with
`project` instead of `key` as its scope. Every event and feedback item of an
envelope counts, and an envelope without any counts as one. Changes apply within
about 30 seconds.

## Spike protection

Spike protection drops a project's error events once they pass a multiple of its
usual rate, so one broken release cannot flood storage and alerts. The usual rate
is the project's average of accepted error events an hour over the last 7 days;
the limit is that average times the multiplier (10 by default), never below a
minimum (1,000 events an hour by default), and it applies to the error events of
the last 60 minutes. Until a project has a day of history only the minimum
applies. Upgrading fills the last week from stored events, so existing projects
have a usual rate from the start.

An envelope that would pass the limit is refused whole with `429`,
`Retry-After: 60` and `X-Sentry-Rate-Limits: 60:error;default:project:spike_protection`:
a Sentry SDK stops sending errors for a minute and keeps sending transactions and
sessions, which spike protection does not count. A transaction in the same
envelope as a refused error is lost with it. Only error events count, after the
key and project rate limits and before deduplication and inbound filters, so
duplicates and filtered events count too.

Protection is on for every project by default. Owners change it under *Spike
protection* on the project's **Filters & limits** page, or with
`PUT /api/v1/projects/<slug>/spike-protection`
(`{"enabled": true, "multiplier": 20, "floor_per_hour": 500}`; `null` or a missing
field follows the default for all projects; the multiplier is 2 to 1,000, the minimum 1 to
10,000,000). `GET` on the same path also returns the usual rate, the current
limit, the events of the last hour and the 10 latest spikes with how many events
each dropped. The defaults for all projects are set with:

| Variable | Default | |
|---|---|---|
| `FAULTLINE_SPIKE_PROTECTION_ENABLED` | `true` | whether projects without their own setting are protected |
| `FAULTLINE_SPIKE_PROTECTION_MULTIPLIER` | `10` | the multiple of the usual rate, 2 to 1,000 |
| `FAULTLINE_SPIKE_PROTECTION_FLOOR_PER_HOUR` | `1000` | the minimum limit, 1 to 10,000,000 |

A spike starts with its first dropped event and ends after an hour without one;
each start notifies the channels that chose event spikes, once (see
[Notifications](#notifications)). Each instance counts the events it admits and
adds them to the database every 10 seconds and at shutdown, and reads every
instance's total back at the same time, so with several instances the limit can
be passed by what the others admitted in the last 10 seconds. A restarted instance
admits a project's events until its first read. Counts are kept for 8 days and
ended spikes for 30. Settings changes apply within about 30 seconds, like the
rate limits.

## Inbound filters

Owners drop events before they are grouped or stored under *Filters & limits* in
a project's settings. The SDK still gets the same `200` and event id as for a
stored event, so it does not retry. Three built-in filters are off until an owner
turns them on:

- **Cross-origin script errors** — `Script error.` (or `Script error`) with no
  stack trace, which the browser sends in place of an error from a script on
  another origin.
- **Browser extensions** — the frame an exception was thrown from is in
  `chrome-extension://`, `moz-extension://`, `safari-extension://`,
  `safari-web-extension://`, `ms-browser-extension://`, `edge-extension://`,
  `chrome://` or `resource://` code.
- **Bots, crawlers and headless browsers** — the event's `request.headers`
  `User-Agent` names a known search, AI or social crawler, an uptime or
  performance checker (Pingdom, Lighthouse), `HeadlessChrome` or PhantomJS, or
  reads `(compatible; …bot…)`. HTTP libraries such as `curl` or `okhttp` are not
  matched: a server-side event carries the user agent of the request it served.

Custom rules match an exception type, a message (the event message and every
exception value in the chain), a release, the `User-Agent` header, or the
environment. A pattern is either a glob in the grouping-rule syntax (exact,
`prefix*`, `*suffix` or `*contains*`, case-sensitive) or an RE2 regular expression
that matches anywhere (`(?i)` ignores case). A glob of `*` alone and a regex that
matches an empty string are refused, since either would drop every event; a
project holds at most 50 rules.

Each filter shows how many events it dropped and when it last did. Counts are
kept in memory and written to the database every 10 seconds and at shutdown, so a
crash loses at most the last interval; removing a filter clears its count.
Changes apply within about 30 seconds. Filters run after deduplication, so an SDK
retry of a dropped event is not counted twice, and only on error events:
transaction spans are not filtered. A filtered event is still charged to the
key's rate limit, and with durable ingestion, where filtering happens when the
spill log is replayed, it is still written to the spill log.

## User feedback

Faultline stores the feedback Sentry SDKs send: the `feedback` envelope item of
the User Feedback API (`Sentry.captureFeedback`, the feedback widget) and the
legacy `user_report` item. Each submission keeps its message, the name, contact
email and page URL the user gave, its environment and release; screenshots and
other attachments sent with it are discarded. The name and email fall back to the
event's `user` context, as in Sentry.

Feedback that names an event (`associated_event_id`, or the `user_report`'s
`event_id`) is shown under *User feedback* on that event's issue, whichever of
the two arrives first: an event stored up to 24 hours before its feedback, or any
time within 7 days after it, is linked. Feedback that names no event, or whose
event never arrives, is listed only for the project. It moves with its issue on a
merge and is deleted with it.

Data scrubbing applies to the stored text as to an event's message: secrets and
card numbers are replaced, and so is a field whose name (`name`,
`contact_email`, `message`, `url`) the project lists as sensitive. An email is
otherwise stored as sent, like `user.email` in an event. A blank message is
ignored and one longer than 4096 characters rejects the envelope, as Sentry does.
Feedback is kept as long as events (`FAULTLINE_EVENT_RETENTION_DAYS`).

`GET /api/v1/issues/<id>/feedback` and `GET /api/v1/projects/<slug>/feedback`
return the newest submissions and their total, `limit` up to 100 (default 50).
Sentry's deprecated `POST /api/0/projects/<org>/<project>/user-feedback/` web API
is not provided.

## Android: readable stack traces

R8 and ProGuard rename classes and methods, so an Android crash arrives as
`a.b.c`. Upload the build's `mapping.txt` and Faultline retraces the frames each
time an issue is opened. Events are stored as the SDK sent them, and grouping and
fingerprints still see the obfuscated names.

Uploads authenticate with a per-project **artifact token**. An owner creates one
on the project's *Debug files* screen, and the raw token is shown once, at
creation; the list afterwards shows only a prefix. The same is available over the
API with `POST /api/v1/projects/<slug>/artifact-tokens` and a JSON body of
`{"name": "gradle"}`, whose reply carries the `raw_token`.

With the Sentry Android Gradle plugin, point it at Faultline. `org` must be set
but Faultline ignores its value, and `projectName` is the project slug:

```kotlin
sentry {
    url = "https://faultline.example.com"
    org = "faultline"
    projectName = "web"
    // export SENTRY_AUTH_TOKEN=<raw_token>
}
```

The plugin uploads the mapping by default. Or upload one by hand:

```sh
SENTRY_AUTH_TOKEN=<raw_token> sentry-cli --url https://faultline.example.com \
  upload-proguard --org faultline --project web path/to/mapping.txt
```

Both `sentry-cli` 2.x (one multipart request) and 3.x (chunked) work; the protocols
were recorded from 2.58.6 and 3.8.0. The Gradle plugin runs whichever `sentry-cli`
it bundles, which was not tested. A frame is retraced only when its event names the
mapping in `debug_meta` (`{"type": "proguard", "uuid": …}`), which the SDK does from
the `sentry-debug-meta.properties` the plugin or `upload-proguard --write-properties`
generates. Source file names come from the SDK, or are guessed as `<Class>.java`, so
a Kotlin frame can show a `.java` name.

A mapping is capped at 200MB uncompressed and, once uploaded, is immutable: a
second upload naming the same mapping UUID with different content is rejected.

Every release build uploads a mapping under a new UUID, local builds included,
so each project keeps only its 30 most recently used mappings, and separately
its 30 most recently used native debug files; older ones are deleted as new
ones arrive. A crash retraced or symbolicated with a file counts as a use, as
does re-uploading it, so the build your users run outlives a run of local
builds. Set `FAULTLINE_DEBUG_FILE_RETENTION` to change the count, or to `0` to
keep everything.

Each project may store 1 GiB of source maps, mappings, and native debug files
combined, counted as stored (gzip-compressed) bytes; an upload that would
exceed it is refused with `413`. Re-uploading content the project already holds
always succeeds. Set `FAULTLINE_ARTIFACT_QUOTA_BYTES` to change the cap, or to
`0` to remove it.

## Apple native symbols

Faultline accepts the Mach-O files inside Apple dSYM bundles through the
current chunked debug-file protocol. Create an artifact token for the target
project, then run:

```sh
SENTRY_AUTH_TOKEN=<raw_token> sentry-cli --url https://faultline.example.com \
  debug-files upload --org faultline --project web path/to/App.app.dSYM
```

Thin and universal Mach-O files are supported. Each architecture is indexed by
its embedded `LC_UUID`; filenames are never trusted as debug identifiers, and a
universal file is stored and charged only once. When an event's
`debug_meta.images` names that UUID, Faultline translates `instruction_addr`
from the reported image load address and resolves the best available function,
source file, and line from DWARF while leaving the stored event unchanged.

Uploads are project-scoped and immutable by UUID. Re-uploading identical
content is a no-op; different content under an occupied UUID is rejected.
Retention and the quota apply as for [ProGuard mappings](#android-readable-stack-traces).
Faultline does not provide stack walking, source bundles, BCSymbolMap handling,
Apple system symbols, or the legacy `upload-dsym` endpoint.

## Notifications

Owners add channels per project under *Notifications*. Each type needs only what
its service asks for:

- **Telegram**: a bot token from [@BotFather](https://t.me/BotFather) and a chat
  id or `@channel` username; add the bot to the chat first.
- **Webhook**: any URL, with an optional signing secret, custom headers and body
  template (see below).
- **Slack**: an incoming webhook URL. Mattermost and Rocket.Chat incoming webhooks
  take the same format.
- **Discord**: a channel webhook URL.
- **Microsoft Teams**: the URL of a Teams workflow built from the *Post to a
  channel when a webhook request is received* template. The message is an
  Adaptive Card (version 1.2).
- **Google Chat**: a space's incoming webhook URL.
- **ntfy**: the topic URL (`https://ntfy.sh/my-alerts`, or a topic on your own
  server), plus an access token for a protected topic.
- **Gotify**: the server URL and an application token.
- **Zulip**: the server URL, a bot's email and API key, and the stream and topic
  to post to.

Every type except the webhook sends a ready-made message: the trigger, the
project, the issue title and location, its level and environment, the threshold
for a frequency alert, and a link to the issue. Text from the issue cannot mention everyone: Slack's `<` and `>` are
escaped, Discord messages allow no mentions, Google Chat's `<` and `>` are
replaced with `‹` and `›`, and Zulip shows the title in a code block.

An owner can also add channels for all projects under *For all projects →
Notifications*: each serves every project, including ones created later, or the
projects it lists, with the same types, triggers and filters as a project's own
channel. A project's mute rules apply to these channels too, and their messages
name the issue's project. There can be up to 20 such channels, and deleting a
project drops it from their lists. Members never see them.

Each channel chooses new issues, regressions (a resolved issue seen again), or
both, a minimum level, and optionally a list of environments. *Test* sends a
sample message right away and shows the destination's own error if it refuses.

A channel can also be told when someone resolves, ignores or reopens an issue
(from the dashboard, an MCP client or a Telegram button alike; setting the status
an issue already has sends nothing), and when a project receives the first event
of a new release. Each is chosen per channel, off by default. A channel also
hears when spike protection starts dropping a project's events, once per spike;
that is on by default, for existing channels too, and has no issue, so the
level, environment, tag and mute filters do not apply to it. A status change
respects the minimum level, and its environment and tag filters are judged on the
issue's latest event, which the message links to. A new release ignores the
minimum level; its filters are judged on the events of that release in the batch
that brought its first one, and the message names the release and links to that
event's issue. A release that exists before any event, as one a source map upload
creates does, is announced on its first event; releases that existed before the
upgrade are not announced. Telegram buttons under a resolve or ignore message
offer *Unresolve*.

A channel can also require tags: with `customer = acme-*` it is notified only
when the event that triggered the notification has a `customer` tag starting
with `acme-` (`*` stands for any text; with several filters, every one must
match). Like the environment filter, it is judged on the events that created or
reopened the issue, and the notification links to the first of them that
matches both; the `environment` and `release` tags are the event's own. For a
frequency alert it is judged on the event that reached the threshold, while the
count still covers every event in the channel's environments.

Mute rules silence notifications about matching issues. A rule names a field
(the issue's title, its culprit, or its exception type, the part of the title
before the first `: `, as in `TypeError` for `TypeError: x is undefined`) and a
Go [RE2](https://github.com/google/re2/wiki/Syntax) pattern searched anywhere in
it, case-sensitive unless it starts with `(?i)`. Rules on a channel mute that
channel; rules under *Notifications → Mute rules* mute every channel of the
project. A title or culprit rule matches the raw value or the one the dashboard
shows. A muted delivery is dropped when it is due, without being sent and without
changing the channel's last delivery; the rules in force then decide, so a rule
added later also silences what is still queued. Test messages are never muted.
Up to 20 rules per channel and per project, each up to 500 characters.

A channel can also send a frequency alert: when an unresolved issue receives a
set number of events (1 to 100,000) within a window of 1 to 1,440 minutes. Only
events in the channel's environments count, and the issue must meet its minimum
level. After an alert, the same issue does not alert that channel again until a
window has passed, however long the burst lasts. An ignored issue never alerts.
The window is measured by when the server received each event, so a burst
replayed from the durable ingestion spill log after an outage still alerts. The count is taken from the stored events when a
batch is written, so it is exact across restarts and several instances; the
message says the threshold was reached ("100 events in 10 minutes"), not how far
past it the issue went.

The environment filter is judged on the events that created or reopened the
issue: an issue first seen in `staging` does not notify a `production`-only
channel, and later production events for it do not either, because the issue is
no longer new.

A Telegram channel can send through a proxy, for a server that cannot reach
`api.telegram.org` directly: an `http://`, `https://`, `socks5://` or
`socks5h://` URL, with `user:password@` if the proxy requires it, for example
`socks5://bot:secret@proxy.example.com:1080`. With SOCKS5 the proxy resolves
`api.telegram.org` itself. MTProto proxy links (`tg://proxy?...`) do not work:
they carry Telegram's app protocol, not the HTTPS Bot API. The proxy address is
checked like a webhook URL (see below), so a proxy on the same Docker network
needs `FAULTLINE_NOTIFY_ALLOW_PRIVATE=true` or its network in
`FAULTLINE_NOTIFY_ALLOWED_NETWORKS`, and one on loopback needs its address there.
The password is stored like the bot token and shown masked.

Set `FAULTLINE_PUBLIC_URL` (for example `https://faultline.example.com`) to put a
link to the issue in each message; without it messages carry no link. The same
setting turns on OAuth sign-in for MCP clients (see [MCP](#mcp)).

Delivery is at least once. The notification is queued in the same transaction
that creates or reopens the issue, or stores the events that reach a threshold, then sent in the background and retried with
backoff (30s doubling to an hour, or longer if the destination's `Retry-After`
asks for it) for up to 8 attempts. A rejection that retrying cannot fix, such as
a bad token or a 404, is not retried. The latest failure is shown on the
channel, and *Deliveries* on a channel lists its last 100 send attempts, test
messages included: when, which event, the HTTP status, the first 2 KiB of the
reply and the error, and whether it was delivered, will be retried or was given
up. A reply that echoes the request back has the channel's secret, URL, header
values and proxy password blanked; each new attempt drops the oldest beyond 100. Bot tokens, signing secrets, access tokens, API keys and webhook header
values are stored in the database in plain text and are never returned by the
API: a channel only says whether a secret is set and names its headers. Changing
a Gotify, ntfy or Zulip channel's URL needs the token entered again, and a
webhook's URL its header values, so a stored credential is never sent to an
address it was not saved for.

### Telegram buttons and personal messages

A Telegram channel can put **Resolve** and **Ignore** buttons under each message
(*Resolve and Ignore buttons* on the channel). A press is honoured only from a
Telegram account linked to a Faultline user who can see the issue's project,
with exactly the access that user has in the dashboard; anyone else gets a
refusal. The message is then edited to show the new status and who set it, and
offers **Unresolve**. Each button carries the issue and the action signed with a
key the server keeps in the database, so it cannot be edited into another issue
or action, or replayed through another bot.

Faultline reads the presses by long polling (`getUpdates`), so the server needs
no public URL; outbound requests go through the channel's proxy. **A bot with
buttons must be used by Faultline alone**: Telegram gives each update to one
reader and refuses `getUpdates` while the bot has a webhook, so another program
on the same bot either misses updates or stops Faultline from seeing them (the
server logs `HTTP 409` then and retries every minute). Faultline never removes a
webhook itself. With several Faultline instances, one of them polls each bot at
a time.

Accounts are linked through an instance bot, which also sends personal
messages; without it nobody can link, so the buttons answer every press with a
refusal:

```
FAULTLINE_TELEGRAM_BOT_TOKEN=123456789:AA...   # from @BotFather; a bot nothing else uses
FAULTLINE_TELEGRAM_PROXY=socks5://user:password@proxy.example.com:1080   # optional
```

Each user links their account under *My account → Telegram messages*: *Link
Telegram* opens `https://t.me/<bot>?start=<code>`, and pressing *Start* links
the account. The code works once, for 10 minutes, only in a private chat with
the instance bot, and only its SHA-256 is stored. Channel bots do not take
codes: whoever created a channel's bot holds its token and could read a code
sent to it. One Telegram account belongs to one Faultline user; linking it
again moves it. *Unlink* ends it.

A linked user gets a personal message when an issue is
assigned to them by someone else (on by default), and can pick projects whose new
issues and regressions they also get. A personal message is queued in the same
transaction as the assignment or the new issue and retried like a channel's; one
for a user who has since been deactivated or lost access to the project is
dropped. A user who has never pressed *Start* in the instance bot cannot be
messaged by it; such a message is dropped and logged.

A webhook receives `POST` with a JSON body:

```json
{
  "event": "issue.new",
  "delivery_id": 42,
  "sent_at": "2026-10-15T09:30:00Z",
  "project": { "slug": "shop", "name": "Shop" },
  "issue": { "id": 7, "title": "TypeError: x is undefined", "culprit": "app.js", "level": "error", "url": "https://faultline.example.com/shop/issues/7?environment=production&event=0b7e3a52-8c5e-4c43-9a4e-6f0a3f0f2b11" },
  "environment": "production",
  "event_id": "0b7e3a52-8c5e-4c43-9a4e-6f0a3f0f2b11",
  "threshold": null,
  "release": null,
  "spike": null
}
```

`event` is `issue.new`, `issue.regression`, `issue.escalation` (an ignored issue
is back), `issue.threshold`, `issue.resolved`, `issue.ignored`,
`issue.unresolved`, `release.new` or `project.spike`, also sent as the `X-Faultline-Event` header;
`release` names the release of a `release.new` event and is `null` otherwise;
`issue.url` is `null` without a public URL. An `issue.threshold` delivery
carries the rule it reached, `"threshold": {"count": 100, "window_minutes": 10}`,
its `event_id` is the newest event of the batch that reached it, and
`environment` is that event's; every other event sends `"threshold": null`.
`event_id` is the event that created or reopened the issue, and `issue.url`
opens the dashboard on that event under that environment; it is `null` for a
delivery queued before the server recorded it. A `project.spike` delivery has
`"issue": null` and `"spike": {"limit_per_hour": 870, "baseline_per_hour": 87, "url": "…/shop/settings/filters#spike-protection"}`,
where `baseline_per_hour` is `null` while the project has less than a day of
history; every other event sends `"spike": null`. A retry
repeats the same `X-Faultline-Delivery` id, so a receiver can drop duplicates.
With a signing secret set, `X-Faultline-Timestamp` carries Unix seconds and
`X-Faultline-Signature` is `sha256=` followed by the hex HMAC-SHA256, under the
secret, of the timestamp, a `.`, and the raw body. Redirects are not followed.

To feed a service that expects its own format, give the webhook a body template
and custom headers. Headers (up to 10, for example `Authorization: Bearer …`)
are sent with every request; the `X-Faultline-*` headers, `Host`, `User-Agent`
and the connection headers cannot be set. A `Content-Type` header replaces
`application/json`. The template is a Go
[`text/template`](https://pkg.go.dev/text/template) rendered for each delivery,
and is checked when the channel is saved: it must render for a sample issue,
and, while the body is sent as JSON, render valid JSON. It can read:

- `.Event` (`issue.new`, …, `release.new`, `project.spike`), `.Trigger` (`new`, `regression`,
  `escalation`, `threshold`, `resolved`, `ignored`, `unresolved`, `release`,
  `spike`, `test`), `.Headline` (`New issue`, …), `.DeliveryID`, `.SentAt`
  (RFC 3339);
- `.Project.Slug`, `.Project.Name`, `.Project.Emoji`;
- `.Issue.ID`, `.Issue.Title`, `.Issue.Culprit`, `.Issue.Level`, `.Issue.URL`
  (empty without a public URL);
- `.Environment`, `.EventID` (either may be empty);
- `.Threshold.Count`, `.Threshold.WindowMinutes` (zero unless the event is
  `issue.threshold`);
- `.Release` (empty unless the event is `release.new`);
- `.Spike.LimitPerHour`, `.Spike.BaselinePerHour` (zero unless the event is
  `project.spike`; the baseline is also zero while unknown). For a spike,
  `.Issue.Title` states the limit, `.Issue.Level` is `warning` and `.Issue.URL`
  links to the project's spike protection settings;
- `.Text`, the whole message as plain text, as ntfy shows it.

`{{json .Issue.Title}}` writes a value as JSON, quotes included, so issue text
cannot break the body; `{{truncate 100 .Issue.Title}}` shortens a string. For
example, a Rocket.Chat-style receiver:

```
{"text": {{json .Text}}, "alias": "Faultline", "level": {{json .Issue.Level}}}
```

`range`, `define` and `template` are refused, and a body over 64 KiB fails the
delivery. With a signing secret, the signature covers the rendered body.

The request leaves from the Faultline server, which can reach what an outside
caller cannot, so no channel URL (webhook, Slack, Discord, Teams, Google Chat,
ntfy, Gotify or Zulip) is allowed to point inside. The operator opens what a
receiver needs with two settings:

- `FAULTLINE_NOTIFY_ALLOW_PRIVATE=true` opens every private range
  (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `fc00::/7`,
  `100.64.0.0/10`): a receiver on the same network, such as n8n, Mattermost or
  an internal service by its container name.
- `FAULTLINE_NOTIFY_ALLOWED_NETWORKS` opens only the ranges it lists, as
  comma-separated CIDR prefixes or single addresses, for example
  `FAULTLINE_NOTIFY_ALLOWED_NETWORKS=172.20.0.0/16,10.8.0.12`. A prefix with host
  bits set (`10.0.0.5/8`) is refused at startup.

Loopback (`localhost`, `127.0.0.0/8`, `::1`) and link-local (`169.254.0.0/16`,
`fe80::/10`) stay refused unless `FAULTLINE_NOTIFY_ALLOWED_NETWORKS` lists a
prefix inside them, such as `127.0.0.1/32` for a receiver on the same host when
Faultline runs outside a container; a broad prefix such as `0.0.0.0/0` opens
the private ranges but not these. Listing loopback lets every project owner's
channel reach every service listening on the host, Faultline's own port
included, so list a single address, and only when that is acceptable.
The cloud metadata addresses (`169.254.169.254`, `fd00:ec2::254`,
`100.100.100.200`), multicast and unspecified addresses are always refused. The check
is made on the address a hostname resolves to when each request is sent, so a
name that later re-resolves inside is caught too; a refused delivery is not
retried, and the reason is shown on the channel. These requests ignore
`HTTPS_PROXY`, since through a proxy only the proxy's address could be checked.

## Issue trackers

*Create task* on an issue opens a task in your tracker and links the two. Owners
connect trackers per project under *Issue trackers* in the project's settings, or
once for several or all projects under *For all projects*, which suits a single
shared board. Anyone who can read an issue can create its task, attach a task that
already exists by its URL, or remove the link; removing a link leaves the task in
the tracker alone.

Each tracker needs only what its API asks for:

- **Linear**: an API key and the team's key, such as `ENG`. Labels are label ids,
  since Linear's API takes no names.
- **GitHub**: a token allowed to write issues and the repository as `owner/name`.
  GitHub drops labels without an error when the token has no push access. For
  GitHub Enterprise Server set its API URL.
- **GitLab**: a token with the `api` scope and the project's path or id; set the URL
  of a self-managed instance.
- **Jira Cloud**: the site URL, the Atlassian account's email, an API token, the
  project key and the issue type (`Task` by default). Jira Data Center has another
  API: connect it as a custom tracker.
- **YouTrack**: the server URL (with `/youtrack` at the end if yours is served from
  that path), a permanent token and the project key.
- **Custom**: any tracker that creates a task from one HTTP request. Set the URL,
  `POST` or `PUT`, a token sent as `Authorization: Bearer`, headers, a JSON body
  template, and where the answer holds the task's id and URL.

A task carries the issue's title, location, level, environment, release, counts,
the latest event's stack trace and, with `FAULTLINE_PUBLIC_URL` set, a link back.
What the application reported is put inside code, so it cannot mention people or
add markup.

A custom tracker's body is a Go [text/template](https://pkg.go.dev/text/template)
with `.Title`, `.Body` (Markdown), `.IssueID`, `.IssueTitle`, `.IssueURL`,
`.ProjectName`, `.ProjectSlug`, `.Level`, `.Culprit`, `.Environment`, `.Release`,
`.TimesSeen`, `.UsersSeen`, `.FirstSeen`, `.LastSeen` and `.StackTrace`. `json` and
`truncate` work as in a [webhook body](#notifications):

```
{"summary": {{json .Title}}, "description": {{json .Body}}, "board": 3}
```

The task's id and URL are read from the answer by
[JSON Pointers](https://www.rfc-editor.org/rfc/rfc6901), `/id` and `/url` unless you
set others, such as `/data/task/key`. When the answer has no page URL, build it from
the id: `https://tracker.example.com/issue/{{.ID}}`. *Preview* shows the request for
a sample issue without sending it.

Faultline asks the tracker once and never retries in the background, so one click
makes at most one task. An issue has one task per integration; a second click, or a
colleague's, gets the first task's link. When the tracker's answer is lost or
unreadable, the task may exist all the same: the issue says so and offers to attach
it. Merging issues moves their tasks to the remaining issue.

Tokens and header values are stored in the database in plain text, like those of
notification channels, and are never returned by the API; changing an integration's
URL needs them entered again. Requests follow the network rules of notification
channels, so a self-hosted tracker on a private address needs
`FAULTLINE_NOTIFY_ALLOW_PRIVATE` or `FAULTLINE_NOTIFY_ALLOWED_NETWORKS` (see
[Notifications](#notifications)).

## AI assistant prompts

**Set up with AI.** The project's *SDK setup & keys* screen has a *Set up with AI*
button. It opens a prompt for Claude Code, Cursor or another coding assistant,
for a platform you pick (browser JavaScript, Node.js, React Native, Android, iOS,
Python, Go, Java/Kotlin, .NET, PHP). The prompt has the assistant install the
official Sentry SDK, configure this project's DSN, release and environment, set up
source map, ProGuard/R8 or dSYM uploads with `sentry-cli` against this Faultline
through an [artifact token](#android-readable-stack-traces) read from
`SENTRY_AUTH_TOKEN`, and send a test error. Owners get their DSN in the prompt;
for members the assistant asks for it. The prompt is built in the browser and is
sent nowhere.

## MCP

Faultline serves the [Model Context Protocol](https://modelcontextprotocol.io) at
`/mcp` (Streamable HTTP, stateless). A connection is one of two kinds, fixed when
you create it: an *issue connection*, with which an AI assistant looks up the errors
it is asked to fix, or an *admin connection*, with which an owner's assistant sets up
projects and alerts.

### Issue connection

These tools read:

- `list_projects` — the projects you can read;
- `search_issues` — the issue stream, with the dashboard's filters (status, level,
  environment, release, assignee, tags, file name, period) and cursor paging. A bare
  version such as `0.5.0` also finds the releases mobile SDKs name
  `com.acme.app@0.5.0+17`, and a release that matches nothing is answered with a hint;
- `list_tag_values` — the tag keys a project's events carry, context fields such as
  `app.version` and `device.family` included, or the values of one key, for the tag
  filter of `search_issues`;
- `get_issue` — one issue as the Markdown digest the dashboard copies for an AI
  assistant: trend, regression, releases, tag breakdown and one event (the latest by
  default, or the latest of a `release`) with its stack trace, tags, contexts and
  breadcrumbs;
- `get_issue_stats` — the issue's event counts over 24 hours, 14 or 90 days;
- `list_issue_events` — the issue's events, by environment, release and period, with cursor
  paging;
- `list_issue_feedback` — the latest 20 [user feedback](#user-feedback) messages about
  the issue, with the contact details their senders left;
- `list_issue_tasks` — the tasks the issue has in your issue trackers, and the tracker
  integrations a new one can be created with;
- `get_event` — one event by id, with its full payload.

Three tools write, and only over a connection with write access:

- `update_issue` — resolve, optionally in the version that ships the fix
  (`resolved_in_release`, which `search_issues` and `get_issue` then show, so an assistant
  does not take the issue again), reopen (`unresolved`) or ignore an issue, with the
  dashboard's ignore conditions (for 1 hour, 24 hours, 7 or 30 days, or until 10,
  100 or 1,000 more events or affected users), assign it to yourself (`me`), to
  a user by email, or to nobody (`none`), and rename it (an empty title returns to the
  computed one). It runs the dashboard's own triage: the
  same project access (an issue in a project you cannot read is "not found"), the
  same assignee check (the user must be active and able to read the project), and
  the same side effects, such as the assignee's personal Telegram message;
- `merge_issues` — merge one issue into another of the same project, as *Merge* in the
  dashboard does. It cannot be undone;
- `create_issue_task` — create a task in an issue tracker with one of the issue's
  integrations, or attach an existing task by its URL without calling the tracker. An
  issue that already has the task answers with it instead of creating a second one. When
  the tracker refuses, the answer has the HTTP status but not the tracker's own text,
  which can quote an event.

Every change these tools make is in the issue's *History*, except a task's link. A call
that did not succeed writes a `faultline: audit:` line to the server log with the user, the
token or grant id, the tool, the issue and the outcome, without the other arguments:
`refused` when Faultline turned it down, `failed` when something broke.

Removing a task's link and deleting issues stay in the dashboard.

### Admin connection

`list_projects` covers every project. These tools read:

- `get_project_settings` — every setting of a project in one answer, led by what needs
  attention: a failing channel, a spike being dropped, no active key;
- `get_instance_settings` — the notification channels, issue tracker integrations and data
  scrubbing rules for all projects;
- `preview_data_scrubbing` — what scrubbing leaves of a sample you pass in, with draft
  rules added to the saved ones;
- `list_notification_deliveries` — a channel's latest deliveries with their HTTP status
  and outcome.

These change settings:

- `create_project` — a project with its first DSN key; answers with the DSN;
- `update_project` — name, platform, allowed domains, rate limit, source links;
- `manage_dsn_key` — create or revoke a key;
- `set_inbound_filters` — built-in filters and the project's own rules;
- `set_spike_protection` — on or off, multiplier, floor, or back to the defaults;
- `manage_grouping_rule` — create, update, move or delete a rule;
- `set_data_scrubbing` — add rules, for a project or all projects, and a
  project's extra sensitive fields;
- `manage_notification_channel` — create, update, delete or test a channel of a project
  or for all projects;
- `set_notification_mute_rules` — add or remove a project's mute rules;
- `manage_tracker_integration` — create, update, delete or preview an integration with
  Linear, GitHub, GitLab, Jira, YouTrack or a custom tracker, of a project or for all
  projects. A preview shows the request for a sample issue and sends nothing.

Each answers with what changed and, when `FAULTLINE_PUBLIC_URL` is set, a link to the
settings page that shows it. A field you leave out stays as it is, and lists are edited
by adding and removing items. Webhook URLs, tokens and header values are never
returned: the URL of a webhook or a custom tracker is shown as its host and last four
characters, and a body template only as set or not.

These stay in the dashboard: users, groups, invites, single sign-on and two-factor
authentication, API tokens, connected apps and artifact tokens, linking Telegram
accounts, deleting a project, removing a scrubbing rule, turning scrubbing off or
exempting a field from it, the icon of a custom tracker, and the text a destination
replied to a delivery.

### Why the two are separate

Event messages, tags and feedback are written by whoever reports errors, and a DSN in a
web page is public. Text planted in an event could steer an assistant that reads it. If
the same connection could add a webhook, that text could send every later error to
someone else's server. So an admin connection has no tool that reads issues, events or
feedback, and an issue connection has none that changes filters, scrubbing, alerts or
tracker integrations: it creates a task only in a tracker an owner has set up.

The separation holds only while one assistant does not have both at once. Connect the
admin one for setup work, in a session without the issue connection, and disconnect it
afterwards.

### Choosing access

Access is chosen per connection, under *Access* when you create a personal API token
and on the consent page of an OAuth client:

- *Read only* (the default; `mcp:read`) — an issue connection with the reading tools.
  It still lists `update_issue`, `merge_issues` and `create_issue_task`, and calling them
  returns an error that says how to get write access.
- *Read and write* (`mcp:read mcp:write`) — also `update_issue`, `merge_issues` and
  `create_issue_task`. The consent page preselects it when the client asks for `mcp:write`.
- *Admin* (`mcp:admin`) — an admin connection. Only an owner can grant it, and the
  consent page never preselects it. The owner role is checked on every request: after a
  demotion the connection lists only the projects that user can read. Each tool
  call writes a `faultline: audit:` line to the server log with the user, the token
  or grant id, the tool name and the project's slug, without the other arguments.

Tokens and connected apps list their access on the *AI assistants* page. Tokens
and apps connected before write access existed stay read-only.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/mcp-dark.png">
  <img alt="AI assistants page: personal tokens and MCP client setup" src="docs/screenshots/mcp-light.png">
</picture>

### Sign in with the browser (OAuth)

When `FAULTLINE_PUBLIC_URL` is an `https` URL with no path, for example
`https://faultline.example.com` (or `http` on `localhost`, `127.0.0.1` or `[::1]`
for local use), `/mcp` is an OAuth protected resource and Faultline is its own
authorization server, following the MCP authorization spec. A client then needs
only the URL:

```bash
claude mcp add --transport http faultline https://faultline.example.com/mcp
```

The same URL works as a Claude.ai custom connector. The client opens Faultline in
the browser; you sign in as usual (password or single sign-on) and approve it on a
consent page that names the app, the host it returns to, and whether it identified
itself with a metadata document or registered itself. Nothing is issued without
your click, and the page is shown on every authorization. The client gets an
access token for one hour, with the access you chose, and a refresh token it
rotates on every use, which keeps that access; a grant left unused for 30 days
expires. Tokens act as you, like a personal token, and stop working when you revoke the app under *AI
assistants → Your connected apps* or your account is deactivated.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/oauth-consent-dark.png">
  <img alt="Consent page shown when an MCP client signs in with the browser" src="docs/screenshots/oauth-consent-light.png">
</picture>

Clients identify themselves with a metadata document at an `https` URL or register
at `/oauth/register`; only public clients with PKCE (`S256`) and redirects to
`https` or a loopback address are accepted. Faultline fetches metadata documents
from public addresses only, whatever `FAULTLINE_NOTIFY_ALLOW_PRIVATE` and
`FAULTLINE_NOTIFY_ALLOWED_NETWORKS` say. When the server cannot reach a client's
document (a host that blocks the server's region, for example), it logs the
cause, and `FAULTLINE_OAUTH_CLIENT_METADATA_DOCUMENTS=false` stops advertising
metadata documents so clients register at `/oauth/register` instead. With
any other `FAULTLINE_PUBLIC_URL`, or none, OAuth is off, the server logs why at
startup, and clients connect with a personal API token.

### Personal API tokens

A client can also authenticate with a personal API token. Create one on the
*AI assistants* page, valid for 30 days, 90 days (the default), a year, or without expiry,
read-only (the default), read and write, or admin for an owner; it is shown once.
The token acts as you: it reaches exactly the projects your role and groups give you, stops working when it expires, is revoked or your account is
deactivated, and cannot sign in to the dashboard. *Connect an AI assistant* on
the same page shows the settings below for your instance. For Claude Code:

```bash
claude mcp add --transport http faultline https://faultline.example.com/mcp --header "Authorization: Bearer fl_pat_…"
```

For VS Code, `.mcp.json` in the workspace root, with the token in the
`FAULTLINE_TOKEN` environment variable:

```json
{
  "mcpServers": {
    "faultline": {
      "type": "http",
      "url": "https://faultline.example.com/mcp",
      "headers": { "Authorization": "Bearer ${FAULTLINE_TOKEN}" }
    }
  }
}
```

Other clients take the same URL and `Authorization` header in their MCP
configuration.

Event messages, stack frames and tags are written by the applications that report
them, and feedback by the people who use those applications. An assistant reads them as
data; review what it proposes before acting on it. Answers keep that text inside code
spans and blocks it cannot close, and say that it is data, so it cannot pass for
Faultline's own words.
Text planted in an event can try to steer an assistant, so give write access only
to a client that asks before calling `update_issue` or `merge_issues`. For unattended
use give the assistant [an account of its own](#agents) instead of your token.

### Agents

An agent that runs without a person at hand (a nightly triage job, a coding agent in CI)
should not hold a personal token: that token reaches every project its owner reads and
acts in their name. An owner creates an agent on the *AI assistants* page instead:

1. *New agent*: name it and choose the projects it may read. Faultline creates the
   account together with a group of its own that grants them; change them later under
   *Groups*. An agent added to another group reads that group's projects too, and
   *Groups → Projects* names the agents of a group for that reason.
2. *New token*: it only reads unless you choose *Read and write*, and always expires,
   after 90 days unless you choose otherwise and after a year at most. The list marks a
   token that expires within 14 days.
3. Connect the agent to `/mcp` with that token, as with a
   [personal API token](#personal-api-tokens).

Over MCP an agent has only these tools: `list_projects`, `search_issues`, `get_issue`,
`get_issue_stats`, `list_issue_events`, `get_event`, `list_issue_feedback`,
`list_tag_values`, `list_issue_tasks`.
A token with *Read and write* access adds only `update_issue`, which changes the status,
assignee and title of an issue. An agent never merges issues or creates tracker tasks:
Faultline could not take that back. It has no password, no single sign-on, no two-factor
authentication and no role to change. People can assign it an issue of a project it reads;
the list of assignees marks it *Agent*. `get_event` leaves out the payload
and the stack trace of an event larger than 256 KB, and a token gets HTTP 429 after 120 requests in a minute.

Give write access only to an agent whose job needs it: text planted in an event can make
the model resolve or hide an issue it should not. An agent may make 30 changes at once and
then one every 2 minutes; past that `update_issue` changes nothing and says when to try
again. Status, assignee and title count separately. A restart of the server starts the
count anew, and several Faultline instances each keep their own. Each change is in the issue's
*History* with the mark *Agent* and the values before and after: to undo one, set the
earlier value again from the issue's page. If an agent goes wrong, revoke its token first.

*Disable* revokes every token of the agent for good: enabled again, it needs a new one.
Creating, disabling and enabling an agent, and issuing and revoking its tokens, each write
a `faultline: audit:` line to the server log with the owner's and the agent's id.

Faultline cannot stop planted text from steering a model that reads it, only limit what
the agent reaches here. The rest is up to where it runs: give it a disposable runner
without production secrets, restrict its network to what the job needs, and take its work
only as a pull request that a person reviews. Events and feedback can hold names and
e-mail addresses, which the agent passes to its model provider: check your
[data scrubbing](#data-scrubbing) rules first.

An older version would take agents for members who may merge issues and create tasks. To go
back to one without agents, first run `faultline migrate down` with the current image, one
migration at a time, until `faultline migrate version` prints `62 clean`. This deletes the
agents, their tokens and the history of issues.

### Skill for admin connections

[`skills/faultline-admin`](skills/faultline-admin/SKILL.md) is an
[agent skill](https://agentskills.io) that walks an assistant through three jobs over an
admin connection: connecting a service end to end, setting up Slack alerts, and silencing
a noisy source. For Claude Code, install it for all your projects:

```bash
mkdir -p ~/.claude/skills/faultline-admin
curl -fsSL https://raw.githubusercontent.com/ramilS/faultline/main/skills/faultline-admin/SKILL.md \
  -o ~/.claude/skills/faultline-admin/SKILL.md
```

Use `.claude/skills/faultline-admin` in a repository instead to share it with a team.
Claude Code then picks it up on its own, or when you type `/faultline-admin`. For another
assistant that supports skills, copy the folder to where it looks for them.

## Inviting users by link

Faultline sends no email. Instead an owner creates an invite under **Administration →
Users → Invite by link**: the invitee's email address, optionally a group to
join, and how long the link stays valid (1, 7, 14 or 30 days; 7 by default).
The dashboard shows the link `https://<your host>/invite/<token>` once; send it
through a channel you trust.

Opening the link shows the address it was issued for. The invitee chooses a
name and a password (12 characters minimum) and is signed in as a **member**,
added to the group if one was chosen. With [single sign-on](#single-sign-on-openid-connect)
configured they can instead continue with the identity provider, which must
report the same, verified email address the invite names. A deployment has
one owner, so an invite always creates a member.

- **Single use.** A link works once; accepting it a second time, after it
  expires, or after an owner revokes it answers *this invite is invalid or has
  expired*. The Users screen lists every invite as pending, accepted, revoked
  or expired, and *Revoke* ends a pending one.
- **Only a hash is stored.** The database keeps the SHA-256 of the 256-bit
  token, as for sessions, so a database dump cannot be turned into working
  links.
- **Rate-limited.** Looking up and accepting an invite share the sign-in
  limiter per source address: five attempts in a burst, then one every twelve
  seconds.
- **Two-factor authentication** is not set up by the invite; the new member
  turns it on from the account page like anyone else.

## My account

*My account* in the menu under your name is one page: your name, which you change
yourself (`PATCH /api/v1/auth/me`), the groups through which you see projects
(`GET /api/v1/auth/groups`), how you sign in, your open sessions and your Telegram
messages. An owner can also rename anyone under **Administration → Users**.

## Two-factor authentication

Any password account can require a code from an authenticator app (1Password,
Google Authenticator, Aegis and others: TOTP, 6 digits, 30 seconds) after the
password. Turn it on under **My account → Sign-in & security**: confirm your password, scan
the QR code or type the key shown under it, and enter a code to prove the app
has it. Two-factor authentication is on only after that code is accepted, and
your other sessions are signed out at that moment.

You then get **10 recovery codes**, shown once. Each signs you in once in place
of an authenticator code; the account page shows how many are left, and *New
recovery codes* (with an authenticator code) replaces the whole set. Turning
two-factor authentication off needs your password and a code.

Sign-in then has two steps. The password step answers `{"mfa_required": true}`
and sets a short-lived, HTTP-only cookie that is not a session; the code goes to
`POST /api/v1/auth/login/mfa` within **5 minutes**. A code is accepted one step
either side of the server's clock, and only once: it cannot be replayed within
its step, so a code seen over a shoulder is already spent. After five wrong codes
the sign-in has to start again from the password, and code attempts are
rate-limited per account across all of them, at sign-in and on the account page
alike: five in a burst, then one every twelve seconds.

An owner can reset another user's two-factor authentication under **Administration →
Users** (*Reset 2FA*) when they have lost their device and their recovery codes;
the reset is written to the server log. An owner who is locked out themselves
resets it from the host:

```sh
docker compose exec faultline faultline user mfa-reset --email admin@example.com
```

What it does not cover:

- **SSO sign-ins skip it.** The identity provider owns the second factor for
  single sign-on accounts, so enforce it there. An account that has both a
  password and a linked identity is asked for a code on the password path only.
- **API tokens and MCP OAuth are unaffected.** A token keeps working whether or
  not two-factor authentication is on; the browser consent for an MCP client
  happens in a signed-in dashboard session, which already passed it.
- **The TOTP secret is stored in the database in plain text**, like notification
  credentials: faultline has no encryption key for stored secrets. Anyone who can
  read the database can generate codes, so protect it and its backups as you would
  the password hashes next to it. Recovery codes are stored only as SHA-256 hashes.

## Single sign-on (OpenID Connect)

Optional. Members sign in through any OpenID Connect provider — Google
Workspace, Zitadel, Okta, Keycloak, Microsoft Entra, Authentik and so on — and
an account is created on their first sign-in. Several providers can be on at
once: the sign-in page shows a button for each. A provider comes from one of two
places:

- **The environment**: one provider, read at startup. Existing Google and
  Zitadel configurations keep working unchanged.
- **The dashboard or the API**: any number, added by the owner under
  **Administration → Single sign-on** (`/api/v1/settings/sso-providers`), effective
  immediately.

Every provider uses the same redirect URI, `/api/v1/auth/sso/callback` on your
Faultline host: `FAULTLINE_OIDC_REDIRECT_URL` when set, otherwise derived from
`FAULTLINE_PUBLIC_URL` when that is `https` (or `localhost`). Register it with
each provider. Without either, providers cannot be added through the API.

### What every provider is configured with

- **Issuer**: Faultline reads the endpoints and signing keys from the issuer's
  `/.well-known/openid-configuration`, and refuses a document that names another
  issuer. `https` only (`http` is accepted for `localhost`).
- **Client id and secret**: a confidential client using the authorization-code
  flow with PKCE.
- **Scopes**: `openid email profile` plus any you add (for example `groups`).
- **Claims**: which claims hold the email, `email_verified`, the name, the
  domain and the groups. The defaults are the standard `email`,
  `email_verified`, `name` and `groups`; the domain defaults to the part of the
  verified email after `@`. Claims are read from the ID token, and from the
  userinfo endpoint too when that option is on (userinfo must describe the same
  subject). Map only claims the provider itself verifies: a claim the user can
  edit lets them choose their own email or groups.
- **Allowed domains and allowed groups**: at least one entry in either list is
  required — Faultline never admits everyone a provider knows. Both are matched
  **exactly**: `company.com` admits that domain only, not `evil-company.com` or
  `eu.company.com`, and the group `eng` is not `engineering`. With both lists
  set an account needs both. The email must be present and `email_verified`
  must be `true` (a boolean or the string `"true"`), whatever the lists say.
- **Link by email**: whether a first sign-in may attach to an existing member
  account with the same email (see [below](#linking-existing-accounts)).

The issuer and the slug — the short name in the provider's URL, which also keys
its linked accounts — cannot change after a provider is added; delete it and
add it again. **Deleting a provider unlinks every account linked through it**:
the accounts stay, and their members sign in another way. The client secret is
stored in the database in plain text, like notification credentials, and is
never returned by the API: leave it empty when editing to keep it. Before
saving, Faultline runs discovery against the issuer, so a typo is refused
instead of breaking the sign-in page.

### Environment variables

| Variable | Meaning |
|---|---|
| `FAULTLINE_OIDC_CLIENT_ID` | OAuth client id. **This one is the switch** for the environment's provider: it is off while this is unset. |
| `FAULTLINE_OIDC_PROVIDER` | `google` (default), `zitadel` or `generic`. |
| `FAULTLINE_OIDC_ISSUER` | `https://accounts.google.com` for Google; your instance URL for Zitadel, e.g. `https://auth.example.com`; the issuer URL for any other provider. |
| `FAULTLINE_OIDC_CLIENT_SECRET` | OAuth client secret. |
| `FAULTLINE_OIDC_REDIRECT_URL` | The redirect URI registered with the provider, Faultline's `/api/v1/auth/sso/callback`. Required with `FAULTLINE_OIDC_CLIENT_ID`; on its own it sets the redirect URI for providers added through the API. |
| `FAULTLINE_OIDC_ALLOWED_HD` | Google only. Comma-separated Workspace domains permitted to sign in. |
| `FAULTLINE_OIDC_ALLOWED_ORGS` | Zitadel only. Comma-separated organization ids permitted to sign in. |
| `FAULTLINE_OIDC_ALLOWED_DOMAINS` | `generic` only. Comma-separated domains permitted to sign in. |
| `FAULTLINE_OIDC_ALLOWED_GROUPS` | `generic` only. Comma-separated groups permitted to sign in. |
| `FAULTLINE_OIDC_SLUG` | `generic` only, `oidc` by default. The provider's slug. |
| `FAULTLINE_OIDC_SCOPES` | `generic` only. Extra scopes, separated by spaces or commas. |
| `FAULTLINE_OIDC_USERINFO` | `generic` only, `false` by default. `true` also reads claims from the userinfo endpoint. |
| `FAULTLINE_OIDC_EMAIL_CLAIM`, `FAULTLINE_OIDC_EMAIL_VERIFIED_CLAIM`, `FAULTLINE_OIDC_NAME_CLAIM`, `FAULTLINE_OIDC_DOMAIN_CLAIM`, `FAULTLINE_OIDC_GROUPS_CLAIM` | `generic` only. Claim names, when they differ from the defaults above. |
| `FAULTLINE_OIDC_NAME` | Optional. The button label: `Google`, `Zitadel` or `SSO` by default. |
| `FAULTLINE_OIDC_LINK_BY_EMAIL` | Optional, `true` by default, as before this switch existed. `false` refuses a first sign-in whose email belongs to an existing account. |
| `FAULTLINE_SSO_ONLY_MEMBERS` | Optional, `false` by default. `true` turns off password sign-in for members; see [below](#password-sign-in-only-for-the-owner). Takes effect only if a provider exists at startup. |

Once `FAULTLINE_OIDC_CLIENT_ID` is set, the issuer, secret, redirect URL and the
allowlist of the chosen provider are required, and the variables of the other
providers must stay empty: the process refuses to start rather than falling back
to a permissive default. It also refuses to start when a provider added through
the API has the environment provider's slug.

`FAULTLINE_OIDC_ALLOWED_HD` is matched exactly, case-insensitively, against
the `hd` claim inside the verified ID token. It is not the email domain:
configuring `company.com` admits `hd == "company.com"` and nothing else — not
somebody whose address merely ends in `@company.com`. A personal Google account
carries no `hd` claim at all, so it can never pass, whatever its address. In the
dashboard, the *Google Workspace* preset sets the domain claim to `hd` for the
same effect.

For Zitadel, register a Web application with a client secret and the redirect
URI above. Faultline requests the `urn:zitadel:iam:user:resourceowner` scope
and reads the profile from the userinfo endpoint, so the application's "User
Info inside ID Token" option is not needed. `FAULTLINE_OIDC_ALLOWED_ORGS` is
matched exactly against `urn:zitadel:iam:user:resourceowner:id`, the id of
the organization that owns the user — the organization id from the Zitadel
console, not its name or domain. A user of another organization on the same
instance cannot pass, and neither can one whose email Zitadel has not
verified. The dashboard's *Zitadel* preset sets the same scope, userinfo and
groups claim; put the organization ids in *Allowed groups*.

A provider that never sends `email_verified` (Microsoft Entra ID, for one) can
be used only with a claim mapping that points at a claim the provider verifies;
otherwise every sign-in is refused.

What a first sign-in produces:

- A **member** account with no group membership. Members reach projects only
  through groups, and there is no seed group, so a new member sees no projects
  until an owner adds them to one (**Administration → Groups**, or `faultline group
  members --add`). This is deliberate: no IdP attribute is mapped to a
  faultline role, so signing in cannot grant access to anything.
- No [two-factor](#two-factor-authentication) step: the identity provider
  owns it.
- A session that lasts **12 hours**, against 7 days for a password session.
  Faultline speaks no SCIM, so it never learns that an IdP account was
  disabled; session expiry is its only revocation mechanism, and the shorter
  lifetime is what bounds how long a disabled IdP account keeps working.

### Linking existing accounts

A returning identity is found by its provider and subject. A first sign-in
whose verified email belongs to an existing account is linked to it only when
the provider has **link by email** on — off by default for providers added
through the API, on by default for the environment's provider. With several
providers, link by email means trusting each of them with every address it can
mark verified: whoever it vouches for gets that member's account. Off, such a
sign-in is refused with the same message as any other refusal, and the operator
log says why; invite the person or turn the option on.

**An owner account is never linked by SSO.** Linking matches on the `email`
claim, which providers such as Google document as neither unique to an account
nor stable over time — for an owner that would hand control of the whole
deployment to whoever holds that mailbox. Owners sign in with a password, which
is retained precisely so the team can still reach its own error tracker when the
identity provider is unreachable. Members are linked as normal, which is how an
existing team migrates to SSO — or from Google to Zitadel: identities are stored
per provider, so after the switch each member is linked again by email on their
first Zitadel sign-in.

The sign-in callback is rate-limited **per source address**, not per account,
because at that point in the flow there is no account yet to key on. If you
terminate TLS at a reverse proxy, faultline sees the proxy's address for
everyone, so the limit becomes deployment-wide: five sign-ins burst, then one
every twelve seconds. A team arriving together drains that in about two
minutes — a refused caller re-clicks the sign-in button — but it is worth
knowing before you conclude SSO is broken.

### Password sign-in only for the owner

With `FAULTLINE_SSO_ONLY_MEMBERS=true` members sign in only through the
identity provider:

- A member's password sign-in fails with the same *invalid credentials* as a
  wrong password or an unknown address, so it reveals nothing about which
  accounts exist. Passwords members set earlier stay stored but stop working.
- A member cannot set or change a password: the owner's *Set password*, *New
  user* and the member's own *Change password* are refused (and hidden in the
  dashboard), an [invite](#inviting-users-by-link) offers only the identity
  provider, and two-factor authentication, which guards the password step, is
  not offered to members.
- **The owner keeps password sign-in** (with two-factor authentication if it is
  on), so the deployment stays reachable when the identity provider is down.
  The login page leads with the SSO button and keeps the password form behind
  *Owner? Sign in with a password*.

- Sessions members opened with a password before the switch keep working
  until they expire (up to 7 days): a session does not record how it was
  signed in. To end them at once, have members use *Sign out of all other sessions*
  or deactivate and reactivate the account.

`GET /api/v1/auth/providers` reports the switch as `sso.required_for_members`,
next to `sso.providers`, the slug and name of each provider.

> **Before enabling this in production, complete one manual sign-in against
> the real provider.** The automated tests verify faultline's own OIDC handling
> against a locally signed token, with real signatures and real discovery — but
> a test IdP cannot reproduce a provider-specific quirk. That gap is known and
> accepted; the manual sign-in is what closes it.

## Metrics

Faultline can serve Prometheus metrics at `GET /metrics`. It is off by default
and never served on the public listener: set `FAULTLINE_METRICS_ADDR` to a
second address, and only that listener answers `/metrics`.

```sh
FAULTLINE_METRICS_ADDR=:9090
FAULTLINE_METRICS_TOKEN=$(openssl rand -hex 24)   # optional, 16 characters minimum
```

With a token set, a scrape must send `Authorization: Bearer <token>`; anything
else gets `401`. Without one, whoever can reach the address can read the
metrics, so leave the token empty only when the address is reachable by your
scraper alone. Compose passes both variables through but does not publish the
port: a Prometheus on the same Docker network scrapes `faultline:9090`.

```yaml
scrape_configs:
  - job_name: faultline
    static_configs:
      - targets: ["faultline:9090"]
    authorization:
      credentials_file: /etc/prometheus/faultline-token
```

No metric carries a project, issue or key label, so nothing tenant-specific is
published and the number of series is fixed:

- `faultline_ingest_envelopes_accepted_total`, and
  `faultline_ingest_envelopes_rejected_total{reason}` with `reason` one of
  `auth`, `origin`, `size`, `parse`, `rate_limit`, `spike_protection`, `spill_full`, `internal`.
- `faultline_ingest_events_accepted_total` — error events in accepted
  envelopes, counted before deduplication.
- `faultline_ingest_envelope_items_total{type,outcome}` — items of accepted
  envelopes. `outcome` is `stored` for `event`, `transaction`, `feedback` and
  `user_report`, and `dropped`
  for every other type (sessions, client reports, attachments…); a type outside
  Sentry's documented list is counted as `other`.
- `faultline_ingest_request_duration_seconds{outcome}` — a histogram of the
  ingest endpoint's own time per request, `accepted` or `rejected`.
- `faultline_spill_sealed_segments`, `faultline_spill_bytes`,
  `faultline_spill_max_bytes` — the durable spill log's replay backlog, present
  only with `FAULTLINE_SPILL_ENABLED=true`. Ingest answers `429` once
  `faultline_spill_bytes` would pass the maximum.
- `faultline_notification_deliveries_total{outcome}` — deliveries that were
  `sent`, `retried`, `abandoned`, or `muted` by a mute rule and dropped unsent,
  and `faultline_notification_deliveries_pending`
  — the outbox size, read from the database on each scrape.
- `faultline_tracker_create_total{kind,outcome}` — tasks asked of issue trackers:
  `linked`, `failed`, or `conflict` when the issue already had one, and
  `faultline_tracker_create_duration_seconds{kind}` — a histogram of the time the
  tracker took.
- `faultline_db_pool_*` — the connection pool: connections in use, idle and in
  total against the limit, and how often and how long acquires waited.
- The standard `go_*` and `process_*` collectors.

A failed outbox query drops only `faultline_notification_deliveries_pending`
from that scrape and is logged; the rest is still served. If the metrics
address cannot be bound, the process stops instead of running without it.

## Repository layout

- `cmd/faultline` — the single server process entrypoint
- `internal` — backend module boundaries and infrastructure
- `web` — the embedded React dashboard
- `migrations` — PostgreSQL and TimescaleDB migrations
- `skills` — agent skills for assistants connected over [MCP](#mcp)
- `e2e` — real Sentry SDKs run against a disposable Faultline; see
  [e2e/README.md](e2e/README.md) for why unit tests cannot replace it

## Development

Building from source needs Go 1.27+ and Node.js 22+, matching the `go`
directive in `go.mod`. That floor already clears the 1.25.0 minimum
`github.com/coreos/go-oidc/v3` declares for the ID-token verification the SSO
sign-in path depends on. The Docker image builds the shipped binary on the
toolchain pinned in `go.mod`'s `toolchain` line, one patch release ahead of
the floor, to get current compiler and runtime fixes.

`make help` lists every target. The ones you will use:

```sh
make install           # npm ci
make build             # dashboard and the server binary
make test              # lint, Go and JavaScript checks; no Docker required
make lint              # Go linters alone; downloads a pinned golangci-lint on first run
make test-integration  # real PostgreSQL/TimescaleDB and ingest suites; needs Docker
make test-integration-clean  # remove integration containers an interrupted run left behind
make test-e2e          # real Sentry SDKs against a disposable stack; needs Docker, Node, and Python
```

`make test-integration` runs every package against a single TimescaleDB
container, started on first use and removed when the last test binary exits.
Each test still gets its own database inside it, so tests stay isolated
without paying for a container each. Kill a run hard enough to skip that
teardown (`kill -9`, a crashed IDE) and the container survives — the next run
reuses it, and `make test-integration-clean` removes it now.

Run `make test-e2e` after touching anything on the ingest path. The unit and
integration suites assert against our own reading of the Sentry protocol, so a
misreading is shared by the code and the tests that cover it — only a real SDK
talking to a real server catches that class of bug.

Building the dashboard before the binary matters: the dashboard is embedded at
compile time and build output is not tracked. `make build` does this in the right
order.

## License

Faultline is released under the [MIT License](LICENSE).
