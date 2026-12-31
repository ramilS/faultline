package api_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/tracker"
)

func TestCreateTrackerIntegrationOfAProject(t *testing.T) {
	const token = "lin_api_newtoken"
	world := newAdminWorld()

	answer := callAdmin(t, world.connect(t), "manage_tracker_integration",
		fmt.Sprintf(`{"project":"web","action":"create","name":"Tasks","kind":"linear","secret":%q,"settings":{"team":"ENG"}}`, token))

	assertContains(t, answer.text, "Created a tracker integration of project `Web` (`web`)", "`Tasks` (id 53): linear at `https://api.linear.app/graphql`, on; team `ENG`",
		"Call action preview", dashboardURL+"/web/settings/trackers")
	assertContains(t, answer.structured, `"integration_id":53`, `"has_secret":true`, `"team":"ENG"`)
	assertHides(t, answer.everything(), token)
	if world.saved[53].Secret != token || world.trackers[2].ProjectID != webProjectID {
		t.Fatalf("stored = %+v with %+v", world.trackers[2], world.saved[53])
	}
}

func TestCreateCustomTrackerMasksWhatItWasGiven(t *testing.T) {
	const token, headerValue = "custom-token-123", "header-secret"
	world := newAdminWorld()

	answer := callAdmin(t, world.connect(t), "manage_tracker_integration", fmt.Sprintf(`{"action":"create","name":"Hook","kind":"http",
		"target":"https://tasks.example/in/abcdef?key=zzzz1234","secret":%q,"headers":{"add":[{"name":"X-Auth","value":%q}]},
		"body_template":"{\"routing_key\":\"rk-secret\"}","projects":{"add":["web"]}}`, token, headerValue))

	assertContains(t, answer.text, "of all projects", "`Hook` (id 53): http at `https://tasks.example/…1234`, on", "serves `web`", dashboardURL+"/settings/trackers")
	assertContains(t, answer.structured, `"header_names":["X-Auth"]`, `"has_body_template":true`)
	assertHides(t, answer.everything(), token, headerValue, "abcdef", "rk-secret")
	if saved := world.saved[53]; saved.Secret != token || saved.Headers[0].Value != headerValue {
		t.Fatalf("stored = %+v", saved)
	}
}

func TestUpdateTrackerIntegrationReportsTheChange(t *testing.T) {
	const token = "ghp_newtrackertoken"
	world := newAdminWorld()
	session := world.connect(t)

	answer := callAdmin(t, session, "manage_tracker_integration",
		fmt.Sprintf(`{"project":"web","action":"update","integration_id":51,"name":"Bugs","secret":%q,"enabled":false,"settings":{"repository":"acme/web","labels":{"add":["faultline"],"remove":["bug"]}}}`, token))

	assertContains(t, answer.text, "name: `Board` → `Bugs`", "secret: `set` → `replaced`", "repository: `acme/shop` → `acme/web`",
		"labels: added `faultline`; removed `bug`", "enabled: `on` → `off`")
	assertHides(t, answer.everything(), token, storedTrackerToken)
	if world.saved[webTrackerID].Secret != token {
		t.Fatalf("stored = %+v, want the new token", world.saved[webTrackerID])
	}
	again := callAdmin(t, session, "manage_tracker_integration", `{"project":"web","action":"update","integration_id":51,"name":"Bugs"}`)
	assertContains(t, again.text, "Nothing changed")
	if world.saved[webTrackerID].Secret != token || world.trackers[0].Settings.Repository != "acme/web" {
		t.Fatalf("stored = %+v, want the unnamed fields kept", world.trackers[0])
	}
}

