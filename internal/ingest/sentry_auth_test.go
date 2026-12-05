package ingest

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSentryKeyFromRequest(t *testing.T) {
	cases := []struct {
		name   string
		target string
		header string
		want   string
	}{
		{"query parameter", "/api/1/envelope/?sentry_version=7&sentry_key=abc123", "", "abc123"},
		{"auth header", "/api/1/envelope/", "Sentry sentry_key=abc123, sentry_version=7", "abc123"},
		{"header wins over query", "/api/1/envelope/?sentry_key=fromquery", "Sentry sentry_key=fromheader", "fromheader"},
		{"header with client and deprecated secret", "/api/1/envelope/", "Sentry sentry_version=7,sentry_client=sentry.python/2.1,sentry_key=abc123,sentry_secret=ignored", "abc123"},
		{"lowercase scheme", "/api/1/envelope/", "sentry sentry_key=abc123", "abc123"},
		{"padded pairs", "/api/1/envelope/", "Sentry  sentry_key = abc123 , sentry_version = 7 ", "abc123"},
		{"no credentials", "/api/1/envelope/", "", ""},
		{"header without the Sentry scheme", "/api/1/envelope/", "Bearer sentry_key=abc123", ""},
		{"header without sentry_key", "/api/1/envelope/", "Sentry sentry_version=7", ""},
		{"valid scheme with empty sentry_key falls through to the query parameter", "/api/1/envelope/?sentry_key=fromquery", "Sentry sentry_version=7", "fromquery"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, testCase.target, http.NoBody)
			if testCase.header != "" {
				request.Header.Set("X-Sentry-Auth", testCase.header)
			}

			if got := SentryKeyFromRequest(request); got != testCase.want {
				t.Fatalf("got %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestProjectIDFromPath(t *testing.T) {
	cases := []struct {
		raw    string
		want   int64
		wantOK bool
	}{
		{"42", 42, true},
		{"1", 1, true},
		{"v1", 0, false},
		{"", 0, false},
		{"0", 0, false},
		{"-1", 0, false},
		{"+1", 0, false},
		{"1e3", 0, false},
		{" 1", 0, false},
		{"99999999999999999999999", 0, false},
	}

	for _, testCase := range cases {
		t.Run(testCase.raw, func(t *testing.T) {
			got, ok := ProjectIDFromPath(testCase.raw)

			if ok != testCase.wantOK || got != testCase.want {
				t.Fatalf("got (%d, %t), want (%d, %t)", got, ok, testCase.want, testCase.wantOK)
			}
		})
	}
}

func TestSentryKeyFromDSN(t *testing.T) {
	cases := []struct {
		name   string
		dsn    string
		want   string
		wantOK bool
	}{
		{"https DSN", "https://abc123@faultline.example.com/1", "abc123", true},
		{"http DSN with port", "http://abc123@localhost:8080/1", "abc123", true},
		{"deprecated secret is ignored", "https://abc123:secret@faultline.example.com/1", "abc123", true},
		{"path prefix before the project id", "https://abc123@example.com/faultline/1", "abc123", true},
		{"trailing slash", "https://abc123@example.com/1/", "abc123", true},
		{"another project", "https://abc123@faultline.example.com/2", "", false},
		{"empty", "", "", false},
		{"not a URL", "not a dsn", "", false},
		{"no public key", "https://faultline.example.com/1", "", false},
		{"empty public key", "https://:secret@faultline.example.com/1", "", false},
		{"unsupported scheme", "ftp://abc123@faultline.example.com/1", "", false},
		{"no host", "https://abc123@/1", "", false},
		{"no project id", "https://abc123@faultline.example.com/", "", false},
		{"non-numeric project id", "https://abc123@faultline.example.com/web", "", false},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, ok := SentryKeyFromDSN(testCase.dsn, 1)
			if got != testCase.want || ok != testCase.wantOK {
				t.Fatalf("got (%q, %v), want (%q, %v)", got, ok, testCase.want, testCase.wantOK)
			}
		})
	}
}
