package command

import (
	"context"
	"fmt"
	"io"

	"github.com/ramilS/faultline/internal/platform/config"
	platformpostgres "github.com/ramilS/faultline/internal/platform/postgres"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

type retentionChecker interface {
	Drift(context.Context, []storagepostgres.RetentionPolicy) ([]storagepostgres.RetentionDrift, error)
}

func retentionPolicies(retention config.RetentionConfig) []storagepostgres.RetentionPolicy {
	return []storagepostgres.RetentionPolicy{
		storagepostgres.EventRetention(retention.EventDays),
		storagepostgres.SpanRetention(retention.SpanDays),
		storagepostgres.FeedbackRetention(retention.EventDays),
	}
}

func applyRetention(ctx context.Context, configuration config.Config, stdout io.Writer) error {
	pool, err := platformpostgres.Open(ctx, configuration.Database)
	if err != nil {
		return err
	}
	defer pool.Close()
	changed, err := storagepostgres.NewRetentionStore(pool).Reconcile(ctx, retentionPolicies(configuration.Retention))
	if err != nil {
		return err
	}
	for _, drift := range changed {
		fmt.Fprintf(stdout, "%s retention: %s -> %d days\n", drift.Hypertable, currentRetention(drift), drift.Days)
	}
	return nil
}

func warnRetentionDrift(ctx context.Context, database *runtimeDatabase, retention config.RetentionConfig, stderr io.Writer) {
	if database.Retention == nil {
		return
	}
	drifts, err := database.Retention.Drift(ctx, retentionPolicies(retention))
	if err != nil {
		fmt.Fprintf(stderr, "faultline: retention: %v\n", err)
		return
	}
	for _, drift := range drifts {
		fmt.Fprintf(stderr, "faultline: retention: %s retention is %s in the database but %d days are configured; run \"faultline migrate up\" to apply it\n",
			drift.Hypertable, currentRetention(drift), drift.Days)
	}
}

func currentRetention(drift storagepostgres.RetentionDrift) string {
	if drift.Current == "" {
		return "unset"
	}
	return drift.Current
}
