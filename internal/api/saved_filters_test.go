package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/savedfilter"
)

type stubSavedFilterService struct {
	filters   []savedfilter.Filter
	err       error
	listSlug  string
	created   *savedfilter.Input
	deletedID int64
}

func (s *stubSavedFilterService) List(_ context.Context, _ access.Scope, _ int64, slug string) ([]savedfilter.Filter, error) {
	s.listSlug = slug
	return s.filters, s.err
}

func (s *stubSavedFilterService) Create(_ context.Context, _ access.Scope, _ int64, input savedfilter.Input) (savedfilter.Filter, error) {
	s.created = &input
	return savedfilter.Filter{ID: 3, ProjectSlug: input.ProjectSlug, Name: input.Name, Query: input.Query, AuthorID: 7}, s.err
}

func (s *stubSavedFilterService) Delete(_ context.Context, _, id int64) error {
	s.deletedID = id
	return s.err
}

func savedFilterRequest(method, target, slug, body string) *http.Request {
	request := newIssueRequest(method, target, body)
	request.SetPathValue("slug", slug)
	return request.WithContext(ContextWithUser(request.Context(), auth.User{ID: 7, Email: "ada@example.com"}))
}

func TestListSavedFiltersMarksTheCallersOwn(t *testing.T) {
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	service := &stubSavedFilterService{filters: []savedfilter.Filter{
		{ID: 1, ProjectSlug: "web", Name: "mine", Query: "assigned=me", AuthorID: 7, AuthorName: "Ada", CreatedAt: created},
		{ID: 2, ProjectSlug: "web", Name: "team", Query: "q=x", Shared: true, AuthorID: 9, AuthorName: "Bob", CreatedAt: created},
	}}
	recorder := httptest.NewRecorder()

	NewSavedFilterHandler(service, Options{}).List(recorder, savedFilterRequest(http.MethodGet, "/api/v1/projects/web/saved-filters", "web", ""))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d (body %s)", recorder.Code, recorder.Body.String())
	}
	var body savedFiltersResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if service.listSlug != "web" || len(body.Filters) != 2 || !body.Filters[0].Mine || body.Filters[1].Mine || body.Filters[1].Author.Name != "Bob" {
		t.Fatalf("filters = %+v", body.Filters)
	}
}

func TestListSavedFiltersOfTheEveryProjectListHaveNoProject(t *testing.T) {
	service := &stubSavedFilterService{filters: []savedfilter.Filter{{ID: 1, Name: "mine", AuthorID: 7}}}
	recorder := httptest.NewRecorder()

	NewSavedFilterHandler(service, Options{}).List(recorder, savedFilterRequest(http.MethodGet, "/api/v1/saved-filters", "", ""))

	var body map[string][]map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if project, present := body["filters"][0]["project_slug"]; !present || project != nil {
		t.Fatalf("project_slug = %v (present %v), want null", project, present)
	}
}

func TestCreateSavedFilterPassesTheProjectAndQuery(t *testing.T) {
	service := &stubSavedFilterService{}
	recorder := httptest.NewRecorder()

	NewSavedFilterHandler(service, Options{}).Create(recorder, savedFilterRequest(http.MethodPost, "/api/v1/projects/web/saved-filters", "web",
		`{"name":"team","query":"q=boom&level=error","shared":true}`))

	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d (body %s)", recorder.Code, recorder.Body.String())
	}
	want := savedfilter.Input{ProjectSlug: "web", Name: "team", Query: "q=boom&level=error", Shared: true}
	if service.created == nil || *service.created != want {
		t.Fatalf("created %+v, want %+v", service.created, want)
	}
}

func TestCreateSavedFilterMapsErrors(t *testing.T) {
	cases := []struct {
		name, body string
		err        error
		want       int
	}{
		{"malformed query", `{"name":"x","query":"q=%zz"}`, nil, http.StatusBadRequest},
		{"unknown field", `{"name":"x","query":"","owner":1}`, nil, http.StatusBadRequest},
		{"invalid name", `{"name":"","query":""}`, savedfilter.ErrInvalidName, http.StatusBadRequest},
		{"shared without project", `{"name":"x","query":"","shared":true}`, savedfilter.ErrSharedWithoutProject, http.StatusBadRequest},
		{"duplicate", `{"name":"x","query":""}`, savedfilter.ErrDuplicateName, http.StatusConflict},
		{"foreign project", `{"name":"x","query":""}`, savedfilter.ErrNotFound, http.StatusNotFound},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()

			NewSavedFilterHandler(&stubSavedFilterService{err: testCase.err}, Options{}).Create(recorder,
				savedFilterRequest(http.MethodPost, "/api/v1/projects/web/saved-filters", "web", testCase.body))

			if recorder.Code != testCase.want {
				t.Fatalf("status = %d, want %d (body %s)", recorder.Code, testCase.want, recorder.Body.String())
			}
		})
	}
}

func TestDeleteSavedFilter(t *testing.T) {
	service := &stubSavedFilterService{}
	recorder := httptest.NewRecorder()
	request := savedFilterRequest(http.MethodDelete, "/api/v1/saved-filters/4", "", "")
	request.SetPathValue("id", "4")

	NewSavedFilterHandler(service, Options{}).Delete(recorder, request)

	if recorder.Code != http.StatusNoContent || service.deletedID != 4 {
		t.Fatalf("status = %d, deleted %d", recorder.Code, service.deletedID)
	}

	recorder = httptest.NewRecorder()
	NewSavedFilterHandler(&stubSavedFilterService{err: savedfilter.ErrNotFound}, Options{}).Delete(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for someone else's filter", recorder.Code)
	}
}
