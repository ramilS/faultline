//go:build integration

package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

type agentBody struct {
	ID       int64  `json:"id"`
	Email    string `json:"email"`
	Projects []struct {
		Slug string `json:"slug"`
	} `json:"projects"`
	Tokens []struct {
		ID        int64   `json:"id"`
		RevokedAt *string `json:"revoked_at"`
	} `json:"tokens"`
}

func (f *memberFixture) projectID(t *testing.T, slug string) int64 {
	t.Helper()
	var id int64
	if err := f.pool.QueryRow(t.Context(), `SELECT id FROM projects WHERE slug = $1`, slug).Scan(&id); err != nil {
		t.Fatalf("project %s: %v", slug, err)
	}
	return id
}

func (f *memberFixture) createAgent(t *testing.T, server *httptest.Server, name string) agentBody {
	t.Helper()
	var created struct {
		Agent agentBody `json:"agent"`
	}
	f.call(t, server, http.MethodPost, "/api/v1/agents", fmt.Sprintf(`{"name":%q,"project_ids":[%d]}`, name, f.projectID(t, "web")), http.StatusCreated, &created)
	return created.Agent
}

func (f *memberFixture) issueAgentToken(t *testing.T, server *httptest.Server, agentID int64) mcpToken {
	t.Helper()
	return f.issueScopedAgentToken(t, server, agentID, "read")
}

func (f *memberFixture) issueScopedAgentToken(t *testing.T, server *httptest.Server, agentID int64, scope string) mcpToken {
	t.Helper()
	var issued struct {
		Token struct {
			ID int64 `json:"id"`
		} `json:"token"`
		RawToken string `json:"raw_token"`
	}
	f.call(t, server, http.MethodPost, fmt.Sprintf("/api/v1/agents/%d/tokens", agentID), fmt.Sprintf(`{"name":"runner","expires_in_days":90,"scope":%q}`, scope), http.StatusCreated, &issued)
	return mcpToken{id: issued.Token.ID, raw: issued.RawToken}
}

func TestAnAgentReadsItsProjectAndNothingElse(t *testing.T) {
	server, member := startServerForMemberOfWebOnly(t)
	owner := member.as(member.addOwner(t, server).cookie)

	bot := owner.createAgent(t, server, "Triage bot")
	if len(bot.Projects) != 1 || bot.Projects[0].Slug != "web" || !strings.HasSuffix(bot.Email, "@agents.invalid") {
		t.Fatalf("agent = %+v", bot)
	}
	session := connectMCP(t, server, owner.issueAgentToken(t, server, bot.ID).raw)

	found, isError := callTool(t, session, "search_issues", nil)
	if titles := issueTitles(t, found); isError || !slices.Equal(titles, []string{"local"}) {
		t.Errorf("the agent finds %v, want only the issue of its project", titles)
	}
	if text, isError := callToolText(t, session, "get_issue", map[string]any{"issue_id": member.foreignIssue}); !isError || text != "issue not found" {
		t.Errorf("a foreign issue = %q (error %v), want not found", text, isError)
	}
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range listed.Tools {
		if !tool.Annotations.ReadOnlyHint {
			t.Errorf("the agent has the writing tool %s", tool.Name)
		}
	}
	if body := owner.call(t, server, http.MethodGet, "/api/v1/users", "", http.StatusOK, nil); !strings.Contains(body, `"kind":"agent"`) {
		t.Errorf("users do not name the agent's kind: %s", body)
	}
}

func TestAnAgentIsAssignedAndItsChangesAreMarkedInTheHistory(t *testing.T) {
	server, member := startServerForMemberOfWebOnly(t)
	owner := member.as(member.addOwner(t, server).cookie)
	bot := owner.createAgent(t, server, "Triage bot")
	assignee := fmt.Sprintf(`{"assignee_id":%d}`, bot.ID)

	if body := member.getJSON(t, server, "/api/v1/users/assignable?project=web"); !strings.Contains(body, bot.Email+`","kind":"agent"`) {
		t.Errorf("the agent is not offered as an assignee: %s", body)
	}
	if body := owner.getJSON(t, server, "/api/v1/users/assignable?project=secret"); strings.Contains(body, bot.Email) {
		t.Errorf("the agent is offered in a project it does not read: %s", body)
	}
	owner.call(t, server, http.MethodPatch, fmt.Sprintf("/api/v1/issues/%d", member.localIssue), assignee, http.StatusOK, nil)
	owner.call(t, server, http.MethodPatch, fmt.Sprintf("/api/v1/issues/%d", member.foreignIssue), assignee, http.StatusBadRequest, nil)

	token := owner.issueScopedAgentToken(t, server, bot.ID, "read_write")
	session := connectMCP(t, server, token.raw)
	if text, isError := callToolText(t, session, "update_issue", map[string]any{"issue_id": member.localIssue, "status": "resolved", "assignee": "none"}); isError {
		t.Fatalf("update_issue refused: %s", text)
	}
	if text, isError := callToolText(t, session, "update_issue", map[string]any{"issue_id": member.foreignIssue, "status": "resolved"}); !isError || text != "issue not found" {
		t.Errorf("a foreign issue = %q (error %v), want not found", text, isError)
	}

	history := member.getJSON(t, server, fmt.Sprintf("/api/v1/issues/%d/changes", member.localIssue))
	marked := fmt.Sprintf(`"author":{"id":%d,"name":"Triage bot","kind":"agent"},"source":"mcp","api_token_id":%d`, bot.ID, token.id)
	if strings.Count(history, marked) != 2 {
		t.Errorf("history does not mark both changes of the agent: %s", history)
	}
}

