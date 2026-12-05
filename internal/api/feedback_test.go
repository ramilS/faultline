package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/feedback"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/project"
)

type stubFeedbackRepository struct {
	page         feedback.Page
	err          error
	gotIssueID   int64
	gotProjectID int64
	gotLimit     int
}

func (s *stubFeedbackRepository) IssueFeedback(_ context.Context, _ access.Scope, issueID int64, limit int) (feedback.Page, error) {
	s.gotIssueID, s.gotLimit = issueID, limit
	return s.page, s.err
}

func (s *stubFeedbackRepository) ProjectFeedback(_ context.Context, projectID int64, limit int) (feedback.Page, error) {
	s.gotProjectID, s.gotLimit = projectID, limit
	return s.page, s.err
}

func TestIssueFeedbackReturnsExactResponseShape(t *testing.T) {
	eventID := uuid.MustParse("6f2c1e94-a3b0-4d4f-9b6e-2a7c0d8e5f13")
	issueID := int64(5)
	email, environment := "jane@example.com", "staging"
	repository := &stubFeedbackRepository{page: feedback.Page{Total: 7, Items: []feedback.Feedback{{
		FeedbackID:        uuid.MustParse("9ec79c33-ec99-42ab-8353-589fcb2e04dc"),
		AssociatedEventID: &eventID,
		IssueID:           &issueID,
		ReceivedAt:        time.Date(2026, 11, 30, 10, 15, 2, 0, time.UTC),
		Source:            "feedback",
		ContactEmail:      &email,
		Message:           "It broke.",
		Environment:       &environment,
	}}}}
	handler := NewFeedbackHandler(repository, sentryCLIProjectResolverStub{}, Options{})
	request := newIssueRequest(http.MethodGet, "/api/v1/issues/5/feedback?limit=500", "")
	request.SetPathValue("id", "5")
	recorder := httptest.NewRecorder()

	handler.IssueFeedback(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d (body %s)", recorder.Code, recorder.Body.String())
	}
	if repository.gotIssueID != 5 || repository.gotLimit != issue.MaxLimit {
		t.Fatalf("issue id = %d, limit = %d, want 5 and the clamped %d", repository.gotIssueID, repository.gotLimit, issue.MaxLimit)
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got, want := sortedKeys(envelope), []string{"feedback", "total"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("envelope keys = %v, want %v", got, want)
	}
	var items []map[string]any
	if err := json.Unmarshal(envelope["feedback"], &items); err != nil || len(items) != 1 {
		t.Fatalf("feedback = %s, err = %v", envelope["feedback"], err)
	}
	want := map[string]any{
		"id":            "9ec79c33-ec99-42ab-8353-589fcb2e04dc",
		"event_id":      "6f2c1e94-a3b0-4d4f-9b6e-2a7c0d8e5f13",
		"issue_id":      float64(5),
		"received_at":   "2026-11-30T10:15:02Z",
		"source":        "feedback",
		"name":          nil,
		"contact_email": "jane@example.com",
		"message":       "It broke.",
		"url":           nil,
		"environment":   "staging",
		"release":       nil,
	}
	if !reflect.DeepEqual(items[0], want) {
		t.Fatalf("item = %v, want %v", items[0], want)
	}
}

func TestFeedbackHandlerErrors(t *testing.T) {
	cases := []struct {
		name       string
		repository *stubFeedbackRepository
		call       func(handler *FeedbackHandler, recorder *httptest.ResponseRecorder)
		wantStatus int
	}{
		{
			name:       "unknown issue",
			repository: &stubFeedbackRepository{err: issue.ErrNotFound},
			call: func(handler *FeedbackHandler, recorder *httptest.ResponseRecorder) {
				request := newIssueRequest(http.MethodGet, "/api/v1/issues/5/feedback", "")
				request.SetPathValue("id", "5")
				handler.IssueFeedback(recorder, request)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "repository failure",
			repository: &stubFeedbackRepository{err: errors.New("database down")},
			call: func(handler *FeedbackHandler, recorder *httptest.ResponseRecorder) {
				request := newIssueRequest(http.MethodGet, "/api/v1/issues/5/feedback", "")
				request.SetPathValue("id", "5")
				handler.IssueFeedback(recorder, request)
			},
			wantStatus: http.StatusInternalServerError,
		},
		{
			name:       "invalid limit",
			repository: &stubFeedbackRepository{},
			call: func(handler *FeedbackHandler, recorder *httptest.ResponseRecorder) {
				request := newIssueRequest(http.MethodGet, "/api/v1/projects/web/feedback?limit=-1", "")
				request.SetPathValue("slug", "web")
				handler.ProjectFeedback(recorder, request)
			},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "unknown project",
			repository: &stubFeedbackRepository{},
			call: func(handler *FeedbackHandler, recorder *httptest.ResponseRecorder) {
				request := newIssueRequest(http.MethodGet, "/api/v1/projects/secret/feedback", "")
				request.SetPathValue("slug", "secret")
				handler.ProjectFeedback(recorder, request)
			},
			wantStatus: http.StatusNotFound,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			projects := sentryCLIProjectResolverStub{projects: map[string]project.Project{"web": {ID: 3, Slug: "web"}}}
			handler := NewFeedbackHandler(testCase.repository, projects, Options{})
			recorder := httptest.NewRecorder()
			testCase.call(handler, recorder)
			if recorder.Code != testCase.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", recorder.Code, testCase.wantStatus, recorder.Body.String())
			}
		})
	}
}

func TestProjectFeedbackReadsTheResolvedProject(t *testing.T) {
	repository := &stubFeedbackRepository{page: feedback.Page{Items: []feedback.Feedback{}}}
	projects := sentryCLIProjectResolverStub{projects: map[string]project.Project{"web": {ID: 3, Slug: "web"}}}
	handler := NewFeedbackHandler(repository, projects, Options{})
	request := newIssueRequest(http.MethodGet, "/api/v1/projects/web/feedback", "")
	request.SetPathValue("slug", "web")
	recorder := httptest.NewRecorder()

	handler.ProjectFeedback(recorder, request)

	if recorder.Code != http.StatusOK || repository.gotProjectID != 3 || repository.gotLimit != issue.DefaultLimit {
		t.Fatalf("status = %d, project = %d, limit = %d", recorder.Code, repository.gotProjectID, repository.gotLimit)
	}
	if body := recorder.Body.String(); body != `{"feedback":[],"total":0}`+"\n" {
		t.Fatalf("body = %q", body)
	}
}
