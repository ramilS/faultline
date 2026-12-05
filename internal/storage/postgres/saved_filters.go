package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/savedfilter"
)

type SavedFilterStore struct {
	pool *pgxpool.Pool
}

var _ savedfilter.Repository = (*SavedFilterStore)(nil)

func NewSavedFilterStore(pool *pgxpool.Pool) *SavedFilterStore {
	return &SavedFilterStore{pool: pool}
}

const savedFilterColumns = `f.id, COALESCE(p.slug, ''), f.name, f.query, f.shared, f.user_id, u.name, f.created_at`

func (store *SavedFilterStore) List(ctx context.Context, scope access.Scope, userID int64, slug string) ([]savedfilter.Filter, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if slug == "" {
		rows, err = store.pool.Query(ctx, `
			SELECT `+savedFilterColumns+`
			FROM saved_issue_filters f
			JOIN users u ON u.id = f.user_id
			LEFT JOIN projects p ON p.id = f.project_id
			WHERE f.user_id = $1 AND f.project_id IS NULL
			ORDER BY lower(f.name), f.id`, userID)
	} else {
		projectID, findErr := store.projectInScope(ctx, store.pool, scope, slug)
		if findErr != nil {
			return nil, findErr
		}
		rows, err = store.pool.Query(ctx, `
			SELECT `+savedFilterColumns+`
			FROM saved_issue_filters f
			JOIN users u ON u.id = f.user_id
			JOIN projects p ON p.id = f.project_id
			WHERE f.project_id = $2 AND (f.user_id = $1 OR f.shared)
			ORDER BY f.user_id <> $1, lower(f.name), f.id`, userID, projectID)
	}
	if err != nil {
		return nil, fmt.Errorf("find saved filters: %w", err)
	}
	filters, err := pgx.CollectRows(rows, scanSavedFilter)
	if err != nil {
		return nil, fmt.Errorf("scan saved filters: %w", err)
	}
	return filters, nil
}

func (store *SavedFilterStore) Create(ctx context.Context, scope access.Scope, userID int64, input savedfilter.Input) (savedfilter.Filter, error) {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return savedfilter.Filter{}, fmt.Errorf("begin create saved filter: %w", err)
	}
	defer tx.Rollback(ctx)

	var projectID *int64
	if input.ProjectSlug != "" {
		id, err := store.projectInScope(ctx, tx, scope, input.ProjectSlug)
		if err != nil {
			return savedfilter.Filter{}, err
		}
		projectID = &id
	}
	rows, err := tx.Query(ctx, `
		WITH created AS (
			INSERT INTO saved_issue_filters (user_id, project_id, name, query, shared)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING *
		)
		SELECT `+savedFilterColumns+`
		FROM created f
		JOIN users u ON u.id = f.user_id
		LEFT JOIN projects p ON p.id = f.project_id`,
		userID, projectID, input.Name, input.Query, input.Shared)
	if err != nil {
		return savedfilter.Filter{}, fmt.Errorf("insert saved filter: %w", err)
	}
	filter, err := pgx.CollectExactlyOneRow(rows, scanSavedFilter)
	if postgresError, ok := errors.AsType[*pgconn.PgError](err); ok && postgresError.Code == "23505" {
		return savedfilter.Filter{}, savedfilter.ErrDuplicateName
	}
	if err != nil {
		return savedfilter.Filter{}, fmt.Errorf("insert saved filter: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return savedfilter.Filter{}, fmt.Errorf("commit saved filter: %w", err)
	}
	return filter, nil
}

func (store *SavedFilterStore) Delete(ctx context.Context, userID, id int64) error {
	tag, err := store.pool.Exec(ctx, `DELETE FROM saved_issue_filters WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return fmt.Errorf("delete saved filter: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return savedfilter.ErrNotFound
	}
	return nil
}

func (store *SavedFilterStore) projectInScope(ctx context.Context, db queryRower, scope access.Scope, slug string) (int64, error) {
	predicate, scopeArgs := scopePredicate(scope, "id", 2)
	var id int64
	err := db.QueryRow(ctx, `SELECT id FROM projects WHERE slug = $1`+predicate, append([]any{slug}, scopeArgs...)...).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, savedfilter.ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("find project %q: %w", slug, err)
	}
	return id, nil
}

func scanSavedFilter(row pgx.CollectableRow) (savedfilter.Filter, error) {
	var filter savedfilter.Filter
	err := row.Scan(&filter.ID, &filter.ProjectSlug, &filter.Name, &filter.Query, &filter.Shared, &filter.AuthorID, &filter.AuthorName, &filter.CreatedAt)
	filter.CreatedAt = filter.CreatedAt.UTC()
	return filter, err
}
