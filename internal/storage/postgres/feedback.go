package postgres

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/feedback"
	"github.com/ramilS/faultline/internal/storage"
)

// feedbackEventLookback bounds how far before a feedback's receipt its
// associated event is looked up in the events hypertable, which has no index
// on event_id. An event that arrives after the feedback links it instead, in
// linkFeedbackToEvents.
const feedbackEventLookback = 24 * time.Hour

// feedbackLinkWindow bounds how old an unlinked feedback may be for a newly
// stored event to claim it, so the update touches only recent chunks.
const feedbackLinkWindow = 7 * 24 * time.Hour

// pendingFeedback is the stored feedback whose associated event was not
// found when it was inserted.
type pendingFeedback struct {
	ids   []pgtype.UUID
	since time.Time
}

// insertFeedback stores the batch's feedback, skipping a feedback id the
// project already holds (a retried or replayed envelope), and resolves each
// one's issue from its associated event. It runs after copyEvents, so an event
// from the same batch is found too. An event another transaction has not
// committed yet is not; that feedback is returned for linkPendingFeedback.
func insertFeedback(ctx context.Context, tx pgx.Tx, batch storage.Batch) (pendingFeedback, error) {
	if len(batch.Feedback) == 0 {
		return pendingFeedback{}, nil
	}
	count := len(batch.Feedback)
	var (
		ids          = make([]pgtype.UUID, count)
		associated   = make([]pgtype.UUID, count)
		receivedAt   = make([]time.Time, count)
		sources      = make([]string, count)
		names        = make([]*string, count)
		emails       = make([]*string, count)
		messages     = make([]string, count)
		urls         = make([]*string, count)
		environments = make([]*string, count)
		releases     = make([]*string, count)
	)
	for index, row := range batch.Feedback {
		ids[index] = pgtype.UUID{Bytes: row.FeedbackID, Valid: true}
		if row.AssociatedEventID != nil {
			associated[index] = pgtype.UUID{Bytes: *row.AssociatedEventID, Valid: true}
		}
		receivedAt[index] = row.ReceivedAt
		sources[index] = row.Source
		names[index] = row.Name
		emails[index] = row.ContactEmail
		messages[index] = row.Message
		urls[index] = row.URL
		environments[index] = row.Environment
		releases[index] = row.Release
	}
	since := slices.MinFunc(receivedAt, func(a, b time.Time) int { return a.Compare(b) }).Add(-feedbackEventLookback)
	rows, err := tx.Query(ctx, `
		INSERT INTO user_feedback (project_id, feedback_id, associated_event_id, issue_id, received_at,
		                           source, name, contact_email, message, url, environment, release)
		SELECT $1, f.feedback_id, f.associated_event_id,
		       (SELECT e.issue_id FROM events e
		        WHERE e.project_id = $1 AND e.event_id = f.associated_event_id AND e.received_at >= $12
		          AND EXISTS (SELECT 1 FROM issues WHERE issues.id = e.issue_id)
		        ORDER BY e.received_at DESC LIMIT 1),
		       f.received_at, f.source, f.name, f.contact_email, f.message, f.url, f.environment, f.release
		FROM unnest($2::uuid[], $3::uuid[], $4::timestamptz[], $5::text[], $6::text[], $7::text[],
		            $8::text[], $9::text[], $10::text[], $11::text[])
		     AS f(feedback_id, associated_event_id, received_at, source, name, contact_email, message, url, environment, release)
		WHERE NOT EXISTS (
		    SELECT 1 FROM user_feedback existing
		    WHERE existing.project_id = $1 AND existing.feedback_id = f.feedback_id AND existing.received_at >= $12
		)
		RETURNING feedback_id, issue_id IS NULL AND associated_event_id IS NOT NULL
	`, batch.ProjectID, ids, associated, receivedAt, sources, names, emails, messages, urls, environments, releases, since)
	if err != nil {
		return pendingFeedback{}, fmt.Errorf("insert user feedback: %w", err)
	}
	pending := pendingFeedback{since: since}
	for rows.Next() {
		var (
			id       pgtype.UUID
			unlinked bool
		)
		if err := rows.Scan(&id, &unlinked); err != nil {
			rows.Close()
			return pendingFeedback{}, fmt.Errorf("insert user feedback: %w", err)
		}
		if unlinked {
			pending.ids = append(pending.ids, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return pendingFeedback{}, fmt.Errorf("insert user feedback: %w", err)
	}
	return pending, nil
}

type execer interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

// linkPendingFeedback retries the event lookup for feedback whose event was
// not visible when it was inserted. It runs after the feedback's transaction
// commits, as linkFeedbackToEvents does after the event's: whichever of the
// two commits last sees the other's row.
func linkPendingFeedback(ctx context.Context, db execer, projectID int64, pending pendingFeedback) error {
	if len(pending.ids) == 0 {
		return nil
	}
	if _, err := db.Exec(ctx, `
		UPDATE user_feedback f SET issue_id = (
		    SELECT e.issue_id FROM events e
		    WHERE e.project_id = $1 AND e.event_id = f.associated_event_id AND e.received_at >= $3
		      AND EXISTS (SELECT 1 FROM issues WHERE issues.id = e.issue_id)
		    ORDER BY e.received_at DESC LIMIT 1)
		WHERE f.project_id = $1 AND f.feedback_id = ANY($2) AND f.issue_id IS NULL AND f.received_at >= $3
	`, projectID, pending.ids, pending.since); err != nil {
		return fmt.Errorf("link pending user feedback: %w", err)
	}
	return nil
}

// linkFeedbackToEvents gives the batch's events' issues to feedback that
// arrived before its event and is still unlinked. It runs after the events'
// transaction commits; see linkPendingFeedback.
func linkFeedbackToEvents(ctx context.Context, db execer, batch storage.Batch, issueIDs map[string]int64) error {
	if len(batch.Events) == 0 {
		return nil
	}
	eventIDs := make([]pgtype.UUID, len(batch.Events))
	eventIssues := make([]int64, len(batch.Events))
	earliest := batch.Events[0].ReceivedAt
	for index, event := range batch.Events {
		eventIDs[index] = pgtype.UUID{Bytes: event.EventID, Valid: true}
		eventIssues[index] = issueIDs[event.Fingerprint]
		if event.ReceivedAt.Before(earliest) {
			earliest = event.ReceivedAt
		}
	}
	if _, err := db.Exec(ctx, `
		UPDATE user_feedback f SET issue_id = e.issue_id
		FROM unnest($2::uuid[], $3::bigint[]) AS e(event_id, issue_id)
		WHERE f.project_id = $1 AND f.issue_id IS NULL AND f.associated_event_id = e.event_id AND f.received_at >= $4
	`, batch.ProjectID, eventIDs, eventIssues, earliest.Add(-feedbackLinkWindow)); err != nil {
		return fmt.Errorf("link user feedback to events: %w", err)
	}
	return nil
}

type FeedbackRepository struct {
	pool *pgxpool.Pool
}

var _ feedback.Repository = (*FeedbackRepository)(nil)

func NewFeedbackRepository(pool *pgxpool.Pool) *FeedbackRepository {
	return &FeedbackRepository{pool: pool}
}

const feedbackColumns = `feedback_id, associated_event_id, issue_id, received_at, source, name, contact_email, message, url, environment, release`

func (repository *FeedbackRepository) IssueFeedback(ctx context.Context, scope access.Scope, issueID int64, limit int) (feedback.Page, error) {
	predicate, scopeArgs := scopePredicate(scope, "project_id", 2)
	var exists bool
	err := repository.pool.QueryRow(ctx, `SELECT true FROM issues WHERE id = $1`+predicate, append([]any{issueID}, scopeArgs...)...).Scan(&exists)
	if err != nil {
		return feedback.Page{}, translateIssueError("issue feedback", err)
	}
	return repository.page(ctx, "issue_id = $1", issueID, limit)
}

// ProjectFeedback returns the project's newest feedback, linked to an issue or
// not. The caller has already checked the project is in scope.
func (repository *FeedbackRepository) ProjectFeedback(ctx context.Context, projectID int64, limit int) (feedback.Page, error) {
	return repository.page(ctx, "project_id = $1", projectID, limit)
}

func (repository *FeedbackRepository) page(ctx context.Context, condition string, id int64, limit int) (feedback.Page, error) {
	var total int64
	if err := repository.pool.QueryRow(ctx, `SELECT count(*) FROM user_feedback WHERE `+condition, id).Scan(&total); err != nil {
		return feedback.Page{}, fmt.Errorf("count user feedback: %w", err)
	}
	rows, err := repository.pool.Query(ctx, `
		SELECT `+feedbackColumns+` FROM user_feedback WHERE `+condition+`
		ORDER BY received_at DESC, feedback_id DESC
		LIMIT $2
	`, id, limit)
	if err != nil {
		return feedback.Page{}, fmt.Errorf("list user feedback: %w", err)
	}
	defer rows.Close()
	items := make([]feedback.Feedback, 0, limit)
	for rows.Next() {
		var (
			item       feedback.Feedback
			feedbackID pgtype.UUID
			associated pgtype.UUID
		)
		if err := rows.Scan(&feedbackID, &associated, &item.IssueID, &item.ReceivedAt, &item.Source, &item.Name,
			&item.ContactEmail, &item.Message, &item.URL, &item.Environment, &item.Release); err != nil {
			return feedback.Page{}, fmt.Errorf("scan user feedback: %w", err)
		}
		item.FeedbackID = feedbackID.Bytes
		if associated.Valid {
			eventID := uuid.UUID(associated.Bytes)
			item.AssociatedEventID = &eventID
		}
		item.ReceivedAt = item.ReceivedAt.UTC()
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return feedback.Page{}, fmt.Errorf("iterate user feedback: %w", err)
	}
	return feedback.Page{Items: items, Total: total}, nil
}
