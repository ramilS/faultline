//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/feedback"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/storage"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

func feedbackEventBatch(projectID int64, fingerprint string, eventID uuid.UUID, at time.Time) storage.Batch {
	return storage.Batch{
		ProjectID: projectID,
		Issues: []storage.IssueDelta{{
			Fingerprint: fingerprint, Title: "ValueError: bad cart", Level: "error", Count: 1, FirstSeen: at, LastSeen: at,
		}},
		Events: []storage.EventRow{{
			ProjectID: projectID, EventID: eventID, Timestamp: at, ReceivedAt: at, Level: "error",
			Environment: "production", Message: "bad cart", Fingerprint: fingerprint, Payload: json.RawMessage(`{}`),
		}},
	}
}

func feedbackRow(projectID int64, associated *uuid.UUID, message string, at time.Time) storage.FeedbackRow {
	email := "jane@example.com"
	return storage.FeedbackRow{
		ProjectID: projectID, FeedbackID: uuid.New(), AssociatedEventID: associated, ReceivedAt: at,
		Source: "feedback", ContactEmail: &email, Message: message,
	}
}

func persistBatch(t *testing.T, ctx context.Context, pool *pgxpool.Pool, batch storage.Batch) {
	t.Helper()
	if err := storagepostgres.NewEventSink(pool).PersistBatch(ctx, batch); err != nil {
		t.Fatalf("PersistBatch: %v", err)
	}
}

func issueFeedback(t *testing.T, ctx context.Context, pool *pgxpool.Pool, issueID int64) feedback.Page {
	t.Helper()
	page, err := storagepostgres.NewFeedbackRepository(pool).IssueFeedback(ctx, access.Unrestricted(), issueID, 50)
	if err != nil {
		t.Fatalf("IssueFeedback: %v", err)
	}
	return page
}

func feedbackMessages(page feedback.Page) []string {
	messages := make([]string, 0, len(page.Items))
	for _, item := range page.Items {
		messages = append(messages, item.Message)
	}
	return messages
}

func TestFeedbackIsLinkedToItsEventsIssueWhicheverArrivesFirst(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	earlierEvent, sameBatchEvent, laterEvent, unknownEvent := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	fingerprint := hex64("feedback-link")

	persistBatch(t, ctx, pool, feedbackEventBatch(projectID, fingerprint, earlierEvent, now.Add(-time.Hour)))
	issueID := issueIDForFingerprint(t, ctx, pool, fingerprint)
	persistBatch(t, ctx, pool, storage.Batch{ProjectID: projectID, Feedback: []storage.FeedbackRow{
		feedbackRow(projectID, &earlierEvent, "after its event", now.Add(-50*time.Minute)),
		feedbackRow(projectID, &laterEvent, "before its event", now.Add(-40*time.Minute)),
		feedbackRow(projectID, &unknownEvent, "event never stored", now.Add(-30*time.Minute)),
		feedbackRow(projectID, nil, "no event at all", now.Add(-20*time.Minute)),
	}})
	sameBatch := feedbackEventBatch(projectID, fingerprint, sameBatchEvent, now.Add(-10*time.Minute))
	sameBatch.Feedback = []storage.FeedbackRow{feedbackRow(projectID, &sameBatchEvent, "with its event", now.Add(-10*time.Minute))}
	persistBatch(t, ctx, pool, sameBatch)

	if got := feedbackMessages(issueFeedback(t, ctx, pool, issueID)); len(got) != 2 || got[0] != "with its event" || got[1] != "after its event" {
		t.Fatalf("issue feedback before the late event = %v", got)
	}

	persistBatch(t, ctx, pool, feedbackEventBatch(projectID, fingerprint, laterEvent, now))

	page := issueFeedback(t, ctx, pool, issueID)
	if got := feedbackMessages(page); page.Total != 3 || len(got) != 3 || got[1] != "before its event" {
		t.Fatalf("issue feedback = %v (total %d), want the late event's feedback linked", got, page.Total)
	}
	if email := page.Items[0].ContactEmail; email == nil || *email != "jane@example.com" || *page.Items[0].IssueID != issueID {
		t.Fatalf("item = %+v", page.Items[0])
	}

	project, err := storagepostgres.NewFeedbackRepository(pool).ProjectFeedback(ctx, projectID, 2)
	if err != nil {
		t.Fatalf("ProjectFeedback: %v", err)
	}
	if got := feedbackMessages(project); project.Total != 5 || len(got) != 2 || got[0] != "with its event" || got[1] != "no event at all" {
		t.Fatalf("project feedback = %v (total %d)", got, project.Total)
	}
	if project.Items[1].IssueID != nil || project.Items[1].AssociatedEventID != nil {
		t.Fatalf("unlinked feedback = %+v", project.Items[1])
	}
}

