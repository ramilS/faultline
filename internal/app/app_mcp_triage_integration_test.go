//go:build integration

package app

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const writeTokenBody = `{"name":"claude code","expires_in_days":30,"scope":"read_write"}`

func connectTriage(t *testing.T) (session *mcp.ClientSession, server *httptest.Server, fixture *memberFixture, duplicate int64) {
	t.Helper()
	server, fixture = startMemberServer(t, memberServerOptions{settingsServices: true})
	var webID int64
	if err := fixture.pool.QueryRow(t.Context(), `SELECT id FROM projects WHERE slug = 'web'`).Scan(&webID); err != nil {
		t.Fatalf("find web: %v", err)
	}
	duplicate, _ = seedIssueWithEvent(t, fixture.pool, webID, "duplicate")
	if _, err := fixture.pool.Exec(t.Context(), `
		INSERT INTO user_feedback (project_id, feedback_id, issue_id, received_at, source, contact_email, message)
		VALUES ($1, $2, $3, now(), 'feedback', 'ann@shop.example', 'Cannot pay')`, webID, uuid.New(), duplicate); err != nil {
		t.Fatalf("seed feedback: %v", err)
	}
	return connectMCP(t, server, createScopedAPIToken(t, server, fixture.cookie, writeTokenBody, "read_write").raw), server, fixture, duplicate
}

func assertAnswers(t *testing.T, session *mcp.ClientSession, tool string, arguments map[string]any, wanted ...string) {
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
}

func TestMCPTriageRenamesMergesAndReadsFeedback(t *testing.T) {
	session, _, fixture, duplicate := connectTriage(t)
	target := map[string]any{"issue_id": fixture.localIssue}
	link := fmt.Sprintf("%s/web/issues/%d", settingsPublicURL, fixture.localIssue)

	assertAnswers(t, session, "list_tag_values", map[string]any{"project": "web"}, "`browser`: 1 values, seen 2 times")
	assertAnswers(t, session, "list_tag_values", map[string]any{"project": "web", "key": "browser"}, "`firefox`: seen 2 times")
	assertAnswers(t, session, "search_issues", map[string]any{"project": "web", "tag": []string{"browser:firefox"}}, link+`"`)
	assertAnswers(t, session, "list_issue_feedback", map[string]any{"issue_id": duplicate}, "`Cannot pay`", "`ann@shop.example`")
	assertAnswers(t, session, "list_issue_feedback", target, "Nobody has sent feedback")

	assertAnswers(t, session, "update_issue", map[string]any{"issue_id": fixture.localIssue, "title": "Checkout broken"}, `"custom_title":"Checkout broken"`, link)
	assertAnswers(t, session, "merge_issues", map[string]any{"source_issue_id": duplicate, "target_issue_id": fixture.localIssue},
		"into issue", "`Checkout broken`", "events: `1` → `2`", link)
	assertAnswers(t, session, "merge_issues", map[string]any{"source_issue_id": duplicate, "target_issue_id": fixture.localIssue}, "Nothing changed")

	assertAnswers(t, session, "list_issue_feedback", target, "`Cannot pay`")
	assertAnswers(t, session, "get_issue", target, "title: `Checkout broken`", link)
	assertAnswers(t, session, "get_issue_stats", target, link)
	assertAnswers(t, session, "list_issue_events", target, link)
	if text, isError := callToolText(t, session, "list_issue_feedback", map[string]any{"issue_id": duplicate}); !isError || !strings.Contains(text, "was merged into issue") {
		t.Fatalf("feedback of the merged issue = %s, want a pointer to the target", text)
	}
	assertAnswers(t, session, "update_issue", map[string]any{"issue_id": fixture.localIssue, "title": ""}, `"custom_title":""`)
}

func TestMCPTriageRefusesWhatTheMemberCannotReach(t *testing.T) {
	session, server, fixture, duplicate := connectTriage(t)
	readOnly := connectMCP(t, server, createAPIToken(t, server, fixture.cookie).raw)
	for name, refused := range map[string]struct {
		session   *mcp.ClientSession
		tool      string
		arguments map[string]any
		want      string
	}{
		"foreign tags":     {session, "list_tag_values", map[string]any{"project": "secret"}, "project not found"},
		"foreign values":   {session, "list_tag_values", map[string]any{"project": "secret", "key": "browser"}, "project not found"},
		"foreign feedback": {session, "list_issue_feedback", map[string]any{"issue_id": fixture.foreignIssue}, "issue not found"},
		"foreign source":   {session, "merge_issues", map[string]any{"source_issue_id": fixture.foreignIssue, "target_issue_id": fixture.localIssue}, "source issue"},
		"foreign target":   {session, "merge_issues", map[string]any{"source_issue_id": fixture.localIssue, "target_issue_id": fixture.foreignIssue}, "target issue"},
		"foreign rename":   {session, "update_issue", map[string]any{"issue_id": fixture.foreignIssue, "title": "Taken"}, "issue not found"},
		"read-only merge":  {readOnly, "merge_issues", map[string]any{"source_issue_id": duplicate, "target_issue_id": fixture.localIssue}, "this connection is read-only"},
		"read-only rename": {readOnly, "update_issue", map[string]any{"issue_id": fixture.localIssue, "title": "Taken"}, "this connection is read-only"},
	} {
		if text, isError := callToolText(t, refused.session, refused.tool, refused.arguments); !isError || !strings.Contains(text, refused.want) {
			t.Errorf("%s = %s, want a refusal with %q", name, text, refused.want)
		}
	}
	var changed int
	if err := fixture.pool.QueryRow(t.Context(), `SELECT count(*) FROM issues WHERE merged_into_id IS NOT NULL OR custom_title <> ''`).Scan(&changed); err != nil || changed != 0 {
		t.Fatalf("issues changed by the refusals = %d, %v; want none", changed, err)
	}
}
