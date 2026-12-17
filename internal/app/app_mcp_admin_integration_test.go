//go:build integration

package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	adminTokenBody      = `{"name":"claude code","expires_in_days":30,"scope":"admin"}`
	onlyWebProject      = `{"projects":[{"name":"Web","platform":"javascript","slug":"web"}]}`
	ownerRequiredAnswer = `{"error":"owner role required"}`
)

func listedProjectSlugs(t *testing.T, session *mcp.ClientSession) []string {
	t.Helper()
	body, isError := callTool(t, session, "list_projects", nil)
	projects, ok := body["projects"].([]any)
	if isError || !ok {
		t.Fatalf("list_projects = %v", body)
	}
	slugs := make([]string, 0, len(projects))
	for _, item := range projects {
		slugs = append(slugs, item.(map[string]any)["slug"].(string))
	}
	slices.Sort(slugs)
	return slugs
}

func assertTools(t *testing.T, session *mcp.ClientSession, want ...string) {
	t.Helper()
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	names := make([]string, 0, len(listed.Tools))
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
	}
	if !slices.Equal(names, want) {
		t.Fatalf("admin tools = %v, want %v", names, want)
	}
}

var fixtureAdminTools = []string{"create_project", "list_projects", "manage_dsn_key", "manage_grouping_rule", "manage_tracker_integration", "update_project"}

func TestMCPAdminTokenListsProjectsAndReadsNoIssues(t *testing.T) {
	server, fixture := startServerForMemberOfWebOnly(t)
	owner := fixture.addOwner(t, server)
	token := createScopedAPIToken(t, server, owner.cookie, adminTokenBody, "admin")
	session := connectMCP(t, server, token.raw)

	assertTools(t, session, fixtureAdminTools...)
	if slugs := listedProjectSlugs(t, session); !slices.Equal(slugs, []string{"secret", "web"}) {
		t.Fatalf("an owner's admin projects = %v, want every project", slugs)
	}
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_issue", Arguments: map[string]any{"issue_id": fixture.localIssue}})
	if err == nil || !strings.Contains(err.Error(), "unknown tool") {
		t.Fatalf("get_issue over an admin connection = %+v, %v; want unknown tool", result, err)
	}
	want := []string{
		fmt.Sprintf(`mcp tool "list_projects" called by user %d with api token %d`, owner.id, token.id),
		fmt.Sprintf(`mcp tool "get_issue" called by user %d with api token %d`, owner.id, token.id),
	}
	if lines := fixture.audit.recorded(); !slices.Equal(lines, want) {
		t.Fatalf("audit = %q, want %q", lines, want)
	}

	if _, err := fixture.pool.Exec(t.Context(), `UPDATE users SET role = 'member' WHERE id = $1`, owner.id); err != nil {
		t.Fatalf("demote the owner: %v", err)
	}
	if slugs := listedProjectSlugs(t, session); len(slugs) != 0 {
		t.Fatalf("a demoted owner without groups sees %v, want nothing", slugs)
	}
	var webID int64
	if err := fixture.pool.QueryRow(t.Context(), `SELECT id FROM projects WHERE slug = 'web'`).Scan(&webID); err != nil {
		t.Fatalf("find web: %v", err)
	}
	if _, err := fixture.pool.Exec(t.Context(),
		`INSERT INTO group_members (group_id, user_id) SELECT group_id, $1 FROM group_projects WHERE project_id = $2`, owner.id, webID); err != nil {
		t.Fatalf("add the demoted owner to web's group: %v", err)
	}
	projects, _ := callTool(t, session, "list_projects", nil)
	if encoded, _ := json.Marshal(projects); string(encoded) != onlyWebProject {
		t.Fatalf("a demoted owner's projects = %s, want %s", encoded, onlyWebProject)
	}
	assertTools(t, session, "list_projects")
	if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "update_project", Arguments: map[string]any{"project": "web", "name": "Taken"}}); err == nil || !strings.Contains(err.Error(), "unknown tool") {
		t.Fatalf("a demoted owner's update_project = %v, want unknown tool", err)
	}
}

