//go:build integration

package app

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connectSettingsAdmin(t *testing.T) (*mcp.ClientSession, *memberFixture) {
	t.Helper()
	server, fixture := startMemberServer(t, memberServerOptions{settingsServices: true})
	owner := fixture.addOwner(t, server)
	return connectMCP(t, server, createScopedAPIToken(t, server, owner.cookie, adminTokenBody, "admin").raw), fixture
}

func changeSettings(t *testing.T, session *mcp.ClientSession, tool string, arguments map[string]any, wanted ...string) {
	t.Helper()
	text, isError := callToolText(t, session, tool, arguments)
	if isError {
		t.Fatalf("%s refused: %s", tool, text)
	}
	for _, want := range wanted {
		if !strings.Contains(text, want) {
			t.Errorf("%s answer lacks %q:\n%s", tool, want, text)
		}
	}
	assertNoChannelSecret(t, tool, text)
}

const (
	channelPath   = "T000/B000/verysecretXYZ9"
	channelURL    = "https://hooks.slack.com/services/" + channelPath
	maskedChannel = "https://hooks.slack.com/…XYZ9"
	webhookSecret = "signing-key-123"
	webhookHeader = "Bearer header-secret"
)

func assertNoChannelSecret(t *testing.T, tool, text string) {
	t.Helper()
	for _, secret := range []string{channelPath, "verysecret", webhookSecret, webhookHeader, "TypeError", "reply body"} {
		if strings.Contains(text, secret) {
			t.Errorf("%s shows %q:\n%s", tool, secret, text)
		}
	}
}

func singleID(t *testing.T, fixture *memberFixture, query string) int64 {
	t.Helper()
	var id int64
	if err := fixture.pool.QueryRow(t.Context(), query).Scan(&id); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return id
}

func TestMCPAdminConnectsAServiceEndToEnd(t *testing.T) {
	session, fixture := connectSettingsAdmin(t)
	project := map[string]any{"project": "billing"}
	with := func(fields map[string]any) map[string]any {
		arguments := map[string]any{"project": "billing"}
		maps.Copy(arguments, fields)
		return arguments
	}

	created, isError := callToolText(t, session, "create_project", map[string]any{"slug": "billing", "name": "Billing", "platform": "go"})
	var publicKey string
	var projectID int64
	if err := fixture.pool.QueryRow(t.Context(), `SELECT k.public_key, p.id FROM project_keys k JOIN projects p ON p.id = k.project_id WHERE p.slug = 'billing'`).Scan(&publicKey, &projectID); err != nil {
		t.Fatalf("find the created key: %v", err)
	}
	if want := fmt.Sprintf("https://%s@faultline.example/%d", publicKey, projectID); isError || !strings.Contains(created, want) {
		t.Fatalf("create_project = %s, want the DSN %s", created, want)
	}

	changeSettings(t, session, "update_project", with(map[string]any{"allowed_domains": map[string]any{"add": []string{"shop.example"}}}), "added `shop.example`")
	changeSettings(t, session, "set_inbound_filters", with(map[string]any{"presets": map[string]any{"enable": []string{"crawlers"}}}), "added `crawlers`")
	changeSettings(t, session, "set_spike_protection", with(map[string]any{"multiplier": 20}), "→ `20`")
	changeSettings(t, session, "manage_grouping_rule", with(map[string]any{"action": "create", "matcher": "logger:db", "template": "db"}), "logger:db => db")
	changeSettings(t, session, "set_data_scrubbing", with(map[string]any{"add_extra_fields": []string{"iban"}}), "added `iban`")
	changeSettings(t, session, "set_data_scrubbing", map[string]any{"add_rules": []map[string]any{{"name": "Order", "pattern": `ord-\d+`}}}, "data scrubbing for all projects")
	changeSettings(t, session, "preview_data_scrubbing", with(map[string]any{"sample": "iban ord-12"}), "iban [Filtered]")
	changeSettings(t, session, "manage_notification_channel", with(map[string]any{"action": "create", "name": "Alerts", "kind": "slack", "target": channelURL}), maskedChannel)
	changeSettings(t, session, "manage_notification_channel", map[string]any{
		"action": "create", "name": "Hook", "kind": "webhook", "target": "https://hooks.example/in", "secret": webhookSecret, "all_projects": true,
		"headers": map[string]any{"add": []map[string]any{{"name": "Authorization", "value": webhookHeader}}},
	}, "serves every project")
	changeSettings(t, session, "set_notification_mute_rules", with(map[string]any{"add": []map[string]any{{"field": "title", "pattern": "noise"}}}), "title ~ noise")

	channelID := singleID(t, fixture, `SELECT id FROM notification_channels WHERE name = 'Alerts'`)
	if _, err := fixture.pool.Exec(t.Context(), `
		INSERT INTO notification_delivery_attempts (channel_id, trigger, attempt, attempted_at, status_code, response_body, error, outcome)
		VALUES ($1, 'new', 1, now(), 400, 'reply body', 'slack: HTTP 400: quotes TypeError', 'abandoned')`, channelID); err != nil {
		t.Fatalf("record attempt: %v", err)
	}
	if _, err := fixture.pool.Exec(t.Context(), `UPDATE notification_channels SET last_error = 'slack: HTTP 400: quotes TypeError', last_error_at = now() WHERE id = $1`, channelID); err != nil {
		t.Fatalf("record last error: %v", err)
	}
	changeSettings(t, session, "list_notification_deliveries", with(map[string]any{"channel_id": channelID}), "HTTP 400, given up")
	hookID := singleID(t, fixture, `SELECT id FROM notification_channels WHERE name = 'Hook'`)
	if _, err := fixture.pool.Exec(t.Context(), `
		INSERT INTO notification_delivery_attempts (channel_id, issue_id, trigger, attempt, attempted_at, status_code, response_body, error, outcome)
		VALUES ($1, $2, 'new', 1, now(), 200, '', '', 'sent')`, hookID, fixture.localIssue); err != nil {
		t.Fatalf("record instance attempt: %v", err)
	}
	delivered, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_notification_deliveries", Arguments: map[string]any{"channel_id": hookID}})
	if err != nil {
		t.Fatalf("list instance deliveries: %v", err)
	}
	structured, err := json.Marshal(delivered.StructuredContent)
	if link := fmt.Sprintf("%s/web/issues/%d", settingsPublicURL, fixture.localIssue); err != nil || !strings.Contains(string(structured), link) {
		t.Fatalf("instance deliveries = %s, %v; want the link %s", structured, err, link)
	}
	changeSettings(t, session, "get_project_settings", project, "Channel `Alerts`", "is failing", "shop.example", "preset crawlers: on", "logger:db => db", "`iban`", maskedChannel, "channel for all projects `Hook`", "noise", settingsPublicURL+"/billing/settings/notifications")
	changeSettings(t, session, "get_instance_settings", nil, "`Hook`", "Order", settingsPublicURL+"/settings/data-scrubbing")

	changeSettings(t, session, "manage_notification_channel", with(map[string]any{"action": "update", "channel_id": channelID, "min_level": "fatal"}), "`error` → `fatal`")
	var stored string
	if err := fixture.pool.QueryRow(t.Context(), `SELECT target FROM notification_channels WHERE id = $1`, channelID).Scan(&stored); err != nil || stored != channelURL {
		t.Fatalf("stored target = %q, %v; want it kept unmasked", stored, err)
	}
	keyID := singleID(t, fixture, `SELECT k.id FROM project_keys k JOIN projects p ON p.id = k.project_id WHERE p.slug = 'billing'`)
	changeSettings(t, session, "manage_dsn_key", with(map[string]any{"action": "revoke", "key_id": keyID}), "Revoked DSN key")
	changeSettings(t, session, "manage_notification_channel", with(map[string]any{"action": "delete", "channel_id": channelID}), "Deleted channel")
}

