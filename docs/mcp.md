# AI assistants and MCP

## AI assistant prompts

**Set up with AI.** The project's *SDK setup & keys* screen has a *Set up with AI*
button. It opens a prompt for Claude Code, Cursor or another coding assistant,
for a platform you pick (browser JavaScript, Node.js, React Native, Android, iOS,
Python, Go, Java/Kotlin, .NET, PHP). The prompt has the assistant install the
official Sentry SDK, configure this project's DSN, release and environment, set up
source map, ProGuard/R8 or dSYM uploads with `sentry-cli` against this Polundra
through an [artifact token](debug-files.md#android-readable-stack-traces) read from
`SENTRY_AUTH_TOKEN`, and send a test error. Owners get their DSN in the prompt;
for members the assistant asks for it. The prompt is built in the browser and is
sent nowhere.

## MCP

Polundra serves the [Model Context Protocol](https://modelcontextprotocol.io) at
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
- `list_issue_feedback` — the latest 20 [user feedback](issues.md#user-feedback) messages about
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
that did not succeed writes a `polundra: audit:` line to the server log with the user, the
token or grant id, the tool, the issue and the outcome, without the other arguments:
`refused` when Polundra turned it down, `failed` when something broke.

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

Each answers with what changed and, when `POLUNDRA_PUBLIC_URL` is set, a link to the
settings page that shows it. A field you leave out stays as it is, and lists are edited
by adding and removing items. Webhook URLs, tokens and header values are never
returned: the URL of a webhook or a custom tracker is shown as its host and last four
characters, and a body template only as set or not.

These stay in the dashboard: users, groups, invites, single sign-on and two-factor
authentication, MCP tokens, connected apps and artifact tokens, linking Telegram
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

Access is chosen per connection, under *Access* when you create a personal MCP token
and on the consent page of an OAuth client:

- *Read only* (the default; `mcp:read`): an issue connection with the reading tools.
  It still lists `update_issue`, `merge_issues` and `create_issue_task`, and calling them
  returns an error that says how to get write access.
- *Read and write* (`mcp:read mcp:write`): also `update_issue`, `merge_issues` and
  `create_issue_task`. The consent page preselects it when the client asks for `mcp:write`.
- *Admin* (`mcp:admin`): an admin connection. Only an owner can grant it, and the
  consent page never preselects it. The owner role is checked on every request: after a
  demotion the connection lists only the projects that user can read. Each tool
  call writes a `polundra: audit:` line to the server log with the user, the token
  or grant id, the tool name and the project's slug, without the other arguments.

Tokens and connected apps list their access on the *AI assistants* page. Tokens
and apps connected before write access existed stay read-only.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/mcp-dark.png">
  <img alt="AI assistants page: connected apps, personal tokens and agents" src="screenshots/mcp-light.png">
</picture>

### Sign in with the browser (OAuth)

When `POLUNDRA_PUBLIC_URL` is an `https` URL with no path, for example
`https://polundra.example.com` (or `http` on `localhost`, `127.0.0.1` or `[::1]`
for local use), `/mcp` is an OAuth protected resource and Polundra is its own
authorization server, following the MCP authorization spec. A client then needs
only the URL:

```bash
claude mcp add --transport http polundra https://polundra.example.com/mcp
```

The same URL works as a Claude.ai custom connector. The client opens Polundra in
the browser; you sign in as usual (password or single sign-on) and approve it on a
consent page that names the app, the host it returns to, and whether it identified
itself with a metadata document or registered itself. Nothing is issued without
your click, and the page is shown on every authorization. The client gets an
access token for one hour, with the access you chose, and a refresh token it
rotates on every use, which keeps that access; a grant left unused for 30 days
expires. Tokens act as you, like a personal token, and stop working when you revoke the
app under *AI assistants → Your connected apps* or your account is deactivated.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/oauth-consent-dark.png">
  <img alt="Consent page shown when an MCP client signs in with the browser" src="screenshots/oauth-consent-light.png">
</picture>

Clients identify themselves with a metadata document at an `https` URL or register
at `/oauth/register`; only public clients with PKCE (`S256`) and redirects to
`https` or a loopback address are accepted. Polundra fetches metadata documents
from public addresses only, whatever `POLUNDRA_NOTIFY_ALLOW_PRIVATE` and
`POLUNDRA_NOTIFY_ALLOWED_NETWORKS` say. When the server cannot reach a client's
document (a host that blocks the server's region, for example), it logs the
cause, and `POLUNDRA_OAUTH_CLIENT_METADATA_DOCUMENTS=false` stops advertising
metadata documents so clients register at `/oauth/register` instead. With
any other `POLUNDRA_PUBLIC_URL`, or none, OAuth is off, the server logs why at
startup, and clients connect with a personal MCP token.

### Personal MCP tokens

A client can also authenticate with a personal MCP token. Create one on the *AI
assistants* page, valid for 30 days, 90 days (the default) or a year,
read-only (the default), read and write, or admin for an owner; it is shown once. The
token acts as you: it reaches exactly the projects your role and groups give you, stops
working when it expires, is revoked or your account is deactivated, and cannot sign in
to the dashboard. *Connect an AI assistant* on the same page shows the settings below
for your instance. For Claude Code:

```bash
claude mcp add --transport http polundra https://polundra.example.com/mcp --header "Authorization: Bearer fl_pat_…"
```

For VS Code, `.mcp.json` in the workspace root, with the token in the
`POLUNDRA_TOKEN` environment variable:

```json
{
  "mcpServers": {
    "polundra": {
      "type": "http",
      "url": "https://polundra.example.com/mcp",
      "headers": { "Authorization": "Bearer ${POLUNDRA_TOKEN}" }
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
Polundra's own words.
Text planted in an event can try to steer an assistant, so give write access only
to a client that asks before calling `update_issue` or `merge_issues`. For unattended
use give the assistant [an account of its own](#agents) instead of your token.

### Agents

An agent that runs without a person at hand (a nightly triage job, a coding agent in CI)
should not hold a personal token: that token reaches every project its owner reads and
acts in their name. An owner creates an agent on the *AI assistants* page instead:

1. *New agent*: name it and choose the projects it may read. Polundra creates the
   account together with a group of its own that grants them; change them later under
   *Groups*. An agent added to another group reads that group's projects too, and
   *Groups → Projects* names the agents of a group for that reason.
2. *New token*: it only reads unless you choose *Read and write*, and always expires,
   after 90 days unless you choose otherwise and after a year at most. The list marks a
   token that expires within 14 days.
3. Connect the agent to `/mcp` with that token, as with a
   [personal MCP token](#personal-mcp-tokens).

Over MCP an agent has only these tools: `list_projects`, `search_issues`, `get_issue`,
`get_issue_stats`, `list_issue_events`, `get_event`, `list_issue_feedback`,
`list_tag_values`, `list_issue_tasks`.
A token with *Read and write* access adds only `update_issue`, which changes the status,
assignee and title of an issue. An agent never merges issues or creates tracker tasks:
Polundra could not take that back. It has no password, no single sign-on, no two-factor
authentication and no role to change. People can assign it an issue of a project it reads;
the list of assignees marks it *Agent*. `get_event` leaves out the payload and the stack
trace of an event larger than 256 KB, and a token gets HTTP 429 after 120 requests in a
minute.

Give write access only to an agent whose job needs it: text planted in an event can make
the model resolve or hide an issue it should not. An agent may make 30 changes at once and
then one every 2 minutes; past that `update_issue` changes nothing and says when to try
again. Status, assignee and title count separately. A restart of the server starts the
count anew, and several Polundra instances each keep their own. Each change is in the issue's
*History* with the mark *Agent* and the values before and after: to undo one, set the
earlier value again from the issue's page. If an agent goes wrong, revoke its token first.

*Disable* revokes every token of the agent for good: enabled again, it needs a new one.
Creating, disabling and enabling an agent, and issuing and revoking its tokens, each write
a `polundra: audit:` line to the server log with the owner's and the agent's id.

Polundra cannot stop planted text from steering a model that reads it, only limit what
the agent reaches here. The rest is up to where it runs: give it a disposable runner
without production secrets, restrict its network to what the job needs, and take its work
only as a pull request that a person reviews. Events and feedback can hold names and
e-mail addresses, which the agent passes to its model provider: check your
[data scrubbing](data-control.md#data-scrubbing) rules first.

An older version would take agents for members who may merge issues and create tasks. To go
back to one without agents, first run `polundra migrate down` with the current image, one
migration at a time, until `polundra migrate version` prints `62 clean`. This deletes the
agents, their tokens and the history of issues.

### Skill for admin connections

[`skills/polundra-admin`](../skills/polundra-admin/SKILL.md) is an
[agent skill](https://agentskills.io) that walks an assistant through three jobs over an
admin connection: connecting a service end to end, setting up Slack alerts, and silencing
a noisy source. For Claude Code, install it for all your projects:

```bash
mkdir -p ~/.claude/skills/polundra-admin
curl -fsSL https://raw.githubusercontent.com/ramilS/polundra/main/skills/polundra-admin/SKILL.md \
  -o ~/.claude/skills/polundra-admin/SKILL.md
```

Use `.claude/skills/polundra-admin` in a repository instead to share it with a team.
Claude Code then picks it up on its own, or when you type `/polundra-admin`. For another
assistant that supports skills, copy the folder to where it looks for them.
