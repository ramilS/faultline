//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/grouping"
	"github.com/ramilS/faultline/internal/issue"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

func countRows(t *testing.T, ctx context.Context, pool *pgxpool.Pool, query string, args ...any) int64 {
	t.Helper()
	var count int64
	if err := pool.QueryRow(ctx, query, args...).Scan(&count); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return count
}

func purgeAllDeletedIssueEvents(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	store := storagepostgres.NewIssueEventPurgeStore(pool)
	for range 1000 {
		purged, err := store.PurgeNextSlice(ctx)
		if err != nil {
			t.Fatalf("PurgeNextSlice: %v", err)
		}
		if !purged {
			return
		}
	}
	t.Fatal("PurgeNextSlice never reported the queue drained")
}

func TestDeleteIssuesRemovesTheIssueItsTombstonesAndItsEvents(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	repository := storagepostgres.NewIssueRepository(pool)
	now := time.Now().UTC()

	seedIssueAt(t, ctx, pool, projectID, hex64("del-source"), "Source", map[string]string{"environment": "production"}, now.Add(-time.Hour))
	seedIssueAt(t, ctx, pool, projectID, hex64("del-target"), "Target", map[string]string{"environment": "production"}, now)
	seedIssueAt(t, ctx, pool, projectID, hex64("del-keep"), "Keep", map[string]string{"environment": "production"}, now)
	sourceID := issueIDForFingerprint(t, ctx, pool, hex64("del-source"))
	targetID := issueIDForFingerprint(t, ctx, pool, hex64("del-target"))
	keepID := issueIDForFingerprint(t, ctx, pool, hex64("del-keep"))
	if _, err := repository.MergeIssue(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, sourceID, targetID); err != nil {
		t.Fatalf("MergeIssue: %v", err)
	}
	userID := seedUser(t, ctx, pool, "owner@example.test", "Owner")
	if _, err := pool.Exec(ctx, `INSERT INTO issue_views (user_id, issue_id, viewed_at) VALUES ($1, $2, now())`, userID, targetID); err != nil {
		t.Fatalf("seed view: %v", err)
	}
	var eventID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT event_id FROM events WHERE issue_id = $1 LIMIT 1`, targetID).Scan(&eventID); err != nil {
		t.Fatalf("find target event: %v", err)
	}

	deleted, err := repository.DeleteIssues(ctx, access.Unrestricted(), []int64{targetID})
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteIssues = %d, %v; want 1, nil", deleted, err)
	}

	if remaining := countRows(t, ctx, pool, `SELECT count(*) FROM issues WHERE id = ANY($1)`, []int64{sourceID, targetID}); remaining != 0 {
		t.Fatalf("issues left of the deleted target and its tombstone = %d, want 0", remaining)
	}
	if rules := countRows(t, ctx, pool, `SELECT count(*) FROM grouping_rules WHERE template = $1`, grouping.MergeTemplate(targetID)); rules != 0 {
		t.Fatalf("merge rules left = %d, want 0", rules)
	}
	for _, table := range []string{"issue_views", "issue_tag_values"} {
		if rows := countRows(t, ctx, pool, `SELECT count(*) FROM `+table+` WHERE issue_id = $1`, targetID); rows != 0 {
			t.Fatalf("%s rows of the deleted issue = %d, want 0", table, rows)
		}
	}
	if _, err := repository.Event(ctx, access.Unrestricted(), eventID); !errors.Is(err, issue.ErrNotFound) {
		t.Fatalf("Event of a deleted issue before its purge: error = %v, want ErrNotFound", err)
	}
	if _, err := repository.LatestEvent(ctx, access.Unrestricted(), targetID); !errors.Is(err, issue.ErrNotFound) {
		t.Fatalf("LatestEvent of a deleted issue: error = %v, want ErrNotFound", err)
	}

	purgeAllDeletedIssueEvents(t, ctx, pool)
	if events := countRows(t, ctx, pool, `SELECT count(*) FROM events WHERE issue_id = $1`, targetID); events != 0 {
		t.Fatalf("events of the deleted issue after the purge = %d, want 0", events)
	}
	if queued := countRows(t, ctx, pool, `SELECT count(*) FROM issue_event_purges`); queued != 0 {
		t.Fatalf("purges still queued = %d, want 0", queued)
	}
	if events := countRows(t, ctx, pool, `SELECT count(*) FROM events WHERE issue_id = $1`, keepID); events != 1 {
		t.Fatalf("events of the kept issue = %d, want 1", events)
	}

	seedIssueAt(t, ctx, pool, projectID, hex64("del-source"), "Source", nil, now)
	reopenedID := issueIDForFingerprint(t, ctx, pool, hex64("del-source"))
	if reopenedID == sourceID || reopenedID == targetID {
		t.Fatalf("a new event with the deleted tombstone's fingerprint landed on issue %d, want a new issue", reopenedID)
	}
}

func TestDeleteIssuesPurgesEventsOnCompressedChunks(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	now := time.Now().UTC()
	seedIssueAt(t, ctx, pool, projectID, hex64("cs-delete"), "Delete", nil, now)
	seedIssueAt(t, ctx, pool, projectID, hex64("cs-keep"), "Keep", nil, now)
	deleteID := issueIDForFingerprint(t, ctx, pool, hex64("cs-delete"))
	keepID := issueIDForFingerprint(t, ctx, pool, hex64("cs-keep"))

	const bulkEventCount = 120_000
	oldStart := now.Add(-96 * time.Hour)
	if _, err := pool.Exec(ctx, `
		INSERT INTO events (project_id, issue_id, event_id, received_at, timestamp, level, environment, message, payload)
		SELECT $1, CASE WHEN g % 2 = 0 THEN $2::bigint ELSE $3::bigint END, gen_random_uuid(),
		       $4::timestamptz + (g * interval '100 milliseconds'), $4, 'error', 'production', 'bulk', '{}'::jsonb
		FROM generate_series(1, $5::int * 2) AS g
	`, projectID, deleteID, keepID, oldStart, bulkEventCount); err != nil {
		t.Fatalf("bulk-insert old events: %v", err)
	}
	convertAllEventChunksToColumnstore(t, ctx, pool)

	deleted, err := storagepostgres.NewIssueRepository(pool).DeleteIssues(ctx, access.Unrestricted(), []int64{deleteID})
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteIssues = %d, %v; want 1, nil", deleted, err)
	}
	purgeAllDeletedIssueEvents(t, ctx, pool)

	if events := countRows(t, ctx, pool, `SELECT count(*) FROM events WHERE issue_id = $1`, deleteID); events != 0 {
		t.Fatalf("events of the deleted issue = %d, want 0", events)
	}
	if events := countRows(t, ctx, pool, `SELECT count(*) FROM events WHERE issue_id = $1`, keepID); events != bulkEventCount+1 {
		t.Fatalf("events of the kept issue = %d, want %d", events, bulkEventCount+1)
	}
}

func TestDeleteIssuesSkipsWhatTheScopeCannotReachOrIsAlreadyMerged(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	repository := storagepostgres.NewIssueRepository(pool)
	now := time.Now().UTC()
	seedIssueAt(t, ctx, pool, projectID, hex64("scope-source"), "Source", nil, now)
	seedIssueAt(t, ctx, pool, projectID, hex64("scope-target"), "Target", nil, now)
	sourceID := issueIDForFingerprint(t, ctx, pool, hex64("scope-source"))
	targetID := issueIDForFingerprint(t, ctx, pool, hex64("scope-target"))
	if _, err := repository.MergeIssue(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, sourceID, targetID); err != nil {
		t.Fatalf("MergeIssue: %v", err)
	}

	for _, testCase := range []struct {
		name  string
		scope access.Scope
		ids   []int64
	}{
		{name: "another project's scope", scope: access.Limited([]int64{projectID + 1}), ids: []int64{targetID}},
		{name: "merged-away issue", scope: access.Unrestricted(), ids: []int64{sourceID}},
		{name: "missing issue", scope: access.Unrestricted(), ids: []int64{targetID + 100}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			deleted, err := repository.DeleteIssues(ctx, testCase.scope, testCase.ids)
			if err != nil || deleted != 0 {
				t.Fatalf("DeleteIssues = %d, %v; want 0, nil", deleted, err)
			}
			if remaining := countRows(t, ctx, pool, `SELECT count(*) FROM issues WHERE id = ANY($1)`, []int64{sourceID, targetID}); remaining != 2 {
				t.Fatalf("issues left = %d, want 2", remaining)
			}
			if queued := countRows(t, ctx, pool, `SELECT count(*) FROM issue_event_purges`); queued != 0 {
				t.Fatalf("purges queued = %d, want 0", queued)
			}
		})
	}
}

func TestDeleteIssuesKeepsATombstoneWhoseTargetStays(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	repository := storagepostgres.NewIssueRepository(pool)
	now := time.Now().UTC()
	seedIssueAt(t, ctx, pool, projectID, hex64("keep-source"), "Source", nil, now)
	seedIssueAt(t, ctx, pool, projectID, hex64("keep-target"), "Target", nil, now)
	seedIssueAt(t, ctx, pool, projectID, hex64("keep-other"), "Other", nil, now)
	sourceID := issueIDForFingerprint(t, ctx, pool, hex64("keep-source"))
	targetID := issueIDForFingerprint(t, ctx, pool, hex64("keep-target"))
	otherID := issueIDForFingerprint(t, ctx, pool, hex64("keep-other"))
	if _, err := repository.MergeIssue(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, sourceID, targetID); err != nil {
		t.Fatalf("MergeIssue: %v", err)
	}

	deleted, err := repository.DeleteIssues(ctx, access.Unrestricted(), []int64{sourceID, otherID})
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteIssues = %d, %v; want 1, nil", deleted, err)
	}
	if remaining := countRows(t, ctx, pool, `SELECT count(*) FROM issues WHERE id = ANY($1)`, []int64{sourceID, targetID}); remaining != 2 {
		t.Fatalf("issues left of the surviving merge = %d, want 2", remaining)
	}
	if remaining := countRows(t, ctx, pool, `SELECT count(*) FROM issues WHERE id = $1`, otherID); remaining != 0 {
		t.Fatalf("the other issue was not deleted")
	}
}

func TestDeleteMatchingDeletesOnlyTheFilteredIssuesInBatches(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	repository := storagepostgres.NewIssueRepository(pool)
	seedIssue(t, ctx, pool, projectID, "prod-one", map[string]string{"environment": "production"})
	seedIssue(t, ctx, pool, projectID, "prod-two", map[string]string{"environment": "production"})
	seedIssue(t, ctx, pool, projectID, "staging", map[string]string{"environment": "staging"})
	filters := issue.ListFilters{
		Scope:       access.Unrestricted(),
		ProjectSlug: testProjectSlug,
		Predicates:  []issue.Predicate{{Field: issue.FieldEnvironment, Values: []string{"production"}}},
	}

	first, err := repository.DeleteMatching(ctx, filters, 1)
	if err != nil || first != (issue.DeleteResult{Deleted: 1, HasMore: true}) {
		t.Fatalf("first DeleteMatching = %+v, %v; want 1 deleted with more", first, err)
	}
	second, err := repository.DeleteMatching(ctx, filters, 1)
	if err != nil || second != (issue.DeleteResult{Deleted: 1, HasMore: false}) {
		t.Fatalf("second DeleteMatching = %+v, %v; want 1 deleted, no more", second, err)
	}

	var title string
	if err := pool.QueryRow(ctx, `SELECT title FROM issues`).Scan(&title); err != nil || title != "staging" {
		t.Fatalf("remaining issue = %q, %v; want only staging", title, err)
	}
}

func TestDeleteMatchingRefusesAProjectOutsideTheScope(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	seedIssue(t, ctx, pool, projectID, "kept", nil)

	_, err := storagepostgres.NewIssueRepository(pool).DeleteMatching(ctx, issue.ListFilters{
		Scope:       access.Limited([]int64{projectID + 1}),
		ProjectSlug: testProjectSlug,
	}, 10)
	if !errors.Is(err, issue.ErrNotFound) {
		t.Fatalf("DeleteMatching error = %v, want ErrNotFound", err)
	}
	if issues := countRows(t, ctx, pool, `SELECT count(*) FROM issues`); issues != 1 {
		t.Fatalf("issues left = %d, want 1", issues)
	}
}
