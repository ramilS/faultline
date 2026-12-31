package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/issue"
)

func getIssueCounts(service *stubIssueService) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/api/v1/issues/counts", http.NoBody)
	request = request.WithContext(access.ContextWithScope(request.Context(), access.Limited([]int64{7})))
	recorder := httptest.NewRecorder()
	NewIssueHandler(service, Options{}).IssueCounts(recorder, request)
	return recorder
}

func TestIssueCountsShapeAndScope(t *testing.T) {
	service := &stubIssueService{projectCounts: []issue.ProjectCounts{{ProjectSlug: "web", Unresolved: 12, New: 3}}}

	recorder := getIssueCounts(service)

	want := `{"projects":[{"project_slug":"web","unresolved_14d":12,"new_24h":3}]}`
	if recorder.Code != http.StatusOK || strings.TrimSpace(recorder.Body.String()) != want {
		t.Fatalf("response = %d %s, want 200 %s", recorder.Code, recorder.Body.String(), want)
	}
	if !slices.Equal(service.lastCountsScope.ProjectIDs(), []int64{7}) {
		t.Fatalf("scope = %v, want the caller's", service.lastCountsScope.ProjectIDs())
	}
}

func TestIssueCountsReportsAFailureWithoutItsText(t *testing.T) {
	recorder := getIssueCounts(&stubIssueService{projectCountsErr: errors.New("relation issues")})

	if recorder.Code != http.StatusInternalServerError || strings.Contains(recorder.Body.String(), "relation") {
		t.Fatalf("response = %d %s, want a plain 500", recorder.Code, recorder.Body.String())
	}
}
