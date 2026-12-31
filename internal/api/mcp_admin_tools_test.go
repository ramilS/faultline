package api_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/grouping"
	"github.com/ramilS/faultline/internal/inboundfilter"
	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/scrub"
	"github.com/ramilS/faultline/internal/spike"
)

func TestAdminToolsAreTypedAndHonestAboutWhatTheyDestroy(t *testing.T) {
	session := newAdminWorld().connect(t)
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	readOnly := []string{"get_instance_settings", "get_project_settings", "list_notification_deliveries", "list_projects", "preview_data_scrubbing"}
	destructive := []string{"manage_dsn_key", "manage_grouping_rule", "manage_notification_channel", "manage_tracker_integration", "set_inbound_filters"}
	additive := []string{"create_project", "set_data_scrubbing", "set_notification_mute_rules", "set_spike_protection", "update_project"}
	names := make([]string, 0, len(listed.Tools))
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
		if tool.Name != "list_projects" && tool.OutputSchema == nil {
			t.Errorf("%s has no output schema", tool.Name)
		}
		if tool.Annotations.ReadOnlyHint != slices.Contains(readOnly, tool.Name) {
			t.Errorf("%s readOnlyHint = %v", tool.Name, tool.Annotations.ReadOnlyHint)
		}
		hint := tool.Annotations.DestructiveHint
		if !tool.Annotations.ReadOnlyHint && (hint == nil || *hint != slices.Contains(destructive, tool.Name)) {
			t.Errorf("%s destructiveHint = %v", tool.Name, hint)
		}
	}
	want := slices.Sorted(slices.Values(slices.Concat(readOnly, destructive, additive)))
	if !slices.Equal(names, want) {
		t.Fatalf("tools = %v, want %v", names, want)
	}
	instructions := session.InitializeResult().Instructions
	for _, name := range want {
		if !strings.Contains(instructions, name) {
			t.Errorf("instructions do not mention %s", name)
		}
	}
}

func TestAFormerOwnerGetsNoConfigurationTools(t *testing.T) {
	world := newAdminWorld()
	world.role = auth.RoleMember

	if names := mcpToolNames(t, world.connect(t)); !slices.Equal(names, []string{"list_projects"}) {
		t.Fatalf("tools = %v, want only list_projects", names)
	}
}

func TestTheAuditLineNamesTheProjectAndNothingElse(t *testing.T) {
	world := newAdminWorld()
	session := world.connect(t)

	callAdmin(t, session, "update_project", `{"project":"web","name":"Secret plan"}`)
	callAdmin(t, session, "create_project", `{"slug":"billing","name":"Billing","platform":"go"}`)
	callAdmin(t, session, "get_project_settings", `{"project":"not a slug\nforged line"}`)
	callAdmin(t, session, "get_instance_settings", `{}`)

	want := []string{
		`mcp tool "update_project" called by user 3 with api token 41 on project "web"`,
		`mcp tool "create_project" called by user 3 with api token 41 on project "billing"`,
		`mcp tool "get_project_settings" called by user 3 with api token 41`,
		`mcp tool "get_instance_settings" called by user 3 with api token 41`,
	}
	if !slices.Equal(world.audited, want) {
		t.Fatalf("audit = %q, want %q", world.audited, want)
	}
}

