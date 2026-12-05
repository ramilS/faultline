package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ramilS/faultline/internal/api"
)

func TestProvidersReportsTheConfiguredProviders(t *testing.T) {
	cases := map[string]struct {
		providers   api.SSOProviders
		onlyMembers bool
		oauth       bool
		want        string
	}{
		"sso unavailable":            {nil, false, false, `{"sso":{"enabled":false,"providers":[]},"mcp_oauth":{"enabled":false}}`},
		"no provider":                {providersOf(), false, false, `{"sso":{"enabled":false,"providers":[]},"mcp_oauth":{"enabled":false}}`},
		"google":                     {providersOf(&stubSSO{name: "google"}), false, false, `{"sso":{"enabled":true,"provider":"google","providers":[{"slug":"google","name":"google"}]},"mcp_oauth":{"enabled":false}}`},
		"two providers":              {providersOf(&stubSSO{name: "zitadel"}, &stubSSO{name: "okta"}), false, false, `{"sso":{"enabled":true,"provider":"zitadel","providers":[{"slug":"zitadel","name":"zitadel"},{"slug":"okta","name":"okta"}]},"mcp_oauth":{"enabled":false}}`},
		"oauth only":                 {providersOf(), false, true, `{"sso":{"enabled":false,"providers":[]},"mcp_oauth":{"enabled":true}}`},
		"members sso only":           {providersOf(&stubSSO{name: "google"}), true, false, `{"sso":{"enabled":true,"provider":"google","providers":[{"slug":"google","name":"google"}],"required_for_members":true},"mcp_oauth":{"enabled":false}}`},
		"members switch without sso": {providersOf(), true, false, `{"sso":{"enabled":false,"providers":[]},"mcp_oauth":{"enabled":false}}`},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			api.NewProvidersHandler(testCase.providers, testCase.onlyMembers, testCase.oauth, api.Options{}).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/auth/providers", http.NoBody))

			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", recorder.Code)
			}
			if got := recorder.Body.String(); got != testCase.want+"\n" {
				t.Fatalf("body = %q, want %q", got, testCase.want)
			}
		})
	}
}
