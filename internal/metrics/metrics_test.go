package metrics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/ingest"
	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/spill"
	"github.com/ramilS/faultline/internal/tracker"
)

const testToken = "0123456789abcdef"

func scrape(t *testing.T, handler http.Handler, method, path, authorization string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, http.NoBody)
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestHandlerGate(t *testing.T) {
	cases := map[string]struct {
		token         string
		method        string
		path          string
		authorization string
		want          int
	}{
		"no token configured serves anyone":       {"", http.MethodGet, "/metrics", "", http.StatusOK},
		"the configured bearer token is served":   {testToken, http.MethodGet, "/metrics", "Bearer " + testToken, http.StatusOK},
		"a missing token is refused":              {testToken, http.MethodGet, "/metrics", "", http.StatusUnauthorized},
		"a wrong token is refused":                {testToken, http.MethodGet, "/metrics", "Bearer fedcba9876543210", http.StatusUnauthorized},
		"the token without the scheme is refused": {testToken, http.MethodGet, "/metrics", testToken, http.StatusUnauthorized},
		"another path is not served":              {"", http.MethodGet, "/", "", http.StatusNotFound},
		"a write method is not served":            {"", http.MethodPost, "/metrics", "", http.StatusMethodNotAllowed},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			handler := New().Handler(HandlerOptions{Token: testCase.token})

			response := scrape(t, handler, testCase.method, testCase.path, testCase.authorization)

			if response.Code != testCase.want {
				t.Fatalf("status = %d, want %d: %s", response.Code, testCase.want, response.Body.String())
			}
			if testCase.want == http.StatusOK && !strings.Contains(response.Body.String(), "faultline_ingest_envelopes_accepted_total") {
				t.Fatalf("body has no Faultline metrics:\n%s", response.Body.String())
			}
			if testCase.want == http.StatusUnauthorized && response.Header().Get("WWW-Authenticate") == "" {
				t.Fatal("401 without a WWW-Authenticate challenge")
			}
		})
	}
}

func scrapeBody(t *testing.T, registry *Registry) string {
	t.Helper()
	return scrape(t, registry.Handler(HandlerOptions{}), http.MethodGet, "/metrics", "").Body.String()
}

func requireLines(t *testing.T, body string, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if !strings.Contains(body, "\n"+line+"\n") {
			t.Fatalf("scrape lacks %q:\n%s", line, body)
		}
	}
}

func TestEnvelopeServedCountsAcceptedEnvelopesByItemType(t *testing.T) {
	registry := New()

	registry.EnvelopeServed(ingest.EnvelopeOutcome{
		Items: []ingest.SentryItem{
			{Type: "event"}, {Type: "event"}, {Type: "transaction"}, {Type: "session"}, {Type: "made_up_type"},
		},
		Events:  2,
		Elapsed: 3 * time.Millisecond,
	})

	body := scrapeBody(t, registry)
	requireLines(t, body,
		"faultline_ingest_envelopes_accepted_total 1",
		"faultline_ingest_events_accepted_total 2",
		`faultline_ingest_envelope_items_total{outcome="stored",type="event"} 2`,
		`faultline_ingest_envelope_items_total{outcome="stored",type="transaction"} 1`,
		`faultline_ingest_envelope_items_total{outcome="dropped",type="session"} 1`,
		`faultline_ingest_envelope_items_total{outcome="dropped",type="other"} 1`,
		`faultline_ingest_request_duration_seconds_count{outcome="accepted"} 1`,
		`faultline_ingest_request_duration_seconds_bucket{outcome="accepted",le="0.005"} 1`,
	)
	if strings.Contains(body, "made_up_type") {
		t.Fatal("a client-supplied item type minted its own label")
	}
	if strings.Contains(body, `outcome="rejected"`) {
		t.Fatal("an accepted envelope was timed as rejected")
	}
}

