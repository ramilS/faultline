package ingest

import (
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/spill"
)

type recordingObserver struct {
	outcomes []EnvelopeOutcome
}

func (o *recordingObserver) EnvelopeServed(outcome EnvelopeOutcome) {
	o.outcomes = append(o.outcomes, outcome)
}

func itemTypes(items []SentryItem) []string {
	types := make([]string, len(items))
	for index, item := range items {
		types[index] = item.Type
	}
	return types
}

func TestServeSentryReportsEveryOutcomeToTheObserver(t *testing.T) {
	twoEvents := "{}\n{\"type\":\"event\"}\n" + testEventPayload + "\n{\"type\":\"event\"}\n" +
		`{"event_id":"0ec79c33ec9942ab8353589fcb2e04dc","level":"error","message":"boom"}` + "\n"
	cases := map[string]struct {
		projectID string
		key       string
		body      string
		storeErr  error
		burst     int
		spiller   Spiller
		want      Rejection
		wantTypes []string
		wantEvent int
	}{
		"an accepted event": {
			body: sentryEnvelopeBody(), want: RejectionNone, wantTypes: []string{"event"}, wantEvent: 1,
		},
		"an accepted envelope of dropped types": {
			body: "{}\n{\"type\":\"session\"}\n{\"sid\":\"abc\"}\n{\"type\":\"client_report\"}\n{}\n",
			want: RejectionNone, wantTypes: []string{"session", "client_report"},
		},
		"a missing key":               {key: "-", body: sentryEnvelopeBody(), want: RejectionAuth},
		"a key of another project":    {projectID: "2", body: sentryEnvelopeBody(), want: RejectionAuth},
		"an unknown key":              {body: sentryEnvelopeBody(), storeErr: ErrKeyNotFound, want: RejectionAuth},
		"a key store failure":         {body: sentryEnvelopeBody(), storeErr: errors.New("db down"), want: RejectionInternal},
		"an oversize envelope":        {body: "{}\n{\"type\":\"event\"}\n" + strings.Repeat("x", MaxCompressedBytes+1) + "\n", want: RejectionSize},
		"a malformed envelope":        {body: "not an envelope\n", want: RejectionParse},
		"an envelope over the budget": {body: twoEvents, burst: 1, want: RejectionRateLimit},
		"a full spill log":            {body: sentryEnvelopeBody(), spiller: &spySpiller{err: spill.ErrSpillFull}, want: RejectionSpillFull},
		"an unwritable spill log":     {body: sentryEnvelopeBody(), spiller: &spySpiller{err: errors.New("disk")}, want: RejectionInternal},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			burst := testCase.burst
			if burst == 0 {
				burst = 1000
			}
			observer := &recordingObserver{}
			handler := NewHandlerWithOptions(HandlerOptions{
				Store:    &fakeKeyStore{info: KeyInfo{ProjectID: 1, PublicKey: testPublicKey, RateLimitRPS: 1000, RateLimitBurst: burst}, err: testCase.storeErr},
				Now:      (&testClock{now: cacheBase}).Now,
				Spiller:  testCase.spiller,
				Durable:  testCase.spiller != nil,
				Observer: observer,
			})
			projectID := testCase.projectID
			if projectID == "" {
				projectID = "1"
			}
			key := testCase.key
			switch key {
			case "":
				key = testPublicKey
			case "-":
				key = ""
			}

			handler.ServeSentry(httptest.NewRecorder(), sentryRequest(projectID, key, testCase.body))

			if len(observer.outcomes) != 1 {
				t.Fatalf("observed %d outcomes, want 1", len(observer.outcomes))
			}
			got := observer.outcomes[0]
			if got.Rejection != testCase.want || got.Events != testCase.wantEvent || !slices.Equal(itemTypes(got.Items), testCase.wantTypes) {
				t.Fatalf("outcome = {Rejection:%q Events:%d Items:%v}, want {%q %d %v}",
					got.Rejection, got.Events, itemTypes(got.Items), testCase.want, testCase.wantEvent, testCase.wantTypes)
			}
		})
	}
}