func TestUpdateCustomTrackerReplacesCredentialsWithoutShowingThem(t *testing.T) {
	const token, headerValue = "replacement-token", "replacement-header"
	world := newAdminWorld()

	answer := callAdmin(t, world.connect(t), "manage_tracker_integration", fmt.Sprintf(`{"action":"update","integration_id":52,"target":"https://tasks.example/in/othersecretABCD",
		"secret":%q,"headers":{"add":[{"name":"x-key","value":%q}]},"body_template":"{\"routing_key\":\"rk-secret\"}"}`, token, headerValue))

	assertContains(t, answer.text, "target: `"+customTrackerShown+"` → `https://tasks.example/…ABCD`", "secret: `set` → `replaced`",
		"header x-key: `set` → `replaced`", "body template: `none` → `set`")
	assertHides(t, answer.everything(), token, headerValue, storedTrackerToken, storedHeaderValue, "trackersecret", "othersecret", "rk-secret")
	if saved := world.saved[instTrackerID]; saved.Secret != token || saved.Headers[0].Value != headerValue {
		t.Fatalf("stored = %+v", saved)
	}
}

func TestTrackerIntegrationRefusalsKeepCredentialsOut(t *testing.T) {
	world := newAdminWorld()
	session := world.connect(t)
	for arguments, want := range map[string]string{
		`{"action":"create","name":"X","kind":"http","target":"https://h.example/s3cretpath","headers":{"Authorization":"s3cretvalue"}}`:                            "invalid arguments",
		`{"action":"create","name":"X","kind":"http","target":["https://h.example/s3cretpath"]}`:                                                                    "wrong type",
		`{"action":"create","name":"X","kind":"linear","secret":["s3cretvalue"]}`:                                                                                   "wrong type",
		`{"action":"create","name":"X","kind":"linear","token":"s3cretvalue"}`:                                                                                      `unexpected additional properties ["token"]`,
		`{"action":"create","name":"X","kind":"http","target":"https://h.example/s3cretpath","headers":{"add":[{"name":"Authorization: s3cretvalue","value":""}]}}`: "must be the name alone",
		`{"action":"create","name":"X","kind":"http","target":"https://h.example/s3cretpath","headers":{"add":[{"name":"s3cretvalue[]","value":"s3cretvalue[]"}]}}`: "not a valid HTTP header name",
		`{"project":"web","action":"create","name":"X","kind":"github","secret":"s3cretvalue","settings":{"repository":"shop"}}`:                                    "repository must be owner/name",
		`{"project":"web","action":"create","name":"Board","kind":"github","secret":"s3cretvalue","settings":{"repository":"acme/shop"}}`:                           "already has this name",
		`{"project":"web","action":"create","name":"X","kind":"github","settings":{"repository":"acme/shop"}}`:                                                      "token is required",
		`{"action":"update","integration_id":52,"target":"https://evil.example/s3cretpath"}`:                                                                        "enter the token again",
		`{"project":"web","action":"update","integration_id":51,"kind":"linear"}`:                                                                                   "kind cannot be changed",
		`{"project":"web","action":"update","integration_id":52,"enabled":false}`:                                                                                   "the project has no tracker integration with this id",
		`{"action":"update","integration_id":51,"enabled":false}`:                                                                                                   "no tracker integration for all projects has this id",
		`{"project":"web","action":"preview","integration_id":52}`:                                                                                                  "the project has no tracker integration with this id",
		`{"project":"web","action":"delete","integration_id":52}`:                                                                                                   "the project has no tracker integration with this id",
		`{"project":"web","action":"update","integration_id":51}`:                                                                                                   "nothing to update",
		`{"action":"preview","integration_id":52,"secret":"s3cretvalue"}`:                                                                                           "takes only integration_id",
		`{"project":"web","action":"create","integration_id":51,"name":"X"}`:                                                                                        "create takes no integration_id",
		`{"project":"web","action":"delete"}`:                                                                                                                       "integration_id is required",
		`{"project":"web","action":"test"}`:                                                                                                                         "invalid action",
	} {
		answer := callAdmin(t, session, "manage_tracker_integration", arguments)
		if !answer.isError || !strings.Contains(answer.text, want) {
			t.Errorf("manage_tracker_integration %s = %+v, want %q", arguments, answer, want)
		}
		assertHides(t, answer.everything(), "s3cret", storedTrackerToken, storedHeaderValue, "trackersecret")
	}
	if len(world.trackers) != 2 || world.trackers[1].Target != customTrackerURL {
		t.Fatalf("trackers = %+v, want nothing stored", world.trackers)
	}
}

