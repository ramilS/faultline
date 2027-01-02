# Issue trackers

*Create task* on an issue opens a task in your tracker and links the two. Owners
connect trackers per project under *Project settings → Issue trackers*, or
once for several or all projects under *Administration → Issue trackers*, which suits a single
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
the latest event's stack trace and, with `POLUNDRA_PUBLIC_URL` set, a link back.
What the application reported is put inside code, so it cannot mention people or
add markup.

A custom tracker's body is a Go [text/template](https://pkg.go.dev/text/template)
with `.Title`, `.Body` (Markdown), `.IssueID`, `.IssueTitle`, `.IssueURL`,
`.ProjectName`, `.ProjectSlug`, `.Level`, `.Culprit`, `.Environment`, `.Release`,
`.TimesSeen`, `.UsersSeen`, `.FirstSeen`, `.LastSeen` and `.StackTrace`. `json` and
`truncate` work as in a [webhook body](notifications.md#webhook-format):

```
{"summary": {{json .Title}}, "description": {{json .Body}}, "board": 3}
```

The task's id and URL are read from the answer by
[JSON Pointers](https://www.rfc-editor.org/rfc/rfc6901), `/id` and `/url` unless you
set others, such as `/data/task/key`. When the answer has no page URL, build it from
the id: `https://tracker.example.com/issue/{{.ID}}`. *Preview* shows the request for
a sample issue without sending it.

Polundra asks the tracker once and never retries in the background, so one click
makes at most one task. An issue has one task per integration; a second click, or a
colleague's, gets the first task's link. When the tracker's answer is lost or
unreadable, the task may exist all the same: the issue says so and offers to attach
it. Merging issues moves their tasks to the remaining issue.

Tokens and header values are stored in the database in plain text, like those of
notification channels, and are never returned by the API; changing an integration's
URL needs them entered again. Requests follow the network rules of notification
channels, so a self-hosted tracker on a private address needs
`POLUNDRA_NOTIFY_ALLOW_PRIVATE` or `POLUNDRA_NOTIFY_ALLOWED_NETWORKS` (see
[the rules](notifications.md#addresses-a-channel-may-reach)).