func TestGetProjectSettingsLeadsWithWhatNeedsAttention(t *testing.T) {
	world := newAdminWorld()
	failedAt := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	world.keys[0].RevokedAt = &failedAt
	world.scrubbing.Enabled = false
	world.spikes = []spike.Record{{StartedAt: time.Now().Add(-time.Minute), LastDroppedAt: time.Now(), Dropped: 77, LimitPerHour: 1000}}
	world.channels[0].LastError = `slack: HTTP 400: cannot show TypeError: secret customer`
	world.channels[0].LastErrorAt = &failedAt
	world.attempts[webChannelID] = []notify.Attempt{{Trigger: notify.TriggerNew, StatusCode: 400, Error: world.channels[0].LastError, Outcome: notify.AttemptAbandoned}}

	answer := callAdmin(t, world.connect(t), "get_project_settings", `{"project":"web"}`)

	attention, rest, _ := strings.Cut(answer.text, "## General")
	assertContains(t, attention, "No active DSN key", "77 dropped", "Data scrubbing is off", "Channel `Alerts` (id 11) is failing, last on 2 Dec 2026: HTTP 400, given up")
	assertContains(t, rest, filterRuleID, "dropped 42", "message:a* => a (id 31)", slackMasked, "channel for all projects `Ops`", "-100200300",
		dashboardURL+"/web/settings/filters", dashboardURL+"/web/settings/notifications", dashboardURL+"/web/settings/keys")
	assertContains(t, rest, "## Limits\n- allowed domains: `a.example`\n- event rate limit per minute: no limit\n"+dashboardURL+"/web/settings/filters\n")
	assertHides(t, answer.everything(), "secret customer", "slacksecret", storedBotKey)
	var settings struct {
		NeedsAttention []string `json:"needs_attention"`
		RevokedKeys    int      `json:"revoked_keys"`
	}
	answer.decode(t, &settings)
	if len(settings.NeedsAttention) != 4 || settings.RevokedKeys != 1 {
		t.Fatalf("structured = %+v", settings)
	}
}

func TestGetProjectSettingsOfAHealthyProject(t *testing.T) {
	answer := callAdmin(t, newAdminWorld().connect(t), "get_project_settings", `{"project":"web"}`)

	assertContains(t, answer.text, "Nothing needs attention.", "https://aaaa1111bbbb@faultline.example/7")
}

func TestProjectSettingsListEveryItem(t *testing.T) {
	const last = 24
	world := newAdminWorld()
	serving := &world.channels[1]
	serving.AllProjects = false
	serving.Projects = []string{"web"}
	world.project.AllowedDomains, world.keys, world.filters.Rules, world.rules = nil, nil, nil, nil
	for index := range last + 1 {
		name := fmt.Sprintf("item-%02d", index)
		world.project.AllowedDomains = append(world.project.AllowedDomains, name+".example")
		world.keys = append(world.keys, project.Key{ID: int64(100 + index), ProjectID: webProjectID, PublicKey: "key" + name})
		world.filters.Rules = append(world.filters.Rules, inboundfilter.Rule{ID: "filter-" + name, Kind: "message", Mode: "glob", Pattern: name})
		world.rules = append(world.rules, grouping.Rule{ID: int64(200 + index), ProjectID: webProjectID, Position: index + 1, Matcher: "message:" + name, Template: "t"})
		world.scrubbing.ExtraFields = append(world.scrubbing.ExtraFields, "extra-"+name)
		world.scrubbing.SafeFields = append(world.scrubbing.SafeFields, "safe-"+name)
		world.scrubbing.Rules = append(world.scrubbing.Rules, scrub.Rule{Name: "scrub-" + name, Pattern: "x"})
		world.muted = append(world.muted, notify.MuteRule{Field: "title", Pattern: "mute-" + name})
		serving.Projects = append(serving.Projects, "served-"+name)
	}
	serving.MuteRules = []notify.MuteRule{{Field: "culprit", Pattern: "vendor/"}}
	serving.TagFilters = []notify.TagFilter{{Key: "customer", Value: "acme-*"}}

	answer := callAdmin(t, world.connect(t), "get_project_settings", `{"project":"web"}`)

	for name, shown := range map[string]string{"text": answer.text, "structured content": answer.structured} {
		t.Run(name, func(t *testing.T) {
			assertContains(t, shown, "item-24.example", "keyitem-24", "filter-item-24", "message:item-24", "extra-item-24", "safe-item-24", "scrub-item-24", "mute-item-24", "served-item-24", "vendor/", "acme-*")
		})
	}
	assertContains(t, answer.text, "key 124:", "(id 224)")
	assertHides(t, answer.text, " more")
}

