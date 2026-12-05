package ingest

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestServeSentryAppliesTheProjectLimitAcrossKeys(t *testing.T) {
	store := &fakeKeyStore{info: KeyInfo{ProjectID: 1, PublicKey: testPublicKey, RateLimitRPS: 1000, RateLimitBurst: 1000, ProjectEventsPerMinute: 1}}
	handler := NewHandler(store, (&testClock{now: cacheBase}).Now, func(error) {}, nil, nil)

	first := httptest.NewRecorder()
	handler.ServeSentry(first, sentryRequest("1", testPublicKey, sentryEnvelopeBody()))
	if first.Code != http.StatusOK {
		t.Fatalf("first envelope: status = %d, want 200: %s", first.Code, first.Body)
	}

	second := httptest.NewRecorder()
	handler.ServeSentry(second, sentryRequest("1", testPublicKey, sentryEnvelopeBody()))
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second envelope: status = %d, want 429", second.Code)
	}
	if got := second.Header().Get("Retry-After"); got != "60" {
		t.Fatalf("Retry-After = %q, want 60 for one event a minute", got)
	}
	if got := second.Header().Get("X-Sentry-Rate-Limits"); got != "60::project" {
		t.Fatalf("X-Sentry-Rate-Limits = %q, want 60::project", got)
	}
}
