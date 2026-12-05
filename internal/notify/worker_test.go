package notify

import (
	"context"
	"errors"
	"testing"
	"time"
)

type queueCall struct {
	op      string
	id      int64
	next    time.Time
	message string
}

type fakeQueue struct {
	pending []PendingDelivery
	calls   []queueCall
}

func (q *fakeQueue) Claim(context.Context, time.Time, int, time.Duration) ([]PendingDelivery, error) {
	claimed := q.pending
	q.pending = nil
	return claimed, nil
}

func (q *fakeQueue) Complete(_ context.Context, delivery PendingDelivery, _ time.Time) error {
	q.calls = append(q.calls, queueCall{op: "complete", id: delivery.ID})
	return nil
}

func (q *fakeQueue) Reschedule(_ context.Context, delivery PendingDelivery, next time.Time, message string, _ time.Time) error {
	q.calls = append(q.calls, queueCall{op: "reschedule", id: delivery.ID, next: next, message: message})
	return nil
}

func (q *fakeQueue) Abandon(_ context.Context, delivery PendingDelivery, message string, _ time.Time) error {
	q.calls = append(q.calls, queueCall{op: "abandon", id: delivery.ID, message: message})
	return nil
}

func (q *fakeQueue) Discard(_ context.Context, delivery PendingDelivery) error {
	q.calls = append(q.calls, queueCall{op: "discard", id: delivery.ID})
	return nil
}

type fakeTransport struct {
	reply Reply
	err   error
	sent  []Notification
}

func (f *fakeTransport) Send(_ context.Context, _ Destination, n Notification, _ int64) (Reply, error) {
	f.sent = append(f.sent, n)
	return f.reply, f.err
}

var workerNow = time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)

func runOnce(t *testing.T, delivery PendingDelivery, sendErr error) ([]queueCall, []Notification, []DeliveryOutcome) {
	t.Helper()
	queue := &fakeQueue{pending: []PendingDelivery{delivery}}
	transport := &fakeTransport{err: sendErr}
	var outcomes []DeliveryOutcome
	worker := NewWorker(queue, transport, WorkerOptions{
		PublicURL:       "https://faultline.example",
		Now:             func() time.Time { return workerNow },
		ObserveDelivery: func(outcome DeliveryOutcome) { outcomes = append(outcomes, outcome) },
	})

	claimed, err := worker.RunOnce(t.Context())
	if err != nil || claimed != 1 {
		t.Fatalf("RunOnce = %d, %v", claimed, err)
	}
	return queue.calls, transport.sent, outcomes
}

func TestWorkerCompletesADeliveredNotificationWithAnIssueLink(t *testing.T) {
	delivery := PendingDelivery{ID: 5, Attempts: 1, Notification: Notification{ProjectSlug: "shop", IssueID: 7, EventID: "e1", Environment: "production"}}

	calls, sent, outcomes := runOnce(t, delivery, nil)

	if len(calls) != 1 || calls[0].op != "complete" || calls[0].id != 5 {
		t.Fatalf("queue calls = %+v, want one complete of 5", calls)
	}
	if len(outcomes) != 1 || outcomes[0] != DeliverySent {
		t.Fatalf("observed outcomes = %v, want [%s]", outcomes, DeliverySent)
	}
	if sent[0].IssueURL != "https://faultline.example/shop/issues/7?environment=production&event=e1" {
		t.Fatalf("IssueURL = %q", sent[0].IssueURL)
	}
}

func TestWorkerDiscardsAMutedDeliveryUnsent(t *testing.T) {
	issue := Notification{Trigger: TriggerNew, ProjectSlug: "shop", IssueID: 7, Title: "ChunkLoadError: Loading chunk 3 failed"}
	cases := map[string]struct {
		rules []MuteRule
		want  queueCall
		sent  int
	}{
		"a matching rule discards it":  {[]MuteRule{{MuteExceptionType, "^ChunkLoadError$"}}, queueCall{op: "discard", id: 5}, 0},
		"no matching rule delivers it": {[]MuteRule{{MuteExceptionType, "^TypeError$"}}, queueCall{op: "complete", id: 5}, 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			calls, sent, _ := runOnce(t, PendingDelivery{ID: 5, Attempts: 1, Notification: issue, MuteRules: tc.rules}, nil)

			if len(calls) != 1 || calls[0] != tc.want || len(sent) != tc.sent {
				t.Fatalf("queue calls = %+v, sent %d; want [%+v], sent %d", calls, len(sent), tc.want, tc.sent)
			}
		})
	}
}

func TestWorkerFailureHandling(t *testing.T) {
	cases := map[string]struct {
		attempts int
		err      error
		want     queueCall
		outcome  DeliveryOutcome
	}{
		"a transient failure is rescheduled with backoff": {
			1, &SendError{Message: "webhook: HTTP 503"},
			queueCall{op: "reschedule", id: 5, next: workerNow.Add(30 * time.Second), message: "webhook: HTTP 503"},
			DeliveryRetried,
		},
		"the destination's Retry-After wins when longer": {
			1, &SendError{Message: "telegram: HTTP 429", RetryAfter: 5 * time.Minute},
			queueCall{op: "reschedule", id: 5, next: workerNow.Add(5 * time.Minute), message: "telegram: HTTP 429"},
			DeliveryRetried,
		},
		"a permanent rejection is abandoned on the first attempt": {
			1, &SendError{Message: "telegram: HTTP 400: Bad Request: chat not found", Permanent: true},
			queueCall{op: "abandon", id: 5, message: "telegram: HTTP 400: Bad Request: chat not found"},
			DeliveryAbandoned,
		},
		"the last allowed attempt is abandoned even when transient": {
			MaxAttempts, &SendError{Message: "webhook: HTTP 503"},
			queueCall{op: "abandon", id: 5, message: "webhook: HTTP 503"},
			DeliveryAbandoned,
		},
		"a plain error is treated as transient": {
			2, errors.New("boom"),
			queueCall{op: "reschedule", id: 5, next: workerNow.Add(time.Minute), message: "boom"},
			DeliveryRetried,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			calls, _, outcomes := runOnce(t, PendingDelivery{ID: 5, Attempts: tc.attempts}, tc.err)

			if len(calls) != 1 || calls[0] != tc.want {
				t.Fatalf("queue calls = %+v, want [%+v]", calls, tc.want)
			}
			if len(outcomes) != 1 || outcomes[0] != tc.outcome {
				t.Fatalf("observed outcomes = %v, want [%s]", outcomes, tc.outcome)
			}
		})
	}
}

func TestRetryDelay(t *testing.T) {
	cases := []struct {
		attempts   int
		retryAfter time.Duration
		want       time.Duration
	}{
		{1, 0, 30 * time.Second},
		{2, 0, time.Minute},
		{3, 0, 2 * time.Minute},
		{7, 0, 32 * time.Minute},
		{8, 0, time.Hour},
		{50, 0, time.Hour},
		{0, 0, 30 * time.Second},
		{1, 10 * time.Second, 30 * time.Second},
		{1, 3 * time.Hour, 3 * time.Hour},
	}
	for _, tc := range cases {
		if got := RetryDelay(tc.attempts, tc.retryAfter); got != tc.want {
			t.Errorf("RetryDelay(%d, %v) = %v, want %v", tc.attempts, tc.retryAfter, got, tc.want)
		}
	}
}
