//go:build integration

package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpToken struct {
	id  int64
	raw string
}

func postAPIToken(t *testing.T, server *httptest.Server, cookie *http.Cookie, body string) recordedResponse {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/auth/tokens", strings.NewReader(body))
	if err != nil {
		t.Fatalf("build create token request: %v", err)
	}
	request.AddCookie(cookie)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", server.URL)
	return send(t, server, request)
}

func createAPIToken(t *testing.T, server *httptest.Server, cookie *http.Cookie) mcpToken {
	t.Helper()
	return createScopedAPIToken(t, server, cookie, `{"name":"claude code","expires_in_days":30}`, "read")
}

func createScopedAPIToken(t *testing.T, server *httptest.Server, cookie *http.Cookie, body, wantScope string) mcpToken {
	t.Helper()
	response := postAPIToken(t, server, cookie, body)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/v1/auth/tokens = %d: %s", response.StatusCode, response.body)
	}
	var created struct {
		Token struct {
			ID        int64     `json:"id"`
			Name      string    `json:"name"`
			Scope     string    `json:"scope"`
			ExpiresAt time.Time `json:"expires_at"`
		} `json:"token"`
		RawToken string `json:"raw_token"`
	}
	if err := json.Unmarshal([]byte(response.body), &created); err != nil || created.RawToken == "" || created.Token.Name != "claude code" || created.Token.Scope != wantScope {
		t.Fatalf("create token body = %s (%v)", response.body, err)
	}
	if lifetime := time.Until(created.Token.ExpiresAt); lifetime < 29*24*time.Hour || lifetime > 30*24*time.Hour {
		t.Fatalf("expires_at = %s, want 30 days from now (body %s)", created.Token.ExpiresAt, response.body)
	}
	if strings.Contains(response.body, "token_hash") {
		t.Fatalf("create token body leaks the stored hash: %s", response.body)
	}
	return mcpToken{id: created.Token.ID, raw: created.RawToken}
}

type bearerTransport struct {
	token string
}

func (b bearerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(clone)
}