func TestInstanceSettingsListEveryItem(t *testing.T) {
	world := newAdminWorld()
	for index := range 25 {
		world.global = append(world.global, scrub.Rule{Name: fmt.Sprintf("rule-%02d", index), Pattern: "x"})
		world.channels[1].Projects = append(world.channels[1].Projects, fmt.Sprintf("served-%02d", index))
	}
	world.channels[1].AllProjects = false

	answer := callAdmin(t, world.connect(t), "get_instance_settings", `{}`)

	assertContains(t, answer.text, "rule-24", "served-24")
	assertContains(t, answer.structured, "rule-24", "served-24")
}

func TestChangeReportsAndDeliveriesAreCutWithACount(t *testing.T) {
	world := newAdminWorld()
	domains := make([]string, 25)
	for index := range domains {
		domains[index] = fmt.Sprintf("host-%02d.example", index)
		world.attempts[webChannelID] = append(world.attempts[webChannelID], notify.Attempt{Trigger: notify.TriggerNew, Number: 1, StatusCode: 200 + index, Outcome: notify.AttemptSent})
	}
	added, err := json.Marshal(domains)
	if err != nil {
		t.Fatal(err)
	}
	session := world.connect(t)

	changed := callAdmin(t, session, "update_project", fmt.Sprintf(`{"project":"web","allowed_domains":{"add":%s}}`, added))
	assertContains(t, changed.text, "host-19.example` and 5 more")
	assertHides(t, changed.everything(), "host-20.example")

	deliveries := callAdmin(t, session, "list_notification_deliveries", `{"project":"web","channel_id":11}`)
	assertContains(t, deliveries.text, "HTTP 219", "and 5 more")
	assertContains(t, deliveries.structured, `"total":25`)
	assertHides(t, deliveries.everything(), "HTTP 220", `"status_code":220`)

	served := callAdmin(t, session, "manage_notification_channel", fmt.Sprintf(`{"action":"update","channel_id":12,"all_projects":false,"projects":{"add":%s}}`, strings.ReplaceAll(string(added), ".example", "")))
	assertContains(t, served.structured, `"total":25`)
	assertHides(t, served.everything(), "host-20")
}

func TestAnUnknownProjectIsRefusedByEveryProjectTool(t *testing.T) {
	session := newAdminWorld().connect(t)
	for tool, arguments := range map[string]string{
		"get_project_settings":         `{"project":"nope"}`,
		"update_project":               `{"project":"nope","name":"x"}`,
		"manage_dsn_key":               `{"project":"nope","action":"create"}`,
		"set_inbound_filters":          `{"project":"nope","presets":{"enable":["crawlers"]}}`,
		"set_spike_protection":         `{"project":"nope","enabled":false}`,
		"manage_grouping_rule":         `{"project":"nope","action":"delete","rule_id":31}`,
		"set_data_scrubbing":           `{"project":"nope","add_extra_fields":["iban"]}`,
		"preview_data_scrubbing":       `{"project":"nope","sample":"x"}`,
		"manage_notification_channel":  `{"project":"nope","action":"delete","channel_id":11}`,
		"manage_tracker_integration":   `{"project":"nope","action":"delete","integration_id":51}`,
		"list_notification_deliveries": `{"project":"nope","channel_id":11}`,
		"set_notification_mute_rules":  `{"project":"nope","add":[{"field":"title","pattern":"x"}]}`,
	} {
		if answer := callAdmin(t, session, tool, arguments); !answer.isError || answer.text != "project not found; list_projects names the projects" {
			t.Errorf("%s on an unknown project = %+v", tool, answer)
		}
	}
}

func TestGetInstanceSettingsShowsChannelsAndRules(t *testing.T) {
	world := newAdminWorld()
	callAdmin(t, world.connect(t), "set_data_scrubbing", `{"add_rules":[{"name":"Order","pattern":"ord-\\d+"}]}`)

	answer := callAdmin(t, world.connect(t), "get_instance_settings", `{}`)

	assertContains(t, answer.text, "`Ops` (id 12): telegram to `-100200300`", "serves every project", `Order: ord-\d+ => [Filtered]`,
		dashboardURL+"/settings/notifications", dashboardURL+"/settings/data-scrubbing")
	assertHides(t, answer.everything(), storedBotKey, "Alerts")
}

