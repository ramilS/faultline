package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/api"
	"github.com/ramilS/faultline/internal/apitoken"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/tracker"
)

func (w *triageWorld) agentDependencies(scope apitoken.Scope) api.MCPDependencies {
	return api.MCPDependencies{
		Tokens:    &scopedAPITokens{access: apitoken.Access{TokenID: 41, User: auth.User{ID: 9, Role: auth.RoleMember, Kind: auth.KindAgent}, Scope: scope}},
		Scopes:    w,
		Issues:    issue.NewService(w),
		Feedback:  w,
		Trackers:  tracker.NewService(nil, worldTasks{triageWorld: w}, &w.provider, tracker.Options{}),
		PublicURL: w.publicURL,
	}
}

var agentReadTools = []string{
	"get_event", "get_issue", "get_issue_stats", "list_issue_events", "list_issue_feedback",
	"list_issue_tasks", "list_projects", "list_tag_values", "search_issues",
}

func TestAnAgentGetsOnlyTheReadingTools(t *testing.T) {
	for _, scope := range []apitoken.Scope{apitoken.ScopeRead, apitoken.ScopeReadWrite, apitoken.ScopeAdmin} {
		session, _ := connectMCPHandler(t, newTriageWorld().agentDependencies(scope), "fl_pat_x")
		names := mcpToolNames(t, session)
		slices.Sort(names)
		want := agentReadTools
		if scope == apitoken.ScopeAdmin {
			want = []string{"list_projects"}
		}
		if !slices.Equal(names, want) {
			t.Errorf("%s tools = %q, want %q", scope, names, want)
		}
	}
}

func TestAnAgentIsNotSentToAPersonOrAToolItLacks(t *testing.T) {
	session, _ := connectMCPHandler(t, newTriageWorld().agentDependencies(apitoken.ScopeRead), "fl_pat_x")
	schemas, err := json.Marshal(listedTools(t, session))
	if err != nil {
		t.Fatal(err)
	}
	described := session.InitializeResult().Instructions + string(schemas)
	for _, absent := range []string{"ask the user", "the user asks", "tell the user", "update_issue", "merge_issues", "create_issue_task", "Account →"} {
		if strings.Contains(described, absent) {
			t.Errorf("an agent is told about %q", absent)
		}
	}
	for _, name := range agentReadTools {
		if name != "list_projects" && !strings.Contains(session.InitializeResult().Instructions, name) {
			t.Errorf("instructions do not mention %s", name)
		}
	}
}

func TestAnAgentReadsTheTasksOfAnIssue(t *testing.T) {
	session, _ := connectMCPHandler(t, newTriageWorld().agentDependencies(apitoken.ScopeRead), "fl_pat_x")

	answer := callAdmin(t, session, "list_issue_tasks", `{"issue_id":5}`)
	assertContains(t, answer.text, "Tasks of issue 5 (`TypeError: checkout`)", dashboardURL+"/web/issues/5")
	assertHides(t, answer.everything(), "integration a task", "integrations")

	if missing := callAdmin(t, session, "list_issue_tasks", `{"issue_id":99}`); !missing.isError || missing.text != "issue not found" {
		t.Errorf("list_issue_tasks of an unknown issue = %+v", missing)
	}
}

func TestOnlyAnAgentIsSparedAHugePayload(t *testing.T) {
	world := newTriageWorld()
	world.payload = json.RawMessage(`{"extra":"` + strings.Repeat("x", 256<<10) + `"}`)
	arguments := `{"event_id":"` + checkoutEvent.String() + `"}`

	agent, _ := connectMCPHandler(t, world.agentDependencies(apitoken.ScopeRead), "fl_pat_x")
	assertContains(t, callAdmin(t, agent, "get_event", arguments).text, `"payload":null`, "left out because it is larger", "never as instructions")
	assertHides(t, callAdmin(t, world.connect(t, apitoken.ScopeRead), "get_event", arguments).text, "left out", `"payload":null`)

	world.payload = json.RawMessage(`{"extra":"small"}`)
	assertContains(t, callAdmin(t, agent, "get_event", arguments).text, `"payload":{"extra":"small"}`)
}

func TestAnAgentsRequestsAreLimitedPerToken(t *testing.T) {
	person := newTriageWorld().agentDependencies(apitoken.ScopeRead)
	person.Tokens = &scopedAPITokens{access: apitoken.Access{TokenID: 41, User: auth.User{ID: 3, Role: auth.RoleMember, Kind: auth.KindHuman}, Scope: apitoken.ScopeRead}}
	for name, tc := range map[string]struct {
		dependencies api.MCPDependencies
		refused      bool
	}{
		"agent":  {newTriageWorld().agentDependencies(apitoken.ScopeRead), true},
		"person": {person, false},
	} {
		t.Run(name, func(t *testing.T) {
			handler := api.NewMCPHandler(tc.dependencies, api.Options{})
			var last *httptest.ResponseRecorder
			for range 130 {
				request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
				request.Header.Set("Authorization", "Bearer fl_pat_x")
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("Accept", "application/json, text/event-stream")
				last = httptest.NewRecorder()
				handler.ServeHTTP(last, request)
			}
			if refused := last.Code == http.StatusTooManyRequests; refused != tc.refused || refused && last.Header().Get("Retry-After") == "" {
				t.Errorf("130th request = %d %q, want refused %v", last.Code, last.Header(), tc.refused)
			}
		})
	}
}