func connectMCP(t *testing.T, server *httptest.Server, token string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "polundra-test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint:   server.URL + "/mcp",
		HTTPClient: &http.Client{Transport: bearerTransport{token: token}},
		MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatalf("connect mcp: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func callToolText(t *testing.T, session *mcp.ClientSession, name string, arguments map[string]any) (string, bool) {
	t.Helper()
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	if len(result.Content) != 1 {
		t.Fatalf("call %s content = %d items, want 1", name, len(result.Content))
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("call %s content = %T, want text", name, result.Content[0])
	}
	return text.Text, result.IsError
}

func callTool(t *testing.T, session *mcp.ClientSession, name string, arguments map[string]any) (map[string]any, bool) {
	t.Helper()
	text, isError := callToolText(t, session, name, arguments)
	if isError {
		return map[string]any{"error": text}, true
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(text), &body); err != nil {
		t.Fatalf("call %s text is not JSON: %s", name, text)
	}
	return body, false
}

func issueTitles(t *testing.T, body map[string]any) []string {
	t.Helper()
	issues, ok := body["issues"].([]any)
	if !ok {
		t.Fatalf("search_issues body has no issues array: %v", body)
	}
	titles := make([]string, 0, len(issues))
	for _, item := range issues {
		titles = append(titles, item.(map[string]any)["title"].(string))
	}
	return titles
}

// The token acts as the member who created it: the tools see the "web"
// project the member reaches through a group, and nothing of "secret".
func TestMCPToolsRunUnderTheTokenOwnersScope(t *testing.T) {
	server, fixture := startServerForMemberOfWebOnly(t)
	token := createAPIToken(t, server, fixture.cookie)
	session := connectMCP(t, server, token.raw)

	tools, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	names := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		readOnly := tool.Annotations != nil && tool.Annotations.ReadOnlyHint
		if writes := slices.Contains([]string{"create_issue_task", "merge_issues", "update_issue"}, tool.Name); readOnly == writes {
			t.Errorf("tool %s read-only hint = %v", tool.Name, readOnly)
		}
	}
	if strings.Join(names, ",") != "create_issue_task,get_event,get_issue,get_issue_stats,list_issue_events,list_issue_feedback,list_issue_tasks,list_projects,list_tag_values,merge_issues,search_issues,update_issue" {
		t.Fatalf("tools = %v", names)
	}

	projects, _ := callTool(t, session, "list_projects", nil)
	if encoded, _ := json.Marshal(projects); string(encoded) != `{"projects":[{"name":"Web","platform":"javascript","slug":"web"}]}` {
		t.Fatalf("list_projects = %s", encoded)
	}

	found, _ := callTool(t, session, "search_issues", map[string]any{})
	if titles := issueTitles(t, found); strings.Join(titles, ",") != "local" {
		t.Fatalf("search_issues titles = %v, want only the member's issue", titles)
	}

	digest, isError := callToolText(t, session, "get_issue", map[string]any{"issue_id": fixture.localIssue})
	heading := "# Issue " + strconv.FormatInt(fixture.localIssue, 10) + " · web\n"
	if isError || !strings.HasPrefix(digest, heading) || !strings.Contains(digest, "title: `local`\n") ||
		!strings.Contains(digest, "\n## Event ") || !strings.Contains(digest, "message: `local`\n") {
		t.Fatalf("get_issue(local) = %q", digest)
	}

	events, _ := callTool(t, session, "list_issue_events", map[string]any{"issue_id": fixture.localIssue})
	listed, ok := events["events"].([]any)
	if !ok || len(listed) != 1 || listed[0].(map[string]any)["message"] != "local" {
		t.Fatalf("list_issue_events(local) = %v", events)
	}
	eventID := listed[0].(map[string]any)["event_id"].(string)
	byEvent, isError := callToolText(t, session, "get_issue", map[string]any{"issue_id": fixture.localIssue, "event_id": eventID})
	if isError || !strings.Contains(byEvent, "## Event "+eventID+"\n") {
		t.Fatalf("get_issue(local, %s) = %q", eventID, byEvent)
	}

	stats, _ := callTool(t, session, "get_issue_stats", map[string]any{"issue_id": fixture.localIssue, "period": "14d"})
	if buckets, ok := stats["buckets"].([]any); stats["period"] != "14d" || !ok || sumBucketCounts(buckets) != 1 {
		t.Fatalf("get_issue_stats(local) = %v", stats)
	}

	foreign, isError := callTool(t, session, "get_issue", map[string]any{"issue_id": fixture.foreignIssue})
	if !isError || foreign["error"] != "issue not found" {
		t.Fatalf("get_issue(foreign) = %v, error=%v; want issue not found", foreign, isError)
	}
	for _, tool := range []string{"get_issue_stats", "list_issue_events"} {
		refused, isError := callTool(t, session, tool, map[string]any{"issue_id": fixture.foreignIssue})
		if !isError || refused["error"] != "issue not found" {
			t.Fatalf("%s(foreign) = %v, error=%v; want issue not found", tool, refused, isError)
		}
	}
	foreignDigest, isError := callToolText(t, session, "get_issue", map[string]any{"issue_id": fixture.localIssue, "event_id": fixture.foreignEvent.String()})
	if !isError || foreignDigest != "event not found" {
		t.Fatalf("get_issue(local, foreign event) = %q, error=%v; want event not found", foreignDigest, isError)
	}
	event, isError := callTool(t, session, "get_event", map[string]any{"event_id": fixture.foreignEvent.String()})
	if !isError || event["error"] != "event not found" {
		t.Fatalf("get_event(foreign) = %v, error=%v; want event not found", event, isError)
	}
	secret, isError := callTool(t, session, "search_issues", map[string]any{"project": "secret"})
	if !isError || secret["error"] != "project not found" {
		t.Fatalf("search_issues(secret) = %v, error=%v; want project not found", secret, isError)
	}
}

