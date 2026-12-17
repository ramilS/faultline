package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/tracker"
)

// selectTrackerLinks takes the age in seconds at which a pending link is stale
// as $1.
const selectTrackerLinks = `
	SELECT l.id, COALESCE(l.integration_id, 0), COALESCE(t.name, ''), COALESCE(t.kind, ''), COALESCE(t.settings->'icon', '{}'),
		l.external_id, l.external_url, l.state, l.state = 'pending' AND l.created_at < now() - make_interval(secs => $1), l.merged_from_issue_id IS NOT NULL, l.created_at
	FROM issue_tracker_links l LEFT JOIN tracker_integrations t ON t.id = l.integration_id`

// trackerServesIssue matches the enabled integrations t of issue i's project.
const trackerServesIssue = `t.enabled AND (t.project_id = i.project_id OR t.project_id IS NULL AND (t.all_projects OR EXISTS (
	SELECT 1 FROM tracker_integration_projects ip WHERE ip.integration_id = t.id AND ip.project_id = i.project_id)))`

type trackerLinkRepository struct{ pool *pgxpool.Pool }

func NewTrackerLinkRepository(pool *pgxpool.Pool) tracker.LinkRepository {
	return &trackerLinkRepository{pool: pool}
}

func scanTrackerLink(row pgx.CollectableRow) (tracker.Link, error) {
	var link tracker.Link
	err := row.Scan(&link.ID, &link.IntegrationID, &link.IntegrationName, &link.Kind, &link.Icon,
		&link.ExternalID, &link.ExternalURL, &link.State, &link.Stale, &link.Merged, &link.CreatedAt)
	return link, err
}

func (repository *trackerLinkRepository) Links(ctx context.Context, issueID int64, pendingTTL time.Duration) ([]tracker.Link, error) {
	rows, err := repository.pool.Query(ctx, selectTrackerLinks+` WHERE l.issue_id = $2 ORDER BY l.id`, pendingTTL.Seconds(), issueID)
	if err != nil {
		return nil, fmt.Errorf("query tracker links: %w", err)
	}
	links, err := pgx.CollectRows(rows, scanTrackerLink)
	if err != nil {
		return nil, fmt.Errorf("read tracker links: %w", err)
	}
	return links, nil
}

func (repository *trackerLinkRepository) Choices(ctx context.Context, issueID int64) ([]tracker.Choice, error) {
	rows, err := repository.pool.Query(ctx, `
		SELECT t.id, t.name, t.kind, COALESCE(t.settings->'icon', '{}'), t.project_id IS NULL
		FROM issues i JOIN tracker_integrations t ON `+trackerServesIssue+`
		WHERE i.id = $1 AND i.merged_into_id IS NULL
		ORDER BY t.project_id IS NULL, t.name`, issueID)
	if err != nil {
		return nil, fmt.Errorf("query trackers of issue: %w", err)
	}
	choices, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (tracker.Choice, error) {
		var choice tracker.Choice
		err := row.Scan(&choice.ID, &choice.Name, &choice.Kind, &choice.Icon, &choice.Instance)
		return choice, err
	})
	if err != nil {
		return nil, fmt.Errorf("read trackers of issue: %w", err)
	}
	return choices, nil
}

