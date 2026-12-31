package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/api"
	"github.com/ramilS/faultline/internal/apitoken"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/sourcemap"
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

func TestAnAgentGetsExactlyTheToolsOfItsScope(t *testing.T) {
	for _, scope := range []apitoken.Scope{apitoken.ScopeRead, apitoken.ScopeReadWrite, apitoken.ScopeAdmin} {
		session, _ := connectMCPHandler(t, newTriageWorld().agentDependencies(scope), "fl_pat_x")
		names := mcpToolNames(t, session)
		slices.Sort(names)
		var want []string
		switch scope {
		case apitoken.ScopeRead:
			want = agentReadTools
		case apitoken.ScopeReadWrite:
			want = append(slices.Clone(agentReadTools), "update_issue")
		case apitoken.ScopeAdmin:
			want = []string{"list_projects"}
		}
		if !slices.Equal(names, want) {
			t.Errorf("%s tools = %q, want %q", scope, names, want)
		}
	}
}

func TestAnAgentIsNotSentToAPersonOrAToolItLacks(t *testing.T) {
	unknown := []string{"ask the user", "the user asks", "tell the user", "merge_issues", "create_issue_task", "AI assistants page"}
	for scope, absent := range map[apitoken.Scope][]string{
		apitoken.ScopeRead:      append(slices.Clone(unknown), "update_issue"),
		apitoken.ScopeReadWrite: append(slices.Clone(unknown), "can only read"),
	} {
		session, _ := connectMCPHandler(t, newTriageWorld().agentDependencies(scope), "fl_pat_x")
		tools := listedTools(t, session)
		schemas, err := json.Marshal(tools)
		if err != nil {
			t.Fatal(err)
		}
		instructions := session.InitializeResult().Instructions
		for _, phrase := range absent {
			if strings.Contains(instructions+string(schemas), phrase) {
				t.Errorf("an agent with %s access is told %q", scope, phrase)
			}
		}
		for _, tool := range tools {
			if tool.Name != "list_projects" && !strings.Contains(instructions, tool.Name) {
				t.Errorf("instructions for %s access do not mention %s", scope, tool.Name)
			}
		}
	}
}

func TestAnAgentsChangesAreLimitedAcrossItsTokens(t *testing.T) {
	world := newTriageWorld()
	dependencies := world.agentDependencies(apitoken.ScopeReadWrite)
	tokens := dependencies.Tokens.(*scopedAPITokens)
	session, audited := connectMCPHandler(t, dependencies, "fl_pat_x")
	if missing := callAdmin(t, session, "update_issue", `{"issue_id":99,"title":"x"}`); !missing.isError {
		t.Fatal("an agent changed a missing issue")
	}
	for index := range 30 {
		tokens.access.TokenID = int64(100 + index%2)
		if answer := callAdmin(t, session, "update_issue", fmt.Sprintf(`{"issue_id":5,"title":"title %d"}`, index)); answer.isError {
			t.Fatalf("change %d refused: %s", index+1, answer.text)
		}
	}
	audited()

	answer := callAdmin(t, session, "update_issue", `{"issue_id":5,"title":"one too many","status":"resolved"}`)

	if !answer.isError {
		t.Fatal("the 31st change was made")
	}
	assertContains(t, answer.text, "nothing was changed", "30 changes at once", "one every 2 minutes", "seconds")
	if found := world.issues[5]; found.CustomTitle != "title 29" || found.Status != issue.StatusUnresolved || len(world.actors) != 30 {
		t.Errorf("a refused change left %+v after %d changes", found, len(world.actors))
	}
	if lines := audited(); len(lines) != 1 || !strings.Contains(lines[0], `"update_issue" refused for user 9`) {
		t.Errorf("audit = %q", lines)
	}
}

