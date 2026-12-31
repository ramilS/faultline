//go:build integration

package postgres_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/storage"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

type eventDelivery struct {
	channelID   int64
	trigger     string
	environment string
	eventID     string
	release     string
}

func eventDeliveries(t *testing.T, ctx context.Context, pool *pgxpool.Pool) []eventDelivery {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT channel_id, trigger, environment, COALESCE(event_id::text, ''), COALESCE(release, '') FROM notification_deliveries ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []eventDelivery
	for rows.Next() {
		var delivery eventDelivery
		if err := rows.Scan(&delivery.channelID, &delivery.trigger, &delivery.environment, &delivery.eventID, &delivery.release); err != nil {
			t.Fatal(err)
		}
		got = append(got, delivery)
	}
	return got
}

func TestStatusChangesQueueTheChannelsThatWantThem(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	repository := storagepostgres.NewIssueRepository(pool)
	statuses := createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "statuses", Enabled: true, NotifyResolved: true, NotifyIgnored: true, NotifyUnresolved: true})
	createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "new-only", Enabled: true, NotifyNew: true})
	createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "staging", Enabled: true, NotifyResolved: true, Environments: []string{"staging"}})
	fingerprint := hex64("notify-status")
	eventID := persistEvent(t, ctx, storagepostgres.NewEventSink(pool), projectID, fingerprint, "error", "production", time.Now())
	issueID := issueIDFor(t, ctx, pool, projectID, fingerprint)
	clearDeliveries(t, ctx, pool)

	steps := []struct {
		name   string
		change func() error
		want   string
	}{
		{"resolve", func() error {
			return repository.UpdateStatus(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, issueID, issue.StatusResolved)
		}, "resolved"},
		{"resolve again", func() error {
			return repository.UpdateStatus(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, issueID, issue.StatusResolved)
		}, ""},
		{"ignore", func() error {
			return repository.Ignore(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, issueID, issue.IgnoreCondition{})
		}, "ignored"},
		{"ignore again with a condition", func() error {
			return repository.Ignore(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, issueID, issue.IgnoreCondition{Kind: issue.IgnoreForDuration, Duration: time.Hour})
		}, ""},
		{"unresolve", func() error {
			return repository.UpdateStatus(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, issueID, issue.StatusUnresolved)
		}, "unresolved"},
	}
	for _, step := range steps {
		if err := step.change(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		got := eventDeliveries(t, ctx, pool)
		clearDeliveries(t, ctx, pool)
		if step.want == "" {
			if len(got) != 0 {
				t.Fatalf("%s queued %+v, want nothing: the status did not change", step.name, got)
			}
			continue
		}
		want := eventDelivery{channelID: statuses.ID, trigger: step.want, environment: "production", eventID: eventID}
		if len(got) != 1 || got[0] != want {
			t.Fatalf("%s queued %+v, want [%+v]", step.name, got, want)
		}
	}
}

func TestAStatusChangeOutsideTheScopeQueuesNothing(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "statuses", Enabled: true, NotifyResolved: true})
	fingerprint := hex64("notify-status-scope")
	persistEvent(t, ctx, storagepostgres.NewEventSink(pool), projectID, fingerprint, "error", "production", time.Now())
	issueID := issueIDFor(t, ctx, pool, projectID, fingerprint)
	clearDeliveries(t, ctx, pool)

	err := storagepostgres.NewIssueRepository(pool).UpdateStatus(ctx, access.Limited([]int64{projectID + 1000}), issue.Actor{Source: issue.SourceDashboard}, issueID, issue.StatusResolved)

	if err == nil {
		t.Fatal("UpdateStatus outside the caller's scope succeeded")
	}
	if left := queuedDeliveries(t, ctx, pool); len(left) != 0 {
		t.Fatalf("a refused status change queued %+v", left)
	}
}

// A release created by a source map upload is not live until its first
// event; that event announces it once, and later batches of it do not.
func TestTheFirstEventOfAReleaseAnnouncesItOnce(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	releases := createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "releases", Enabled: true, NotifyRelease: true, MinLevel: "fatal"})
	createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "staging", Enabled: true, NotifyRelease: true, Environments: []string{"staging"}})
	if _, err := pool.Exec(ctx, `INSERT INTO releases (project_id, version) VALUES ($1, 'shop@2.4.0')`, projectID); err != nil {
		t.Fatal(err)
	}
	sink := storagepostgres.NewEventSink(pool)
	release := "shop@2.4.0"
	persistInRelease := func(fingerprint string, at time.Time) storage.EventRow {
		event := newEventRow(projectID, fingerprint, at)
		event.Release = &release
		err := sink.PersistBatch(ctx, storage.Batch{
			ProjectID: projectID,
			Releases:  []string{release},
			Issues:    []storage.IssueDelta{{Fingerprint: fingerprint, Title: "boom", Level: "warning", Count: 1, FirstSeen: at, LastSeen: at}},
			Events:    []storage.EventRow{event},
		})
		if err != nil {
			t.Fatalf("persist batch: %v", err)
		}
		return event
	}

	first := persistInRelease(hex64("release-first"), time.Now())
	got := eventDeliveries(t, ctx, pool)
	want := eventDelivery{channelID: releases.ID, trigger: "release", environment: "production", eventID: first.EventID.String(), release: release}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("first event queued %+v, want [%+v]", got, want)
	}
	clearDeliveries(t, ctx, pool)

	persistInRelease(hex64("release-second"), time.Now())
	if left := eventDeliveries(t, ctx, pool); len(left) != 0 {
		t.Fatalf("a later event of the release queued %+v", left)
	}
}

func TestNotificationsOfAStatusChangeReachAWebhook(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	receiver := &webhookReceiver{status: http.StatusNoContent}
	server := httptest.NewServer(receiver)
	t.Cleanup(server.Close)
	createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "hook", Kind: notify.KindWebhook, Target: server.URL, Enabled: true, NotifyResolved: true})
	fingerprint := hex64("notify-status-e2e")
	persistEvent(t, ctx, storagepostgres.NewEventSink(pool), projectID, fingerprint, "error", "production", time.Now())
	issueID := issueIDFor(t, ctx, pool, projectID, fingerprint)
	if err := storagepostgres.NewIssueRepository(pool).UpdateStatus(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, issueID, issue.StatusResolved); err != nil {
		t.Fatal(err)
	}

	worker := notify.NewWorker(storagepostgres.NewNotificationQueue(pool), loopbackSender(), notify.WorkerOptions{})
	if _, err := worker.RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	if len(receiver.requests) != 1 || receiver.requests[0]["event"] != "issue.resolved" || receiver.headers[0].Get("X-Faultline-Event") != "issue.resolved" {
		t.Fatalf("webhook received %v", receiver.requests)
	}
}
