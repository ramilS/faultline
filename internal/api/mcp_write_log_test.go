package api_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ramilS/faultline/internal/api"
	"github.com/ramilS/faultline/internal/apitoken"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/oauth"
)

func TestUnsuccessfulWritesAreLoggedWithTheirOutcome(t *testing.T) {
	world := newTriageWorld()
	var reported []error
	session, audited := connectMCPHandlerReporting(t, api.MCPDependencies{
		Tokens: &scopedAPITokens{access: apitoken.Access{TokenID: 41, User: auth.User{ID: 3, Role: auth.RoleMember}, Scope: apitoken.ScopeReadWrite}},
		Scopes: world, Issues: issue.NewService(world),
	}, "fl_pat_x", func(err error) { reported = append(reported, err) })
	world.mergeErr = errors.New("connection reset")

	for _, call := range []struct{ tool, arguments string }{
		{"update_issue", `{"issue_id":5,"title":"s3cret"}`},
		{"get_issue", `{"issue_id":99}`},
		{"update_issue", `{"issue_id":99,"title":"s3cret"}`},
		{"update_issue", `{"issue_id":5,"status":"s3cret"}`},
		{"update_issue", `{"issue_id":"s3cret"}`},
		{"merge_issues", `{"source_issue_id":4,"target_issue_id":5}`},
	} {
		callAdmin(t, session, call.tool, call.arguments)
	}

	want := []string{
		`mcp tool "update_issue" refused for user 3 with api token 41 on issue 99`,
		`mcp tool "update_issue" refused for user 3 with api token 41 on issue 5`,
		`mcp tool "update_issue" refused for user 3 with api token 41`,
		`mcp tool "merge_issues" failed for user 3 with api token 41 on issues 4 and 5`,
	}
	if lines := audited(); !slices.Equal(lines, want) {
		t.Errorf("audit = %q, want %q", lines, want)
	}
	if len(reported) != 1 {
		t.Errorf("reported = %v, want the failure once", reported)
	}
}

func TestAWriteToolTheConnectionLacksIsLoggedAsRefused(t *testing.T) {
	session, audited := connectMCPHandler(t, newTriageWorld().agentDependencies(apitoken.ScopeRead), "fl_pat_x")

	if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "merge_issues", Arguments: map[string]any{"source_issue_id": 4, "target_issue_id": 5}}); err == nil {
		t.Fatal("an agent called merge_issues")
	}

	if lines := audited(); !slices.Equal(lines, []string{`mcp tool "merge_issues" refused for user 9 with api token 41 on issues 4 and 5`}) {
		t.Errorf("audit = %q", lines)
	}
}

func TestAChangeOverMCPNamesItsAuthorAndCredential(t *testing.T) {
	user := auth.User{ID: 3, Role: auth.RoleMember}
	for name, testCase := range map[string]struct {
		dependencies api.MCPDependencies
		token        string
		want         issue.Actor
	}{
		"api token": {
			api.MCPDependencies{Tokens: &scopedAPITokens{access: apitoken.Access{TokenID: 41, User: user, Scope: apitoken.ScopeReadWrite}}},
			"fl_pat_x", issue.Actor{UserID: 3, Source: issue.SourceMCP, APITokenID: 41},
		},
		"oauth grant": {
			api.MCPDependencies{OAuth: grantedOAuth{oauth.Access{GrantID: 42, User: user, Scope: oauth.ScopeWrite}}},
			"fl_oat_x", issue.Actor{UserID: 3, Source: issue.SourceMCP, OAuthGrantID: 42},
		},
	} {
		t.Run(name, func(t *testing.T) {
			world := newTriageWorld()
			testCase.dependencies.Scopes, testCase.dependencies.Issues = world, issue.NewService(world)
			session, _ := connectMCPHandler(t, testCase.dependencies, testCase.token)

			callAdmin(t, session, "update_issue", `{"issue_id":5,"title":"Checkout","status":"resolved"}`)
			callAdmin(t, session, "merge_issues", `{"source_issue_id":4,"target_issue_id":5}`)

			if want := []issue.Actor{testCase.want, testCase.want, testCase.want}; !slices.Equal(world.actors, want) {
				t.Errorf("actors = %+v, want %+v", world.actors, want)
			}
		})
	}
}
