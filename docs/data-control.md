# What is stored

## Data scrubbing

Scrubbing is on by default for every project: before an event is stored, values
under keys such as `password`, `token`, `api_key`, `auth` or `cookie`, card
numbers, and the event's `user.ip_address` (unless the project stores user IPs)
are replaced with `[Filtered]`. Owners add sensitive fields, safe fields, or turn
it off per project under *Data scrubbing*.

Owners can also add regex rules that replace matches in any string (a bot token
in a URL, an account number in a message), from a preset gallery or as a custom
pattern, previewed through the server's own scrubber: per project under *Data
scrubbing*, or for every project under *Administration →
Data scrubbing*. Rules for all projects still apply to a project that turns scrubbing off.

Rules added in the dashboard run before the built-in scrubbing, so they see the
original text. A rule an assistant adds over an [admin MCP connection](mcp.md#admin-connection)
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
`POLUNDRA_EVENT_RETENTION_DAYS` and `POLUNDRA_SPAN_RETENTION_DAYS` (1 to 3650)
to change that (user feedback follows the event setting), then run
`docker compose up -d`: its `migrate` service runs `polundra migrate up`, which applies
the change. Without Compose, run that command yourself.

`migrate up` replaces only a policy whose interval differs from the setting and
prints each one it changed (`events retention: 30 days -> 14 days`). Restarting
the server alone does not touch the policies; while one differs from the setting, the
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
every subdomain of example.com, but not example.com itself; ports are ignored,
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
| `POLUNDRA_SPIKE_PROTECTION_ENABLED` | `true` | whether projects without their own setting are protected |
| `POLUNDRA_SPIKE_PROTECTION_MULTIPLIER` | `10` | the multiple of the usual rate, 2 to 1,000 |
| `POLUNDRA_SPIKE_PROTECTION_FLOOR_PER_HOUR` | `1000` | the minimum limit, 1 to 10,000,000 |

A spike starts with its first dropped event and ends after an hour without one;
each start notifies the channels that chose event spikes, once (see
[Notifications](notifications.md)). Each instance counts the events it admits and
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

- **Cross-origin script errors**: `Script error.` (or `Script error`) with no
  stack trace, which the browser sends in place of an error from a script on
  another origin.
- **Browser extensions**: the frame an exception was thrown from is in
  `chrome-extension://`, `moz-extension://`, `safari-extension://`,
  `safari-web-extension://`, `ms-browser-extension://`, `edge-extension://`,
  `chrome://` or `resource://` code.
- **Bots, crawlers and headless browsers**: the event's `request.headers`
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
