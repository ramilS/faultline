//go:build integration

package command

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/platform/config"
	migrate "github.com/ramilS/faultline/internal/platform/migrate"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

func TestUserMFAResetRemovesTheFactorFromTheHost(t *testing.T) {
	databaseURL := testdatabase.StartTimescale(t)
	ctx := t.Context()
	if err := migrate.Run(databaseURL, migrate.Up, &bytes.Buffer{}); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	defer pool.Close()
	id := seedGroupCommandUser(t, ctx, pool, "owner@example.com", "Owner")
	factors := storagepostgres.NewMFARepository(pool)
	if err := factors.SavePending(ctx, id, []byte("secret")); err != nil {
		t.Fatalf("SavePending: %v", err)
	}
	if err := factors.Enable(ctx, id, 1, nil, time.Now()); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	dependencies := defaultDependencies(0)
	dependencies.loadConfiguration = func() (config.Config, error) {
		return config.Config{Database: testDatabaseConfig(databaseURL)}, nil
	}

	stdout, stderr, code := runGroupCommand(ctx, dependencies, "user", "mfa-reset", "--email", "OWNER@example.com")
	if code != 0 || stdout != "reset two-factor authentication for owner@example.com\n" {
		t.Fatalf("mfa-reset: exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	if state, err := factors.Find(ctx, id); err == nil {
		t.Fatalf("factor survived the reset: %+v", state)
	}

	_, stderr, code = runGroupCommand(ctx, dependencies, "user", "mfa-reset", "--email", "owner@example.com")
	if code != 1 || !strings.Contains(stderr, "has no two-factor authentication to reset") {
		t.Fatalf("second reset: exit = %d, stderr = %q", code, stderr)
	}
}
