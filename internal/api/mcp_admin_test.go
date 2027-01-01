package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ramilS/polundra/internal/access"
	"github.com/ramilS/polundra/internal/api"
	"github.com/ramilS/polundra/internal/apitoken"
	"github.com/ramilS/polundra/internal/auth"
	"github.com/ramilS/polundra/internal/oauth"
	"github.com/ramilS/polundra/internal/project"
)

type scopedAPITokens struct {
	api.APITokenService
	access  apitoken.Access
	created []apitoken.NewToken
}

func (s *scopedAPITokens) Authenticate(context.Context, string) (apitoken.Access, error) {
	return s.access, nil
}

func (s *scopedAPITokens) Create(_ context.Context, _ int64, input apitoken.NewToken) (apitoken.Token, string, error) {
	s.created = append(s.created, input)
	return apitoken.Token{ID: 5, Scope: input.Scope}, "fl_pat_raw", nil
}

type grantedOAuth struct{ access oauth.Access }

func (grantedOAuth) Issuer() string { return "https://polundra.example" }
func (g grantedOAuth) Authenticate(context.Context, string) (oauth.Access, error) {
	return g.access, nil
}

type oneProject struct{ api.ProjectService }

func (oneProject) ListProjects(context.Context, access.Scope) ([]project.Project, error) {
	return []project.Project{{Slug: "web", Name: "Web", Platform: "javascript"}}, nil
}

type bearer string

func (b bearer) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(clone)
}

func connectMCPHandler(t *testing.T, dependencies api.MCPDependencies, token string) (session *mcp.ClientSession, audited func() []string) {
	t.Helper()
	return connectMCPHandlerReporting(t, dependencies, token, func(err error) { t.Errorf("handler reported: %v", err) })
}