func TestMCPAdminRefusalsChangeNothing(t *testing.T) {
	session, fixture := connectSettingsAdmin(t)
	snapshot := func() string {
		t.Helper()
		var state string
		if err := fixture.pool.QueryRow(t.Context(), `
			SELECT json_build_object(
				'projects', (SELECT json_agg(p ORDER BY id) FROM projects p), 'keys', (SELECT count(*) FROM project_keys),
				'grouping', (SELECT count(*) FROM grouping_rules), 'channels', (SELECT count(*) FROM notification_channels),
				'mute', (SELECT count(*) FROM notification_project_mute_rules), 'global', (SELECT rules FROM instance_scrubbing))::text`).Scan(&state); err != nil {
			t.Fatalf("read settings: %v", err)
		}
		return state
	}
	before := snapshot()
	for _, refused := range []struct {
		tool      string
		arguments map[string]any
		want      string
	}{
		{"create_project", map[string]any{"slug": "web", "name": "Web", "platform": "go"}, "already exists"},
		{"update_project", map[string]any{"project": "web", "name": "Shop", "platform": "cobol"}, "platform must be one of"},
		{"manage_dsn_key", map[string]any{"project": "web", "action": "revoke", "key_id": 999999}, "has no DSN key"},
		{"set_inbound_filters", map[string]any{"project": "web", "presets": map[string]any{"enable": []string{"crawlers", "nope"}}}, "unknown preset"},
		{"set_spike_protection", map[string]any{"project": "web", "enabled": false, "multiplier": 1}, "multiplier must be between"},
		{"manage_grouping_rule", map[string]any{"project": "web", "action": "update", "rule_id": 999999, "template": "x"}, "grouping rule not found"},
		{"set_data_scrubbing", map[string]any{"add_rules": []map[string]any{{"name": "bad", "pattern": "("}}}, "not valid RE2"},
		{"manage_notification_channel", map[string]any{"project": "web", "action": "create", "name": "Hook", "kind": "webhook", "target": "http://127.0.0.1/" + webhookSecret}, "must not point at"},
		{"manage_notification_channel", map[string]any{"action": "create", "name": "Ops", "kind": "slack", "target": channelURL, "projects": map[string]any{"add": []string{"nope"}}}, "does not exist"},
		{"set_notification_mute_rules", map[string]any{"project": "web", "add": []map[string]any{{"field": "title", "pattern": "("}}}, "not a valid regular expression"},
		{"get_project_settings", map[string]any{"project": "nope"}, "project not found"},
	} {
		text, isError := callToolText(t, session, refused.tool, refused.arguments)
		if !isError || !strings.Contains(text, refused.want) {
			t.Errorf("%s = %s, want a refusal with %q", refused.tool, text, refused.want)
		}
		assertNoChannelSecret(t, refused.tool, text)
	}
	if after := snapshot(); after != before {
		t.Fatalf("settings after the refusals = %s\nwant %s", after, before)
	}
}
