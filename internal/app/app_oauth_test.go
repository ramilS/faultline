package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashboardHTMLRefusesFraming(t *testing.T) {
	for _, path := range []string{"/", "/oauth/authorize?client_id=x", "/issues"} {
		recorder := httptest.NewRecorder()
		New(Dependencies{Database: &healthChecker{}}).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, http.NoBody))

		if !strings.HasPrefix(recorder.Header().Get("Content-Type"), "text/html") ||
			recorder.Header().Get("X-Frame-Options") != "DENY" ||
			recorder.Header().Get("Content-Security-Policy") != "frame-ancestors 'none'" {
			t.Errorf("GET %s headers = %v, want HTML that refuses framing", path, recorder.Header())
		}
	}
}

func TestOAuthOffAnswersNotFound(t *testing.T) {
	cases := []struct{ method, path string }{
		{http.MethodGet, "/.well-known/oauth-protected-resource/mcp"},
		{http.MethodGet, "/.well-known/oauth-authorization-server"},
		{http.MethodPost, "/oauth/token"},
		{http.MethodPost, "/oauth/register"},
		{http.MethodPost, "/api/v1/oauth/requests"},
		{http.MethodGet, "/api/v1/oauth/grants"},
	}
	for _, testCase := range cases {
		recorder := httptest.NewRecorder()
		New(Dependencies{Database: &healthChecker{}}).ServeHTTP(recorder, httptest.NewRequest(testCase.method, testCase.path, http.NoBody))

		if recorder.Code != http.StatusNotFound || !strings.Contains(recorder.Body.String(), "mcp oauth is not enabled") {
			t.Errorf("%s %s = %d %s, want 404", testCase.method, testCase.path, recorder.Code, recorder.Body)
		}
	}
}
