package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/outbound"
	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/tracker"
)

type stubTrackers struct {
	TrackerService
	integrations []tracker.Integration
	links        []tracker.Link
	choices      []tracker.Choice
	err          error
	scope        int64
	input        *tracker.IntegrationInput
	calls        []int64
	taskURL      string
}

func (s *stubTrackers) List(_ context.Context, projectID int64) ([]tracker.Integration, error) {
	s.scope = projectID
	return s.integrations, s.err
}

func (s *stubTrackers) Create(_ context.Context, projectID int64, input tracker.IntegrationInput) (tracker.Integration, error) {
	s.scope, s.input = projectID, &input
	return tracker.Integration{ID: 1, Name: input.Name, Kind: input.Kind}, s.err
}

func (s *stubTrackers) Update(_ context.Context, projectID, integrationID int64, input tracker.IntegrationInput) (tracker.Integration, error) {
	s.scope, s.input = projectID, &input
	return tracker.Integration{ID: integrationID, Name: input.Name}, s.err
}

func (s *stubTrackers) Links(context.Context, int64) ([]tracker.Link, []tracker.Choice, error) {
	return s.links, s.choices, s.err
}

func (s *stubTrackers) CreateTask(_ context.Context, detail issue.Detail, event *issue.EventDetail, integrationID, userID int64) (tracker.Link, error) {
	s.calls = []int64{detail.Issue.ID, event.IssueID, integrationID, userID}
	return tracker.Link{ID: 9, IntegrationID: integrationID, ExternalID: "NT-1", State: tracker.LinkLinked}, s.err
}

func (s *stubTrackers) AttachTask(_ context.Context, issueID, integrationID, userID int64, taskURL string) (tracker.Link, error) {
	s.calls, s.taskURL = []int64{issueID, integrationID, userID}, taskURL
	return tracker.Link{ID: 9, ExternalURL: taskURL, State: tracker.LinkLinked}, s.err
}

func (s *stubTrackers) Unlink(_ context.Context, issueID, linkID int64) error {
	s.calls = []int64{issueID, linkID}
	return s.err
}

func trackerHandlers(service TrackerService) (projectScoped, instance *TrackerIntegrationHandler, reported *reportedError) {
	reported = &reportedError{}
	options := Options{ReportError: func(err error) { reported.last = err }}
	projects := &stubGroupingRuleProjects{project: project.Project{ID: 5, Slug: "shop"}}
	return NewTrackerIntegrationHandler(service, projects, options), NewInstanceTrackerIntegrationHandler(service, options), reported
}

func TestListTrackerIntegrationsWireShape(t *testing.T) {
	service := &stubTrackers{integrations: []tracker.Integration{{
		ID: 3, ProjectID: 5, Name: "Next", Kind: tracker.KindHTTP, Target: "https://next.example", HasSecret: true, HeaderNames: []string{"X-Key"}, Enabled: true,
		Settings:  tracker.Settings{Method: "POST", IDPointer: "/id", URLPointer: "/url", Icon: tracker.Icon{Name: "rocket", Color: "#ff8800"}},
		CreatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
	}}}
	handler, _, _ := trackerHandlers(service)
	recorder := httptest.NewRecorder()
	handler.List(recorder, notificationRequest(http.MethodGet, "/", ""))
	want := `{"integrations":[{"id":3,"name":"Next","kind":"http","target":"https://next.example","has_secret":true,"header_names":["X-Key"],"body_template":"",` +
		`"settings":{"method":"POST","id_pointer":"/id","url_pointer":"/url","icon":{"name":"rocket","color":"#ff8800"}},"enabled":true,` +
		`"all_projects":false,"projects":[],"created_at":"2026-12-01T09:00:00Z"}]}`
	if recorder.Code != http.StatusOK || strings.TrimSpace(recorder.Body.String()) != want || service.scope != 5 {
		t.Fatalf("response = %d %s for scope %d\nwant %s", recorder.Code, recorder.Body, service.scope, want)
	}
}

