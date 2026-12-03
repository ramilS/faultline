package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ramilS/faultline/internal/api"
)

func TestProvidersReportsTheConfiguredProvider(t *testing.T) {
	cases := map[string]struct {
		provider string
		oauth    bool
		want     string
	}{
		"off":        {"", false, `{"sso":{"enabled":false},"mcp_oauth":{"enabled":false}}`},
		"google":     {"google", false, `{"sso":{"enabled":true,"provider":"google"},"mcp_oauth":{"enabled":false}}`},
		"zitadel":    {"zitadel", false, `{"sso":{"enabled":true,"provider":"zitadel"},"mcp_oauth":{"enabled":false}}`},
		"oauth only": {"", true, `{"sso":{"enabled":false},"mcp_oauth":{"enabled":true}}`},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			api.NewProvidersHandler(testCase.provider, testCase.oauth).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/auth/providers", http.NoBody))

			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", recorder.Code)
			}
			if got := recorder.Body.String(); got != testCase.want+"\n" {
				t.Fatalf("body = %q, want %q", got, testCase.want)
			}
		})
	}
}
