package api

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/issue"
)

func getChanges(service *stubIssueService, query string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := newIssueRequest(http.MethodGet, "/api/v1/issues/5/changes"+query, "")
	request.SetPathValue("id", "5")
	NewIssueHandler(service, Options{}).IssueChanges(recorder, request)
	return recorder
}

func TestIssueChangesDescribeEachKind(t *testing.T) {
	at := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	token := int64(41)
	bot := &issue.ChangePerson{ID: 9, Name: "Nightly triage", Kind: auth.KindAgent}
	service := &stubIssueService{changes: issue.ChangePage{NextBefore: 3, Changes: []issue.Change{
		{
			ID: 6, IssueID: 5, Kind: issue.ChangeOfStatus, Author: bot, Source: issue.SourceMCP, APITokenID: &token, At: at,
			Before: issue.ChangeState{Status: issue.StatusResolved, ResolvedInRelease: "0.5.2"},
			After:  issue.ChangeState{Status: issue.StatusIgnored, IgnoreUntil: &issue.ActiveIgnore{Kind: issue.IgnoreForEvents, Count: 10}},
		},
		{ID: 5, Kind: issue.ChangeOfTitle, Source: issue.SourceDashboard, At: at, After: issue.ChangeState{Title: "Checkout fails"}},
		{ID: 4, Kind: issue.ChangeOfAssignee, Source: issue.SourceDashboard, At: at, After: issue.ChangeState{Assignee: bot}},
		{ID: 3, Kind: issue.ChangeByMerge, Source: issue.SourceDashboard, At: at, After: issue.ChangeState{MergedIssueID: 7}},
	}}}

	recorder := getChanges(service, "?before=8")

	if recorder.Code != http.StatusOK || service.lastChangesBefore != 8 || !service.lastChangesScope.IsUnrestricted() {
		t.Fatalf("status = %d, before = %d, scope = %+v", recorder.Code, service.lastChangesBefore, service.lastChangesScope)
	}
	for _, want := range []string{
		`{"id":6,"issue_id":5,"kind":"status","author":{"id":9,"name":"Nightly triage","kind":"agent"},"source":"mcp","api_token_id":41,"oauth_grant_id":null,"created_at":"2026-12-30T10:00:00Z",` +
			`"before":{"status":"resolved","resolved_in_release":"0.5.2","ignore_until":null},` +
			`"after":{"status":"ignored","resolved_in_release":null,"ignore_until":{"kind":"events","until":null,"count":10}}}`,
		`"before":{"title":""},"after":{"title":"Checkout fails"}`,
		`"before":{"assignee":null},"after":{"assignee":{"id":9,"name":"Nightly triage","kind":"agent"}}`,
		`"before":null,"after":{"merged_issue_id":7}`,
		`"author":null`,
		`"next_before":3`,
	} {
		if !strings.Contains(recorder.Body.String(), want) {
			t.Errorf("body lacks %s:\n%s", want, recorder.Body.String())
		}
	}
}

func TestIssueChangesOfAnUntouchedIssueAreAnEmptyList(t *testing.T) {
	if body := strings.TrimSpace(getChanges(&stubIssueService{}, "").Body.String()); body != `{"changes":[],"next_before":null}` {
		t.Errorf("body = %s", body)
	}
}

func TestIssueChangesRefusals(t *testing.T) {
	if code := getChanges(&stubIssueService{err: issue.ErrNotFound}, "").Code; code != http.StatusNotFound {
		t.Errorf("an unreachable issue answered %d", code)
	}
	for _, query := range []string{"?before=x", "?before=0", "?before=-1"} {
		if code := getChanges(&stubIssueService{}, query).Code; code != http.StatusBadRequest {
			t.Errorf("%s answered %d", query, code)
		}
	}
}

func TestEveryDashboardChangeNamesItsAuthor(t *testing.T) {
	want := issue.Actor{UserID: 3, Source: issue.SourceDashboard}
	for name, body := range map[string]string{
		"status":     `{"status":"resolved"}`,
		"release":    `{"status":"resolved","resolved_in_release":"0.5.2"}`,
		"ignore":     `{"status":"ignored","ignore_until":{"events":10}}`,
		"title":      `{"title":"Checkout"}`,
		"assignee":   `{"assignee_id":7}`,
		"merge into": `{"target_id":9}`,
	} {
		t.Run(name, func(t *testing.T) {
			service := &stubIssueService{}
			handler := NewIssueHandler(service, Options{})
			request := newIssueRequest(http.MethodPost, "/api/v1/issues/5", body)
			request.SetPathValue("id", "5")
			request = request.WithContext(ContextWithUser(request.Context(), auth.User{ID: 3}))

			change := handler.PatchIssue
			if name == "merge into" {
				change = handler.MergeIssue
			}
			change(httptest.NewRecorder(), request)

			if !reflect.DeepEqual(service.actors, []issue.Actor{want}) {
				t.Errorf("actors = %+v, want %+v", service.actors, want)
			}
		})
	}
}
