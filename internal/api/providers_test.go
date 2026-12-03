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
		want     string
	}{
		"off":     {"", `{"sso":{"enabled":false}}`},
		"google":  {"google", `{"sso":{"enabled":true,"provider":"google"}}`},
		"zitadel": {"zitadel", `{"sso":{"enabled":true,"provider":"zitadel"}}`},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			api.NewProvidersHandler(testCase.provider).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/auth/providers", http.NoBody))

			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", recorder.Code)
			}
			if got := recorder.Body.String(); got != testCase.want+"\n" {
				t.Fatalf("body = %q, want %q", got, testCase.want)
			}
		})
	}
}
