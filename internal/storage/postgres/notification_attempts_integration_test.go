//go:build integration

package postgres_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/notify"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

func TestTheDeliveryLogKeepsTheNewestAttemptsOfEachChannel(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	busy := createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "busy", Enabled: true, NotifyNew: true})
	quiet := createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "quiet", Enabled: true, NotifyNew: true})
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	if err := channels.RecordAttempt(ctx, notify.Attempt{ChannelID: quiet.ID, Trigger: notify.TriggerTest, Number: 1, At: at, Outcome: notify.AttemptSent}); err != nil {
		t.Fatal(err)
	}
	for number := 1; number <= notify.AttemptsKeptPerChannel+5; number++ {
		err := channels.RecordAttempt(ctx, notify.Attempt{ChannelID: busy.ID, Trigger: notify.TriggerNew, Number: number, At: at, StatusCode: 503, Outcome: notify.AttemptRetried})
		if err != nil {
			t.Fatalf("RecordAttempt %d: %v", number, err)
		}
	}

	var stored int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notification_delivery_attempts WHERE channel_id = $1`, busy.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != notify.AttemptsKeptPerChannel {
		t.Fatalf("stored %d attempts of the channel, want %d", stored, notify.AttemptsKeptPerChannel)
	}
	attempts, err := channels.Attempts(ctx, projectID, busy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts) != notify.AttemptsKeptPerChannel || attempts[0].Number != notify.AttemptsKeptPerChannel+5 || attempts[len(attempts)-1].Number != 6 {
		t.Fatalf("kept %d attempts, newest %d, oldest %d; want %d from 106 down to 6",
			len(attempts), attempts[0].Number, attempts[len(attempts)-1].Number, notify.AttemptsKeptPerChannel)
	}
	if others, err := channels.Attempts(ctx, projectID, quiet.ID); err != nil || len(others) != 1 {
		t.Fatalf("another channel's log = %+v, %v; want its one attempt untouched", others, err)
	}
	if _, err := channels.Attempts(ctx, projectID+1000, busy.ID); !errors.Is(err, notify.ErrChannelNotFound) {
		t.Fatalf("Attempts from another project = %v, want ErrChannelNotFound", err)
	}
}

// A receiver that echoes the request back cannot put the channel's header
// value into the log the dashboard shows.
func TestAFailingWebhookIsLoggedWithItsReplyAndNoSecret(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("overloaded; you sent " + request.Header.Get("Authorization")))
	}))
	t.Cleanup(server.Close)
	token := "Bearer header-secret"
	channel := createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "hook", Kind: notify.KindWebhook, Target: server.URL, Enabled: true, NotifyNew: true,
		Headers: []notify.HeaderInput{{Name: "Authorization", Value: &token}}})
	worker := notify.NewWorker(storagepostgres.NewNotificationQueue(pool), loopbackSender(), notify.WorkerOptions{Log: channels})
	persistEvent(t, ctx, storagepostgres.NewEventSink(pool), projectID, hex64("attempt-log"), "error", "production", time.Now())

	if _, err := worker.RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	attempts, err := channels.Attempts(ctx, projectID, channel.ID)
	if err != nil || len(attempts) != 1 {
		t.Fatalf("Attempts = %+v, %v; want one", attempts, err)
	}
	got := attempts[0]
	if got.StatusCode != http.StatusServiceUnavailable || got.Outcome != notify.AttemptRetried || got.Error != "webhook: HTTP 503" ||
		got.Trigger != notify.TriggerNew || got.Number != 1 || got.IssueID == 0 || got.ProjectSlug == "" {
		t.Fatalf("logged %+v", got)
	}
	if got.ResponseBody != "overloaded; you sent [redacted]" || strings.Contains(got.ResponseBody, "header-secret") {
		t.Fatalf("logged body %q", got.ResponseBody)
	}
}
