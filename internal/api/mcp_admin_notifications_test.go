package api_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/notify"
)

func TestCreateNotificationChannelMasksWhatItWasGiven(t *testing.T) {
	const signingKey, headerValue = "signing-key-123", "Bearer header-secret"
	world := newAdminWorld()

	answer := callAdmin(t, world.connect(t), "manage_notification_channel", fmt.Sprintf(`{"project":"web","action":"create","name":"Hook","kind":"webhook",
		"target":"https://user:pw@hooks.example/in/abcdef?key=zzzz1234","secret":%q,"headers":{"add":[{"name":"Authorization","value":%q}]},
		"body_template":"{\"routing_key\":\"rk-secret\"}","environments":{"add":["production"]}}`, signingKey, headerValue))

	assertContains(t, answer.text, "`Hook` (id 13): webhook to `https://hooks.example/…1234`, on", "level error and above", dashboardURL+"/web/settings/notifications")
	assertContains(t, answer.structured, `"has_secret":true`, `"header_names":["Authorization"]`, `"has_body_template":true`)
	assertHides(t, answer.everything(), signingKey, headerValue, "header-secret", "abcdef", "user:pw", "rk-secret")
	if world.channels[2].Target == "" || world.channels[2].ProjectID != webProjectID {
		t.Fatalf("stored = %+v", world.channels[2])
	}
}

func TestUpdateNotificationChannelReportsTheChange(t *testing.T) {
	world := newAdminWorld()
	session := world.connect(t)

	answer := callAdmin(t, session, "manage_notification_channel",
		`{"project":"web","action":"update","channel_id":11,"target":"https://hooks.slack.com/services/T1/B1/othersecretABCD","events":{"new":false,"release":true},"threshold":{"count":10,"window_minutes":5}}`)

	assertContains(t, answer.text, "target: `"+slackMasked+"` → `https://hooks.slack.com/…ABCD`", "events: added `release`; removed `new`", "threshold: `off` → `10 events in 5 minutes`")
	assertHides(t, answer.everything(), "slacksecret", "othersecret")
	if world.channels[0].Name != "Alerts" || !world.channels[0].Enabled {
		t.Fatalf("stored = %+v, want the unnamed fields kept", world.channels[0])
	}
	again := callAdmin(t, session, "manage_notification_channel", `{"project":"web","action":"update","channel_id":11,"enabled":true}`)
	assertContains(t, again.text, "Nothing changed")
}

func TestUpdateInstanceChannelReplacesItsSecretWithoutShowingIt(t *testing.T) {
	const token = "987654321:BBnewnewnewnewnewnewnewnewnewnewnew"
	world := newAdminWorld()

	answer := callAdmin(t, world.connect(t), "manage_notification_channel",
		fmt.Sprintf(`{"action":"update","channel_id":12,"secret":%q,"proxy":"socks5://bob:proxypass@proxy.example:1080"}`, token))

	assertContains(t, answer.text, "secret: `set` → `replaced`", "proxy: `none` → `set`", dashboardURL+"/settings/notifications")
	assertContains(t, answer.structured, `"proxy":"socks5://proxy.example:1080"`)
	assertHides(t, answer.everything(), token, storedBotKey, "proxypass", "bob")
}

