package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/inboundfilter"
	"github.com/ramilS/faultline/internal/project"
)

type InboundFilterStore struct {
	pool *pgxpool.Pool
}

var (
	_ inboundfilter.Repository = (*InboundFilterStore)(nil)
	_ inboundfilter.DropStore  = (*InboundFilterStore)(nil)
)

func NewInboundFilterStore(pool *pgxpool.Pool) *InboundFilterStore {
	return &InboundFilterStore{pool: pool}
}

func (store *InboundFilterStore) Get(ctx context.Context, projectID int64) (inboundfilter.Config, error) {
	return scanInboundFilters(store.pool.QueryRow(ctx, selectInboundFilters, projectID))
}

const selectInboundFilters = `SELECT inbound_filter_presets, inbound_filter_rules FROM projects WHERE id = $1`

func scanInboundFilters(row pgx.Row) (inboundfilter.Config, error) {
	var presets []string
	var config inboundfilter.Config
	err := row.Scan(&presets, &config.Rules)
	if errors.Is(err, pgx.ErrNoRows) {
		return inboundfilter.Config{}, project.ErrNotFound
	}
	if err != nil {
		return inboundfilter.Config{}, fmt.Errorf("find inbound filters: %w", err)
	}
	config.Presets = presetIDs(presets)
	return config, nil
}

func (store *InboundFilterStore) Update(ctx context.Context, projectID int64, config inboundfilter.Config) error {
	return pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		return updateInboundFilters(ctx, tx, projectID, config)
	})
}

func (store *InboundFilterStore) Edit(ctx context.Context, projectID int64, edit func(inboundfilter.Config) (inboundfilter.Config, error)) (before, after inboundfilter.Config, err error) {
	err = pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		before, err = scanInboundFilters(tx.QueryRow(ctx, selectInboundFilters+` FOR NO KEY UPDATE`, projectID))
		if err != nil {
			return err
		}
		if after, err = edit(before); err != nil {
			return err
		}
		return updateInboundFilters(ctx, tx, projectID, after)
	})
	if err != nil {
		return inboundfilter.Config{}, inboundfilter.Config{}, err
	}
	return before, after, nil
}

func updateInboundFilters(ctx context.Context, tx pgx.Tx, projectID int64, config inboundfilter.Config) error {
	tag, err := tx.Exec(ctx,
		`UPDATE projects SET inbound_filter_presets = $2, inbound_filter_rules = $3 WHERE id = $1`,
		projectID, presetStrings(config.Presets), config.Rules)
	if err != nil {
		return fmt.Errorf("update inbound filters: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return project.ErrNotFound
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM inbound_filter_drops WHERE project_id = $1 AND NOT (filter_key = ANY($2::text[]))`,
		projectID, config.Keys()); err != nil {
		return fmt.Errorf("forget removed inbound filter drops: %w", err)
	}
	return nil
}

func (store *InboundFilterStore) Drops(ctx context.Context, projectID int64) (map[string]inboundfilter.DropStat, error) {
	rows, err := store.pool.Query(ctx,
		`SELECT filter_key, dropped, last_dropped_at FROM inbound_filter_drops WHERE project_id = $1`, projectID)
	if err != nil {
		return nil, fmt.Errorf("find inbound filter drops: %w", err)
	}
	defer rows.Close()
	drops := make(map[string]inboundfilter.DropStat)
	for rows.Next() {
		var key string
		var stat inboundfilter.DropStat
		if err := rows.Scan(&key, &stat.Dropped, &stat.LastDroppedAt); err != nil {
			return nil, fmt.Errorf("scan inbound filter drops: %w", err)
		}
		drops[key] = stat
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read inbound filter drops: %w", err)
	}
	return drops, nil
}

// AddDrops skips drops of a project deleted since they were counted.
func (store *InboundFilterStore) AddDrops(ctx context.Context, drops []inboundfilter.Drop) error {
	projectIDs := make([]int64, len(drops))
	keys := make([]string, len(drops))
	counts := make([]int64, len(drops))
	lastDropped := make([]time.Time, len(drops))
	for index, drop := range drops {
		projectIDs[index], keys[index], counts[index], lastDropped[index] = drop.ProjectID, drop.FilterKey, drop.Count, drop.LastDroppedAt
	}
	_, err := store.pool.Exec(ctx, `
		INSERT INTO inbound_filter_drops (project_id, filter_key, dropped, last_dropped_at)
		SELECT batch.project_id, batch.filter_key, batch.dropped, batch.last_dropped_at
		FROM unnest($1::bigint[], $2::text[], $3::bigint[], $4::timestamptz[]) AS batch(project_id, filter_key, dropped, last_dropped_at)
		JOIN projects ON projects.id = batch.project_id
		ON CONFLICT (project_id, filter_key) DO UPDATE SET
			dropped = inbound_filter_drops.dropped + EXCLUDED.dropped,
			last_dropped_at = GREATEST(inbound_filter_drops.last_dropped_at, EXCLUDED.last_dropped_at)`,
		projectIDs, keys, counts, lastDropped)
	if err != nil {
		return fmt.Errorf("add inbound filter drops: %w", err)
	}
	return nil
}

func presetIDs(values []string) []inboundfilter.PresetID {
	ids := make([]inboundfilter.PresetID, len(values))
	for index, value := range values {
		ids[index] = inboundfilter.PresetID(value)
	}
	return ids
}

func presetStrings(ids []inboundfilter.PresetID) []string {
	values := make([]string, len(ids))
	for index, id := range ids {
		values[index] = string(id)
	}
	return values
}
