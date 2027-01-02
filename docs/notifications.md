# Notifications

Owners add channels per project under *Notifications*. Each type needs only what
its service asks for:

- **Telegram**: a bot token from [@BotFather](https://t.me/BotFather) and a chat
  id or `@channel` username; add the bot to the chat first.
- **Webhook**: any URL, with an optional signing secret, custom headers and body
  template ([format](#webhook-format)).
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

Every type except the webhook sends a ready-made message: the trigger, the project, the
issue title and location, its level and environment, the threshold for a frequency
alert, and a link to the issue. Text from the issue cannot mention everyone: Slack's `<`
and `>` are escaped, Discord messages allow no mentions, Google Chat's `<` and `>` are
replaced with `‹` and `›`, and Zulip shows the title in a code block.

An owner can also add channels for all projects under *Administration →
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

A channel can also send a frequency alert: when an unresolved issue receives a set
number of events (1 to 100,000) within a window of 1 to 1,440 minutes. Only events in
the channel's environments count, and the issue must meet its minimum level. After an
alert, the same issue does not alert that channel again until a window has passed,
however long the burst lasts. An ignored issue never alerts. The window is measured by
when the server received each event, so a burst replayed from the durable ingestion
spill log after an outage still alerts. The count is taken from the stored events when a
batch is written, so it is exact across restarts and several instances; the message says
the threshold was reached ("100 events in 10 minutes"), not how far past it the issue
went.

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
checked like a webhook URL ([rules](#addresses-a-channel-may-reach)), so a proxy on the same Docker network
needs `POLUNDRA_NOTIFY_ALLOW_PRIVATE=true` or its network in
`POLUNDRA_NOTIFY_ALLOWED_NETWORKS`, and one on loopback needs its address there.
The password is stored like the bot token and shown masked.

Set `POLUNDRA_PUBLIC_URL` (for example `https://polundra.example.com`) to put a
link to the issue in each message; without it messages carry no link. The same
setting turns on OAuth sign-in for MCP clients (see [MCP](mcp.md#mcp)).

Delivery is at least once. The notification is queued in the same transaction that
creates or reopens the issue, or stores the events that reach a threshold, then sent in
the background and retried with backoff (30s doubling to an hour, or longer if the
destination's `Retry-After` asks for it) for up to 8 attempts. A rejection that retrying
cannot fix, such as a bad token or a 404, is not retried. The latest failure is shown on
the channel, and *Deliveries* on a channel lists its last 100 send attempts, test
messages included: when, which event, the HTTP status, the first 2 KiB of the reply and
the error, and whether it was delivered, will be retried or was given up. A reply that
echoes the request back has the channel's secret, URL, header values and proxy password
blanked; each new attempt drops the oldest beyond 100.

Bot tokens, signing secrets, access tokens, API keys and webhook header values are
stored in the database in plain text and are never returned by the API: a channel only
says whether a secret is set and names its headers. Changing a Gotify, ntfy or Zulip
channel's URL needs the token entered again, and a webhook's URL its header values, so a
stored credential is never sent to an address it was not saved for.

## Telegram buttons and personal messages

A Telegram channel can put **Resolve** and **Ignore** buttons under each message
(*Resolve and Ignore buttons* on the channel). A press is honoured only from a
Telegram account linked to a Polundra user who can see the issue's project,
with exactly the access that user has in the dashboard; anyone else gets a
refusal. The message is then edited to show the new status and who set it, and
offers **Unresolve**. Each button carries the issue and the action signed with a
key the server keeps in the database, so it cannot be edited into another issue
or action, or replayed through another bot.

Polundra reads the presses by long polling (`getUpdates`), so the server needs
no public URL; outbound requests go through the channel's proxy. **A bot with
buttons must be used by Polundra alone**: Telegram gives each update to one
reader and refuses `getUpdates` while the bot has a webhook, so another program
on the same bot either misses updates or stops Polundra from seeing them (the
server logs `HTTP 409` then and retries every minute). Polundra never removes a
webhook itself. With several Polundra instances, one of them polls each bot at
a time.

Accounts are linked through an instance bot, which also sends personal
messages; without it nobody can link, so the buttons answer every press with a
refusal:

```
POLUNDRA_TELEGRAM_BOT_TOKEN=123456789:AA...   # from @BotFather; a bot nothing else uses
POLUNDRA_TELEGRAM_PROXY=socks5://user:password@proxy.example.com:1080   # optional
```

Each user links their account under *My account → Telegram messages*: *Link
Telegram* opens `https://t.me/<bot>?start=<code>`, and pressing *Start* links
the account. The code works once, for 10 minutes, only in a private chat with
the instance bot, and only its SHA-256 is stored. Channel bots do not take
codes: whoever created a channel's bot holds its token and could read a code
sent to it. One Telegram account belongs to one Polundra user; linking it
again moves it. *Unlink* ends it.

A linked user gets a personal message when an issue is
assigned to them by someone else (on by default), and can pick projects whose new
issues and regressions they also get. A personal message is queued in the same
transaction as the assignment or the new issue and retried like a channel's; one
for a user who has since been deactivated or lost access to the project is
dropped. A user who has never pressed *Start* in the instance bot cannot be
messaged by it; such a message is dropped and logged.

## Webhook format

A webhook receives `POST` with a JSON body:

```json
{
  "event": "issue.new",
  "delivery_id": 42,
  "sent_at": "2026-10-15T09:30:00Z",
  "project": { "slug": "shop", "name": "Shop" },
  "issue": { "id": 7, "title": "TypeError: x is undefined", "culprit": "app.js", "level": "error", "url": "https://polundra.example.com/shop/issues/7?environment=production&event=0b7e3a52-8c5e-4c43-9a4e-6f0a3f0f2b11" },
  "environment": "production",
  "event_id": "0b7e3a52-8c5e-4c43-9a4e-6f0a3f0f2b11",
  "threshold": null,
  "release": null,
  "spike": null
}
```

`event` is `issue.new`, `issue.regression`, `issue.escalation` (an ignored issue is
back), `issue.threshold`, `issue.resolved`, `issue.ignored`, `issue.unresolved`,
`release.new` or `project.spike`, also sent as the `X-Polundra-Event` header; `release`
names the release of a `release.new` event and is `null` otherwise; `issue.url` is
`null` without a public URL. An `issue.threshold` delivery carries the rule it reached,
`"threshold": {"count": 100, "window_minutes": 10}`, its `event_id` is the newest event
of the batch that reached it, and `environment` is that event's; every other event sends
`"threshold": null`. `event_id` is the event that created or reopened the issue, and
`issue.url` opens the dashboard on that event under that environment; it is `null` for a
delivery queued before the server recorded it. A `project.spike` delivery has `"issue":
null` and `"spike": {"limit_per_hour": 870, "baseline_per_hour": 87, "url":
"…/shop/settings/filters#spike-protection"}`, where `baseline_per_hour` is `null` while
the project has less than a day of history; every other event sends `"spike": null`. A
retry repeats the same `X-Polundra-Delivery` id, so a receiver can drop duplicates. With
a signing secret set, `X-Polundra-Timestamp` carries Unix seconds and
`X-Polundra-Signature` is `sha256=` followed by the hex HMAC-SHA256, under the secret,
of the timestamp, a `.`, and the raw body. Redirects are not followed.

To feed a service that expects its own format, give the webhook a body template
and custom headers. Headers (up to 10, for example `Authorization: Bearer …`)
are sent with every request; the `X-Polundra-*` headers, `Host`, `User-Agent`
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
{"text": {{json .Text}}, "alias": "Polundra", "level": {{json .Issue.Level}}}
```

`range`, `define` and `template` are refused, and a body over 64 KiB fails the
delivery. With a signing secret, the signature covers the rendered body.

## Addresses a channel may reach

The request leaves from the Polundra server, which can reach what an outside
caller cannot, so no channel URL (webhook, Slack, Discord, Teams, Google Chat,
ntfy, Gotify or Zulip) is allowed to point inside. The operator opens what a
receiver needs with two settings:

- `POLUNDRA_NOTIFY_ALLOW_PRIVATE=true` opens every private range
  (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `fc00::/7`,
  `100.64.0.0/10`): a receiver on the same network, such as n8n, Mattermost or
  an internal service by its container name.
- `POLUNDRA_NOTIFY_ALLOWED_NETWORKS` opens only the ranges it lists, as
  comma-separated CIDR prefixes or single addresses, for example
  `POLUNDRA_NOTIFY_ALLOWED_NETWORKS=172.20.0.0/16,10.8.0.12`. A prefix with host
  bits set (`10.0.0.5/8`) is refused at startup.

Loopback (`localhost`, `127.0.0.0/8`, `::1`) and link-local (`169.254.0.0/16`,
`fe80::/10`) stay refused unless `POLUNDRA_NOTIFY_ALLOWED_NETWORKS` lists a
prefix inside them, such as `127.0.0.1/32` for a receiver on the same host when
Polundra runs outside a container; a broad prefix such as `0.0.0.0/0` opens
the private ranges but not these. Listing loopback lets every project owner's
channel reach every service listening on the host, Polundra's own port
included, so list a single address, and only when that is acceptable.
The cloud metadata addresses (`169.254.169.254`, `fd00:ec2::254`,
`100.100.100.200`), multicast and unspecified addresses are always refused. The check
is made on the address a hostname resolves to when each request is sent, so a
name that later re-resolves inside is caught too; a refused delivery is not
retried, and the reason is shown on the channel. These requests ignore
`HTTPS_PROXY`, since through a proxy only the proxy's address could be checked.