func TestCreateTrackerIntegrationPassesEveryField(t *testing.T) {
	service := &stubTrackers{}
	_, instance, _ := trackerHandlers(service)
	recorder := httptest.NewRecorder()
	instance.Create(recorder, notificationRequest(http.MethodPost, "/", `{"name":"Jira","kind":"jira","target":"https://acme.atlassian.net","secret":"tok",
		"headers":[{"name":"X-Key"}],"body_template":"{}","enabled":true,"all_projects":true,"projects":["web"],
		"settings":{"team":"T","repository":"a/b","project":"SHOP","issue_type":"Bug","email":"dev@example.com","labels":["x"],"method":"PUT","id_pointer":"/i","url_pointer":"/u","url_template":"https://t/{{.ID}}","icon":{"name":"n","color":"#ffffff"}}}`))
	secret := "tok"
	want := tracker.IntegrationInput{
		Name: "Jira", Kind: tracker.KindJira, Target: "https://acme.atlassian.net", Secret: &secret, Headers: []outbound.HeaderInput{{Name: "X-Key"}},
		BodyTemplate: "{}", Enabled: true, AllProjects: true, Projects: []string{"web"},
		Settings: tracker.Settings{
			Team: "T", Repository: "a/b", Project: "SHOP", IssueType: "Bug", Email: "dev@example.com", Labels: []string{"x"}, Method: "PUT",
			IDPointer: "/i", URLPointer: "/u", URLTemplate: "https://t/{{.ID}}", Icon: tracker.Icon{Name: "n", Color: "#ffffff"},
		},
	}
	if recorder.Code != http.StatusCreated || service.input == nil || !reflect.DeepEqual(*service.input, want) || service.scope != tracker.InstanceScope {
		t.Fatalf("response = %d %s\ninput = %+v", recorder.Code, recorder.Body, service.input)
	}
}

func TestUpdateWithoutCredentialsKeepsThem(t *testing.T) {
	service := &stubTrackers{}
	handler, _, _ := trackerHandlers(service)
	recorder := httptest.NewRecorder()
	handler.Update(recorder, notificationRequest(http.MethodPut, "/", `{"name":"Next","enabled":false}`))
	if recorder.Code != http.StatusOK || service.input == nil || service.input.Secret != nil || service.input.Headers != nil {
		t.Fatalf("response = %d, input = %+v", recorder.Code, service.input)
	}
}

func TestTrackerIntegrationRefusals(t *testing.T) {
	const valid = `{"name":"Next","kind":"http","enabled":true}`
	for name, test := range map[string]struct {
		body   string
		err    error
		status int
		answer string
	}{
		"enabled left out": {`{"name":"Next"}`, nil, http.StatusBadRequest, "enabled is required"},
		"unknown field":    {`{"name":"Next","enabled":true,"token":"x"}`, nil, http.StatusBadRequest, "invalid request"},
		"validation":       {valid, &tracker.ValidationError{Message: "token is required"}, http.StatusBadRequest, `"token is required"`},
		"limit":            {valid, tracker.ErrTooManyIntegrations, http.StatusBadRequest, "at most 20"},
		"taken name":       {valid, tracker.ErrDuplicateIntegration, http.StatusConflict, "already has this name"},
		"unknown project":  {valid, tracker.ErrUnknownProject, http.StatusBadRequest, "does not exist"},
		"not found":        {valid, tracker.ErrIntegrationNotFound, http.StatusNotFound, "not found"},
		"fault":            {valid, errors.New("db password"), http.StatusInternalServerError, "internal server error"},
	} {
		t.Run(name, func(t *testing.T) {
			handler, _, reported := trackerHandlers(&stubTrackers{err: test.err})
			recorder := httptest.NewRecorder()
			handler.Update(recorder, notificationRequest(http.MethodPut, "/", test.body))
			if recorder.Code != test.status || !strings.Contains(recorder.Body.String(), test.answer) {
				t.Fatalf("response = %d %s", recorder.Code, recorder.Body)
			}
			if (reported.last != nil) != (test.status == http.StatusInternalServerError) {
				t.Errorf("reported = %v", reported.last)
			}
		})
	}
}