func (repository *trackerLinkRepository) Reserve(ctx context.Context, issueID, integrationID, userID int64, pendingTTL time.Duration) (tracker.Reservation, error) {
	var reservation tracker.Reservation
	err := pgx.BeginFunc(ctx, repository.pool, func(tx pgx.Tx) error {
		projectName, err := lockLinkableIssue(ctx, tx, issueID)
		if err != nil {
			return err
		}
		reservation.ProjectName = projectName
		if reservation.Destination, err = servingTracker(ctx, tx, issueID, integrationID); err != nil {
			return err
		}
		if err := dropStaleLink(ctx, tx, issueID, integrationID, pendingTTL); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO issue_tracker_links (issue_id, integration_id, state, created_by) VALUES ($1, $2, 'pending', $3)
			ON CONFLICT DO NOTHING RETURNING id`, issueID, integrationID, userID).Scan(&reservation.LinkID)
		if errors.Is(err, pgx.ErrNoRows) {
			return existingLink(ctx, tx, issueID, integrationID, "", pendingTTL)
		}
		if err != nil {
			return fmt.Errorf("insert tracker link: %w", err)
		}
		return nil
	})
	if err != nil {
		return tracker.Reservation{}, err
	}
	return reservation, nil
}

// lockLinkableIssue keeps the issue from being merged away until the link is
// written: a link added to a merged issue would never be seen.
func lockLinkableIssue(ctx context.Context, tx pgx.Tx, issueID int64) (string, error) {
	var projectName string
	err := tx.QueryRow(ctx, `
		SELECT p.name FROM issues i JOIN projects p ON p.id = i.project_id
		WHERE i.id = $1 AND i.merged_into_id IS NULL FOR KEY SHARE OF i`, issueID).Scan(&projectName)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", tracker.ErrIssueNotFound
	}
	if err != nil {
		return "", fmt.Errorf("lock issue for tracker link: %w", err)
	}
	return projectName, nil
}

func servingTracker(ctx context.Context, tx pgx.Tx, issueID, integrationID int64) (tracker.Destination, error) {
	var destination tracker.Destination
	err := tx.QueryRow(ctx, `
		SELECT t.kind, t.target, t.secret, t.headers, t.body_template, t.settings
		FROM issues i JOIN tracker_integrations t ON `+trackerServesIssue+`
		WHERE i.id = $1 AND t.id = $2 FOR KEY SHARE OF t`, issueID, integrationID).
		Scan(&destination.Kind, &destination.Target, &destination.Secret, &destination.Headers, &destination.BodyTemplate, &destination.Settings)
	if errors.Is(err, pgx.ErrNoRows) {
		return tracker.Destination{}, tracker.ErrIntegrationNotFound
	}
	if err != nil {
		return tracker.Destination{}, fmt.Errorf("read tracker of issue: %w", err)
	}
	return destination, nil
}

func dropStaleLink(ctx context.Context, tx pgx.Tx, issueID, integrationID int64, pendingTTL time.Duration) error {
	if _, err := tx.Exec(ctx, `
		DELETE FROM issue_tracker_links
		WHERE issue_id = $1 AND integration_id = $2 AND state = 'pending' AND merged_from_issue_id IS NULL
			AND created_at < now() - make_interval(secs => $3)`, issueID, integrationID, pendingTTL.Seconds()); err != nil {
		return fmt.Errorf("drop stale tracker link: %w", err)
	}
	return nil
}

func existingLink(ctx context.Context, tx pgx.Tx, issueID, integrationID int64, taskURL string, pendingTTL time.Duration) error {
	rows, err := tx.Query(ctx, selectTrackerLinks+`
		WHERE l.issue_id = $2 AND (l.integration_id = $3 AND l.merged_from_issue_id IS NULL OR $4 <> '' AND l.external_url = $4)
		ORDER BY l.external_url = $4 DESC, l.id LIMIT 1`, pendingTTL.Seconds(), issueID, integrationID, taskURL)
	if err != nil {
		return fmt.Errorf("query existing tracker link: %w", err)
	}
	link, err := pgx.CollectExactlyOneRow(rows, scanTrackerLink)
	if err != nil {
		return fmt.Errorf("read existing tracker link: %w", err)
	}
	return &tracker.LinkExistsError{Link: link}
}

func (repository *trackerLinkRepository) Complete(ctx context.Context, linkID int64, ref tracker.ExternalRef) (tracker.Link, error) {
	link, err := repository.complete(ctx, linkID, ref)
	if violation, ok := errors.AsType[*pgconn.PgError](err); !ok || violation.Code != "23505" {
		return link, err
	}
	rows, err := repository.pool.Query(ctx, `
		WITH reserved AS (DELETE FROM issue_tracker_links WHERE id = $2 RETURNING issue_id)
		`+selectTrackerLinks+` JOIN reserved ON reserved.issue_id = l.issue_id WHERE l.external_url = $3`, 0, linkID, ref.URL)
	if err != nil {
		return tracker.Link{}, fmt.Errorf("replace reserved tracker link: %w", err)
	}
	link, err = pgx.CollectExactlyOneRow(rows, scanTrackerLink)
	if err != nil {
		return tracker.Link{}, fmt.Errorf("read tracker link with the task's url: %w", err)
	}
	return link, nil
}

func (repository *trackerLinkRepository) complete(ctx context.Context, linkID int64, ref tracker.ExternalRef) (tracker.Link, error) {
	var link tracker.Link
	err := pgx.BeginFunc(ctx, repository.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE issue_tracker_links SET state = 'linked', external_id = $2, external_url = $3, updated_at = now()
			WHERE id = $1`, linkID, ref.ID, ref.URL)
		if err != nil {
			return fmt.Errorf("complete tracker link: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return tracker.ErrLinkNotFound
		}
		link, err = trackerLinkByID(ctx, tx, linkID)
		return err
	})
	return link, err
}

