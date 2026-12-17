package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/outbound"
	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/tracker"
)

const trackerIntegrationColumns = `
	id, COALESCE(project_id, 0), name, kind, target, secret <> '', body_template,
	ARRAY(SELECT header->>'name' FROM jsonb_array_elements(headers) WITH ORDINALITY AS listed(header, position) ORDER BY position),
	settings, enabled, all_projects,
	ARRAY(SELECT p.slug FROM tracker_integration_projects ip JOIN projects p ON p.id = ip.project_id WHERE ip.integration_id = tracker_integrations.id ORDER BY p.slug),
	created_at`

// instanceTrackersLockClassID serializes creating instance integrations, which
// have no project row to lock; see groupingRuleLockClassID.
const instanceTrackersLockClassID int32 = 0x7472_6b00

// trackerInScope matches the integrations of project $1, or the instance's when
// $1 is tracker.InstanceScope.
const trackerInScope = `(project_id = $1 OR ($1 = 0 AND project_id IS NULL))`

type trackerIntegrationRepository struct{ pool *pgxpool.Pool }

func NewTrackerIntegrationRepository(pool *pgxpool.Pool) tracker.IntegrationRepository {
	return &trackerIntegrationRepository{pool: pool}
}

func (repository *trackerIntegrationRepository) List(ctx context.Context, projectID int64) ([]tracker.Integration, error) {
	rows, err := repository.pool.Query(ctx, `SELECT `+trackerIntegrationColumns+` FROM tracker_integrations WHERE `+trackerInScope+` ORDER BY id`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list tracker integrations: %w", err)
	}
	integrations, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (tracker.Integration, error) {
		var integration tracker.Integration
		err := row.Scan(trackerIntegrationTargets(&integration)...)
		return integration, err
	})
	if err != nil {
		return nil, fmt.Errorf("read tracker integrations: %w", err)
	}
	return integrations, nil
}

func (repository *trackerIntegrationRepository) Get(ctx context.Context, projectID, integrationID int64) (tracker.Integration, tracker.Destination, error) {
	return trackerWithDestination(ctx, repository.pool, projectID, integrationID)
}

func trackerWithDestination(ctx context.Context, queries rowQuerier, projectID, integrationID int64) (tracker.Integration, tracker.Destination, error) {
	var (
		integration tracker.Integration
		secret      string
		headers     []outbound.Header
	)
	err := queries.QueryRow(ctx, `SELECT `+trackerIntegrationColumns+`, secret, headers FROM tracker_integrations WHERE `+trackerInScope+` AND id = $2`, projectID, integrationID).
		Scan(append(trackerIntegrationTargets(&integration), &secret, &headers)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return tracker.Integration{}, tracker.Destination{}, tracker.ErrIntegrationNotFound
	}
	if err != nil {
		return tracker.Integration{}, tracker.Destination{}, fmt.Errorf("get tracker integration: %w", err)
	}
	return integration, tracker.Destination{
		Kind: integration.Kind, Target: integration.Target, Secret: secret, Headers: headers,
		BodyTemplate: integration.BodyTemplate, Settings: integration.Settings,
	}, nil
}

func (repository *trackerIntegrationRepository) Create(ctx context.Context, projectID int64, input tracker.IntegrationInput) (tracker.Integration, error) {
	var created tracker.Integration
	err := pgx.BeginFunc(ctx, repository.pool, func(tx pgx.Tx) error {
		count, err := lockTrackerCount(ctx, tx, projectID)
		if err != nil {
			return err
		}
		if count >= tracker.MaxIntegrations {
			return tracker.ErrTooManyIntegrations
		}
		headers, err := encodeHeaders(input.Headers)
		if err != nil {
			return err
		}
		var integrationID int64
		err = tx.QueryRow(ctx, `
			INSERT INTO tracker_integrations (project_id, name, kind, target, secret, headers, body_template, settings, enabled, all_projects)
			VALUES (NULLIF($1::bigint, 0), $2, $3, $4, $5, COALESCE($6::jsonb, '[]'), $7, $8, $9, $10)
			RETURNING id`,
			projectID, input.Name, string(input.Kind), input.Target, valueOrEmpty(input.Secret), headers,
			input.BodyTemplate, input.Settings, input.Enabled, input.AllProjects,
		).Scan(&integrationID)
		if err != nil {
			return trackerWriteError("insert tracker integration", err)
		}
		if err := linkTrackerProjects(ctx, tx, integrationID, input.Projects); err != nil {
			return err
		}
		created, _, err = trackerWithDestination(ctx, tx, projectID, integrationID)
		return err
	})
	if err != nil {
		return tracker.Integration{}, err
	}
	return created, nil
}

