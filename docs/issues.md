# Issues and user feedback

## Issues

Events with the same fingerprint form one issue, across releases. When the default
grouping is wrong, add grouping rules to the project or merge issues by hand.

### Triage

Resolve, ignore, reopen, assign, rename or merge an issue. A resolved issue reopens when
it recurs, and an open issue you have read becomes unread again on its next event. A
renamed issue shows its new title everywhere, notifications and MCP included, until you
reset it; search matches both the new and the computed title.

*Resolve in a version* names the version with the fix. Events of older versions are
counted but keep the issue resolved; one from that version or a newer one reopens it.
Build numbers are not compared, a pre-release is older than its version, and an event
whose release holds no version reopens the issue.

*History* on the issue's page lists every change of status, title and assignee and every
merge: the value before and after, who made it, and whether it came through the
dashboard, MCP or a Telegram button. `GET /api/v1/issues/<id>/changes` returns the same,
50 changes at a time (`before` takes the answer's `next_before`), with the id of the API
token or connected app behind a change over MCP. A merged issue brings its history along
and takes no more changes of its own. Polundra's own actions, such as reopening a
resolved issue, are not listed, nor are changes made before the version that added
*History*.

Owners can delete issues one at a time, by selection, or every issue matching the list's
filters. An issue's events go with it: they disappear at once and are purged from storage
in the background. Deletion cannot be undone. A later event with the same fingerprint
opens a new issue.

### Issue list

The project switcher above the sidebar's links decides what *Issues* and *Project settings*
open, and the dashboard remembers the choice. *All projects* in it opens *All issues*, one
stream of every project you can access; with a single project, its own issues open instead.
Inside *Project settings* and *Administration* the sidebar lists their sections, and *Back to
issues* leaves them. Environment, release and tag pickers stay per project, because tag values
belong to a project. *Projects* shows, for each project, the unresolved issues seen in 14
days and how many of them are new in 24 hours (`GET /api/v1/issues/counts`).

The list refreshes every 30 seconds while its tab is visible. Loaded rows update in
place, and issues that rose to the top wait behind an *N new* button, so the list does
not move under the cursor. The *Auto-refresh* toggle is remembered per browser.

*Saved filters* name the list's current filters, for a project or for *All issues*. A
project's saved filter can be shared with everyone who can read the project; only its
author can delete it.

### Filters

*Filters* above the list holds the level, *Only unseen*, environment, release, *Device*
and *OS*. *More filters* lists the other fields the project's events carry, so a mobile
project sees many and a backend one few:

- device: family, manufacturer, architecture, simulator, orientation, connection type,
  online and low-memory state, locale;
- system: OS name and whether it is rooted;
- app: version, build, identifier, build type and foreground state;
- runtime and browser;
- your own tags.

These fields act as ordinary tags (`tag=app.version:2.4.0` on the endpoints below) in
channel tag filters and grouping rules too. A tag the SDK sets under the same name wins,
and data scrubbing applies to them. Except for the device model and OS, they are read
only from events received since the version that added them.

`filename:cart.js` in the search box, or `filename=` on
`GET /api/v1/projects/{slug}/issues` and `/api/v1/issues`, keeps issues whose culprit or
a stack frame's file name contains it, case-insensitively. `*` is a wildcard within one
file name, and `filename:!vendor/` excludes. The names are those the SDK sent, so
minified JavaScript matches its bundle names. An issue older than this filter matches
from its next event on.

### Issue page

The page shows occurrence charts, tag facets, request timelines and the stack trace, and
pages through the issue's events. http(s) links in event messages and exception values
open in a new tab.

## User feedback

Polundra stores the feedback Sentry SDKs send: the `feedback` envelope item of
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
Feedback is kept as long as events (`POLUNDRA_EVENT_RETENTION_DAYS`).

`GET /api/v1/issues/<id>/feedback` and `GET /api/v1/projects/<slug>/feedback`
return the newest submissions and their total, `limit` up to 100 (default 50).
Sentry's deprecated `POST /api/0/projects/<org>/<project>/user-feedback/` web API
is not provided.
