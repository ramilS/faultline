package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/spike"
)

const recentSpikesListed = 10

type SpikeStore struct {
	pool *pgxpool.Pool
}

var _ spike.Store = (*SpikeStore)(nil)

func NewSpikeStore(pool *pgxpool.Pool) *SpikeStore {
	return &SpikeStore{pool: pool}
}

// Record relies on spike.Guard.Flush passing counts and drops sorted by project,
// so two instances lock the same rows in the same order.
func (store *SpikeStore) Record(ctx context.Context, counts []spike.Count, drops []spike.Drop) error {
	if len(counts) == 0 && len(drops) == 0 {
		return nil
	}
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin record spike counts: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := addEventCounts(ctx, tx, counts); err != nil {
		return err
	}
	for _, drop := range drops {
		if err := recordSpikeDrop(ctx, tx, drop); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit spike counts: %w", err)
	}
	return nil
}

func addEventCounts(ctx context.Context, tx pgx.Tx, counts []spike.Count) error {
	if len(counts) == 0 {
		return nil
	}
	projectIDs := make([]int64, len(counts))
	minutes := make([]time.Time, len(counts))
	accepted := make([]int64, len(counts))
	for index, count := range counts {
		projectIDs[index], minutes[index], accepted[index] = count.ProjectID, count.Minute, count.Accepted
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO project_event_counts (project_id, minute, accepted)
		SELECT batch.project_id, batch.minute, batch.accepted
		FROM unnest($1::bigint[], $2::timestamptz[], $3::bigint[]) WITH ORDINALITY AS batch(project_id, minute, accepted, position)
		JOIN projects ON projects.id = batch.project_id
		ORDER BY batch.position
		ON CONFLICT (project_id, minute) DO UPDATE SET accepted = project_event_counts.accepted + EXCLUDED.accepted`,
		projectIDs, minutes, accepted)
	if err != nil {
		return fmt.Errorf("add event counts: %w", err)
	}
	return nil
}

// recordSpikeDrop ends the project's open spike if it went quiet before
// these drops, then adds them to the open spike or starts one. Only the
// statement that starts a spike queues its notifications: the unique index
// on open spikes makes a concurrent instance add to it instead.
func recordSpikeDrop(ctx context.Context, tx pgx.Tx, drop spike.Drop) error {
	if _, err := tx.Exec(ctx, `
		UPDATE project_spikes SET ended_at = last_dropped_at
		WHERE project_id = $1 AND ended_at IS NULL AND last_dropped_at < $2`,
		drop.ProjectID, drop.FirstDroppedAt.Add(-spike.QuietPeriod)); err != nil {
		return fmt.Errorf("end quiet spike: %w", err)
	}
	var (
		spikeID int64
		started bool
	)
	err := tx.QueryRow(ctx, `
		INSERT INTO project_spikes (project_id, started_at, last_dropped_at, dropped, limit_per_hour, baseline_per_hour)
		SELECT id, $2, $3, $4, $5, $6 FROM projects WHERE id = $1
		ON CONFLICT (project_id) WHERE ended_at IS NULL DO UPDATE SET
			dropped = project_spikes.dropped + EXCLUDED.dropped,
			last_dropped_at = GREATEST(project_spikes.last_dropped_at, EXCLUDED.last_dropped_at),
			limit_per_hour = EXCLUDED.limit_per_hour
		RETURNING id, xmax = 0`,
		drop.ProjectID, drop.FirstDroppedAt, drop.LastDroppedAt, drop.Dropped, drop.LimitPerHour, drop.Baseline.RoundedPerHour(),
	).Scan(&spikeID, &started)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("record spike: %w", err)
	}
	if !started {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO notification_deliveries (channel_id, spike_id, trigger)
		SELECT c.id, $2, 'spike'
		FROM notification_channels c
		WHERE c.enabled AND c.notify_spike AND (c.project_id = $1 OR (c.project_id IS NULL AND (c.all_projects OR EXISTS (
			SELECT 1 FROM notification_channel_projects cp WHERE cp.channel_id = c.id AND cp.project_id = $1
		))))`, drop.ProjectID, spikeID); err != nil {
		return fmt.Errorf("enqueue spike notifications: %w", err)
	}
	return nil
}

func (store *SpikeStore) Window(ctx context.Context, projectIDs []int64, since time.Time) (map[int64]int64, error) {
	rows, err := store.pool.Query(ctx, `
		SELECT project_id, sum(accepted)::bigint FROM project_event_counts
		WHERE project_id = ANY($1::bigint[]) AND minute > $2
		GROUP BY project_id`, projectIDs, since)
	if err != nil {
		return nil, fmt.Errorf("sum event window: %w", err)
	}
	windows := make(map[int64]int64, len(projectIDs))
	var projectID, accepted int64
	if _, err := pgx.ForEachRow(rows, []any{&projectID, &accepted}, func() error {
		windows[projectID] = accepted
		return nil
	}); err != nil {
		return nil, fmt.Errorf("scan event window: %w", err)
	}
	return windows, nil
}

