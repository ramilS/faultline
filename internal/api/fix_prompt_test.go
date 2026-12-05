package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/fixprompt"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/project"
)

type fixPromptProjects struct{}

func (fixPromptProjects) FindProject(_ context.Context, _ access.Scope, slug string) (project.Project, error) {
	if slug != "web" {
		return project.Project{}, project.ErrNotFound
	}
	return project.Project{ID: 9, Slug: "web"}, nil
}

type memoryFixPrompts struct {
	stored *string
}

func (m *memoryFixPrompts) Template(context.Context, int64) (*string, error) {
	return m.stored, nil
}

func (m *memoryFixPrompts) SetTemplate(_ context.Context, _ int64, template *string) error {
	m.stored = template
	return nil
}

func fixPromptHandler(stored *string, links DigestLinkService) *FixPromptHandler {
	service := fixprompt.NewService(&memoryFixPrompts{stored: stored})
	return NewFixPromptHandler(service, fixPromptProjects{}, digestService(), links, "https://faultline.example.com", Options{})
}

func projectRequest(method, target, body, slug string) *http.Request {
	request := newIssueRequest(method, target, body)
	request.SetPathValue("slug", slug)
	return request
}

func issuePromptRequest() *http.Request {
	request := newIssueRequest(http.MethodGet, "/api/v1/issues/5/fix-prompt", "")
	request.SetPathValue("id", "5")
	return request.WithContext(ContextWithUser(request.Context(), auth.User{ID: 7}))
}

func TestFixPromptReadsTheDefaultWithItsVariables(t *testing.T) {
	recorder := httptest.NewRecorder()

	fixPromptHandler(nil, nil).Get(recorder, projectRequest(http.MethodGet, "/api/v1/projects/web/fix-prompt", "", "web"))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, key := range []string{"template", "default_template", "custom", "variables", "max_template_length"} {
		if _, ok := body[key]; !ok {
			t.Errorf("response lacks %q: %s", key, recorder.Body)
		}
	}
	if string(body["custom"]) != "false" || string(body["max_template_length"]) != "8000" {
		t.Errorf("custom = %s, max = %s", body["custom"], body["max_template_length"])
	}
	if !strings.Contains(string(body["variables"]), `{"name":"stack_trace","description":`) {
		t.Errorf("variables = %s", body["variables"])
	}
}

func TestFixPromptUpdateValidatesAndResets(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		wantStatus int
		wantBody   string
	}{
		{"custom template", `{"template":"Fix {{title}}"}`, http.StatusOK, `"custom":true`},
		{"null resets", `{"template":null}`, http.StatusOK, `"custom":false`},
		{"unknown variable", `{"template":"{{token}}"}`, http.StatusBadRequest, `unknown variable {{token}}`},
		{"missing field", `{}`, http.StatusBadRequest, `template must be a string or null`},
		{"wrong type", `{"template":3}`, http.StatusBadRequest, `template must be a string or null`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()

			fixPromptHandler(nil, nil).Update(recorder, projectRequest(http.MethodPut, "/api/v1/projects/web/fix-prompt", testCase.body, "web"))

			if recorder.Code != testCase.wantStatus || !strings.Contains(recorder.Body.String(), testCase.wantBody) {
				t.Fatalf("status = %d, body = %s; want %d with %s", recorder.Code, recorder.Body, testCase.wantStatus, testCase.wantBody)
			}
		})
	}
}

func TestFixPromptOfAnUnknownProjectIsNotFound(t *testing.T) {
	recorder := httptest.NewRecorder()

	fixPromptHandler(nil, nil).Get(recorder, projectRequest(http.MethodGet, "/api/v1/projects/secret/fix-prompt", "", "secret"))

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
}

