package ingest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/spike"
)

// emptySpikeStore reports a project with no history, so only the floor
// applies.
type emptySpikeStore struct{}

func (emptySpikeStore) Record(context.Context, []spike.Count, []spike.Drop) error { return nil }

func (emptySpikeStore) Window(context.Context, []int64, time.Time) (map[int64]int64, error) {
	return map[int64]int64{}, nil
}

func (emptySpikeStore) History(context.Context, []int64, time.Time, time.Time) (map[int64]spike.History, error) {
	return map[int64]spike.History{}, nil
}

func (emptySpikeStore) Prune(context.Context, time.Time, time.Time) error { return nil }

func spikeGuardedHandler(t *testing.T) *Handler {
	t.Helper()
	clock := &testClock{now: cacheBase}
	guard := spike.NewGuard(spike.Settings{Enabled: true, Multiplier: 10, FloorPerHour: 1}, clock.Now)
	guard.Admit(1, spike.Override{}, 1)
	if err := guard.Flush(context.Background(), emptySpikeStore{}); err != nil {
		t.Fatal(err)
	}
	store := &fakeKeyStore{info: KeyInfo{ProjectID: 1, PublicKey: testPublicKey, RateLimitRPS: 1000, RateLimitBurst: 1000}}
	return NewHandlerWithOptions(HandlerOptions{Store: store, Now: clock.Now, Spikes: guard})
}

func TestServeSentryAcceptsEventsUnderTheSpikeLimit(t *testing.T) {
	handler := spikeGuardedHandler(t)

	recorder := httptest.NewRecorder()
	handler.ServeSentry(recorder, sentryRequest("1", testPublicKey, sentryEnvelopeBody()))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 for the first event under a floor of 1: %s", recorder.Code, recorder.Body)
	}
	if got := recorder.Header().Get("X-Sentry-Rate-Limits"); got != "" {
		t.Fatalf("X-Sentry-Rate-Limits = %q on an accepted envelope", got)
	}
}

func TestServeSentryRefusesASpikeAsAnErrorRateLimit(t *testing.T) {
	handler := spikeGuardedHandler(t)
	handler.ServeSentry(httptest.NewRecorder(), sentryRequest("1", testPublicKey, sentryEnvelopeBody()))

	recorder := httptest.NewRecorder()
	handler.ServeSentry(recorder, sentryRequest("1", testPublicKey, sentryEnvelopeBody()))

	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429 for a second event past a floor of 1", recorder.Code)
	}
	if got := recorder.Header().Get("Retry-After"); got != "60" {
		t.Fatalf("Retry-After = %q, want 60", got)
	}
	if got := recorder.Header().Get("X-Sentry-Rate-Limits"); got != "60:error;default:project:spike_protection" {
		t.Fatalf("X-Sentry-Rate-Limits = %q, want error and default limited for 60s", got)
	}
}