// lockTrackerCount locks the project row before counting, as
// notificationChannelRepository.Create does, so that two concurrent creates
// cannot both see room for one more.
func lockTrackerCount(ctx context.Context, tx pgx.Tx, projectID int64) (int, error) {
	if projectID == tracker.InstanceScope {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1, 0)`, instanceTrackersLockClassID); err != nil {
			return 0, fmt.Errorf("lock instance tracker integrations: %w", err)
		}
	} else {
		var locked int64
		err := tx.QueryRow(ctx, `SELECT id FROM projects WHERE id = $1 FOR NO KEY UPDATE`, projectID).Scan(&locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, project.ErrNotFound
		}
		if err != nil {
			return 0, fmt.Errorf("lock project for tracker integration: %w", err)
		}
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM tracker_integrations WHERE `+trackerInScope, projectID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count tracker integrations: %w", err)
	}
	return count, nil
}

func linkTrackerProjects(ctx context.Context, tx pgx.Tx, integrationID int64, slugs []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM tracker_integration_projects WHERE integration_id = $1`, integrationID); err != nil {
		return fmt.Errorf("unlink tracker integration projects: %w", err)
	}
	if len(slugs) == 0 {
		return nil
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO tracker_integration_projects (integration_id, project_id)
		SELECT $1, id FROM projects WHERE slug = ANY($2::text[])
	`, integrationID, slugs)
	if err != nil {
		return fmt.Errorf("link tracker integration projects: %w", err)
	}
	if tag.RowsAffected() != int64(len(slugs)) {
		return tracker.ErrUnknownProject
	}
	return nil
}

// Edit locks the integration in a statement of its own: a statement that waits
// for the lock would read the project list as it was before the wait.
func (repository *trackerIntegrationRepository) Edit(ctx context.Context, projectID, integrationID int64, edit func(tracker.Integration, tracker.Destination) (*tracker.IntegrationInput, error)) (before, after tracker.Integration, err error) {
	err = pgx.BeginFunc(ctx, repository.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM tracker_integrations WHERE `+trackerInScope+` AND id = $2 FOR NO KEY UPDATE`, projectID, integrationID); err != nil {
			return fmt.Errorf("lock tracker integration: %w", err)
		}
		var stored tracker.Destination
		var err error
		if before, stored, err = trackerWithDestination(ctx, tx, projectID, integrationID); err != nil {
			return err
		}
		input, err := edit(before, stored)
		if err != nil {
			return err
		}
		if input == nil {
			after = before
			return nil
		}
		headers, err := encodeHeaders(input.Headers)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE tracker_integrations SET
				name = $2, target = $3, secret = COALESCE($4, secret), headers = COALESCE($5::jsonb, headers),
				body_template = $6, settings = $7, enabled = $8, all_projects = $9, updated_at = now()
			WHERE id = $1`,
			integrationID, input.Name, input.Target, input.Secret, headers,
			input.BodyTemplate, input.Settings, input.Enabled, input.AllProjects,
		); err != nil {
			return trackerWriteError("update tracker integration", err)
		}
		if err := linkTrackerProjects(ctx, tx, integrationID, input.Projects); err != nil {
			return err
		}
		after, _, err = trackerWithDestination(ctx, tx, projectID, integrationID)
		return err
	})
	if err != nil {
		return tracker.Integration{}, tracker.Integration{}, err
	}
	return before, after, nil
}

func (repository *trackerIntegrationRepository) Delete(ctx context.Context, projectID, integrationID int64) error {
	tag, err := repository.pool.Exec(ctx, `DELETE FROM tracker_integrations WHERE `+trackerInScope+` AND id = $2`, projectID, integrationID)
	if err != nil {
		return fmt.Errorf("delete tracker integration: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return tracker.ErrIntegrationNotFound
	}
	return nil
}

func trackerIntegrationTargets(integration *tracker.Integration) []any {
	return []any{
		&integration.ID, &integration.ProjectID, &integration.Name, &integration.Kind, &integration.Target, &integration.HasSecret,
		&integration.BodyTemplate, &integration.HeaderNames, &integration.Settings, &integration.Enabled, &integration.AllProjects,
		&integration.Projects, &integration.CreatedAt,
	}
}

func trackerWriteError(operation string, err error) error {
	if violation, ok := errors.AsType[*pgconn.PgError](err); ok && violation.Code == "23505" {
		return tracker.ErrDuplicateIntegration
	}
	return fmt.Errorf("%s: %w", operation, err)
}