func TestNotificationChannelRefusalsKeepCredentialsOut(t *testing.T) {
	world := newAdminWorld()
	world.channels = append(world.channels, notify.Channel{ID: 14, ProjectID: webProjectID, Name: "Push", Kind: notify.KindNtfy, Target: "https://ntfy.sh/storedtopic", HasSecret: true, NotifyNew: true, MinLevel: "error"})
	world.secrets[14] = "tk_stored"
	session := world.connect(t)
	for arguments, want := range map[string]string{
		`{"project":"web","action":"create","name":"X","kind":"webhook","target":"https://h.example/s3cretpath","headers":{"Authorization":"s3cretvalue"}}`:                            "invalid arguments",
		`{"project":"web","action":"create","name":"X","kind":"webhook","target":"https://h.example/s3cretpath","headers":{"add":[{"name":"Authorization: s3cretvalue","value":""}]}}`: "must be the name alone",
		`{"project":"web","action":"create","name":"X","kind":"telegram","target":"-1001","secret":"s3cretvalue"}`:                                                                     "bot token must look like",
		`{"project":"web","action":"create","name":"X","kind":"slack","target":["https://h.example/s3cretpath"]}`:                                                                      "wrong type",
		`{"project":"web","action":"create","name":"X","kind":"slack","target":"https://h.example/s3cretpath","token":"s3cretvalue"}`:                                                  `unexpected additional properties ["token"]`,
		`{"project":"web","action":"create","name":"X","kind":"webhook","target":"https://h.example/s3cretpath","headers":{"add":[{"name":"Host","value":"s3cretvalue"}]}}`:            "cannot be overridden",
		`{"project":"web","action":"update","channel_id":14,"target":"https://evil.example/s3cretpath"}`:                                                                               "enter the access token again",
		`{"project":"web","action":"update","channel_id":12,"enabled":false}`:                                                                                                          "the project has no channel with this id",
		`{"action":"update","channel_id":11,"enabled":false}`:                                                                                                                          "the instance has no channel with this id",
		`{"project":"web","action":"update","channel_id":11}`:                                                                                                                          "nothing to update",
		`{"project":"web","action":"test","channel_id":11,"target":"https://h.example/s3cretpath"}`:                                                                                    "takes only channel_id",
		`{"project":"web","action":"delete"}`: "channel_id is required",
		`{"project":"web","action":"mute"}`:   "invalid action",
	} {
		answer := callAdmin(t, session, "manage_notification_channel", arguments)
		if !answer.isError || !strings.Contains(answer.text, want) {
			t.Errorf("manage_notification_channel %s = %+v, want %q", arguments, answer, want)
		}
		assertHides(t, answer.everything(), "s3cret", "tk_stored", "storedtopic")
	}
	if len(world.channels) != 3 || world.channels[2].Target != "https://ntfy.sh/storedtopic" {
		t.Fatalf("channels = %+v, want nothing stored", world.channels)
	}
}

func TestTestNotificationChannelGivesTheDestinationsReason(t *testing.T) {
	world := newAdminWorld()
	session := world.connect(t)

	assertContains(t, callAdmin(t, session, "manage_notification_channel", `{"project":"web","action":"test","channel_id":11}`).text, "accepted it")
	if len(world.sent) != 1 || world.sent[0].Target != slackURL {
		t.Fatalf("sent = %+v", world.sent)
	}
	world.sendErr = &notify.SendError{Message: "slack: HTTP 404: no_service"}
	if refused := callAdmin(t, session, "manage_notification_channel", `{"project":"web","action":"test","channel_id":11}`); !refused.isError || refused.text != "the test message was not delivered: slack: HTTP 404: no_service" {
		t.Fatalf("failed test = %+v", refused)
	}
}

func TestDeleteNotificationChannelNamesWhatIsGone(t *testing.T) {
	world := newAdminWorld()

	answer := callAdmin(t, world.connect(t), "manage_notification_channel", `{"project":"web","action":"delete","channel_id":11}`)

	assertContains(t, answer.text, "Deleted channel `Alerts` (id 11, slack to `"+slackMasked+"`)")
	assertHides(t, answer.everything(), "slacksecret")
	if len(world.channels) != 1 {
		t.Fatalf("channels = %+v, want only the instance channel", world.channels)
	}
}

func TestDeliveriesShowErrorTextOnlyWhenItCannotQuoteAnEvent(t *testing.T) {
	world := newAdminWorld()
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	world.attempts[webChannelID] = []notify.Attempt{
		{At: at, Trigger: notify.TriggerNew, IssueID: 5, Number: 2, ProjectSlug: "web", StatusCode: 400, Error: "slack: HTTP 400: quotes TypeError", ResponseBody: "reply body", Outcome: notify.AttemptAbandoned},
		{At: at, Trigger: notify.TriggerNew, IssueID: 5, Number: 1, Error: "slack: dial tcp: timeout", Outcome: notify.AttemptRetried},
		{At: at, Trigger: notify.TriggerNew, IssueID: 5, Number: 1, Error: `slack: malformed HTTP response "TypeError in a"`, Outcome: notify.AttemptRetried},
		{At: at, Trigger: notify.TriggerNew, IssueID: 5, Number: 1, Error: `slack: net/http: HTTP/1.x transport connection broken: unsupported transfer encoding: "TypeError in b"`, Outcome: notify.AttemptRetried},
		{At: at, Trigger: notify.TriggerTest, Number: 1, StatusCode: 404, Error: "slack: HTTP 404: no_service", ResponseBody: "reply body", Outcome: notify.AttemptTestFailed},
	}
	session := world.connect(t)

	answer := callAdmin(t, session, "list_notification_deliveries", `{"project":"web","channel_id":11}`)

	assertContains(t, answer.text, "issue 5, attempt 2: HTTP 400, given up", "attempt 1: slack: dial tcp: timeout", "slack: HTTP 404: no_service")
	assertContains(t, answer.structured, `"issue_url":"`+dashboardURL+`/web/issues/5"`, `"status_code":400`)
	assertHides(t, answer.everything(), "TypeError", "reply body")
	if refused := callAdmin(t, session, "list_notification_deliveries", `{"project":"web","channel_id":12}`); !refused.isError || !strings.Contains(refused.text, "no channel with this id") {
		t.Fatalf("another scope's channel = %+v, want a refusal", refused)
	}
}

