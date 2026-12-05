//go:build integration

package postgres_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/notify"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

func TestInstanceChannelsAreKeptApartFromProjectChannels(t *testing.T) {
	ctx, pool, webID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	createChannel(t, ctx, channels, webID, notify.ChannelInput{Name: "web-own", Enabled: true, NotifyNew: true})
	every := createChannel(t, ctx, channels, notify.InstanceScope, notify.ChannelInput{Name: "every", Enabled: true, NotifyNew: true, AllProjects: true})
	listed := createChannel(t, ctx, channels, notify.InstanceScope, notify.ChannelInput{Name: "listed", Enabled: true, NotifyNew: true, Projects: []string{"web"}})

	if every.ProjectID != 0 || !every.AllProjects || len(every.Projects) != 0 {
		t.Fatalf("all-projects channel = %+v", every)
	}
	if listed.AllProjects || !slices.Equal(listed.Projects, []string{"web"}) {
		t.Fatalf("listed channel = %+v", listed)
	}
	instance, err := channels.List(ctx, notify.InstanceScope)
	if err != nil || len(instance) != 2 {
		t.Fatalf("instance channels = %+v, %v; want every and listed", instance, err)
	}
	own, err := channels.List(ctx, webID)
	if err != nil || len(own) != 1 || own[0].Name != "web-own" {
		t.Fatalf("project channels = %+v, %v; want only web-own", own, err)
	}
	if _, _, err := channels.Get(ctx, webID, every.ID); !errors.Is(err, notify.ErrChannelNotFound) {
		t.Fatalf("Get of an instance channel through a project = %v, want not found", err)
	}
	if err := channels.Delete(ctx, notify.InstanceScope, own[0].ID); !errors.Is(err, notify.ErrChannelNotFound) {
		t.Fatalf("Delete of a project channel through the instance = %v, want not found", err)
	}
}

func TestInstanceChannelListingAnUnknownProjectIsRefused(t *testing.T) {
	ctx, pool, _ := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	listed := createChannel(t, ctx, channels, notify.InstanceScope, notify.ChannelInput{Name: "listed", Enabled: true, NotifyNew: true, Projects: []string{"web"}})

	_, err := channels.Create(ctx, notify.InstanceScope, notify.ChannelInput{
		Name: "ghost", Kind: notify.KindWebhook, Target: "https://hooks.example/ghost", Enabled: true, NotifyNew: true,
		MinLevel: "debug", Environments: []string{}, Projects: []string{"web", "nope"},
	})
	if !errors.Is(err, notify.ErrUnknownProject) {
		t.Fatalf("Create = %v, want ErrUnknownProject", err)
	}
	_, err = channels.Update(ctx, notify.InstanceScope, listed.ID, notify.ChannelInput{
		Name: "listed", Target: "https://hooks.example/listed", Enabled: true, NotifyNew: true,
		MinLevel: "debug", Environments: []string{}, Projects: []string{"nope"},
	})
	if !errors.Is(err, notify.ErrUnknownProject) {
		t.Fatalf("Update = %v, want ErrUnknownProject", err)
	}
	instance, err := channels.List(ctx, notify.InstanceScope)
	if err != nil || len(instance) != 1 || !slices.Equal(instance[0].Projects, []string{"web"}) {
		t.Fatalf("instance channels = %+v, %v; want listed alone, still on web", instance, err)
	}
}

// An instance channel is told about the projects it serves and names the
// issue's own project, whose mute rules apply to it.
func TestInstanceChannelsAreNotifiedForTheProjectsTheyServe(t *testing.T) {
	ctx, pool, webID := issueTestEnv(t)
	var apiID int64
	if err := pool.QueryRow(ctx, `INSERT INTO projects (slug, name, platform) VALUES ('api','API','go') RETURNING id`).Scan(&apiID); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	receiver := &webhookReceiver{status: http.StatusNoContent}
	server := httptest.NewServer(receiver)
	t.Cleanup(server.Close)
	every := createChannel(t, ctx, channels, notify.InstanceScope, notify.ChannelInput{Name: "every", Kind: notify.KindWebhook, Target: server.URL + "/every", Enabled: true, NotifyNew: true, AllProjects: true})
	listed := createChannel(t, ctx, channels, notify.InstanceScope, notify.ChannelInput{Name: "listed", Kind: notify.KindWebhook, Target: server.URL + "/listed", Enabled: true, NotifyNew: true, Projects: []string{"web"}})
	sink := storagepostgres.NewEventSink(pool)

	persistEvent(t, ctx, sink, apiID, hex64("instance-api"), "error", "production", time.Now())
	if got := queuedDeliveries(t, ctx, pool); len(got) != 1 || got[0].channelID != every.ID {
		t.Fatalf("deliveries for api = %+v, want one to every", got)
	}
	if _, err := notify.NewWorker(storagepostgres.NewNotificationQueue(pool), loopbackSender(), notify.WorkerOptions{}).RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if len(receiver.requests) != 1 {
		t.Fatalf("webhooks received %d requests, want 1", len(receiver.requests))
	}
	if sent, _ := receiver.requests[0]["project"].(map[string]any); sent["slug"] != "api" {
		t.Fatalf("payload project = %v, want the issue's project api", receiver.requests[0]["project"])
	}

	persistEvent(t, ctx, sink, webID, hex64("instance-web"), "error", "production", time.Now())
	got := queuedDeliveries(t, ctx, pool)
	channelIDs := []int64{}
	for _, delivery := range got {
		channelIDs = append(channelIDs, delivery.channelID)
	}
	if !slices.Equal(channelIDs, []int64{every.ID, listed.ID}) {
		t.Fatalf("deliveries for web go to %v, want every and listed", channelIDs)
	}
	clearDeliveries(t, ctx, pool)

	if err := channels.SetProjectMuteRules(ctx, apiID, []notify.MuteRule{{Field: notify.MuteTitle, Pattern: `^boom$`}}); err != nil {
		t.Fatal(err)
	}
	persistEvent(t, ctx, sink, apiID, hex64("instance-api-muted"), "error", "production", time.Now())
	if _, err := notify.NewWorker(storagepostgres.NewNotificationQueue(pool), loopbackSender(), notify.WorkerOptions{}).RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if len(receiver.requests) != 1 {
		t.Fatalf("webhooks received %d requests after api muted the issue, want still 1", len(receiver.requests))
	}
}
