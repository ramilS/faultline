//go:build integration

package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type listedChange struct {
	Kind       string         `json:"kind"`
	Source     string         `json:"source"`
	APITokenID *int64         `json:"api_token_id"`
	Author     map[string]any `json:"author"`
	After      map[string]any `json:"after"`
}

func TestAPartlyFailedUpdateShowsTheStepsItMade(t *testing.T) {
	server, fixture := startMemberServer(t, memberServerOptions{reportError: func(error) {}})
	token := createScopedAPIToken(t, server, fixture.cookie, writeTokenBody, "read_write")
	session := connectMCP(t, server, token.raw)
	if _, err := fixture.pool.Exec(t.Context(), `ALTER TABLE issues ADD CONSTRAINT nobody_assigned CHECK (assignee_id IS NULL)`); err != nil {
		t.Fatal(err)
	}

	answer, isError := callToolText(t, session, "update_issue", map[string]any{
		"issue_id": fixture.localIssue, "title": "Checkout broken", "status": "resolved", "assignee": "me",
	})
	if !isError {
		t.Fatalf("update_issue = %s, want the assignee step to fail", answer)
	}

	var listed struct {
		Changes []listedChange `json:"changes"`
	}
	body := fixture.getJSON(t, server, fmt.Sprintf("/api/v1/issues/%d/changes", fixture.localIssue))
	if err := json.Unmarshal([]byte(body), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Changes) != 2 || listed.Changes[0].After["status"] != "resolved" || listed.Changes[1].After["title"] != "Checkout broken" {
		t.Fatalf("changes = %s, want the status, then the title", body)
	}
	for _, change := range listed.Changes {
		if change.Source != "mcp" || change.APITokenID == nil || *change.APITokenID != token.id || change.Author["kind"] != "human" {
			t.Errorf("change = %+v, want token %d of a person", change, token.id)
		}
	}
	want := fmt.Sprintf(`mcp tool "update_issue" failed for user %d with api token %d on issue %d`, fixture.memberID, token.id, fixture.localIssue)
	if lines := strings.Join(fixture.audit.recorded(), "\n"); !strings.Contains(lines, want) {
		t.Errorf("audit lacks %q:\n%s", want, lines)
	}
}
