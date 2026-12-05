//go:build integration

package postgres_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/project"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

func TestMuteRulesAreStoredOnTheChannelAndTheProject(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	rules := []notify.MuteRule{{Field: notify.MuteCulprit, Pattern: `^vendor/`}}

	created := createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "hook", Enabled: true, NotifyNew: true, MuteRules: rules})
	if !reflect.DeepEqual(created.MuteRules, rules) {
		t.Fatalf("created channel mute rules = %+v, want %+v", created.MuteRules, rules)
	}
	plain := createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "plain", Enabled: true, NotifyNew: true})
	if plain.MuteRules == nil || len(plain.MuteRules) != 0 {
		t.Fatalf("a channel without rules = %#v, want an empty list", plain.MuteRules)
	}

	if stored, err := channels.ProjectMuteRules(ctx, projectID); err != nil || len(stored) != 0 {
		t.Fatalf("ProjectMuteRules before any = %+v, %v", stored, err)
	}
	if err := channels.SetProjectMuteRules(ctx, projectID, rules); err != nil {
		t.Fatalf("SetProjectMuteRules: %v", err)
	}
	if stored, err := channels.ProjectMuteRules(ctx, projectID); err != nil || !reflect.DeepEqual(stored, rules) {
		t.Fatalf("ProjectMuteRules = %+v, %v; want %+v", stored, err, rules)
	}
	if err := channels.SetProjectMuteRules(ctx, 999999, rules); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("SetProjectMuteRules(unknown project) = %v, want project.ErrNotFound", err)
	}
	if _, err := channels.ProjectMuteRules(ctx, 999999); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("ProjectMuteRules(unknown project) = %v, want project.ErrNotFound", err)
	}
}

// The muted channel's delivery is dropped unsent and leaves no verdict on the
// channel; a project rule then mutes every channel.
func TestMutedDeliveriesAreDroppedUnsent(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	receiver := &webhookReceiver{status: http.StatusNoContent}
	server := httptest.NewServer(receiver)
	t.Cleanup(server.Close)
	createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "muted", Kind: notify.KindWebhook, Target: server.URL + "/muted", Enabled: true, NotifyNew: true,
		MuteRules: []notify.MuteRule{{Field: notify.MuteCulprit, Pattern: `^app\.js$`}}})
	createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "open", Kind: notify.KindWebhook, Target: server.URL + "/open", Enabled: true, NotifyNew: true})
	worker := notify.NewWorker(storagepostgres.NewNotificationQueue(pool), loopbackSender(), notify.WorkerOptions{})
	sink := storagepostgres.NewEventSink(pool)

	persistEvent(t, ctx, sink, projectID, hex64("mute-channel"), "error", "production", time.Now())
	if _, err := worker.RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if len(receiver.requests) != 1 {
		t.Fatalf("webhooks received %d requests, want 1 (the unmuted channel's)", len(receiver.requests))
	}
	if left := queuedDeliveries(t, ctx, pool); len(left) != 0 {
		t.Fatalf("deliveries left queued: %+v", left)
	}
	listed, err := channels.List(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	if muted := listed[0]; muted.LastSuccessAt != nil || muted.LastError != "" {
		t.Fatalf("muted channel = %+v, want no recorded outcome", muted)
	}

	if err := channels.SetProjectMuteRules(ctx, projectID, []notify.MuteRule{{Field: notify.MuteTitle, Pattern: `^boom$`}}); err != nil {
		t.Fatal(err)
	}
	persistEvent(t, ctx, sink, projectID, hex64("mute-project"), "error", "production", time.Now())
	if _, err := worker.RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if len(receiver.requests) != 1 {
		t.Fatalf("webhooks received %d requests after a project rule muted the issue, want still 1", len(receiver.requests))
	}
}
