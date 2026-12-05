package ingest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/alloweddomains"
)

func newGuardedSentryHandler(domains ...string) *Handler {
	store := &fakeKeyStore{info: KeyInfo{ProjectID: 1, PublicKey: testPublicKey, RateLimitRPS: 1000, RateLimitBurst: 1000, AllowedDomains: alloweddomains.List(domains)}}
	return NewHandler(store, (&testClock{now: cacheBase}).Now, func(error) {}, nil, nil)
}

type readTrackingBody struct {
	reader io.Reader
	read   bool
}

func (b *readTrackingBody) Read(p []byte) (int, error) {
	b.read = true
	return b.reader.Read(p)
}

func TestServeSentryAdmitsByAllowedDomains(t *testing.T) {
	for _, tc := range []struct {
		name    string
		domains []string
		origin  string
		want    int
	}{
		{name: "listed origin", domains: []string{"app.example.com"}, origin: "https://app.example.com", want: http.StatusOK},
		{name: "wildcard subdomain", domains: []string{"*.example.com"}, origin: "https://shop.example.com", want: http.StatusOK},
		{name: "no origin from a server SDK", domains: []string{"app.example.com"}, want: http.StatusOK},
		{name: "empty list accepts any origin", origin: "https://copied-dsn.test", want: http.StatusOK},
		{name: "unlisted origin", domains: []string{"app.example.com"}, origin: "https://copied-dsn.test", want: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observer := &recordingObserver{}
			handler := newGuardedSentryHandler(tc.domains...)
			handler.observer = observer
			request := sentryRequest("1", testPublicKey, sentryEnvelopeBody())
			if tc.origin != "" {
				request.Header.Set("Origin", tc.origin)
			}
			recorder := httptest.NewRecorder()

			handler.ServeSentry(recorder, request)

			if recorder.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, tc.want, recorder.Body)
			}
			wantRejection := RejectionNone
			if tc.want == http.StatusForbidden {
				wantRejection = RejectionOrigin
				if body := recorder.Body.String(); !strings.Contains(body, `"detail":"origin not allowed"`) {
					t.Fatalf("body = %s", body)
				}
			}
			if len(observer.outcomes) != 1 || observer.outcomes[0].Rejection != wantRejection {
				t.Fatalf("outcomes = %+v, want rejection %q", observer.outcomes, wantRejection)
			}
		})
	}
}

func TestServeSentryRefusesAnUnlistedOriginBeforeReadingTheBody(t *testing.T) {
	handler := newGuardedSentryHandler("app.example.com")
	body := &readTrackingBody{reader: strings.NewReader(sentryEnvelopeBody())}
	request := httptest.NewRequest(http.MethodPost, "/api/1/envelope/?sentry_key="+testPublicKey, body)
	request.SetPathValue("project_id", "1")
	request.Header.Set("Origin", "https://copied-dsn.test")
	recorder := httptest.NewRecorder()

	handler.ServeSentry(recorder, request)

	if recorder.Code != http.StatusForbidden || body.read {
		t.Fatalf("status = %d, body read = %v", recorder.Code, body.read)
	}
}

func TestPreflightIsRefusedForAnOriginTheKeysProjectDoesNotAllow(t *testing.T) {
	handler := newGuardedSentryHandler("app.example.com")
	for _, tc := range []struct {
		name   string
		origin string
		key    string
		want   int
	}{
		{name: "listed origin", origin: "https://app.example.com", key: testPublicKey, want: http.StatusNoContent},
		{name: "unlisted origin", origin: "https://copied-dsn.test", key: testPublicKey, want: http.StatusForbidden},
		{name: "no key to resolve", origin: "https://copied-dsn.test", want: http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodOptions, "/api/1/envelope/?sentry_key="+tc.key, http.NoBody)
			request.SetPathValue("project_id", "1")
			request.Header.Set("Origin", tc.origin)
			request.Header.Set("Access-Control-Request-Method", "POST")
			recorder := httptest.NewRecorder()

			WithCORS(http.HandlerFunc(handler.ServeSentry), handler.RefusesOrigin).ServeHTTP(recorder, request)

			if recorder.Code != tc.want {
				t.Fatalf("status = %d, want %d", recorder.Code, tc.want)
			}
			granted := recorder.Header().Get("Access-Control-Allow-Origin") != ""
			if granted != (tc.want == http.StatusNoContent) {
				t.Fatalf("Access-Control-Allow-Origin granted = %v on %d", granted, recorder.Code)
			}
		})
	}
}