func issueTriageState(t *testing.T, fixture *memberFixture, issueID int64) string {
	t.Helper()
	var status string
	var assigneeID *int64
	if err := fixture.pool.QueryRow(t.Context(), `SELECT status, assignee_id FROM issues WHERE id = $1`, issueID).Scan(&status, &assigneeID); err != nil {
		t.Fatalf("read issue %d: %v", issueID, err)
	}
	if assigneeID != nil {
		return status + " assigned " + strconv.FormatInt(*assigneeID, 10)
	}
	return status
}

func TestMCPUpdateIssueNeedsAWriteToken(t *testing.T) {
	server, fixture := startServerForMemberOfWebOnly(t)

	readOnly := connectMCP(t, server, createAPIToken(t, server, fixture.cookie).raw)
	refused, isError := callTool(t, readOnly, "update_issue", map[string]any{"issue_id": fixture.localIssue, "status": "resolved"})
	if !isError || !strings.HasPrefix(refused["error"].(string), "this connection is read-only") {
		t.Fatalf("update_issue with a read token = %v, want a read-only refusal", refused)
	}
	if state := issueTriageState(t, fixture, fixture.localIssue); state != "unresolved" {
		t.Fatalf("issue after a refused write = %q, want unresolved", state)
	}

	writer := createScopedAPIToken(t, server, fixture.cookie, `{"name":"claude code","expires_in_days":30,"scope":"read_write"}`, "read_write")
	if listed := fixture.getJSON(t, server, "/api/v1/auth/tokens"); !strings.Contains(listed, `"scope":"read"`) || !strings.Contains(listed, `"scope":"read_write"`) {
		t.Fatalf("GET /api/v1/auth/tokens = %s, want both scopes", listed)
	}
	if response := postAPIToken(t, server, fixture.cookie, `{"name":"ci","scope":"root"}`); response.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST with scope root = %d, want 400: %s", response.StatusCode, response.body)
	}
	session := connectMCP(t, server, writer.raw)

	resolved, isError := callTool(t, session, "update_issue", map[string]any{"issue_id": fixture.localIssue, "status": "resolved", "assignee": "me"})
	if isError || resolved["issue"].(map[string]any)["status"] != "resolved" {
		t.Fatalf("update_issue(resolve, me) = %v", resolved)
	}
	member := strconv.FormatInt(fixture.memberID, 10)
	if state := issueTriageState(t, fixture, fixture.localIssue); state != "resolved assigned "+member {
		t.Fatalf("issue after resolve = %q", state)
	}

	ignored, isError := callTool(t, session, "update_issue", map[string]any{
		"issue_id": fixture.localIssue, "status": "ignored", "ignore_until": map[string]any{"events": 100}, "assignee": "none",
	})
	ignoreUntil, _ := ignored["issue"].(map[string]any)["ignore_until"].(map[string]any)
	if isError || ignoreUntil["kind"] != "events" || ignoreUntil["count"] != float64(100) {
		t.Fatalf("update_issue(ignore until 100 events) = %v", ignored)
	}
	if state := issueTriageState(t, fixture, fixture.localIssue); state != "ignored" {
		t.Fatalf("issue after ignore and unassign = %q", state)
	}

	for name, arguments := range map[string]map[string]any{
		"bad ignore count":        {"status": "ignored", "ignore_until": map[string]any{"events": 7}},
		"ignore_until on resolve": {"status": "resolved", "ignore_until": map[string]any{"duration": "1h"}},
		"unknown assignee":        {"assignee": "nobody@example.com"},
		"nothing to update":       {},
	} {
		arguments["issue_id"] = fixture.localIssue
		if refused, isError := callTool(t, session, "update_issue", arguments); !isError {
			t.Errorf("update_issue(%s) = %v, want an error", name, refused)
		}
	}
	if state := issueTriageState(t, fixture, fixture.localIssue); state != "ignored" {
		t.Fatalf("issue after refused updates = %q, want ignored", state)
	}

	byEmail, isError := callTool(t, session, "update_issue", map[string]any{"issue_id": fixture.localIssue, "status": "unresolved", "assignee": "Member@Example.com"})
	if isError || byEmail["issue"].(map[string]any)["assignee"].(map[string]any)["email"] != "member@example.com" {
		t.Fatalf("update_issue(reopen, by email) = %v", byEmail)
	}

	foreign, isError := callTool(t, session, "update_issue", map[string]any{"issue_id": fixture.foreignIssue, "status": "resolved"})
	if !isError || foreign["error"] != "issue not found" {
		t.Fatalf("update_issue(foreign) = %v, want issue not found", foreign)
	}
	if state := issueTriageState(t, fixture, fixture.foreignIssue); state != "unresolved" {
		t.Fatalf("foreign issue after a refused write = %q, want unresolved", state)
	}
}

