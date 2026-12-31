//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/issue"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

func retentionJob(t *testing.T, ctx context.Context, pool *pgxpool.Pool, hypertable string) (int64, time.Duration) {
	t.Helper()
	var (
		jobID     int64
		dropAfter time.Duration
	)
	if err := pool.QueryRow(ctx, `
		SELECT job_id, (config->>'drop_after')::interval
		FROM timescaledb_information.jobs
		WHERE proc_name = 'policy_retention' AND hypertable_name = $1
	`, hypertable).Scan(&jobID, &dropAfter); err != nil {
		t.Fatalf("read %s retention job: %v", hypertable, err)
	}
	return jobID, dropAfter
}

func TestRetentionStoreReconcilesOnlyChangedPolicies(t *testing.T) {
	ctx, pool, _ := issueTestEnv(t)
	store := storagepostgres.NewRetentionStore(pool)
	defaults := []storagepostgres.RetentionPolicy{storagepostgres.EventRetention(30), storagepostgres.SpanRetention(7)}
	configured := []storagepostgres.RetentionPolicy{storagepostgres.EventRetention(14), storagepostgres.SpanRetention(7)}
	spanJob, _ := retentionJob(t, ctx, pool, "spans")

	drifts, err := store.Drift(ctx, defaults)
	if err != nil || len(drifts) != 0 {
		t.Fatalf("drift against the migration's policies = %#v, error = %v", drifts, err)
	}
	drifts, err = store.Drift(ctx, configured)
	if err != nil {
		t.Fatalf("drift: %v", err)
	}
	if want := (storagepostgres.RetentionDrift{Hypertable: "events", Current: "30 days", Days: 14}); len(drifts) != 1 || drifts[0] != want {
		t.Fatalf("drift = %#v, want [%#v]", drifts, want)
	}
	if _, dropAfter := retentionJob(t, ctx, pool, "events"); dropAfter != 30*24*time.Hour {
		t.Fatalf("Drift changed the events policy to %s", dropAfter)
	}

	changed, err := store.Reconcile(ctx, configured)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(changed) != 1 || changed[0].Hypertable != "events" || changed[0].Days != 14 {
		t.Fatalf("reconcile changed = %#v", changed)
	}
	eventJob, dropAfter := retentionJob(t, ctx, pool, "events")
	if dropAfter != 14*24*time.Hour {
		t.Fatalf("events drop_after = %s, want 14 days", dropAfter)
	}
	if job, _ := retentionJob(t, ctx, pool, "spans"); job != spanJob {
		t.Fatalf("unchanged spans policy was replaced: job %d -> %d", spanJob, job)
	}

	changed, err = store.Reconcile(ctx, configured)
	if err != nil || len(changed) != 0 {
		t.Fatalf("second reconcile changed = %#v, error = %v", changed, err)
	}
	if job, _ := retentionJob(t, ctx, pool, "events"); job != eventJob {
		t.Fatalf("matching events policy was replaced: job %d -> %d", eventJob, job)
	}
}

func TestRetentionStoreRestoresMissingPolicy(t *testing.T) {
	ctx, pool, _ := issueTestEnv(t)
	if _, err := pool.Exec(ctx, `SELECT remove_retention_policy('spans')`); err != nil {
		t.Fatalf("remove spans policy: %v", err)
	}
	store := storagepostgres.NewRetentionStore(pool)
	policies := []storagepostgres.RetentionPolicy{storagepostgres.EventRetention(30), storagepostgres.SpanRetention(3)}

	changed, err := store.Reconcile(ctx, policies)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	if want := (storagepostgres.RetentionDrift{Hypertable: "spans", Days: 3}); len(changed) != 1 || changed[0] != want {
		t.Fatalf("reconcile changed = %#v, want [%#v]", changed, want)
	}
	if _, dropAfter := retentionJob(t, ctx, pool, "spans"); dropAfter != 3*24*time.Hour {
		t.Fatalf("spans drop_after = %s, want 3 days", dropAfter)
	}
}

func dropEventsOlderThan(t *testing.T, ctx context.Context, pool *pgxpool.Pool, age time.Duration) {
	t.Helper()
	if _, err := pool.Exec(ctx, `SELECT drop_chunks('events', older_than => $1::interval)`, age.String()); err != nil {
		t.Fatalf("drop event chunks: %v", err)
	}
}

func hourlyCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, issueID int64, at time.Time) int64 {
	t.Helper()
	var n int64
	if err := pool.QueryRow(ctx, `
		SELECT COALESCE(sum(n), 0)::bigint FROM issue_counts_hourly WHERE issue_id = $1 AND bucket = time_bucket('1 hour', $2::timestamptz)
	`, issueID, at).Scan(&n); err != nil {
		t.Fatalf("hourly count: %v", err)
	}
	return n
}

func TestIssueOutlivesItsExpiredEvents(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	expired := time.Now().UTC().Add(-40 * 24 * time.Hour)
	seedIssueAt(t, ctx, pool, projectID, hex64("expired"), "Expired", nil, expired)
	issueID := issueIDForFingerprint(t, ctx, pool, hex64("expired"))
	refreshAggregate(t, ctx, pool)

	dropEventsOlderThan(t, ctx, pool, 30*24*time.Hour)

	var events int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE issue_id = $1`, issueID).Scan(&events); err != nil || events != 0 {
		t.Fatalf("events left = %d, error = %v; the fixture must sit in a dropped chunk", events, err)
	}
	repository := storagepostgres.NewIssueRepository(pool)
	detail, err := repository.Detail(ctx, access.Unrestricted(), issueID)
	if err != nil || detail.Issue.TimesSeen != 1 {
		t.Fatalf("detail = times seen %d, error = %v", detail.Issue.TimesSeen, err)
	}
	if _, err := repository.LatestEvent(ctx, access.Unrestricted(), issueID); !errors.Is(err, issue.ErrNotFound) {
		t.Fatalf("latest event error = %v, want ErrNotFound", err)
	}
	buckets, err := repository.Stats(ctx, access.Unrestricted(), issueID, issue.Period90d)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	var total int64
	for _, bucket := range buckets {
		total += bucket.Count
	}
	if total != 1 {
		t.Fatalf("90d stats total = %d, want 1 from the aggregate after its events expired", total)
	}
}

func TestMergeKeepsAggregateHistoryOlderThanRetainedEvents(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	now := time.Now().UTC()
	expired := now.Add(-40 * 24 * time.Hour)
	seedIssueAt(t, ctx, pool, projectID, hex64("bystander"), "Bystander", nil, expired)
	seedIssueAtTimes(t, ctx, pool, projectID, "Merge Source", []time.Time{expired, now.Add(-time.Hour)})
	seedIssueAt(t, ctx, pool, projectID, hex64("merge-target"), "Merge Target", nil, now)
	bystanderID := issueIDForFingerprint(t, ctx, pool, hex64("bystander"))
	sourceID := issueIDForFingerprint(t, ctx, pool, hex64("Merge Source"))
	targetID := issueIDForFingerprint(t, ctx, pool, hex64("merge-target"))
	refreshAggregate(t, ctx, pool)
	dropEventsOlderThan(t, ctx, pool, 30*24*time.Hour)
	if n := hourlyCount(t, ctx, pool, bystanderID, expired); n != 1 {
		t.Fatalf("bystander count before merge = %d, want 1", n)
	}

	refreshDone := make(chan struct{})
	var reportedErr error
	repository := storagepostgres.NewIssueRepositoryWithOptions(pool, storagepostgres.IssueRepositoryOptions{
		ReportError:                func(err error) { reportedErr = err },
		AfterMergeSparklineRefresh: func() { close(refreshDone) },
	})
	if _, err := repository.MergeIssue(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, sourceID, targetID); err != nil {
		t.Fatalf("merge issue: %v", err)
	}
	select {
	case <-refreshDone:
	case <-time.After(10 * time.Second):
		t.Fatal("background sparkline refresh did not complete in time")
	}
	if reportedErr != nil {
		t.Fatalf("sparkline refresh error: %v", reportedErr)
	}

	if n := hourlyCount(t, ctx, pool, bystanderID, expired); n != 1 {
		t.Fatalf("bystander count after merge = %d, want 1: the refresh reached history whose events had expired", n)
	}
	if n := hourlyCount(t, ctx, pool, targetID, now.Add(-time.Hour)); n != 1 {
		t.Fatalf("target count for the moved retained event = %d, want 1", n)
	}
}
