package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ramilS/faultline/internal/issue"
)

func TestDeleteMatchingIssuesRefusesAnIDSelection(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		target     string
		wantStatus int
		wantCalls  int
	}{
		{name: "id parameter", target: "/api/v1/projects/web/issues?id=4&status=unresolved", wantStatus: http.StatusBadRequest},
		{name: "filters only", target: "/api/v1/projects/web/issues?status=unresolved", wantStatus: http.StatusOK, wantCalls: 1},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			service := &stubIssueService{}
			recorder := httptest.NewRecorder()
			request := newIssueRequest(http.MethodDelete, testCase.target, "")
			request.SetPathValue("slug", "web")
			NewIssueHandler(service, Options{}).DeleteMatchingIssues(recorder, request)

			if recorder.Code != testCase.wantStatus || service.deleteCalls != testCase.wantCalls {
				t.Fatalf("status = %d, calls = %d; want %d, %d", recorder.Code, service.deleteCalls, testCase.wantStatus, testCase.wantCalls)
			}
			if testCase.wantCalls == 1 && (service.lastDeleteMatching.ProjectSlug != "web" ||
				len(service.lastDeleteMatching.Predicates) != 1 || service.lastDeleteMatching.Predicates[0].Field != issue.FieldStatus) {
				t.Fatalf("filters = %+v", service.lastDeleteMatching)
			}
		})
	}
}

func TestDeleteIssuesRejectsAMalformedID(t *testing.T) {
	service := &stubIssueService{}
	recorder := httptest.NewRecorder()
	NewIssueHandler(service, Options{}).DeleteIssues(recorder, newIssueRequest(http.MethodDelete, "/api/v1/issues?id=4&id=x", ""))

	if recorder.Code != http.StatusBadRequest || service.deleteCalls != 0 {
		t.Fatalf("status = %d, calls = %d; want 400 and no call", recorder.Code, service.deleteCalls)
	}
}