func TestCreateProjectAnswersWithTheDSN(t *testing.T) {
	world := newAdminWorld()

	answer := callAdmin(t, world.connect(t), "create_project", `{"slug":"billing","name":"Billing","platform":"go"}`)

	assertContains(t, answer.text, "```\nhttps://cccc2222dddd@faultline.example/8\n```", dashboardURL+"/billing/settings/keys")
	if key := world.keys[len(world.keys)-1]; key.RateLimitRPS != 200 || key.RateLimitBurst != 1000 || key.ProjectID != 8 {
		t.Fatalf("created key = %+v, want the dashboard's default limits", key)
	}
}

func TestCreateProjectWithoutAPublicURLSaysTheHostIsMissing(t *testing.T) {
	world := newAdminWorld()
	world.publicURL = ""

	answer := callAdmin(t, world.connect(t), "create_project", `{"slug":"billing","name":"Billing","platform":"go"}`)

	assertContains(t, answer.text, "`cccc2222dddd`, project id 8", "host is missing")
	assertHides(t, answer.everything(), `"dsn"`, `"url"`, "dashboard: ", "keys page")
}

func TestCreateProjectWhoseKeyFailsSaysTheProjectExists(t *testing.T) {
	world := newAdminWorld()
	world.keyErr = errStorageDown

	answer := callAdmin(t, world.connect(t), "create_project", `{"slug":"billing","name":"Billing","platform":"go"}`)

	assertContains(t, answer.text, "Created project `Billing` (`billing`)", "do not create it again", "manage_dsn_key")
	assertHides(t, answer.everything(), errStorageDown.Error())
	if len(world.reported) != 1 {
		t.Fatalf("reported = %v, want the key failure", world.reported)
	}
}

func TestCreateProjectRefusals(t *testing.T) {
	session := newAdminWorld().connect(t)
	for arguments, want := range map[string]string{
		`{"slug":"web","name":"Web","platform":"go"}`:            "already exists",
		`{"slug":"settings","name":"Web","platform":"go"}`:       "slug must be",
		`{"slug":"billing","name":"Billing","platform":"cobol"}`: "platform must be one of javascript",
	} {
		if answer := callAdmin(t, session, "create_project", arguments); !answer.isError || !strings.Contains(answer.text, want) {
			t.Errorf("create_project %s = %+v, want %q", arguments, answer, want)
		}
	}
}

func TestUpdateProjectReportsBeforeAndAfter(t *testing.T) {
	world := newAdminWorld()
	session := world.connect(t)

	answer := callAdmin(t, session, "update_project",
		`{"project":"web","name":"Shop","allowed_domains":{"add":["b.example"],"remove":["a.example"]},"event_rate_limit_per_minute":600}`)

	assertContains(t, answer.text, "name: `Web` → `Shop`", "allowed domains: added `b.example`; removed `a.example`",
		"event rate limit per minute: `no limit` → `600`", dashboardURL+"/web/settings/general")
	if world.project.Platform != "javascript" || !slices.Equal(world.project.AllowedDomains, []string{"b.example"}) {
		t.Fatalf("stored = %+v", world.project)
	}
	again := callAdmin(t, session, "update_project", `{"project":"web","name":"Shop"}`)
	assertContains(t, again.text, "Nothing changed")
	if !strings.Contains(again.structured, `"changes":[]`) {
		t.Fatalf("structured = %s, want no changes", again.structured)
	}
}

