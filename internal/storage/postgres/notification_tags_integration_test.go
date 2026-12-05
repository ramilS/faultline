//go:build integration

package postgres_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/storage"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

// A batch of two events on a new issue: the acme channel is told about the
// acme event, the globex channel about nothing.
func TestTagFiltersAreJudgedOnTheEventsOfTheBatch(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	filters := []notify.TagFilter{{Key: "customer", Value: "acme-*"}}
	acme := createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "acme", Enabled: true, NotifyNew: true, TagFilters: filters})
	if !reflect.DeepEqual(acme.TagFilters, filters) {
		t.Fatalf("created channel tag filters = %+v, want %+v", acme.TagFilters, filters)
	}
	createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "globex", Enabled: true, NotifyNew: true, TagFilters: []notify.TagFilter{{Key: "customer", Value: "globex"}}})
	fingerprint := hex64("notify-tags")
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	untagged := newEventRow(projectID, fingerprint, at)
	tagged := newEventRow(projectID, fingerprint, at.Add(time.Second))
	tagged.Tags = map[string]string{"customer": "acme-eu"}

	err := storagepostgres.NewEventSink(pool).PersistBatch(ctx, storage.Batch{
		ProjectID: projectID,
		Issues:    []storage.IssueDelta{{Fingerprint: fingerprint, Title: "boom", Level: "error", Count: 2, FirstSeen: at, LastSeen: tagged.ReceivedAt}},
		Events:    []storage.EventRow{untagged, tagged},
	})
	if err != nil {
		t.Fatalf("persist batch: %v", err)
	}

	var channelID int64
	var eventID string
	if err := pool.QueryRow(ctx, `SELECT channel_id, event_id::text FROM notification_deliveries`).Scan(&channelID, &eventID); err != nil {
		t.Fatalf("want exactly one delivery: %v (deliveries %+v)", err, queuedDeliveries(t, ctx, pool))
	}
	if channelID != acme.ID || eventID != tagged.EventID.String() {
		t.Fatalf("delivery to channel %d for event %s, want channel %d for the tagged event %s", channelID, eventID, acme.ID, tagged.EventID)
	}
}