func TestEnvelopeServedCountsRejectionsByReason(t *testing.T) {
	registry := New()

	registry.EnvelopeServed(ingest.EnvelopeOutcome{Rejection: ingest.RejectionRateLimit})
	registry.EnvelopeServed(ingest.EnvelopeOutcome{Rejection: ingest.RejectionRateLimit})
	registry.EnvelopeServed(ingest.EnvelopeOutcome{Rejection: ingest.RejectionAuth})

	requireLines(t, scrapeBody(t, registry),
		`faultline_ingest_envelopes_rejected_total{reason="rate_limit"} 2`,
		`faultline_ingest_envelopes_rejected_total{reason="auth"} 1`,
		`faultline_ingest_envelopes_rejected_total{reason="size"} 0`,
		"faultline_ingest_envelopes_accepted_total 0",
		`faultline_ingest_request_duration_seconds_count{outcome="rejected"} 3`,
	)
}

func TestDeliveryObservedCountsByOutcome(t *testing.T) {
	registry := New()

	registry.DeliveryObserved(notify.DeliveryRetried)
	registry.DeliveryObserved(notify.DeliveryRetried)
	registry.DeliveryObserved(notify.DeliverySent)

	requireLines(t, scrapeBody(t, registry),
		`faultline_notification_deliveries_total{outcome="sent"} 1`,
		`faultline_notification_deliveries_total{outcome="retried"} 2`,
		`faultline_notification_deliveries_total{outcome="abandoned"} 0`,
		`faultline_notification_deliveries_total{outcome="muted"} 0`,
	)
}

func TestTaskCreatedCountsByTrackerAndOutcome(t *testing.T) {
	registry := New()

	registry.TaskCreated(tracker.KindJira, tracker.OutcomeLinked, 2*time.Second)
	registry.TaskCreated(tracker.KindJira, tracker.OutcomeFailed, 3*time.Second)
	registry.TaskCreated(tracker.KindJira, tracker.OutcomeConflict, time.Second)

	requireLines(t, scrapeBody(t, registry),
		`faultline_tracker_create_total{kind="jira",outcome="linked"} 1`,
		`faultline_tracker_create_total{kind="jira",outcome="failed"} 1`,
		`faultline_tracker_create_total{kind="jira",outcome="conflict"} 1`,
		`faultline_tracker_create_total{kind="youtrack",outcome="failed"} 0`,
		`faultline_tracker_create_duration_seconds_sum{kind="jira"} 5`,
		`faultline_tracker_create_duration_seconds_count{kind="jira"} 2`,
	)
}

func TestCollectorsPublishBacklogs(t *testing.T) {
	registry := New()
	registry.Register(
		SpillCollector(func() spill.Stats { return spill.Stats{SealedSegments: 3, Bytes: 4096, MaxBytes: 8192} }),
		NotificationBacklogCollector(func(context.Context) (int64, error) { return 7, nil }),
	)

	requireLines(t, scrapeBody(t, registry),
		"faultline_spill_sealed_segments 3",
		"faultline_spill_bytes 4096",
		"faultline_spill_max_bytes 8192",
		"faultline_notification_deliveries_pending 7",
	)
}

func TestABacklogQueryFailureKeepsTheRestOfTheScrape(t *testing.T) {
	registry := New()
	registry.Register(NotificationBacklogCollector(func(context.Context) (int64, error) {
		return 0, errors.New("database down")
	}))
	var reported []error

	response := scrape(t, registry.Handler(HandlerOptions{ReportError: func(err error) { reported = append(reported, err) }}), http.MethodGet, "/metrics", "")

	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "faultline_ingest_envelopes_accepted_total") {
		t.Fatalf("status = %d, want the other metrics served:\n%s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "faultline_notification_deliveries_pending ") {
		t.Fatal("a failed backlog query published a value")
	}
	if len(reported) != 1 || !strings.Contains(reported[0].Error(), "database down") {
		t.Fatalf("reported = %v, want the query failure once", reported)
	}
}