func TestPreviewTrackerIntegrationShowsTheRequestWithoutCredentials(t *testing.T) {
	world := newAdminWorld()
	session := world.connect(t)

	known := callAdmin(t, session, "manage_tracker_integration", `{"project":"web","action":"preview","integration_id":51}`)
	assertContains(t, known.text, "Nothing was sent", "POST `https://api.github.com/repos/acme/shop/issues`", "```\n{", `"labels":["bug"]`)
	assertContains(t, known.structured, `"method":"POST"`, `"changes":[]`)

	custom := callAdmin(t, session, "manage_tracker_integration", `{"action":"preview","integration_id":52}`)
	assertContains(t, custom.text, "POST `"+customTrackerShown+"`", "issue_url")
	assertHides(t, custom.everything(), "trackersecret", storedTrackerToken, storedHeaderValue, "body_hidden")

	world.trackers[1].BodyTemplate = `{"routing_key":"rk-secret","title":{{json .Title}}}`
	templated := callAdmin(t, session, "manage_tracker_integration", `{"action":"preview","integration_id":52}`)
	assertContains(t, templated.text, "only the dashboard shows it")
	assertContains(t, templated.structured, `"body_hidden":true`)
	assertHides(t, templated.everything(), "rk-secret", "routing_key")
}

func TestDeleteTrackerIntegrationNamesWhatIsGone(t *testing.T) {
	world := newAdminWorld()

	answer := callAdmin(t, world.connect(t), "manage_tracker_integration", `{"action":"delete","integration_id":52}`)

	assertContains(t, answer.text, "Deleted tracker integration `Shared` (id 52, http at `"+customTrackerShown+"`) of all projects", "keep the links")
	assertContains(t, answer.structured, `"setting":"tracker integrations"`)
	assertHides(t, answer.everything(), "trackersecret")
	if len(world.trackers) != 1 || world.trackers[0].ID != webTrackerID {
		t.Fatalf("trackers = %+v, want only the project's", world.trackers)
	}
}

func TestSettingsListTheTrackerIntegrationsThatServeTheProject(t *testing.T) {
	world := newAdminWorld()
	world.trackers = append(world.trackers, tracker.Integration{ID: 54, Name: "Elsewhere", Kind: tracker.KindLinear, Projects: []string{"api"}},
		tracker.Integration{ID: 55, Name: "Listed", Kind: tracker.KindLinear, Projects: []string{"web"}})
	session := world.connect(t)

	project := callAdmin(t, session, "get_project_settings", `{"project":"web"}`)
	assertContains(t, project.text, "## Issue trackers\n- `Board` (id 51): github at `https://api.github.com`, on; repository `acme/shop`; labels `bug`\n",
		"- integration for all projects `Shared` (id 52): http at `"+customTrackerShown+"`", "integration for all projects `Listed`", dashboardURL+"/web/settings/trackers")
	assertContains(t, project.structured, `"instance_integrations":{"items":[`, `"repository":"acme/shop"`)
	assertHides(t, project.everything(), "Elsewhere", "trackersecret", storedTrackerToken, storedHeaderValue)

	instance := callAdmin(t, session, "get_instance_settings", `{}`)
	assertContains(t, instance.text, "## Issue trackers\n- `Shared` (id 52)", "serves every project", "`Elsewhere`", dashboardURL+"/settings/trackers")
	assertHides(t, instance.everything(), "Board", "trackersecret", storedTrackerToken, storedHeaderValue)
}

func TestWithoutTheTrackerServiceSettingsLeaveTrackersOut(t *testing.T) {
	world := newAdminWorld()
	world.withoutTrackers = true
	session := world.connect(t)

	if names := mcpToolNames(t, session); slices.Contains(names, "manage_tracker_integration") {
		t.Fatalf("tools = %v, want no tracker tool", names)
	}
	for tool, arguments := range map[string]string{"get_project_settings": `{"project":"web"}`, "get_instance_settings": `{}`} {
		answer := callAdmin(t, session, tool, arguments)
		if answer.isError {
			t.Fatalf("%s = %s", tool, answer.text)
		}
		assertHides(t, answer.everything(), "Issue trackers", `"trackers`)
	}
}
