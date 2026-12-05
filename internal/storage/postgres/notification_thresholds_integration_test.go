//go:build integration

package postgres_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/notify"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

type thresholdDelivery struct {
	channelID   int64
	issueID     int64
	environment string
	eventID     string
	count       int
	window      int
}

func thresholdDeliveries(t *testing.T, ctx context.Context, pool *pgxpool.Pool) []thresholdDelivery {
	t.Helper()
	rows, err := pool.Query(ctx, `
		SELECT channel_id, issue_id, environment, COALESCE(event_id::text, ''), threshold_count, threshold_window_minutes
		FROM notification_deliveries WHERE trigger = 'threshold' ORDER BY id
	`)
	if err != nil {
		t.Fatalf("query threshold deliveries: %v", err)
	}
	defer rows.Close()
	var deliveries []thresholdDelivery
	for rows.Next() {
		var delivery thresholdDelivery
		if err := rows.Scan(&delivery.channelID, &delivery.issueID, &delivery.environment, &delivery.eventID, &delivery.count, &delivery.window); err != nil {
			t.Fatalf("scan threshold delivery: %v", err)
		}
		deliveries = append(deliveries, delivery)
	}
	return deliveries
}

func thresholdChannel(t *testing.T, ctx context.Context, channels notify.ChannelRepository, projectID int64, name string, count, window int, environments ...string) notify.Channel {
	t.Helper()
	if environments == nil {
		environments = []string{}
	}
	return createChannel(t, ctx, channels, projectID, notify.ChannelInput{
		Name: name, Enabled: true, Threshold: &notify.Threshold{Count: count, WindowMinutes: window}, Environments: environments,
	})
}

func TestThresholdAlertFiresWhenTheWindowFillsAndThenCoolsDown(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	sink := storagepostgres.NewEventSink(pool)
	channel := thresholdChannel(t, ctx, channels, projectID, "burst", 3, 10)
	fingerprint := hex64("threshold-burst")
	base := time.Date(2026, 10, 15, 9, 0, 0, 0, time.UTC)
	at := func(minutes int) time.Time { return base.Add(time.Duration(minutes) * time.Minute) }

	persistEvent(t, ctx, sink, projectID, fingerprint, "error", "production", at(0))
	persistEvent(t, ctx, sink, projectID, fingerprint, "error", "production", at(1))
	if got := thresholdDeliveries(t, ctx, pool); len(got) != 0 {
		t.Fatalf("two events of three queued %+v", got)
	}

	crossing := persistEvent(t, ctx, sink, projectID, fingerprint, "error", "production", at(2))
	issueID := issueIDFor(t, ctx, pool, projectID, fingerprint)
	want := thresholdDelivery{channelID: channel.ID, issueID: issueID, environment: "production", eventID: crossing, count: 3, window: 10}
	if got := thresholdDeliveries(t, ctx, pool); len(got) != 1 || got[0] != want {
		t.Fatalf("after the third event deliveries = %+v, want [%+v]", got, want)
	}

	persistEvent(t, ctx, sink, projectID, fingerprint, "error", "production", at(3))
	persistEvent(t, ctx, sink, projectID, fingerprint, "error", "production", at(11))
	if got := thresholdDeliveries(t, ctx, pool); len(got) != 1 {
		t.Fatalf("the cooldown let more alerts through: %+v", got)
	}

	persistEvent(t, ctx, sink, projectID, fingerprint, "error", "production", at(12))
	persistEvent(t, ctx, sink, projectID, fingerprint, "error", "production", at(13))
	if got := thresholdDeliveries(t, ctx, pool); len(got) != 2 {
		t.Fatalf("a full window after the cooldown ended queued %d alerts, want 2", len(got))
	}
}

func TestThresholdAlertCountsOnlyTheChannelsEnvironments(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	sink := storagepostgres.NewEventSink(pool)
	production := thresholdChannel(t, ctx, channels, projectID, "production", 2, 10, "production")
	everywhere := thresholdChannel(t, ctx, channels, projectID, "everywhere", 2, 10)
	fingerprint := hex64("threshold-environments")
	base := time.Date(2026, 10, 15, 9, 0, 0, 0, time.UTC)

	persistEvent(t, ctx, sink, projectID, fingerprint, "error", "staging", base)
	persistEvent(t, ctx, sink, projectID, fingerprint, "error", "staging", base.Add(time.Minute))
	got := thresholdDeliveries(t, ctx, pool)
	if len(got) != 1 || got[0].channelID != everywhere.ID || got[0].environment != "staging" {
		t.Fatalf("after two staging events deliveries = %+v, want one for the unfiltered channel", got)
	}

	persistEvent(t, ctx, sink, projectID, fingerprint, "error", "production", base.Add(2*time.Minute))
	if got := thresholdDeliveries(t, ctx, pool); len(got) != 1 {
		t.Fatalf("one production event crossed a production threshold of two: %+v", got)
	}

	persistEvent(t, ctx, sink, projectID, fingerprint, "error", "production", base.Add(3*time.Minute))
	got = thresholdDeliveries(t, ctx, pool)
	if len(got) != 2 || got[1].channelID != production.ID || got[1].environment != "production" {
		t.Fatalf("after two production events deliveries = %+v, want a second one for the production channel", got)
	}
}

func TestThresholdAlertSkipsAnIgnoredIssue(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	sink := storagepostgres.NewEventSink(pool)
	thresholdChannel(t, ctx, channels, projectID, "burst", 2, 10)
	fingerprint := hex64("threshold-ignored")
	base := time.Date(2026, 10, 15, 9, 0, 0, 0, time.UTC)

	persistEvent(t, ctx, sink, projectID, fingerprint, "error", "production", base)
	setIssueStatus(t, ctx, pool, issueIDFor(t, ctx, pool, projectID, fingerprint), "ignored")
	persistEvent(t, ctx, sink, projectID, fingerprint, "error", "production", base.Add(time.Minute))

	if got := thresholdDeliveries(t, ctx, pool); len(got) != 0 {
		t.Fatalf("an ignored issue fired a threshold alert: %+v", got)
	}
}

func TestThresholdAlertReachesAWebhookEndToEnd(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	receiver := &webhookReceiver{status: http.StatusNoContent}
	server := httptest.NewServer(receiver)
	t.Cleanup(server.Close)
	createChannel(t, ctx, channels, projectID, notify.ChannelInput{
		Name: "hook", Kind: notify.KindWebhook, Target: server.URL, Enabled: true, Threshold: &notify.Threshold{Count: 2, WindowMinutes: 5},
	})
	sink := storagepostgres.NewEventSink(pool)
	worker := notify.NewWorker(storagepostgres.NewNotificationQueue(pool), loopbackSender(), notify.WorkerOptions{})
	fingerprint := hex64("threshold-e2e")
	now := time.Now()

	persistEvent(t, ctx, sink, projectID, fingerprint, "error", "production", now.Add(-time.Minute))
	persistEvent(t, ctx, sink, projectID, fingerprint, "error", "production", now)
	if _, err := worker.RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	if len(receiver.requests) != 1 {
		t.Fatalf("webhook received %d requests, want 1", len(receiver.requests))
	}
	threshold, _ := receiver.requests[0]["threshold"].(map[string]any)
	if receiver.requests[0]["event"] != "issue.threshold" || receiver.headers[0].Get("X-Faultline-Event") != "issue.threshold" ||
		threshold["count"] != float64(2) || threshold["window_minutes"] != float64(5) {
		t.Fatalf("payload = %v, headers = %v", receiver.requests[0], receiver.headers[0])
	}
}
