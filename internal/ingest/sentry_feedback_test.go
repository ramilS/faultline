package ingest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ramilS/faultline/internal/pipeline"
	"github.com/ramilS/faultline/internal/scrub"
	"github.com/ramilS/faultline/internal/storage"
)

// The fixtures follow the envelope examples of the Sentry developer docs
// (sdk/telemetry/feedbacks and sdk/telemetry/user-reports): a `feedback` item
// sent with its screenshot attachment, and a legacy `user_report` sent in the
// same envelope as the event it reports on.
func feedbackFixture(t *testing.T, name string) SentryEnvelope {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "feedback", name))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	envelope, err := parseSentryEnvelope(data)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return envelope
}

func TestEnvelopeFromSentryItemsMapsAFeedbackItem(t *testing.T) {
	parsed, err := EnvelopeFromSentryItems(feedbackFixture(t, "feedback.envelope"), time.Unix(0, 0))
	if err != nil {
		t.Fatalf("map: %v", err)
	}
	if len(parsed.Events) != 0 || len(parsed.Feedback) != 1 {
		t.Fatalf("events = %d, feedback = %d, want 0 and 1", len(parsed.Events), len(parsed.Feedback))
	}
	got := parsed.Feedback[0]
	if got.FeedbackID != uuid.MustParse("9ec79c33ec9942ab8353589fcb2e04dc") || got.Source != FeedbackSourceFeedback {
		t.Fatalf("id = %s, source = %q", got.FeedbackID, got.Source)
	}
	if got.AssociatedEventID == nil || *got.AssociatedEventID != uuid.MustParse("6f2c1e94a3b04d4f9b6e2a7c0d8e5f13") {
		t.Fatalf("associated event = %v", got.AssociatedEventID)
	}
	assertField(t, "name", got.Name, "Jane Doe")
	assertField(t, "contact_email", got.ContactEmail, "jane.doe@example.com")
	assertField(t, "url", got.URL, "https://shop.example.com/checkout")
	assertField(t, "environment", got.Environment, "staging")
	assertField(t, "release", got.Release, "web@4.2.0")
	if got.Message != "The checkout button does nothing. password=hunter2" {
		t.Fatalf("message = %q", got.Message)
	}
}

func TestEnvelopeFromSentryItemsMapsAUserReportSentWithItsEvent(t *testing.T) {
	parsed, err := EnvelopeFromSentryItems(feedbackFixture(t, "user_report.envelope"), time.Unix(0, 0))
	if err != nil {
		t.Fatalf("map: %v", err)
	}
	if len(parsed.Events) != 1 || len(parsed.Feedback) != 1 {
		t.Fatalf("events = %d, feedback = %d, want 1 and 1", len(parsed.Events), len(parsed.Feedback))
	}
	got := parsed.Feedback[0]
	eventID := uuid.MustParse("6f2c1e94a3b04d4f9b6e2a7c0d8e5f13")
	if got.Source != FeedbackSourceUserReport || got.AssociatedEventID == nil || *got.AssociatedEventID != eventID {
		t.Fatalf("feedback = %+v", got)
	}
	if got.FeedbackID == eventID || got.FeedbackID != uuid.NewSHA1(userReportNamespace, eventID[:]) {
		t.Fatalf("user report id = %s, want one derived from the event id", got.FeedbackID)
	}
	assertField(t, "name", got.Name, "John Me")
	assertField(t, "contact_email", got.ContactEmail, "john@example.com")
	if got.Message != "It broke." || got.Environment != nil || got.URL != nil {
		t.Fatalf("feedback = %+v", got)
	}
}

func TestMapSentryFeedbackCases(t *testing.T) {
	longMessage := strings.Repeat("é", MaxFeedbackMessageRunes+1)
	exactMessage := strings.Repeat("é", MaxFeedbackMessageRunes)
	cases := []struct {
		name    string
		payload string
		header  string
		wantOK  bool
		wantErr bool
		check   func(t *testing.T, got Feedback)
	}{
		{
			name:    "user context fills contact email and name",
			payload: `{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc","user":{"email":"u@example.com","username":"neo"},"contexts":{"feedback":{"message":"hi"}}}`,
			wantOK:  true,
			check: func(t *testing.T, got Feedback) {
				assertField(t, "contact_email", got.ContactEmail, "u@example.com")
				assertField(t, "name", got.Name, "neo")
				assertField(t, "environment", got.Environment, DefaultEnvironment)
				if got.AssociatedEventID != nil {
					t.Fatalf("associated event = %v, want none", got.AssociatedEventID)
				}
			},
		},
		{
			name:    "missing payload id falls back to the envelope header",
			payload: `{"contexts":{"feedback":{"message":"hi","associated_event_id":"not-an-id"}}}`,
			header:  "9ec79c33ec9942ab8353589fcb2e04dc",
			wantOK:  true,
			check: func(t *testing.T, got Feedback) {
				if got.FeedbackID != uuid.MustParse("9ec79c33ec9942ab8353589fcb2e04dc") || got.AssociatedEventID != nil {
					t.Fatalf("feedback = %+v", got)
				}
			},
		},
		{
			name:    "message at the code point limit is kept",
			payload: `{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc","contexts":{"feedback":{"message":"` + exactMessage + `"}}}`,
			wantOK:  true,
		},
		{
			name:    "over-long optional field is dropped, not the feedback",
			payload: `{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc","contexts":{"feedback":{"message":"hi","url":"` + strings.Repeat("a", MaxFeedbackFieldBytes+1) + `"}}}`,
			wantOK:  true,
			check: func(t *testing.T, got Feedback) {
				if got.URL != nil {
					t.Fatalf("url kept: %d bytes", len(*got.URL))
				}
			},
		},
		{name: "blank message is dropped", payload: `{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc","contexts":{"feedback":{"message":"  "}}}`},
		{name: "no feedback context is dropped", payload: `{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc"}`},
		{name: "message over the limit is rejected", payload: `{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc","contexts":{"feedback":{"message":"` + longMessage + `"}}}`, wantErr: true},
		{name: "missing id is rejected", payload: `{"contexts":{"feedback":{"message":"hi"}}}`, wantErr: true},
		{name: "malformed JSON is rejected", payload: `{"contexts":`, wantErr: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, ok, err := mapSentryFeedback([]byte(testCase.payload), testCase.header)
			if testCase.wantErr {
				if !errors.Is(err, ErrInvalidEnvelope) {
					t.Fatalf("err = %v, want ErrInvalidEnvelope", err)
				}
				return
			}
			if err != nil || ok != testCase.wantOK {
				t.Fatalf("ok = %v, err = %v, want ok = %v", ok, err, testCase.wantOK)
			}
			if testCase.check != nil {
				testCase.check(t, got)
			}
		})
	}
}

