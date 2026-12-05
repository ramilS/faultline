package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/fixprompt"
	"github.com/ramilS/faultline/internal/project"
)

type FixPromptStore struct {
	pool *pgxpool.Pool
}

var _ fixprompt.Repository = (*FixPromptStore)(nil)

func NewFixPromptStore(pool *pgxpool.Pool) *FixPromptStore {
	return &FixPromptStore{pool: pool}
}

func (store *FixPromptStore) Template(ctx context.Context, projectID int64) (*string, error) {
	var template *string
	err := store.pool.QueryRow(ctx, `SELECT fix_prompt_template FROM projects WHERE id = $1`, projectID).Scan(&template)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, project.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find fix prompt template: %w", err)
	}
	return template, nil
}

func (store *FixPromptStore) SetTemplate(ctx context.Context, projectID int64, template *string) error {
	tag, err := store.pool.Exec(ctx, `UPDATE projects SET fix_prompt_template = $2 WHERE id = $1`, projectID, template)
	if err != nil {
		return fmt.Errorf("update fix prompt template: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return project.ErrNotFound
	}
	return nil
}
