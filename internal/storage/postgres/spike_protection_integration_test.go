//go:build integration

package postgres_test

import (
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/spike"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

func TestSpikeStoreSumsTheCountsOfEveryInstance(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	store := storagepostgres.NewSpikeStore(pool)
	now := time.Now().UTC().Truncate(time.Minute)
	old := now.Add(-30 * time.Hour)

	for _, counts := range [][]spike.Count{
		{{ProjectID: projectID, Minute: old, Accepted: 60}, {ProjectID: projectID, Minute: now, Accepted: 3}},
		{{ProjectID: projectID, Minute: now, Accepted: 4}, {ProjectID: projectID + 1000, Minute: now, Accepted: 9}},
	} {
		if err := store.Record(ctx, counts, nil); err != nil {
			t.Fatal(err)
		}
	}

	windows, err := store.Window(ctx, []int64{projectID}, now.Add(-spike.Window))
	if err != nil {
		t.Fatal(err)
	}
	if windows[projectID] != 7 {
		t.Fatalf("window = %d, want 7 from both instances", windows[projectID])
	}
	histories, err := store.History(ctx, []int64{projectID}, now.Add(-spike.HistoryWindow), now.Add(-spike.Window))
	if err != nil {
		t.Fatal(err)
	}
	if got := histories[projectID]; got.Events != 60 || !got.Since.Equal(old) {
		t.Fatalf("history = %+v, want 60 events since %s", got, old)
	}
}

func TestASpikeNotifiesItsChannelsOnce(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	wanted := createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "spikes", Enabled: true, NotifySpike: true})
	createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "issues", Enabled: true, NotifyNew: true})
	clearDeliveries(t, ctx, pool)
	store := storagepostgres.NewSpikeStore(pool)
	started := time.Now().UTC().Truncate(time.Second)
	baseline := spike.Baseline{PerHour: 87, Known: true}
	drop := func(at time.Time, dropped int64) spike.Drop {
		return spike.Drop{ProjectID: projectID, Dropped: dropped, FirstDroppedAt: at, LastDroppedAt: at, LimitPerHour: 870, Baseline: baseline}
	}

	for _, d := range []spike.Drop{drop(started, 5), drop(started.Add(time.Minute), 7)} {
		if err := store.Record(ctx, nil, []spike.Drop{d}); err != nil {
			t.Fatal(err)
		}
	}

	got := eventDeliveries(t, ctx, pool)
	if len(got) != 1 || got[0].channelID != wanted.ID || got[0].trigger != "spike" {
		t.Fatalf("deliveries = %+v, want one spike delivery to channel %d", got, wanted.ID)
	}
	records, err := store.Spikes(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Dropped != 12 || records[0].EndedAt != nil {
		t.Fatalf("spikes = %+v, want one open spike with 12 dropped", records)
	}

	claimed, err := storagepostgres.NewNotificationQueue(pool).Claim(ctx, time.Now().Add(time.Minute), 10, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 {
		t.Fatalf("claimed %d deliveries, want the spike's", len(claimed))
	}
	n := claimed[0].Notification
	if n.Spike == nil || n.Spike.LimitPerHour != 870 || *n.Spike.BaselinePerHour != 87 || n.IssueID != 0 || n.Title != "Dropping error events above 870 events an hour" {
		t.Fatalf("claimed notification = %+v", n)
	}
}

func TestADropAfterAQuietHourStartsANewSpike(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	createChannel(t, ctx, storagepostgres.NewNotificationChannelRepository(pool), projectID, notify.ChannelInput{Name: "spikes", Enabled: true, NotifySpike: true})
	clearDeliveries(t, ctx, pool)
	store := storagepostgres.NewSpikeStore(pool)
	first := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Second)
	second := first.Add(spike.QuietPeriod + time.Minute)

	for _, at := range []time.Time{first, second} {
		d := spike.Drop{ProjectID: projectID, Dropped: 1, FirstDroppedAt: at, LastDroppedAt: at, LimitPerHour: 1000}
		if err := store.Record(ctx, nil, []spike.Drop{d}); err != nil {
			t.Fatal(err)
		}
	}

	if got := eventDeliveries(t, ctx, pool); len(got) != 2 {
		t.Fatalf("deliveries = %+v, want one per spike", got)
	}
	records, err := store.Spikes(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[1].EndedAt == nil || !records[1].EndedAt.Equal(first) || records[0].EndedAt != nil {
		t.Fatalf("spikes = %+v, want the first ended at its last drop and the second open", records)
	}
}

func TestSpikeProtectionOverrideRoundTrips(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	store := storagepostgres.NewSpikeStore(pool)
	enabled, floor := false, 250

	if err := store.UpdateOverride(ctx, projectID, spike.Override{Enabled: &enabled, FloorPerHour: &floor}); err != nil {
		t.Fatal(err)
	}
	got, err := store.Override(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled == nil || *got.Enabled || got.Multiplier != nil || got.FloorPerHour == nil || *got.FloorPerHour != 250 {
		t.Fatalf("override = %+v, want disabled with a floor of 250 and the default multiplier", got)
	}
	if err := store.UpdateOverride(ctx, projectID+1000, spike.Override{}); err == nil {
		t.Fatal("updating an unknown project succeeded")
	}
}
