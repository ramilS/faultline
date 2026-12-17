package notify

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ramilS/faultline/internal/outbound"
)

func TestRedactReplyBlanksEverySecretOfTheDestination(t *testing.T) {
	destination := Destination{
		Kind:    KindWebhook,
		Target:  "https://hooks.example/services/T000/B000?token=url-token",
		Secret:  "signing-key",
		Headers: []Header{{Name: "Authorization", Value: "Bearer header-secret"}, {Name: "X-Short", Value: "ab"}},
		Proxy:   "socks5://bot:proxy-password@proxy.example:1080",
	}
	echo := "got https://hooks.example/services/T000/B000?token=url-token with token=url-token, " +
		"signing-key, Bearer header-secret, proxy-password and ab"

	got := redactReply([]byte(echo), destination)

	for _, secret := range []string{"url-token", "signing-key", "header-secret", "proxy-password", "/services/T000/B000"} {
		if strings.Contains(got, secret) {
			t.Errorf("redacted reply %q still shows %q", got, secret)
		}
	}
	if !strings.HasSuffix(got, " and ab") {
		t.Errorf("redacted reply %q blanked a value shorter than %d bytes", got, outbound.MinRedactedLength)
	}
}

func TestRedactReplyTruncatesOnARuneBoundary(t *testing.T) {
	body := strings.Repeat("я", MaxAttemptBodyBytes)

	got := redactReply([]byte(body), Destination{})

	if len(got) > MaxAttemptBodyBytes || !utf8.ValidString(got) || len(got) < MaxAttemptBodyBytes-1 {
		t.Fatalf("truncated reply is %d bytes, valid UTF-8 %v", len(got), utf8.ValidString(got))
	}
}

type recordedAttempts struct {
	attempts []Attempt
}

func (r *recordedAttempts) RecordAttempt(_ context.Context, attempt Attempt) error {
	r.attempts = append(r.attempts, attempt)
	return nil
}

func TestWorkerLogsEveryAttemptWithItsOutcome(t *testing.T) {
	cases := map[string]struct {
		attempts int
		reply    Reply
		err      error
		want     Attempt
	}{
		"delivered": {1, Reply{Status: 204}, nil, Attempt{StatusCode: 204, Outcome: AttemptSent}},
		"retried": {2, Reply{Status: 503, Body: []byte("busy")}, &SendError{Message: "webhook: HTTP 503"},
			Attempt{StatusCode: 503, ResponseBody: "busy", Error: "webhook: HTTP 503", Outcome: AttemptRetried}},
		"abandoned": {1, Reply{}, &SendError{Message: "webhook: destination address is not allowed: 10.0.0.1", Permanent: true},
			Attempt{Error: "webhook: destination address is not allowed: 10.0.0.1", Outcome: AttemptAbandoned}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			queue := &fakeQueue{pending: []PendingDelivery{{ID: 5, ChannelID: 3, Attempts: tc.attempts, Destination: Destination{Kind: KindWebhook, Secret: "signing-key"},
				Notification: Notification{Trigger: TriggerNew, IssueID: 7}}}}
			log := &recordedAttempts{}
			worker := NewWorker(queue, &fakeTransport{reply: tc.reply, err: tc.err}, WorkerOptions{Now: func() time.Time { return workerNow }, Log: log})

			if _, err := worker.RunOnce(t.Context()); err != nil {
				t.Fatalf("RunOnce: %v", err)
			}

			want := tc.want
			want.ChannelID, want.IssueID, want.Trigger, want.Number, want.At = 3, 7, TriggerNew, tc.attempts, workerNow
			if len(log.attempts) != 1 || log.attempts[0] != want {
				t.Fatalf("logged %+v, want [%+v]", log.attempts, want)
			}
		})
	}
}