func trackerLinkByID(ctx context.Context, tx pgx.Tx, linkID int64) (tracker.Link, error) {
	rows, err := tx.Query(ctx, selectTrackerLinks+` WHERE l.id = $2`, 0, linkID)
	if err != nil {
		return tracker.Link{}, fmt.Errorf("query tracker link: %w", err)
	}
	link, err := pgx.CollectExactlyOneRow(rows, scanTrackerLink)
	if err != nil {
		return tracker.Link{}, fmt.Errorf("read tracker link: %w", err)
	}
	return link, nil
}

func (repository *trackerLinkRepository) Release(ctx context.Context, linkID int64) error {
	if _, err := repository.pool.Exec(ctx, `DELETE FROM issue_tracker_links WHERE id = $1 AND state = 'pending'`, linkID); err != nil {
		return fmt.Errorf("delete pending tracker link: %w", err)
	}
	return nil
}

func (repository *trackerLinkRepository) Attach(ctx context.Context, issueID, integrationID, userID int64, taskURL string, pendingTTL time.Duration) (tracker.Link, error) {
	var link tracker.Link
	err := pgx.BeginFunc(ctx, repository.pool, func(tx pgx.Tx) error {
		if _, err := lockLinkableIssue(ctx, tx, issueID); err != nil {
			return err
		}
		if integrationID != 0 {
			if _, err := servingTracker(ctx, tx, issueID, integrationID); err != nil {
				return err
			}
			if err := dropStaleLink(ctx, tx, issueID, integrationID, pendingTTL); err != nil {
				return err
			}
		}
		var linkID int64
		err := tx.QueryRow(ctx, `
			INSERT INTO issue_tracker_links (issue_id, integration_id, state, external_url, created_by)
			VALUES ($1, NULLIF($2::bigint, 0), 'linked', $3, $4)
			ON CONFLICT DO NOTHING RETURNING id`, issueID, integrationID, taskURL, userID).Scan(&linkID)
		if errors.Is(err, pgx.ErrNoRows) {
			return existingLink(ctx, tx, issueID, integrationID, taskURL, pendingTTL)
		}
		if err != nil {
			return fmt.Errorf("insert attached tracker link: %w", err)
		}
		link, err = trackerLinkByID(ctx, tx, linkID)
		return err
	})
	if err != nil {
		return tracker.Link{}, err
	}
	return link, nil
}

// Unlink refuses a task that is still being created: dropping its reservation
// would let a second one be created beside it.
func (repository *trackerLinkRepository) Unlink(ctx context.Context, issueID, linkID int64, pendingTTL time.Duration) error {
	tag, err := repository.pool.Exec(ctx, `
		DELETE FROM issue_tracker_links
		WHERE id = $1 AND issue_id = $2 AND (state = 'linked' OR created_at < now() - make_interval(secs => $3))`, linkID, issueID, pendingTTL.Seconds())
	if err != nil {
		return fmt.Errorf("delete tracker link: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	var pending bool
	if err := repository.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM issue_tracker_links WHERE id = $1 AND issue_id = $2)`, linkID, issueID).Scan(&pending); err != nil {
		return fmt.Errorf("find tracker link: %w", err)
	}
	if pending {
		return tracker.ErrLinkPending
	}
	return tracker.ErrLinkNotFound
}

// moveTrackerLinks gives the target of a merge the tasks of its source. A task
// both issues have stays once.
func moveTrackerLinks(ctx context.Context, tx pgx.Tx, sourceID, targetID int64) error {
	if _, err := tx.Exec(ctx, `
		DELETE FROM issue_tracker_links source USING issue_tracker_links target
		WHERE source.issue_id = $1 AND target.issue_id = $2 AND source.external_url <> '' AND source.external_url = target.external_url
	`, sourceID, targetID); err != nil {
		return fmt.Errorf("drop duplicate tracker links: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE issue_tracker_links SET issue_id = $2, merged_from_issue_id = $1 WHERE issue_id = $1`, sourceID, targetID); err != nil {
		return fmt.Errorf("move tracker links: %w", err)
	}
	return nil
}