func (store *SpikeStore) History(ctx context.Context, projectIDs []int64, from, to time.Time) (map[int64]spike.History, error) {
	rows, err := store.pool.Query(ctx, `
		SELECT project_id, sum(accepted)::bigint, min(minute) FROM project_event_counts
		WHERE project_id = ANY($1::bigint[]) AND minute >= $2 AND minute <= $3
		GROUP BY project_id`, projectIDs, from, to)
	if err != nil {
		return nil, fmt.Errorf("sum event history: %w", err)
	}
	histories := make(map[int64]spike.History, len(projectIDs))
	var (
		projectID int64
		history   spike.History
	)
	if _, err := pgx.ForEachRow(rows, []any{&projectID, &history.Events, &history.Since}, func() error {
		histories[projectID] = history
		return nil
	}); err != nil {
		return nil, fmt.Errorf("scan event history: %w", err)
	}
	return histories, nil
}

func (store *SpikeStore) Prune(ctx context.Context, countsBefore, spikesBefore time.Time) error {
	if _, err := store.pool.Exec(ctx, `DELETE FROM project_event_counts WHERE minute < $1`, countsBefore); err != nil {
		return fmt.Errorf("prune event counts: %w", err)
	}
	if _, err := store.pool.Exec(ctx, `DELETE FROM project_spikes WHERE ended_at < $1`, spikesBefore); err != nil {
		return fmt.Errorf("prune ended spikes: %w", err)
	}
	return nil
}

func (store *SpikeStore) Override(ctx context.Context, projectID int64) (spike.Override, error) {
	return scanSpikeOverride(store.pool.QueryRow(ctx, selectSpikeOverride, projectID))
}

const selectSpikeOverride = `
	SELECT spike_protection_enabled, spike_protection_multiplier, spike_protection_floor_per_hour
	FROM projects WHERE id = $1`

func scanSpikeOverride(row pgx.Row) (spike.Override, error) {
	var override spike.Override
	err := row.Scan(&override.Enabled, &override.Multiplier, &override.FloorPerHour)
	if errors.Is(err, pgx.ErrNoRows) {
		return spike.Override{}, project.ErrNotFound
	}
	if err != nil {
		return spike.Override{}, fmt.Errorf("get spike protection: %w", err)
	}
	return override, nil
}

func (store *SpikeStore) UpdateOverride(ctx context.Context, projectID int64, override spike.Override) error {
	return pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		return updateSpikeOverride(ctx, tx, projectID, override)
	})
}

func (store *SpikeStore) EditOverride(ctx context.Context, projectID int64, edit func(spike.Override) (spike.Override, error)) (before spike.Override, err error) {
	err = pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		before, err = scanSpikeOverride(tx.QueryRow(ctx, selectSpikeOverride+` FOR NO KEY UPDATE`, projectID))
		if err != nil {
			return err
		}
		edited, err := edit(before)
		if err != nil {
			return err
		}
		return updateSpikeOverride(ctx, tx, projectID, edited)
	})
	if err != nil {
		return spike.Override{}, err
	}
	return before, nil
}

func updateSpikeOverride(ctx context.Context, tx pgx.Tx, projectID int64, override spike.Override) error {
	tag, err := tx.Exec(ctx, `
		UPDATE projects SET spike_protection_enabled = $2, spike_protection_multiplier = $3, spike_protection_floor_per_hour = $4
		WHERE id = $1`, projectID, override.Enabled, override.Multiplier, override.FloorPerHour)
	if err != nil {
		return fmt.Errorf("update spike protection: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return project.ErrNotFound
	}
	return nil
}

func (store *SpikeStore) Spikes(ctx context.Context, projectID int64) ([]spike.Record, error) {
	rows, err := store.pool.Query(ctx, `
		SELECT started_at, last_dropped_at, ended_at, dropped, limit_per_hour, baseline_per_hour
		FROM project_spikes WHERE project_id = $1
		ORDER BY started_at DESC LIMIT $2`, projectID, recentSpikesListed)
	if err != nil {
		return nil, fmt.Errorf("list spikes: %w", err)
	}
	records, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (spike.Record, error) {
		var record spike.Record
		err := row.Scan(&record.StartedAt, &record.LastDroppedAt, &record.EndedAt, &record.Dropped, &record.LimitPerHour, &record.BaselinePerHour)
		return record, err
	})
	if err != nil {
		return nil, fmt.Errorf("scan spikes: %w", err)
	}
	return records, nil
}