func TestMCPMemberCannotCreateAnAdminToken(t *testing.T) {
	server, fixture := startServerForMemberOfWebOnly(t)

	if response := postAPIToken(t, server, fixture.cookie, adminTokenBody); response.StatusCode != http.StatusForbidden || response.body != ownerRequiredAnswer {
		t.Fatalf("a member's admin token = %d %s, want 403", response.StatusCode, response.body)
	}
	if listed := fixture.getJSON(t, server, "/api/v1/auth/tokens"); listed != `{"tokens":[]}` {
		t.Fatalf("tokens after the refusal = %s, want none", listed)
	}
}

func decideOAuthRequest(t *testing.T, server *httptest.Server, cookie *http.Cookie, rid, decision string) (int, string) {
	t.Helper()
	response, body := oauthDo(t, server, oauthRequest(t, server, http.MethodPost, "/api/v1/oauth/requests/"+rid+"/decision", "application/json", decision, cookie))
	return response.StatusCode, body
}

func authorizationCode(t *testing.T, body string) string {
	t.Helper()
	var decided struct {
		Redirect string `json:"redirect"`
	}
	if err := json.Unmarshal([]byte(body), &decided); err != nil {
		t.Fatalf("decision body %s: %v", body, err)
	}
	redirect, err := url.Parse(decided.Redirect)
	if err != nil || redirect.Query().Get("code") == "" {
		t.Fatalf("decision redirect = %q (%v), want a code", decided.Redirect, err)
	}
	return redirect.Query().Get("code")
}

func TestOAuthAdminGrantNeedsAnOwner(t *testing.T) {
	server, fixture := startMemberServer(t, memberServerOptions{oauth: true})
	owner := fixture.addOwner(t, server)
	clientID := registerOAuthClient(t, server)

	memberRequest := startOAuthRequest(t, server, authorizeQuery(clientID))
	if status, body := decideOAuthRequest(t, server, fixture.cookie, memberRequest, `{"approve":true,"access":"admin"}`); status != http.StatusForbidden || body != ownerRequiredAnswer {
		t.Fatalf("a member's admin approval = %d %s, want 403", status, body)
	}
	if status, body := decideOAuthRequest(t, server, fixture.cookie, memberRequest, `{"approve":true,"access":"root"}`); status != http.StatusBadRequest {
		t.Fatalf("an unknown access level = %d %s, want 400", status, body)
	}
	status, body := decideOAuthRequest(t, server, fixture.cookie, memberRequest, `{"approve":true,"access":"read"}`)
	if status != http.StatusOK {
		t.Fatalf("read approval after two refusals = %d %s, want the request still usable", status, body)
	}
	if status, tokens, body := exchangeOAuthCode(t, server, clientID, authorizationCode(t, body)); status != http.StatusOK || tokens.Scope != "mcp:read" {
		t.Fatalf("the member's token exchange = %d %s", status, body)
	}

	ownerRequest := startOAuthRequest(t, server, authorizeQuery(clientID))
	status, body = decideOAuthRequest(t, server, owner.cookie, ownerRequest, `{"approve":true,"access":"admin"}`)
	if status != http.StatusOK {
		t.Fatalf("an owner's admin approval = %d %s", status, body)
	}
	status, issued, body := exchangeOAuthCode(t, server, clientID, authorizationCode(t, body))
	if status != http.StatusOK || issued.Scope != "mcp:admin" {
		t.Fatalf("admin token exchange = %d %s", status, body)
	}
	status, refreshed, body := refreshOAuthToken(t, server, clientID, issued.RefreshToken)
	if status != http.StatusOK || refreshed.Scope != "mcp:admin" {
		t.Fatalf("admin refresh = %d %s", status, body)
	}

	session := connectMCP(t, server, refreshed.AccessToken)
	assertTools(t, session, fixtureAdminTools...)
	if slugs := listedProjectSlugs(t, session); !slices.Equal(slugs, []string{"secret", "web"}) {
		t.Fatalf("admin projects = %v, want every project", slugs)
	}
	var grantID int64
	var scope string
	if err := fixture.pool.QueryRow(t.Context(), `SELECT id, scope FROM oauth_grants WHERE user_id = $1`, owner.id).Scan(&grantID, &scope); err != nil || scope != "mcp:admin" {
		t.Fatalf("stored grant scope = %q, %v; want mcp:admin", scope, err)
	}
	want := []string{fmt.Sprintf(`mcp tool "list_projects" called by user %d with oauth grant %d`, owner.id, grantID)}
	if lines := fixture.audit.recorded(); !slices.Equal(lines, want) {
		t.Fatalf("audit = %q, want %q", lines, want)
	}
}