func TestDeliveriesOfAnInstanceChannelLinkToTheIssuesProject(t *testing.T) {
	world := newAdminWorld()
	world.attempts[instChannelID] = []notify.Attempt{{Trigger: notify.TriggerNew, IssueID: 5, ProjectSlug: "api", Number: 1, StatusCode: 200, Outcome: notify.AttemptSent}}

	answer := callAdmin(t, world.connect(t), "list_notification_deliveries", `{"channel_id":12}`)

	assertContains(t, answer.structured, `"issue_url":"`+dashboardURL+`/api/issues/5"`)
}

func TestAThresholdPartCanChangeAlone(t *testing.T) {
	world := newAdminWorld()
	session := world.connect(t)
	update := func(threshold string) toolAnswer {
		return callAdmin(t, session, "manage_notification_channel", `{"project":"web","action":"update","channel_id":11,"threshold":`+threshold+`}`)
	}

	if refused := update(`{"count":10}`); !refused.isError || !strings.Contains(refused.text, "threshold window must be") {
		t.Fatalf("count alone with no stored threshold = %+v, want the window asked for", refused)
	}
	assertContains(t, update(`{"count":10,"window_minutes":5}`).text, "threshold: `off` → `10 events in 5 minutes`")
	assertContains(t, update(`{"count":20}`).text, "→ `20 events in 5 minutes`")
	assertContains(t, update(`{"window_minutes":30}`).text, "→ `20 events in 30 minutes`")
	assertContains(t, update(`{"count":0}`).text, "→ `off`")
}

func TestARefusedTestThatCouldNotBeLoggedReportsTheLogFailure(t *testing.T) {
	world := newAdminWorld()
	world.sendErr = &notify.SendError{Message: "slack: HTTP 404: no_service", Permanent: true}
	world.logErr = errStorageDown

	refused := callAdmin(t, world.connect(t), "manage_notification_channel", `{"project":"web","action":"test","channel_id":11}`)

	if !refused.isError || refused.text != "the test message was not delivered: slack: HTTP 404: no_service" {
		t.Fatalf("answer = %+v, want the destination's reason", refused)
	}
	if len(world.reported) != 1 || !errors.Is(world.reported[0], errStorageDown) {
		t.Fatalf("reported = %v, want the log failure", world.reported)
	}
}

func TestALastErrorWithoutItsDeliveryIsNotQuoted(t *testing.T) {
	world := newAdminWorld()
	world.channels[1].LastError = "telegram: HTTP 400: quotes TypeError"
	world.channels[1].LastErrorAt = new(time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC))

	answer := callAdmin(t, world.connect(t), "get_instance_settings", `{}`)

	assertContains(t, answer.text, "Channel `Ops` (id 12) is failing", "its details are in the dashboard")
	assertHides(t, answer.everything(), "quotes TypeError")
}

func TestSetNotificationMuteRules(t *testing.T) {
	world := newAdminWorld()
	world.muted = []notify.MuteRule{{Field: notify.MuteTitle, Pattern: "old"}, {Field: notify.MuteCulprit, Pattern: "kept"}}
	session := world.connect(t)

	answer := callAdmin(t, session, "set_notification_mute_rules", `{"project":"web","add":[{"field":"exception_type","pattern":"^Abort"}],"remove":[{"field":"title","pattern":"old"}]}`)

	assertContains(t, answer.text, "added `exception_type ~ ^Abort`; removed `title ~ old`", dashboardURL+"/web/settings/notifications")
	if want := []notify.MuteRule{{Field: notify.MuteCulprit, Pattern: "kept"}, {Field: notify.MuteExceptionType, Pattern: "^Abort"}}; !slices.Equal(world.muted, want) {
		t.Fatalf("stored = %v, want %v", world.muted, want)
	}
	for arguments, want := range map[string]string{
		`{"project":"web"}`: "nothing to update",
		`{"project":"web","add":[{"field":"level","pattern":"x"}]}`: "title, culprit or exception_type",
	} {
		if refused := callAdmin(t, session, "set_notification_mute_rules", arguments); !refused.isError || !strings.Contains(refused.text, want) {
			t.Errorf("set_notification_mute_rules %s = %+v, want %q", arguments, refused, want)
		}
	}
}