// persistBatchHeldBeforeCommit persists batch while another transaction holds
// the issue_tag_values row of heldIssueID, so the batch stops at
// upsertTagValues: after its feedback and linking steps, before its commit.
// release lets it commit; wait returns its error.
func persistBatchHeldBeforeCommit(t *testing.T, ctx context.Context, pool *pgxpool.Pool, batch storage.Batch, heldIssueID int64) (release func(), wait func() error) {
	t.Helper()
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin holder: %v", err)
	}
	if _, err := holder.Exec(ctx, `SELECT 1 FROM issue_tag_values WHERE issue_id = $1 FOR UPDATE`, heldIssueID); err != nil {
		t.Fatalf("lock tag row: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- storagepostgres.NewEventSink(pool).PersistBatch(ctx, batch) }()
	deadline := time.Now().Add(10 * time.Second)
	for countRows(t, ctx, pool, `SELECT count(*) FROM pg_locks WHERE NOT granted`) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("batch never blocked on the held tag row")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return func() { _ = holder.Rollback(ctx) }, func() error { return <-done }
}

func taggedEventBatch(projectID int64, fingerprint string, eventID uuid.UUID, at time.Time) storage.Batch {
	batch := feedbackEventBatch(projectID, fingerprint, eventID, at)
	batch.Issues[0].Tags = []storage.TagDelta{{Key: "held", Value: "row", Count: 1, FirstSeen: at, LastSeen: at}}
	return batch
}

// TestFeedbackLinksWhenItsTransactionOverlapsTheEvents pins the race between
// two shards flushing at once: each transaction's linking statement runs
// before the other commits, so neither sees the other's row.
func TestFeedbackLinksWhenItsTransactionOverlapsTheEvents(t *testing.T) {
	cases := []struct {
		name             string
		eventCommitsLast bool
	}{
		{name: "event commits after the feedback", eventCommitsLast: true},
		{name: "feedback commits after the event", eventCommitsLast: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			ctx, pool, projectID := issueTestEnv(t)
			now := time.Now().UTC()
			eventID := uuid.New()
			fingerprint, other := hex64("race-event"), hex64("race-other")
			persistBatch(t, ctx, pool, taggedEventBatch(projectID, fingerprint, uuid.New(), now.Add(-time.Minute)))
			persistBatch(t, ctx, pool, taggedEventBatch(projectID, other, uuid.New(), now.Add(-time.Minute)))
			issueID := issueIDForFingerprint(t, ctx, pool, fingerprint)
			otherID := issueIDForFingerprint(t, ctx, pool, other)

			event := taggedEventBatch(projectID, fingerprint, eventID, now)
			feedbackOnly := storage.Batch{ProjectID: projectID, Feedback: []storage.FeedbackRow{feedbackRow(projectID, &eventID, "raced", now)}}
			first, second, heldIssueID := event, feedbackOnly, issueID
			if !testCase.eventCommitsLast {
				first = taggedEventBatch(projectID, other, uuid.New(), now)
				first.Feedback = feedbackOnly.Feedback
				second, heldIssueID = feedbackEventBatch(projectID, fingerprint, eventID, now), otherID
			}

			release, wait := persistBatchHeldBeforeCommit(t, ctx, pool, first, heldIssueID)
			persistBatch(t, ctx, pool, second)
			release()
			if err := wait(); err != nil {
				t.Fatalf("held batch: %v", err)
			}

			if got := feedbackMessages(issueFeedback(t, ctx, pool, issueID)); len(got) != 1 || got[0] != "raced" {
				t.Fatalf("issue feedback = %v, want the raced feedback linked", got)
			}
		})
	}
}