func postMCP(t *testing.T, server *httptest.Server, token, origin string) recordedResponse {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, server.URL+"/mcp",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	if err != nil {
		t.Fatalf("build mcp request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("MCP-Protocol-Version", "2025-06-18")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	return send(t, server, request)
}

func TestMCPRefusesCallersWithoutALiveToken(t *testing.T) {
	server, fixture := startServerForMemberOfWebOnly(t)
	token := createAPIToken(t, server, fixture.cookie)

	if response := postMCP(t, server, token.raw, ""); response.StatusCode != http.StatusOK {
		t.Fatalf("ping with a live token = %d: %s", response.StatusCode, response.body)
	}
	if response := postMCP(t, server, token.raw, "https://attacker.example"); response.StatusCode != http.StatusForbidden {
		t.Fatalf("ping from a foreign origin = %d, want 403: %s", response.StatusCode, response.body)
	}
	if response := postMCP(t, server, token.raw, server.URL); response.StatusCode != http.StatusOK {
		t.Fatalf("ping from the dashboard's own origin = %d, want 200: %s", response.StatusCode, response.body)
	}
	for _, body := range []string{`{"name":"ci"}`, `{"name":"ci","expires_in_days":0}`, `{"name":"ci","expires_in_days":366}`, `{"name":"ci","expires_in_days":213504}`} {
		if response := postAPIToken(t, server, fixture.cookie, body); response.StatusCode != http.StatusBadRequest {
			t.Fatalf("POST %s = %d, want 400: %s", body, response.StatusCode, response.body)
		}
	}
	if response := postMCP(t, server, "", ""); response.StatusCode != http.StatusUnauthorized || response.body != `{"error":"invalid api token"}` {
		t.Fatalf("ping without a token = %d %s, want 401", response.StatusCode, response.body)
	}

	request, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/auth/tokens/"+strconv.FormatInt(token.id, 10)+"/revoke", http.NoBody)
	if err != nil {
		t.Fatalf("build revoke request: %v", err)
	}
	request.AddCookie(fixture.cookie)
	request.Header.Set("Origin", server.URL)
	if response := send(t, server, request); response.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke token = %d: %s", response.StatusCode, response.body)
	}
	if response := postMCP(t, server, token.raw, ""); response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("ping with a revoked token = %d, want 401: %s", response.StatusCode, response.body)
	}

	listed := fixture.getJSON(t, server, "/api/v1/auth/tokens")
	if !strings.Contains(listed, `"revoked_at":"`) || strings.Contains(listed, "raw_token") {
		t.Fatalf("GET /api/v1/auth/tokens = %s, want the revoked token without its raw value", listed)
	}
}

func sumBucketCounts(buckets []any) float64 {
	var total float64
	for _, bucket := range buckets {
		total += bucket.(map[string]any)["count"].(float64)
	}
	return total
}