func TestUpdateProjectRefusals(t *testing.T) {
	world := newAdminWorld()
	session := world.connect(t)
	for arguments, want := range map[string]string{
		`{"project":"web"}`: "nothing to update",
		`{"project":"web","name":"Shop","event_rate_limit_per_minute":-1}`:                          "0 for no limit",
		`{"project":"web","name":"Shop","source_links":{"template":"https://git.example/no-path"}}`: "must contain {path}",
	} {
		if answer := callAdmin(t, session, "update_project", arguments); !answer.isError || !strings.Contains(answer.text, want) {
			t.Errorf("update_project %s = %+v, want %q", arguments, answer, want)
		}
	}
	if world.project.Name != "Web" {
		t.Fatalf("name = %q, want a refused call to change nothing", world.project.Name)
	}
}

func TestManageDSNKey(t *testing.T) {
	world := newAdminWorld()
	session := world.connect(t)

	created := callAdmin(t, session, "manage_dsn_key", `{"project":"web","action":"create"}`)
	assertContains(t, created.text, "https://cccc2222dddd@faultline.example/7")

	revoked := callAdmin(t, session, "manage_dsn_key", `{"project":"web","action":"revoke","key_id":21}`)
	assertContains(t, revoked.text, "Revoked DSN key 21", "aaaa••••bbbb")
	if world.keys[0].RevokedAt == nil {
		t.Fatal("key 21 is not revoked")
	}
	assertContains(t, callAdmin(t, session, "manage_dsn_key", `{"project":"web","action":"revoke","key_id":21}`).text, "Nothing changed", "2 Dec 2026")

	for arguments, want := range map[string]string{
		`{"project":"web","action":"revoke","key_id":99}`: "has no DSN key 99",
		`{"project":"web","action":"revoke"}`:             "key_id is required",
		`{"project":"web","action":"create","key_id":21}`: "only for action revoke",
		`{"project":"web","action":"rotate"}`:             "must be create or revoke",
	} {
		if answer := callAdmin(t, session, "manage_dsn_key", arguments); !answer.isError || !strings.Contains(answer.text, want) {
			t.Errorf("manage_dsn_key %s = %+v, want %q", arguments, answer, want)
		}
	}
}

func TestSetInboundFilters(t *testing.T) {
	world := newAdminWorld()
	session := world.connect(t)

	answer := callAdmin(t, session, "set_inbound_filters",
		`{"project":"web","presets":{"enable":["crawlers"]},"rules":{"add":[{"kind":"environment","pattern":"dev*"}]}}`)

	assertContains(t, answer.text, "presets: added `crawlers`", "environment glob dev*", dashboardURL+"/web/settings/filters")
	if len(world.filters.Rules) != 2 {
		t.Fatalf("rules = %+v, want the stored one kept", world.filters.Rules)
	}
	for arguments, want := range map[string]string{
		`{"project":"web"}`: "nothing to update",
		`{"project":"web","presets":{"enable":["localhost"]}}`:      `unknown preset "localhost"`,
		`{"project":"web","rules":{"remove":["00000000000000ff"]}}`: "has no rule with id",
	} {
		if refused := callAdmin(t, session, "set_inbound_filters", arguments); !refused.isError || !strings.Contains(refused.text, want) {
			t.Errorf("set_inbound_filters %s = %+v, want %q", arguments, refused, want)
		}
	}
}

func TestSetSpikeProtection(t *testing.T) {
	session := newAdminWorld().connect(t)

	assertContains(t, callAdmin(t, session, "set_spike_protection", `{"project":"web","multiplier":20}`).text, "multiplier: `10 (default for all projects)` → `20`")
	assertContains(t, callAdmin(t, session, "set_spike_protection", `{"project":"web","reset":true}`).text, "multiplier: `20` → `10 (default for all projects)`")
	assertContains(t, callAdmin(t, session, "set_spike_protection", `{"project":"web","reset":true}`).text, "Nothing changed")

	for arguments, want := range map[string]string{
		`{"project":"web"}`:                             "nothing to update",
		`{"project":"web","multiplier":1}`:              "multiplier must be between 2",
		`{"project":"web","multiplier":5,"reset":true}`: "send it alone",
	} {
		if refused := callAdmin(t, session, "set_spike_protection", arguments); !refused.isError || !strings.Contains(refused.text, want) {
			t.Errorf("set_spike_protection %s = %+v, want %q", arguments, refused, want)
		}
	}
}

