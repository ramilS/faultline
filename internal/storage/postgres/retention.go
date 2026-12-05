package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type RetentionPolicy struct {
	hypertable string
	days       int
}

func EventRetention(days int) RetentionPolicy {
	return RetentionPolicy{hypertable: "events", days: days}
}

func FeedbackRetention(days int) RetentionPolicy {
	return RetentionPolicy{hypertable: "user_feedback", days: days}
}

func SpanRetention(days int) RetentionPolicy {
	return RetentionPolicy{hypertable: "spans", days: days}
}

type RetentionDrift struct {
	Hypertable string
	// Current is the policy's drop_after as TimescaleDB stores it, empty when
	// the hypertable has no retention policy.
	Current string
	Days    int
}

type RetentionStore struct {
	pool *pgxpool.Pool
}

func NewRetentionStore(pool *pgxpool.Pool) *RetentionStore {
	return &RetentionStore{pool: pool}
}

func (store *RetentionStore) Drift(ctx context.Context, policies []RetentionPolicy) ([]RetentionDrift, error) {
	drifts := make([]RetentionDrift, 0, len(policies))
	for _, policy := range policies {
		drift, differs, err := retentionDrift(ctx, store.pool, policy)
		if err != nil {
			return nil, err
		}
		if differs {
			drifts = append(drifts, drift)
		}
	}
	return drifts, nil
}

func (store *RetentionStore) Reconcile(ctx context.Context, policies []RetentionPolicy) ([]RetentionDrift, error) {
	changed := make([]RetentionDrift, 0, len(policies))
	for _, policy := range policies {
		drift, err := reconcileRetention(ctx, store.pool, policy)
		if err != nil {
			return nil, err
		}
		if drift != nil {
			changed = append(changed, *drift)
		}
	}
	return changed, nil
}

func reconcileRetention(ctx context.Context, pool *pgxpool.Pool, policy RetentionPolicy) (*RetentionDrift, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s retention: begin: %w", policy.hypertable, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	drift, differs, err := retentionDrift(ctx, tx, policy)
	if err != nil || !differs {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `SELECT remove_retention_policy($1::regclass, if_exists => true)`, policy.hypertable); err != nil {
		return nil, fmt.Errorf("%s retention: remove policy: %w", policy.hypertable, err)
	}
	if _, err := tx.Exec(ctx, `SELECT add_retention_policy($1::regclass, drop_after => make_interval(days => $2))`, policy.hypertable, policy.days); err != nil {
		return nil, fmt.Errorf("%s retention: add policy: %w", policy.hypertable, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("%s retention: commit: %w", policy.hypertable, err)
	}
	return &drift, nil
}

type rowQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func retentionDrift(ctx context.Context, querier rowQuerier, policy RetentionPolicy) (RetentionDrift, bool, error) {
	drift := RetentionDrift{Hypertable: policy.hypertable, Days: policy.days}
	var matches bool
	err := querier.QueryRow(ctx, `
		SELECT config->>'drop_after', (config->>'drop_after')::interval = make_interval(days => $2)
		FROM timescaledb_information.jobs
		WHERE proc_name = 'policy_retention' AND hypertable_schema = 'public' AND hypertable_name = $1
	`, policy.hypertable, policy.days).Scan(&drift.Current, &matches)
	if errors.Is(err, pgx.ErrNoRows) {
		return drift, true, nil
	}
	if err != nil {
		return RetentionDrift{}, false, fmt.Errorf("%s retention: read policy: %w", policy.hypertable, err)
	}
	return drift, !matches, nil
}