func TestSendTestLogsItsOutcome(t *testing.T) {
	cases := map[string]struct {
		reply   Reply
		err     error
		outcome AttemptOutcome
	}{
		"delivered": {Reply{Status: 200, Body: []byte(`{"ok":true}`)}, nil, AttemptSent},
		"refused":   {Reply{Status: 400, Body: []byte(`{"ok":false}`)}, &SendError{Message: "telegram: HTTP 400", Permanent: true}, AttemptTestFailed},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			repository := newMemoryChannels(Channel{ID: 3, Kind: KindWebhook, Target: "https://hooks.example/x"})
			service := NewService(repository, &recordingTransport{reply: tc.reply, err: tc.err}, ServiceOptions{})

			err := service.SendTest(t.Context(), 1, 3, ProjectRef{Slug: "shop", Name: "Shop"})

			if !errors.Is(err, tc.err) {
				t.Fatalf("SendTest = %v, want %v", err, tc.err)
			}
			if len(repository.attempts) != 1 {
				t.Fatalf("logged %+v, want one attempt", repository.attempts)
			}
			got := repository.attempts[0]
			if got.ChannelID != 3 || got.Trigger != TriggerTest || got.Outcome != tc.outcome || got.StatusCode != tc.reply.Status || got.ResponseBody != string(tc.reply.Body) {
				t.Fatalf("logged %+v", got)
			}
		})
	}
}

func TestARefusalThatEchoesTheRequestKeepsTheCredentialsOut(t *testing.T) {
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("denied " + r.URL.Path))
	}))
	t.Cleanup(receiver.Close)
	sender := NewSender(SenderOptions{Client: receiver.Client()})

	_, err := sender.Send(t.Context(), Destination{Kind: KindSlack, Target: receiver.URL + "/services/T0/s3cret"}, Notification{Trigger: TriggerTest}, 0)

	if err == nil || strings.Contains(err.Error(), "s3cret") || !strings.Contains(err.Error(), "slack: HTTP 403: denied [redacted]") {
		t.Fatalf("error = %v, want the path redacted", err)
	}
}

func TestAReplyThatQuotesOnePartOfAChatURLIsBlanked(t *testing.T) {
	destination := Destination{Kind: KindGoogleChat, Target: "https://chat.example/v1/spaces/AAQA7xyz9/messages/team%2Fs3cretpath?key=AIzaSyKey1234&token=tok-3n-abcdef&sig=onlyLettersInThisOne%3D"}
	for _, part := range []string{"AAQA7xyz9", "team/s3cretpath", "team%2Fs3cretpath", "/v1/spaces/AAQA7xyz9/messages/team%2Fs3cretpath", "AIzaSyKey1234", "tok-3n-abcdef", "onlyLettersInThisOne%3D", "onlyLettersInThisOne="} {
		if got := redactReply([]byte("unknown "+part+"!"), destination); got != "unknown [redacted]!" {
			t.Errorf("reply quoting %s = %q", part, got)
		}
	}
	if got := redactReply([]byte("no messages in spaces"), destination); got != "no messages in spaces" {
		t.Errorf("a word of the path was blanked: %q", got)
	}
	webhook := Destination{Kind: KindWebhook, Target: "https://hooks.example/orders2026"}
	if got := redactReply([]byte("orders2026 failed"), webhook); got != "orders2026 failed" {
		t.Errorf("a webhook's path was blanked: %q", got)
	}
}

func TestALongerTokenIsBlankedWholeWhenAnotherIsItsStart(t *testing.T) {
	destination := Destination{Kind: KindSlack, Target: "https://hooks.example/abcd1234/abcd1234efgh"}

	if got := redactReply([]byte("bad abcd1234efgh"), destination); got != "bad [redacted]" {
		t.Fatalf("reply = %q, want the whole token blanked", got)
	}
}

func TestAttemptsBlankTheSecretsOfErrorsLoggedEarlier(t *testing.T) {
	repository := newMemoryChannels(Channel{ID: 3, Kind: KindSlack, Target: "https://hooks.slack.com/services/T000/B000/s3cretXYZ9"})
	repository.attempts = []Attempt{{ChannelID: 3, Error: "slack: HTTP 403: denied /services/T000/B000/s3cretXYZ9"}}

	attempts, err := NewService(repository, nil, ServiceOptions{}).Attempts(t.Context(), 1, 3)

	if err != nil || len(attempts) != 1 || attempts[0].Error != "slack: HTTP 403: denied [redacted]" {
		t.Fatalf("Attempts = %+v, %v; want the path blanked", attempts, err)
	}
}
