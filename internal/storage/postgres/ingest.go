package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/ingest"
)

type ingestKeyStore struct {
	pool *pgxpool.Pool
}

var _ ingest.KeyStore = (*ingestKeyStore)(nil)

// NewIngestKeyStore returns an ingest key resolver backed by pool. It reports
// unknown and revoked keys identically as ingest.ErrKeyNotFound.
func NewIngestKeyStore(pool *pgxpool.Pool) ingest.KeyStore {
	return &ingestKeyStore{pool: pool}
}

func (store *ingestKeyStore) FindByPublicKey(ctx context.Context, publicKey string) (ingest.KeyInfo, error) {
	var info ingest.KeyInfo
	var allowedDomains []string
	var projectPerMinute *int
	err := store.pool.QueryRow(ctx, `
		SELECT k.project_id, k.public_key, k.rate_limit_rps, k.rate_limit_burst, p.allowed_domains, p.event_rate_limit_per_minute,
		       p.spike_protection_enabled, p.spike_protection_multiplier, p.spike_protection_floor_per_hour
		FROM project_keys k JOIN projects p ON p.id = k.project_id
		WHERE k.public_key = $1 AND k.revoked_at IS NULL
	`, publicKey).Scan(&info.ProjectID, &info.PublicKey, &info.RateLimitRPS, &info.RateLimitBurst, &allowedDomains, &projectPerMinute,
		&info.Spike.Enabled, &info.Spike.Multiplier, &info.Spike.FloorPerHour)
	if errors.Is(err, pgx.ErrNoRows) {
		return ingest.KeyInfo{}, ingest.ErrKeyNotFound
	}
	if err != nil {
		return ingest.KeyInfo{}, fmt.Errorf("find ingest key: %w", err)
	}
	info.AllowedDomains = allowedDomains
	if projectPerMinute != nil {
		info.ProjectEventsPerMinute = *projectPerMinute
	}
	return info, nil
}