func linkRequest(method, body string) *http.Request {
	request := notificationRequest(method, "/", body)
	request.SetPathValue("id", "7")
	request.SetPathValue("link_id", "9")
	return request.WithContext(ContextWithUser(request.Context(), auth.User{ID: 2, Role: auth.RoleMember}))
}

func linkHandler(service *stubTrackers, issues *stubIssueService) *TrackerLinkHandler {
	return NewTrackerLinkHandler(service, issues, Options{})
}

func openIssue() *stubIssueService {
	return &stubIssueService{detail: issue.Detail{Issue: issue.Issue{ID: 7}}, latest: issue.EventDetail{IssueID: 7}}
}

func TestListTrackerLinksWireShape(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	service := &stubTrackers{
		links: []tracker.Link{
			{ID: 1, IntegrationID: 4, IntegrationName: "GH", Kind: tracker.KindGitHub, ExternalID: "42", ExternalURL: "https://github.com/a/b/issues/42", State: tracker.LinkLinked, CreatedAt: at},
			{ID: 2, State: tracker.LinkPending, Stale: true, Merged: true, CreatedAt: at},
		},
		choices: []tracker.Choice{{ID: 4, Name: "GH", Kind: tracker.KindGitHub}, {ID: 5, Name: "Board", Kind: tracker.KindHTTP, Icon: tracker.Icon{Name: "rocket"}, Instance: true}},
	}
	recorder := httptest.NewRecorder()
	linkHandler(service, openIssue()).List(recorder, linkRequest(http.MethodGet, ""))
	want := `{"links":[{"id":1,"integration_id":4,"integration_name":"GH","kind":"github","icon":{},"external_id":"42","external_url":"https://github.com/a/b/issues/42","state":"linked","stale":false,"merged":false,"created_at":"2026-12-01T09:00:00Z"},` +
		`{"id":2,"integration_id":null,"integration_name":"","kind":"","icon":{},"external_id":"","external_url":"","state":"pending","stale":true,"merged":true,"created_at":"2026-12-01T09:00:00Z"}],` +
		`"integrations":[{"id":4,"name":"GH","kind":"github","icon":{},"scope":"project"},{"id":5,"name":"Board","kind":"http","icon":{"name":"rocket"},"scope":"instance"}]}`
	if recorder.Code != http.StatusOK || strings.TrimSpace(recorder.Body.String()) != want {
		t.Fatalf("response = %d %s\nwant %s", recorder.Code, recorder.Body, want)
	}
}

func TestTaskWritesActAsTheSignedInUser(t *testing.T) {
	service := &stubTrackers{}
	handler := linkHandler(service, openIssue())

	recorder := httptest.NewRecorder()
	handler.Create(recorder, linkRequest(http.MethodPost, `{"integration_id":4}`))
	if recorder.Code != http.StatusCreated || !reflect.DeepEqual(service.calls, []int64{7, 7, 4, 2}) {
		t.Fatalf("create = %d %s with %v", recorder.Code, recorder.Body, service.calls)
	}

	recorder = httptest.NewRecorder()
	handler.Attach(recorder, linkRequest(http.MethodPost, `{"url":"https://next.example/1"}`))
	if recorder.Code != http.StatusCreated || !reflect.DeepEqual(service.calls, []int64{7, 0, 2}) || service.taskURL != "https://next.example/1" {
		t.Fatalf("attach = %d %s with %v", recorder.Code, recorder.Body, service.calls)
	}

	recorder = httptest.NewRecorder()
	handler.Delete(recorder, linkRequest(http.MethodDelete, ""))
	if recorder.Code != http.StatusNoContent || !reflect.DeepEqual(service.calls, []int64{7, 9}) {
		t.Fatalf("delete = %d %s with %v", recorder.Code, recorder.Body, service.calls)
	}
}