func TestFixPromptPreviewRendersTheProjectsLatestEvent(t *testing.T) {
	handler := fixPromptHandler(nil, nil)
	issues := handler.issues.(*stubIssueService)
	issues.page = issue.Page{Issues: []issue.Issue{{ID: 5, ProjectSlug: "web"}}}
	recorder := httptest.NewRecorder()

	handler.Preview(recorder, projectRequest(http.MethodPost, "/api/v1/projects/web/fix-prompt/preview",
		`{"template":"{{title}} | {{message}} | {{digest_link}} | {{issue_url}}"}`, "web"))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body)
	}
	var body struct {
		Prompt  *string `json:"prompt"`
		IssueID *int64  `json:"issue_id"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := "TypeError: boom | latest boom | <temporary digest link, created when the prompt is copied> | https://faultline.example.com/web/issues/5"
	if body.Prompt == nil || *body.Prompt != want || body.IssueID == nil || *body.IssueID != 5 {
		t.Fatalf("body = %s\nwant prompt %q for issue 5", recorder.Body, want)
	}
	if issues.lastFilters.ProjectSlug != "web" || issues.lastFilters.Sort != issue.SortLastSeen || issues.lastFilters.Limit != 1 {
		t.Fatalf("filters = %+v", issues.lastFilters)
	}
}

func TestFixPromptPreviewOfAProjectWithoutIssuesHasNoPrompt(t *testing.T) {
	recorder := httptest.NewRecorder()

	fixPromptHandler(nil, nil).Preview(recorder, projectRequest(http.MethodPost, "/api/v1/projects/web/fix-prompt/preview", `{"template":"{{title}}"}`, "web"))

	if recorder.Code != http.StatusOK || strings.TrimSpace(recorder.Body.String()) != `{"prompt":null,"issue_id":null}` {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body)
	}
}

func TestFixPromptPreviewRejectsAnInvalidTemplate(t *testing.T) {
	recorder := httptest.NewRecorder()

	fixPromptHandler(nil, nil).Preview(recorder, projectRequest(http.MethodPost, "/api/v1/projects/web/fix-prompt/preview", `{"template":"{{nope}}"}`, "web"))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
}

func TestIssuePromptUsesTheProjectsTemplate(t *testing.T) {
	recorder := httptest.NewRecorder()

	fixPromptHandler(new("Fix {{title}} ({{message}})"), nil).IssuePrompt(recorder, issuePromptRequest())

	if recorder.Code != http.StatusOK || recorder.Body.String() != "Fix TypeError: boom (latest boom)" {
		t.Fatalf("status = %d, body = %q", recorder.Code, recorder.Body)
	}
	if got := recorder.Header().Get("Content-Type"); got != "text/markdown; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
}

func TestIssuePromptCreatesADigestLinkOnlyWhenTheTemplateAsksForOne(t *testing.T) {
	cases := []struct {
		name      string
		template  *string
		wantLinks int64
		wantBody  string
	}{
		{"template with a link", new("Read {{digest_link}}"), 5, "Read https://faultline.example.com/api/v1/digest-links/fl_dig_secret"},
		{"default template", nil, 0, "Issue: https://faultline.example.com/web/issues/5"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			links := &stubDigestLinkService{raw: "fl_dig_secret"}
			recorder := httptest.NewRecorder()

			fixPromptHandler(testCase.template, links).IssuePrompt(recorder, issuePromptRequest())

			if !strings.Contains(recorder.Body.String(), testCase.wantBody) || links.createdIssue != testCase.wantLinks {
				t.Fatalf("body = %q, created link for issue %d", recorder.Body, links.createdIssue)
			}
			if testCase.wantLinks != 0 && (links.createdTTL != "24h" || links.createdBy == nil || *links.createdBy != 7) {
				t.Fatalf("link ttl = %q, by = %v", links.createdTTL, links.createdBy)
			}
		})
	}
}

func TestIssuePromptOfAnIssueOutsideScopeIsNotFound(t *testing.T) {
	handler := fixPromptHandler(nil, nil)
	handler.issues.(*stubIssueService).err = issue.ErrNotFound
	recorder := httptest.NewRecorder()

	handler.IssuePrompt(recorder, issuePromptRequest())

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
}