func TestFeedbackRetriedWithTheSameIDIsStoredOnce(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	row := feedbackRow(projectID, nil, "once", time.Now().UTC())
	persistBatch(t, ctx, pool, storage.Batch{ProjectID: projectID, Feedback: []storage.FeedbackRow{row}})
	retried := row
	retried.ReceivedAt = row.ReceivedAt.Add(time.Minute)
	persistBatch(t, ctx, pool, storage.Batch{ProjectID: projectID, Feedback: []storage.FeedbackRow{retried}})

	if stored := countRows(t, ctx, pool, `SELECT count(*) FROM user_feedback WHERE feedback_id = $1`, row.FeedbackID); stored != 1 {
		t.Fatalf("stored rows = %d, want 1", stored)
	}
}

func TestIssueFeedbackOutsideScopeIsNotFound(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	eventID := uuid.New()
	batch := feedbackEventBatch(projectID, hex64("feedback-scope"), eventID, time.Now().UTC())
	batch.Feedback = []storage.FeedbackRow{feedbackRow(projectID, &eventID, "private", time.Now().UTC())}
	persistBatch(t, ctx, pool, batch)
	issueID := issueIDForFingerprint(t, ctx, pool, hex64("feedback-scope"))
	repository := storagepostgres.NewFeedbackRepository(pool)

	if _, err := repository.IssueFeedback(ctx, access.Limited([]int64{projectID + 1}), issueID, 50); !errors.Is(err, issue.ErrNotFound) {
		t.Fatalf("foreign scope err = %v, want issue.ErrNotFound", err)
	}
	page, err := repository.IssueFeedback(ctx, access.Limited([]int64{projectID}), issueID, 50)
	if err != nil || page.Total != 1 {
		t.Fatalf("own scope page = %+v, err = %v", page, err)
	}
}

func TestMergedIssueTakesItsSourcesFeedbackAndDeletingItRemovesIt(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	now := time.Now().UTC()
	sourceEvent, targetEvent := uuid.New(), uuid.New()
	source := feedbackEventBatch(projectID, hex64("feedback-source"), sourceEvent, now)
	source.Feedback = []storage.FeedbackRow{feedbackRow(projectID, &sourceEvent, "on source", now)}
	persistBatch(t, ctx, pool, source)
	target := feedbackEventBatch(projectID, hex64("feedback-target"), targetEvent, now)
	target.Feedback = []storage.FeedbackRow{feedbackRow(projectID, &targetEvent, "on target", now)}
	persistBatch(t, ctx, pool, target)
	sourceID := issueIDForFingerprint(t, ctx, pool, hex64("feedback-source"))
	targetID := issueIDForFingerprint(t, ctx, pool, hex64("feedback-target"))
	issues := storagepostgres.NewIssueRepository(pool)

	if _, err := issues.MergeIssue(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, sourceID, targetID); err != nil {
		t.Fatalf("MergeIssue: %v", err)
	}
	if page := issueFeedback(t, ctx, pool, targetID); page.Total != 2 {
		t.Fatalf("target feedback after merge = %v", feedbackMessages(page))
	}

	if deleted, err := issues.DeleteIssues(ctx, access.Unrestricted(), []int64{targetID}); err != nil || deleted != 1 {
		t.Fatalf("DeleteIssues = %d, %v", deleted, err)
	}
	if left := countRows(t, ctx, pool, `SELECT count(*) FROM user_feedback WHERE project_id = $1`, projectID); left != 0 {
		t.Fatalf("feedback left after deleting its issue = %d, want 0", left)
	}
}

func TestFeedbackRetentionFollowsTheEventRetention(t *testing.T) {
	ctx, pool, _ := issueTestEnv(t)
	store := storagepostgres.NewRetentionStore(pool)

	if drifts, err := store.Drift(ctx, []storagepostgres.RetentionPolicy{storagepostgres.FeedbackRetention(30)}); err != nil || len(drifts) != 0 {
		t.Fatalf("drift against the migration's policy = %#v, error = %v", drifts, err)
	}
	if _, err := store.Reconcile(ctx, []storagepostgres.RetentionPolicy{storagepostgres.FeedbackRetention(14)}); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if _, dropAfter := retentionJob(t, ctx, pool, "user_feedback"); dropAfter != 14*24*time.Hour {
		t.Fatalf("user_feedback drop_after = %s, want 14 days", dropAfter)
	}
}