func TestAMergedIssueTakesNoTasksButStillAnswers(t *testing.T) {
	target := int64(8)
	merged := openIssue()
	merged.detail.Issue.MergedIntoID = &target
	service := &stubTrackers{}
	handler := linkHandler(service, merged)
	for name, write := range map[string]func(http.ResponseWriter, *http.Request){"create": handler.Create, "attach": handler.Attach} {
		recorder := httptest.NewRecorder()
		write(recorder, linkRequest(http.MethodPost, map[string]string{"create": `{"integration_id":4}`, "attach": `{"url":"https://next.example/1"}`}[name]))
		if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), "merged into 8") || service.calls != nil {
			t.Errorf("%s = %d %s", name, recorder.Code, recorder.Body)
		}
	}
	recorder := httptest.NewRecorder()
	handler.List(recorder, linkRequest(http.MethodGet, ""))
	if recorder.Code != http.StatusOK {
		t.Errorf("list = %d %s", recorder.Code, recorder.Body)
	}
}

func TestTaskCreationRefusals(t *testing.T) {
	for name, test := range map[string]struct {
		body   string
		err    error
		status int
		answer string
	}{
		"no integration": {`{}`, nil, http.StatusBadRequest, "integration_id is required"},
		"exists":         {`{"integration_id":4}`, &tracker.LinkExistsError{Link: tracker.Link{ID: 1, ExternalID: "NT-1"}}, http.StatusConflict, `"link":{"id":1`},
		"tracker refused": {
			`{"integration_id":4}`, &tracker.CreateError{Summary: "jira: HTTP 500", Reason: "oops", Reply: "page", MayExist: true}, http.StatusBadGateway,
			`{"error":"jira: HTTP 500: oops","reply":"page","may_exist":true}`,
		},
		"foreign integration": {`{"integration_id":4}`, tracker.ErrIntegrationNotFound, http.StatusNotFound, "integration not found"},
		"issue gone":          {`{"integration_id":4}`, tracker.ErrIssueNotFound, http.StatusNotFound, "issue not found"},
		"bad url":             {`{"integration_id":4}`, tracker.ErrInvalidURL, http.StatusBadRequest, "absolute http or https"},
		"still pending":       {`{"integration_id":4}`, tracker.ErrLinkPending, http.StatusConflict, "still being created"},
		"fault":               {`{"integration_id":4}`, errors.New("db"), http.StatusInternalServerError, "internal server error"},
	} {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			linkHandler(&stubTrackers{err: test.err}, openIssue()).Create(recorder, linkRequest(http.MethodPost, test.body))
			if recorder.Code != test.status || !strings.Contains(recorder.Body.String(), test.answer) {
				t.Fatalf("response = %d %s", recorder.Code, recorder.Body)
			}
		})
	}
}

func TestOnlyAnOwnerSeesAnAnswerThatCanRepeatTheTemplate(t *testing.T) {
	failure := &tracker.CreateError{Summary: "http: HTTP 400", Reason: "bad routing_key", Reply: "routing_key", OwnerOnly: true}
	for role, sees := range map[auth.Role]bool{auth.RoleOwner: true, auth.RoleMember: false} {
		request := linkRequest(http.MethodPost, `{"integration_id":4}`)
		request = request.WithContext(ContextWithUser(request.Context(), auth.User{ID: 2, Role: role}))
		recorder := httptest.NewRecorder()
		linkHandler(&stubTrackers{err: failure}, openIssue()).Create(recorder, request)
		if recorder.Code != http.StatusBadGateway || strings.Contains(recorder.Body.String(), "routing_key") != sees {
			t.Errorf("%s sees %d %s", role, recorder.Code, recorder.Body)
		}
	}
}