func TestAnAgentsLimitCountsEveryFieldItChanges(t *testing.T) {
	world := newTriageWorld()
	session, _ := connectMCPHandler(t, world.agentDependencies(apitoken.ScopeReadWrite), "fl_pat_x")
	for index := range 15 {
		if answer := callAdmin(t, session, "update_issue", `{"issue_id":5,"title":"x","status":"resolved"}`); answer.isError {
			t.Fatalf("call %d refused: %s", index+1, answer.text)
		}
	}

	if answer := callAdmin(t, session, "update_issue", `{"issue_id":5,"title":"y"}`); !answer.isError || len(world.actors) != 30 {
		t.Errorf("after 30 changes in 15 calls: %+v, %d changes made", answer, len(world.actors))
	}
}

func TestOnlyAnAgentIsRefusedABatch(t *testing.T) {
	person := newTriageWorld().agentDependencies(apitoken.ScopeRead)
	person.Tokens = &scopedAPITokens{access: apitoken.Access{TokenID: 41, User: auth.User{ID: 3, Role: auth.RoleMember, Kind: auth.KindHuman}, Scope: apitoken.ScopeRead}}
	for name, tc := range map[string]struct {
		dependencies api.MCPDependencies
		want         int
	}{
		"agent":  {newTriageWorld().agentDependencies(apitoken.ScopeRead), http.StatusBadRequest},
		"person": {person, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(" \n[{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ping\"}]"))
			request.Header.Set("Authorization", "Bearer fl_pat_x")
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Accept", "application/json, text/event-stream")
			recorder := httptest.NewRecorder()

			api.NewMCPHandler(tc.dependencies, api.Options{}).ServeHTTP(recorder, request)

			if recorder.Code != tc.want {
				t.Errorf("a batch answered %d %s, want %d", recorder.Code, recorder.Body.String(), tc.want)
			}
		})
	}
}

type countingBody struct{ read int }

func (b *countingBody) Read(target []byte) (int, error) {
	if b.read > 1<<20 {
		return 0, io.EOF
	}
	for index := range target {
		target[index] = ' '
	}
	b.read += len(target)
	return len(target), nil
}

func TestABlankBodyOfAnAgentIsReadOnlyUpToTheLimit(t *testing.T) {
	body := &countingBody{}
	request := httptest.NewRequest(http.MethodPost, "/mcp", body)
	request.Header.Set("Authorization", "Bearer fl_pat_x")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	recorder := httptest.NewRecorder()

	api.NewMCPHandler(newTriageWorld().agentDependencies(apitoken.ScopeRead), api.Options{}).ServeHTTP(recorder, request)

	if recorder.Code < 400 || recorder.Code >= 500 || body.read > 128<<10 {
		t.Errorf("answered %d after reading %d bytes", recorder.Code, body.read)
	}
}

func TestRefusedBatchesCountTowardsTheAgentsLimit(t *testing.T) {
	handler := api.NewMCPHandler(newTriageWorld().agentDependencies(apitoken.ScopeRead), api.Options{})
	var last int
	for range 130 {
		request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("[]"))
		request.Header.Set("Authorization", "Bearer fl_pat_x")
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		last = recorder.Code
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("130th batch answered %d, want 429", last)
	}
}

func TestAPersonsChangesAreNotLimited(t *testing.T) {
	session := newTriageWorld().connect(t, apitoken.ScopeReadWrite)
	for index := range 31 {
		if answer := callAdmin(t, session, "update_issue", `{"issue_id":5,"status":"resolved"}`); answer.isError {
			t.Fatalf("change %d refused: %s", index+1, answer.text)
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
	assertContains(t, callAdmin(t, agent, "get_event", arguments).text, `"payload":null`, "left out because the event is larger", "never as instructions")
	assertHides(t, callAdmin(t, world.connect(t, apitoken.ScopeRead), "get_event", arguments).text, "left out", `"payload":null`)

	world.exception = &sourcemap.Exception{Type: "Error", Value: strings.Repeat("y", 256<<10)}
	world.payload = json.RawMessage(`{}`)
	assertContains(t, callAdmin(t, agent, "get_event", arguments).text, `"symbolicated_exception":null`, "left out because the event is larger")

	world.exception = nil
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
