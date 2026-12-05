package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/project"
)

func putProjectSetting(t *testing.T, handler http.HandlerFunc, setting, body string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPut, "/api/v1/projects/shop/"+setting, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.SetPathValue("slug", "shop")
	handler(recorder, request)
	return recorder
}

func TestUpdateAllowedDomainsReturnsTheNormalizedListByLiteralKey(t *testing.T) {
	service := &projectServiceStub{updated: project.Project{ID: 3, Slug: "shop", Name: "Shop"}}

	recorder := putProjectSetting(t, newProjectHandler(service).UpdateAllowedDomains, "allowed-domains", `{"allowed_domains":["App.Example.com","*.example.org"]}`)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.updateSlug != "shop" || len(service.domainCalls) != 1 {
		t.Fatalf("service slug = %q, calls = %v", service.updateSlug, service.domainCalls)
	}
	stored := decodeBody(t, recorder)["project"].(map[string]any)
	if got := fmt.Sprint(stored["allowed_domains"]); got != "[app.example.com *.example.org]" {
		t.Fatalf("allowed_domains = %s", got)
	}
}

func TestProjectResponseCarriesAnEmptyAllowedDomainsList(t *testing.T) {
	if got := toProjectResponse(project.Project{}).AllowedDomains; got == nil || len(got) != 0 {
		t.Fatalf("AllowedDomains = %#v, want an empty list so it encodes as []", got)
	}
}

func TestUpdateAllowedDomainsRefusals(t *testing.T) {
	for _, tc := range []struct {
		name    string
		body    string
		err     error
		status  int
		message string
	}{
		{name: "invalid domain", body: `{"allowed_domains":["*"]}`, status: http.StatusBadRequest, message: `"*" is not a host name`},
		{name: "missing field", body: `{}`, status: http.StatusBadRequest, message: "allowed_domains is required"},
		{name: "malformed", body: `{"allowed_domains":"example.com"}`, status: http.StatusBadRequest, message: "invalid request"},
		{name: "missing project", body: `{"allowed_domains":[]}`, err: fmt.Errorf("update allowed domains: %w", project.ErrNotFound), status: http.StatusNotFound, message: "project not found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &projectServiceStub{updateErr: tc.err}

			recorder := putProjectSetting(t, newProjectHandler(service).UpdateAllowedDomains, "allowed-domains", tc.body)

			if recorder.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, tc.status, recorder.Body.String())
			}
			if message, _ := decodeBody(t, recorder)["error"].(string); !strings.Contains(message, tc.message) {
				t.Fatalf("error = %q, want it to contain %q", message, tc.message)
			}
		})
	}
}