func TestMapSentryUserReportPrefersTheEnvelopeHeaderEventID(t *testing.T) {
	header := uuid.MustParse("9ec79c33ec9942ab8353589fcb2e04dc")
	got, ok, err := mapSentryUserReport([]byte(`{"event_id":"6f2c1e94a3b04d4f9b6e2a7c0d8e5f13","comments":"x"}`), "9ec79c33ec9942ab8353589fcb2e04dc")
	if err != nil || !ok || *got.AssociatedEventID != header {
		t.Fatalf("feedback = %+v, ok = %v, err = %v", got, ok, err)
	}
	if _, ok, err := mapSentryUserReport([]byte(`{"event_id":"6f2c1e94a3b04d4f9b6e2a7c0d8e5f13","comments":""}`), ""); ok || err != nil {
		t.Fatalf("empty comments: ok = %v, err = %v, want dropped", ok, err)
	}
	if _, _, err := mapSentryUserReport([]byte(`{"comments":"x"}`), ""); !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatalf("no event id: err = %v, want ErrInvalidEnvelope", err)
	}
}

type dispatchedFeedback struct {
	hint string
	row  storage.FeedbackRow
}

func dispatchFeedbackFixture(t *testing.T, name string, settings ProjectSettings, dedup *Deduplicator) ([]string, []dispatchedFeedback) {
	t.Helper()
	parsed, err := EnvelopeFromSentryItems(feedbackFixture(t, name), time.Unix(0, 0))
	if err != nil {
		t.Fatalf("map: %v", err)
	}
	var eventHints []string
	var feedback []dispatchedFeedback
	DispatchEnvelope(t.Context(), parsed, 5, time.Unix(100, 0).UTC(), dedup, nil, fixedSettings(settings), nil, nil,
		func(hint string, _ int64, _ pipeline.Item) { eventHints = append(eventHints, hint) },
		func(int64, []storage.SpanRow) {},
		func(hint string, projectID int64, rows []storage.FeedbackRow) {
			if projectID != 5 || len(rows) != 1 {
				t.Errorf("dispatch project %d with %d rows", projectID, len(rows))
			}
			for _, row := range rows {
				feedback = append(feedback, dispatchedFeedback{hint: hint, row: row})
			}
		},
		func(err error) { t.Errorf("reported %v", err) })
	return eventHints, feedback
}

func TestDispatchEnvelopeSendsAUserReportToItsEventsShard(t *testing.T) {
	eventHints, feedback := dispatchFeedbackFixture(t, "user_report.envelope", ProjectSettings{Scrub: scrub.DefaultConfig()}, NewDeduplicator())
	if len(eventHints) != 1 || len(feedback) != 1 {
		t.Fatalf("events = %v, feedback = %v", eventHints, feedback)
	}
	if feedback[0].hint != eventHints[0] {
		t.Fatalf("feedback hint = %q, want the event's %q", feedback[0].hint, eventHints[0])
	}
	if !feedback[0].row.ReceivedAt.Equal(time.Unix(100, 0)) || feedback[0].row.Source != FeedbackSourceUserReport {
		t.Fatalf("row = %+v", feedback[0].row)
	}
}

func TestDispatchEnvelopeScrubsAndDeduplicatesFeedback(t *testing.T) {
	settings := ProjectSettings{Scrub: scrub.Config{Enabled: true, ExtraFields: []string{"contact_email"}}}
	dedup := NewDeduplicator()

	_, feedback := dispatchFeedbackFixture(t, "feedback.envelope", settings, dedup)
	if len(feedback) != 1 {
		t.Fatalf("feedback = %v", feedback)
	}
	row := feedback[0].row
	if feedback[0].hint != row.FeedbackID.String() {
		t.Fatalf("hint = %q, want the feedback id when its event is not in the envelope", feedback[0].hint)
	}
	if row.Message != "The checkout button does nothing. password=[Filtered]" {
		t.Fatalf("message = %q", row.Message)
	}
	assertField(t, "contact_email", row.ContactEmail, scrub.Filtered)
	assertField(t, "name", row.Name, "Jane Doe")

	if _, again := dispatchFeedbackFixture(t, "feedback.envelope", settings, dedup); len(again) != 0 {
		t.Fatalf("retried envelope dispatched %d feedback, want 0", len(again))
	}
}

func assertField(t *testing.T, name string, got *string, want string) {
	t.Helper()
	if got == nil || *got != want {
		t.Fatalf("%s = %v, want %q", name, got, want)
	}
}