func connectMCPHandlerReporting(t *testing.T, dependencies api.MCPDependencies, token string, reportError func(error)) (session *mcp.ClientSession, audited func() []string) {
	t.Helper()
	if dependencies.Scopes == nil {
		dependencies.Scopes = allowAllScopes{}
	}
	if dependencies.Projects == nil {
		dependencies.Projects = oneProject{}
	}
	lines := make(chan string, 16)
	server := httptest.NewServer(api.NewMCPHandler(dependencies, api.Options{
		ReportError: reportError,
		Audit:       func(line string) { lines <- line },
	}))
	t.Cleanup(server.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: server.URL, HTTPClient: &http.Client{Transport: bearer(token)}, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session, func() []string {
		var drained []string
		for len(lines) > 0 {
			drained = append(drained, <-lines)
		}
		return drained
	}
}

func mcpToolNames(t *testing.T, session *mcp.ClientSession) []string {
	t.Helper()
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	names := make([]string, 0, len(listed.Tools))
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func TestAdminConnectionServesNoIssueToolsAndAuditsEachCall(t *testing.T) {
	owner := auth.User{ID: 3, Role: auth.RoleOwner}
	cases := map[string]struct {
		dependencies   api.MCPDependencies
		token          string
		wantCredential string
	}{
		"api token": {
			api.MCPDependencies{Tokens: &scopedAPITokens{access: apitoken.Access{TokenID: 41, User: owner, Scope: apitoken.ScopeAdmin}}},
			"fl_pat_x", "api token 41",
		},
		"oauth grant": {
			api.MCPDependencies{OAuth: grantedOAuth{oauth.Access{GrantID: 42, User: owner, Scope: oauth.ScopeAdmin}}},
			"fl_oat_x", "oauth grant 42",
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			session, audited := connectMCPHandler(t, testCase.dependencies, testCase.token)

			if names := mcpToolNames(t, session); !slices.Equal(names, []string{"create_project", "list_projects", "manage_dsn_key", "update_project"}) {
				t.Fatalf("admin tools = %v, want the tools whose services are wired", names)
			}
			if instructions := session.InitializeResult().Instructions; !strings.HasPrefix(instructions, "This is an admin connection") {
				t.Fatalf("admin instructions = %q", instructions)
			}
			if lines := audited(); len(lines) != 0 {
				t.Fatalf("audit before any tool call = %q", lines)
			}

			result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_projects"})
			if err != nil || result.IsError {
				t.Fatalf("list_projects = %+v, %v", result, err)
			}
			_, err = session.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_issue", Arguments: map[string]any{"issue_id": 1, "event_id": "s3cret"}})
			if err == nil || !strings.Contains(err.Error(), `unknown tool "get_issue"`) {
				t.Fatalf("get_issue over an admin connection = %v, want unknown tool", err)
			}
			want := []string{
				`mcp tool "list_projects" called by user 3 with ` + testCase.wantCredential,
				`mcp tool "get_issue" called by user 3 with ` + testCase.wantCredential,
			}
			if lines := audited(); !slices.Equal(lines, want) {
				t.Fatalf("audit = %q, want %q", lines, want)
			}
		})
	}
}

func TestAdminConnectionOfAFormerOwnerIsToldItLostAdminAccess(t *testing.T) {
	session, _ := connectMCPHandler(t, api.MCPDependencies{
		Tokens: &scopedAPITokens{access: apitoken.Access{TokenID: 41, User: auth.User{ID: 3, Role: auth.RoleMember}, Scope: apitoken.ScopeAdmin}},
	}, "fl_pat_x")

	if names := mcpToolNames(t, session); !slices.Equal(names, []string{"list_projects"}) {
		t.Fatalf("tools = %v, want only list_projects", names)
	}
	if instructions := session.InitializeResult().Instructions; !strings.Contains(instructions, "no longer an owner") {
		t.Fatalf("instructions = %q, want the lost role named", instructions)
	}
}

func TestReadAndWriteConnectionsKeepTheIssueToolsUnaudited(t *testing.T) {
	want := []string{"get_event", "get_issue", "get_issue_stats", "list_issue_events", "list_projects", "list_tag_values", "merge_issues", "search_issues", "update_issue"}
	for _, scope := range []apitoken.Scope{apitoken.ScopeRead, apitoken.ScopeReadWrite} {
		t.Run(string(scope), func(t *testing.T) {
			session, audited := connectMCPHandler(t, api.MCPDependencies{
				Tokens: &scopedAPITokens{access: apitoken.Access{TokenID: 41, User: auth.User{ID: 3, Role: auth.RoleOwner}, Scope: scope}},
			}, "fl_pat_x")

			if names := mcpToolNames(t, session); !slices.Equal(names, want) {
				t.Fatalf("tools = %v, want %v", names, want)
			}
			if instructions := session.InitializeResult().Instructions; !strings.HasPrefix(instructions, "Polundra groups error events") {
				t.Fatalf("instructions = %q", instructions)
			}
			if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_projects"}); err != nil {
				t.Fatalf("list_projects: %v", err)
			}
			if lines := audited(); len(lines) != 0 {
				t.Fatalf("audit = %q, want none", lines)
			}
		})
	}
}

func TestOnlyAnOwnerCreatesAnAdminToken(t *testing.T) {
	cases := map[string]struct {
		role       auth.Role
		scope      string
		wantStatus int
		wantStored int
	}{
		"owner, admin":  {auth.RoleOwner, "admin", http.StatusCreated, 1},
		"member, admin": {auth.RoleMember, "admin", http.StatusForbidden, 0},
		"member, write": {auth.RoleMember, "read_write", http.StatusCreated, 1},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			service := &scopedAPITokens{}
			request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/tokens", strings.NewReader(`{"name":"ci","expires_in_days":30,"scope":"`+testCase.scope+`"}`))
			request.Header.Set("Content-Type", "application/json")
			request = request.WithContext(api.ContextWithUser(request.Context(), auth.User{ID: 3, Role: testCase.role}))
			recorder := httptest.NewRecorder()
			api.NewAPITokenHandler(service, api.Options{}).Create(recorder, request)
			if recorder.Code != testCase.wantStatus || len(service.created) != testCase.wantStored {
				t.Fatalf("create = %d %s, stored %v; want %d", recorder.Code, recorder.Body, service.created, testCase.wantStatus)
			}
			if testCase.wantStored == 1 && !strings.Contains(recorder.Body.String(), `"scope":"`+testCase.scope+`"`) {
				t.Fatalf("create body = %s, want scope %s", recorder.Body, testCase.scope)
			}
		})
	}
}
