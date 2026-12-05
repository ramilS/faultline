package postgres

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/grouping"
	"github.com/ramilS/faultline/internal/issue"
)

// eventPurgeSlice matches the events hypertable's chunk_time_interval, so one
// slice touches at most two chunks.
const eventPurgeSlice = 6 * time.Hour

type deletedIssue struct {
	id        int64
	projectID int64
	live      bool
}

func (repository *issueRepository) DeleteIssues(ctx context.Context, scope access.Scope, ids []int64) (int, error) {
	tx, err := repository.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin delete issues: %w", err)
	}
	defer tx.Rollback(ctx)

	deleted, projects, err := deleteIssueRows(ctx, tx, scope, ids)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit delete issues: %w", err)
	}
	repository.invalidateRules(projects)
	return deleted, nil
}

func (repository *issueRepository) DeleteMatching(ctx context.Context, filters issue.ListFilters, limit int) (issue.DeleteResult, error) {
	filters.Cursor = nil
	query, args, err := buildFilteredIssueQuery(filters, "i.id")
	if err != nil {
		return issue.DeleteResult{}, err
	}
	limit = max(limit, 1)
	args = append(args, limit+1)
	query += " ORDER BY i.id LIMIT $" + strconv.Itoa(len(args))

	tx, err := repository.pool.Begin(ctx)
	if err != nil {
		return issue.DeleteResult{}, fmt.Errorf("begin delete matching issues: %w", err)
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return issue.DeleteResult{}, translateIssueError("select matching issues", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return issue.DeleteResult{}, translateIssueError("select matching issues", err)
	}
	if len(ids) == 0 {
		if err := repository.requireProjectInScope(ctx, filters.Scope, filters.ProjectSlug); err != nil {
			return issue.DeleteResult{}, err
		}
		return issue.DeleteResult{}, nil
	}
	hasMore := len(ids) > limit
	ids = ids[:min(len(ids), limit)]

	deleted, projects, err := deleteIssueRows(ctx, tx, filters.Scope, ids)
	if err != nil {
		return issue.DeleteResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return issue.DeleteResult{}, fmt.Errorf("commit delete matching issues: %w", err)
	}
	repository.invalidateRules(projects)
	return issue.DeleteResult{Deleted: deleted, HasMore: hasMore}, nil
}

func (repository *issueRepository) invalidateRules(projectIDs []int64) {
	if repository.invalidator == nil {
		return
	}
	for _, projectID := range projectIDs {
		repository.invalidator.Invalidate(projectID)
	}
}

// deleteIssueRows deletes the live issues among ids that scope reaches, the
// tombstones merged into them, and the grouping rules MergeIssue created to
// route fingerprints onto them, so that a later event with one of their
// fingerprints opens a new issue. It returns the number of live issues
// deleted and the projects whose grouping rules changed.
func deleteIssueRows(ctx context.Context, tx pgx.Tx, scope access.Scope, ids []int64) (int, []int64, error) {
	issues, err := lockIssuesForDeletion(ctx, tx, scope, ids)
	if err != nil {
		return 0, nil, err
	}
	var (
		allIDs, projectIDs []int64
		liveCount          int
		templates          = map[int64][]string{}
	)
	for _, row := range issues {
		allIDs = append(allIDs, row.id)
		projectIDs = append(projectIDs, row.projectID)
		if row.live {
			liveCount++
			templates[row.projectID] = append(templates[row.projectID], grouping.MergeTemplate(row.id))
		}
	}
	if liveCount == 0 {
		return 0, nil, nil
	}

	changedProjects := slices.Sorted(maps.Keys(templates))
	for _, projectID := range changedProjects {
		if err := lockProjectForRuleMutation(ctx, tx, projectID); err != nil {
			return 0, nil, fmt.Errorf("delete issues: lock project for grouping rule mutation: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM grouping_rules WHERE project_id = $1 AND template = ANY($2)
		`, projectID, templates[projectID]); err != nil {
			return 0, nil, fmt.Errorf("delete issues: delete merge rules: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO issue_event_purges (issue_id, project_id)
		SELECT * FROM unnest($1::bigint[], $2::bigint[])
		ON CONFLICT (issue_id) DO NOTHING
	`, allIDs, projectIDs); err != nil {
		return 0, nil, fmt.Errorf("delete issues: queue event purge: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM user_feedback WHERE issue_id = ANY($1)`, allIDs); err != nil {
		return 0, nil, fmt.Errorf("delete issues: delete user feedback: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM issues WHERE id = ANY($1)`, allIDs); err != nil {
		return 0, nil, fmt.Errorf("delete issues: %w", err)
	}
	return liveCount, changedProjects, nil
}

// lockIssuesForDeletion locks the live issues among ids together with the
// tombstones merged into them, in ascending id order as
// lockMergeParticipants does. A second pass picks up a tombstone whose merge
// committed while the first statement waited on its target's lock.
func lockIssuesForDeletion(ctx context.Context, tx pgx.Tx, scope access.Scope, ids []int64) ([]deletedIssue, error) {
	predicate, scopeArgs := scopePredicate(scope, "project_id", 2)
	rows, err := tx.Query(ctx, `
		SELECT id, project_id, merged_into_id IS NULL
		FROM issues
		WHERE ((id = ANY($1) AND merged_into_id IS NULL) OR merged_into_id = ANY($1))`+predicate+`
		ORDER BY id
		FOR UPDATE
	`, append([]any{ids}, scopeArgs...)...)
	if err != nil {
		return nil, translateIssueError("delete issues: lock", err)
	}
	locked, err := pgx.CollectRows(rows, scanDeletedIssue)
	if err != nil {
		return nil, translateIssueError("delete issues: lock", err)
	}

	var liveIDs, lockedIDs []int64
	for _, row := range locked {
		lockedIDs = append(lockedIDs, row.id)
		if row.live {
			liveIDs = append(liveIDs, row.id)
		}
	}
	if len(liveIDs) == 0 {
		return nil, nil
	}
	rows, err = tx.Query(ctx, `
		SELECT id, project_id, false
		FROM issues
		WHERE merged_into_id = ANY($1) AND id <> ALL($2)
		ORDER BY id
		FOR UPDATE
	`, liveIDs, lockedIDs)
	if err != nil {
		return nil, translateIssueError("delete issues: lock late tombstones", err)
	}
	late, err := pgx.CollectRows(rows, scanDeletedIssue)
	if err != nil {
		return nil, translateIssueError("delete issues: lock late tombstones", err)
	}

	return append(locked, late...), nil
}

func scanDeletedIssue(row pgx.CollectableRow) (deletedIssue, error) {
	var scanned deletedIssue
	err := row.Scan(&scanned.id, &scanned.projectID, &scanned.live)
	return scanned, err
}

type issueEventPurgeStore struct {
	pool *pgxpool.Pool
}

var _ issue.EventPurgeStore = (*issueEventPurgeStore)(nil)

func NewIssueEventPurgeStore(pool *pgxpool.Pool) issue.EventPurgeStore {
	return &issueEventPurgeStore{pool: pool}
}

// PurgeNextSlice deletes the oldest eventPurgeSlice of one deleted issue's
// events, or forgets the issue once none are left. SKIP LOCKED lets several
// instances purge different issues at once.
func (store *issueEventPurgeStore) PurgeNextSlice(ctx context.Context) (bool, error) {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin purge issue events: %w", err)
	}
	defer tx.Rollback(ctx)

	var issueID, projectID int64
	err = tx.QueryRow(ctx, `
		SELECT issue_id, project_id FROM issue_event_purges
		ORDER BY requested_at, issue_id
		LIMIT 1
		FOR UPDATE SKIP LOCKED
	`).Scan(&issueID, &projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("claim issue event purge: %w", err)
	}

	var oldest *time.Time
	if err := tx.QueryRow(ctx, `
		SELECT min(received_at) FROM events WHERE project_id = $1 AND issue_id = $2
	`, projectID, issueID).Scan(&oldest); err != nil {
		return false, fmt.Errorf("find oldest event of deleted issue %d: %w", issueID, err)
	}
	if oldest == nil {
		if _, err := tx.Exec(ctx, `DELETE FROM issue_event_purges WHERE issue_id = $1`, issueID); err != nil {
			return false, fmt.Errorf("finish event purge of deleted issue %d: %w", issueID, err)
		}
	} else {
		if _, err := tx.Exec(ctx, `
			DELETE FROM events WHERE project_id = $1 AND issue_id = $2 AND received_at < $3
		`, projectID, issueID, oldest.Add(eventPurgeSlice)); err != nil {
			return false, fmt.Errorf("purge events of deleted issue %d: %w", issueID, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit issue event purge: %w", err)
	}
	return true, nil
}