func TestATokenOfADisabledAgentStaysDead(t *testing.T) {
	server, member := startServerForMemberOfWebOnly(t)
	owner := member.as(member.addOwner(t, server).cookie)
	bot := owner.createAgent(t, server, "Triage bot")
	token := owner.issueAgentToken(t, server, bot.ID)
	personal := createAPIToken(t, server, member.cookie)
	account := fmt.Sprintf("/api/v1/users/%d", bot.ID)
	ping := func(raw string) int {
		t.Helper()
		request, err := http.NewRequest(http.MethodPost, server.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+raw)
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
		return send(t, server, request).StatusCode
	}
	if status := ping(token.raw); status != http.StatusOK {
		t.Fatalf("a fresh token = %d", status)
	}

	owner.call(t, server, http.MethodPatch, account, `{"deactivated":true}`, http.StatusOK, nil)
	owner.call(t, server, http.MethodPost, fmt.Sprintf("/api/v1/agents/%d/tokens", bot.ID), `{"name":"late","expires_in_days":1}`, http.StatusConflict, nil)
	if status := ping(token.raw); status != http.StatusUnauthorized {
		t.Errorf("a disabled agent's token = %d, want 401", status)
	}
	owner.call(t, server, http.MethodPatch, account, `{"deactivated":false}`, http.StatusOK, nil)
	if status := ping(token.raw); status != http.StatusUnauthorized {
		t.Errorf("the old token after enabling the agent = %d, want 401", status)
	}
	if status := ping(owner.issueAgentToken(t, server, bot.ID).raw); status != http.StatusOK {
		t.Errorf("a new token = %d, want 200", status)
	}

	// A person keeps their tokens over a deactivation, as before.
	person := fmt.Sprintf("/api/v1/users/%d", member.memberID)
	owner.call(t, server, http.MethodPatch, person, `{"deactivated":true}`, http.StatusOK, nil)
	owner.call(t, server, http.MethodPatch, person, `{"deactivated":false}`, http.StatusOK, nil)
	if status := ping(personal.raw); status != http.StatusOK {
		t.Errorf("a person's token after reactivation = %d, want 200", status)
	}

	audit := strings.Join(member.audit.recorded(), "\n")
	for _, want := range []string{"created by user", "issued for agent", "disabled, its tokens revoked,", "enabled by user"} {
		if !strings.Contains(audit, want) {
			t.Errorf("audit lacks %q:\n%s", want, audit)
		}
	}
	if strings.Contains(audit, token.raw) {
		t.Error("audit contains the token")
	}
}

func TestAgentAdministrationRefusals(t *testing.T) {
	server, member := startServerForMemberOfWebOnly(t)
	owner := member.as(member.addOwner(t, server).cookie)
	bot := owner.createAgent(t, server, "Triage bot")
	web := member.projectID(t, "web")

	for _, tc := range []struct {
		name, method, target, body string
		byOwner, byMember          int
	}{
		{"list", http.MethodGet, "/api/v1/agents", "", 200, 403},
		{"no projects", http.MethodPost, "/api/v1/agents", `{"name":"x","project_ids":[]}`, 400, 403},
		{"unknown project", http.MethodPost, "/api/v1/agents", fmt.Sprintf(`{"name":"Orphan","project_ids":[%d,999999]}`, web), 400, 403},
		{"token of a person", http.MethodPost, fmt.Sprintf("/api/v1/agents/%d/tokens", member.memberID), `{"name":"x","expires_in_days":1}`, 404, 403},
		{"token without expiry", http.MethodPost, fmt.Sprintf("/api/v1/agents/%d/tokens", bot.ID), `{"name":"x"}`, 400, 403},
		{"token for too long", http.MethodPost, fmt.Sprintf("/api/v1/agents/%d/tokens", bot.ID), `{"name":"x","expires_in_days":366}`, 400, 403},
		{"admin token", http.MethodPost, fmt.Sprintf("/api/v1/agents/%d/tokens", bot.ID), `{"name":"x","expires_in_days":1,"scope":"admin"}`, 400, 403},
		{"unknown token", http.MethodPost, fmt.Sprintf("/api/v1/agents/%d/tokens/999999/revoke", bot.ID), "", 404, 403},
		{"role", http.MethodPatch, fmt.Sprintf("/api/v1/users/%d", bot.ID), `{"role":"owner"}`, 409, 403},
		{"password", http.MethodPost, fmt.Sprintf("/api/v1/users/%d/password", bot.ID), `{"password":"correct-horse-battery"}`, 409, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner.call(t, server, tc.method, tc.target, tc.body, tc.byOwner, nil)
			member.call(t, server, tc.method, tc.target, tc.body, tc.byMember, nil)
		})
	}

	var leftovers int
	if err := member.pool.QueryRow(t.Context(), `
		SELECT (SELECT count(*) FROM users WHERE name = 'Orphan') + (SELECT count(*) FROM groups WHERE name LIKE '%Orphan')
	`).Scan(&leftovers); err != nil || leftovers != 0 {
		t.Errorf("a refused agent left %d rows (%v)", leftovers, err)
	}
	if _, err := member.pool.Exec(t.Context(), `UPDATE users SET role = 'owner' WHERE id = $1`, bot.ID); err == nil {
		t.Error("the database let an agent become an owner")
	}
	if err := storagepostgres.NewAuthRepository(member.pool).Users.UpdatePasswordHash(t.Context(), bot.ID, "hash"); err == nil {
		t.Error("the database let an agent have a password")
	}
}