func TestSetSpikeProtectionReportsWhatItStoredWithoutReadingItBack(t *testing.T) {
	world := newAdminWorld()
	world.spikeErr = errStorageDown

	answer := callAdmin(t, world.connect(t), "set_spike_protection", `{"project":"web","multiplier":20}`)

	assertContains(t, answer.text, "multiplier: `10 (default for all projects)` → `20`")
	if answer.isError || len(world.reported) != 0 {
		t.Fatalf("answer = %+v, reported = %v", answer, world.reported)
	}
}

func TestManageGroupingRule(t *testing.T) {
	world := newAdminWorld()
	session := world.connect(t)

	assertContains(t, callAdmin(t, session, "manage_grouping_rule", `{"project":"web","action":"update","rule_id":31,"template":"b"}`).text, "template: `a` → `b`")
	if world.rules[0].Matcher != "message:a*" {
		t.Fatalf("matcher = %q, want it kept", world.rules[0].Matcher)
	}
	assertContains(t, callAdmin(t, session, "manage_grouping_rule", `{"project":"web","action":"move","rule_id":31,"direction":"down"}`).text, "Nothing changed: grouping rule 31", "is already the last one")
	assertContains(t, callAdmin(t, session, "manage_grouping_rule", `{"project":"web","action":"create","matcher":"logger:db","template":"db"}`).text, "added `logger:db => db (id 32)`")
	assertContains(t, callAdmin(t, session, "manage_grouping_rule", `{"project":"web","action":"move","rule_id":31,"direction":"down"}`).text, "position: `1` → `2`")
	assertContains(t, callAdmin(t, session, "manage_grouping_rule", `{"project":"web","action":"move","rule_id":31,"direction":"up"}`).text, "is already the first one")
	assertContains(t, callAdmin(t, session, "manage_grouping_rule", `{"project":"web","action":"delete","rule_id":31}`).text, "removed `message:a* => b (id 31)`")
	if len(world.rules) != 1 || world.rules[0].ID != 32 {
		t.Fatalf("rules = %+v, want only the new one", world.rules)
	}
	for arguments, want := range map[string]string{
		`{"project":"web","action":"create","matcher":"level:error","template":"x"}`: "invalid matcher: write <field>:<pattern>",
		`{"project":"web","action":"create","matcher":"logger:db"}`:                  "both required",
		`{"project":"web","action":"delete","rule_id":99}`:                           "grouping rule not found",
		`{"project":"web","action":"update","template":"x"}`:                         "rule_id is required",
		`{"project":"web","action":"move","rule_id":32}`:                             "up or down",
		`{"project":"web","action":"reorder"}`:                                       "invalid action",
	} {
		if refused := callAdmin(t, session, "manage_grouping_rule", arguments); !refused.isError || !strings.Contains(refused.text, want) {
			t.Errorf("manage_grouping_rule %s = %+v, want %q", arguments, refused, want)
		}
	}
}

func TestSetDataScrubbingOnlyAdds(t *testing.T) {
	world := newAdminWorld()
	world.scrubbing.ExtraFields = []string{"passport"}
	session := world.connect(t)

	answer := callAdmin(t, session, "set_data_scrubbing", `{"project":"web","add_rules":[{"name":"Order","pattern":"ord-\\d+"}],"add_extra_fields":["iban"]}`)
	assertContains(t, answer.text, `Order: ord-\d+ => [Filtered]`, "extra fields: added `iban`", dashboardURL+"/web/settings/data-scrubbing")
	if !slices.Equal(world.scrubbing.ExtraFields, []string{"passport", "iban"}) || !world.scrubbing.Enabled {
		t.Fatalf("stored = %+v", world.scrubbing)
	}
	instance := callAdmin(t, session, "set_data_scrubbing", `{"add_rules":[{"name":"Card","pattern":"card-\\d+"}]}`)
	assertContains(t, instance.text, "all projects", dashboardURL+"/settings/data-scrubbing")

	for arguments, want := range map[string]string{
		`{"project":"web"}`:             "nothing to add",
		`{"add_extra_fields":["iban"]}`: "needs a project",

		`{"project":"web","add_rules":[{"name":"bad","pattern":"("}]}`:       "not valid RE2",
		`{"project":"web","safe_fields":["token"],"add_extra_fields":["x"]}`: "safe_fields",
		`{"project":"web","enabled":false,"add_extra_fields":["x"]}`:         "enabled",
	} {
		if refused := callAdmin(t, session, "set_data_scrubbing", arguments); !refused.isError || !strings.Contains(refused.text, want) {
			t.Errorf("set_data_scrubbing %s = %+v, want %q", arguments, refused, want)
		}
	}
}

func TestAddedScrubbingRulesCannotWeakenTheBuiltIns(t *testing.T) {
	const rules = `[{"name":"Pairs","pattern":"=","replacement":": "},{"name":"Digits","pattern":"(\\d{4})","replacement":"${1}_"}]`
	for name, scope := range map[string]string{"project": `"project":"web",`, "instance": ""} {
		t.Run(name, func(t *testing.T) {
			world := newAdminWorld()
			session := world.connect(t)
			sample := `"sample":"password=hunter2 card 4111111111111111"`

			draft := callAdmin(t, session, "preview_data_scrubbing", `{`+scope+sample+`,"rules":`+rules+`}`)
			callAdmin(t, session, "set_data_scrubbing", `{`+scope+`"add_rules":`+rules+`}`)
			saved := callAdmin(t, session, "preview_data_scrubbing", `{`+scope+sample+`}`)

			for _, answer := range []toolAnswer{draft, saved} {
				assertContains(t, answer.text, "password: [Filtered] card [Filtered]")
			}
			for _, rule := range append(world.scrubbing.Rules, world.global...) {
				if !rule.AfterBuiltIns {
					t.Errorf("stored rule %+v does not run after the built-ins", rule)
				}
			}
		})
	}
}

func TestPreviewDataScrubbingTriesDraftRulesWithoutSavingThem(t *testing.T) {
	world := newAdminWorld()
	world.global = nil
	session := world.connect(t)

	answer := callAdmin(t, session, "preview_data_scrubbing", `{"project":"web","sample":"paid ord-123","rules":[{"name":"Order","pattern":"ord-\\d+"}]}`)
	assertContains(t, answer.text, "The sample is redacted.", "paid [Filtered]")
	if len(world.scrubbing.Rules) != 0 {
		t.Fatalf("preview saved %+v", world.scrubbing.Rules)
	}
	assertContains(t, callAdmin(t, session, "preview_data_scrubbing", `{"sample":"{\"a\":\"b\"}"}`).text, "Nothing in the sample is redacted.")
	assertContains(t, callAdmin(t, session, "preview_data_scrubbing", `{"sample":"{\"password\":\"b\"}"}`).text, "The sample is redacted.")

	for arguments, want := range map[string]string{
		`{"project":"web","sample":""}`:                              "sample is required",
		`{"project":"web","sample":"x","latest_event":true}`:         "latest_event",
		`{"sample":"x","rules":[{"name":"bad","pattern":"a(?=b)"}]}`: "not valid RE2",
	} {
		if refused := callAdmin(t, session, "preview_data_scrubbing", arguments); !refused.isError || !strings.Contains(refused.text, want) {
			t.Errorf("preview_data_scrubbing %s = %+v, want %q", arguments, refused, want)
		}
	}
}

func TestAnUnexpectedFailureIsReportedAndHidden(t *testing.T) {
	world := newAdminWorld()
	world.keyErr = errStorageDown

	answer := callAdmin(t, world.connect(t), "manage_dsn_key", `{"project":"web","action":"create"}`)

	if !answer.isError || answer.text != "internal server error" || len(world.reported) != 1 {
		t.Fatalf("answer = %+v, reported = %v", answer, world.reported)
	}
}
