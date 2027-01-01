//go:build integration

package postgres_test

import (
	"errors"
	"testing"
	"time"

	"github.com/ramilS/polundra/internal/apitoken"
	"github.com/ramilS/polundra/internal/auth"
	storagepostgres "github.com/ramilS/polundra/internal/storage/postgres"
	"github.com/ramilS/polundra/internal/testdatabase"
)

func TestAPITokenRepositoryKeepsTokensToTheirOwner(t *testing.T) {
	pool := testdatabase.Migrated(t)
	ctx := t.Context()
	users := storagepostgres.NewAuthRepository(pool).Users
	createUser := func(email string) auth.User {
		created, err := users.Create(ctx, auth.NewUser{Email: email, Name: email, PasswordHash: "hash", Role: auth.RoleMember})
		if err != nil {
			t.Fatalf("create %s: %v", email, err)
		}
		return created
	}
	alice, bob := createUser("alice@example.com"), createUser("bob@example.com")
	service := apitoken.NewService(storagepostgres.NewAPITokenRepository(pool), apitoken.Options{})

	token, raw, err := service.Create(ctx, alice.ID, apitoken.NewToken{Name: "laptop", Lifetime: time.Hour, Scope: apitoken.ScopeRead})
	if err != nil {
		t.Fatalf("create token: %v", err)
	}

	if err := service.Revoke(ctx, bob.ID, token.ID); !errors.Is(err, apitoken.ErrNotFound) {
		t.Fatalf("revoke by another user err = %v, want ErrNotFound", err)
	}
	if listed, err := service.List(ctx, bob.ID); err != nil || len(listed) != 0 {
		t.Fatalf("bob's tokens = %+v, %v; want none", listed, err)
	}
	granted, err := service.Authenticate(ctx, raw)
	if err != nil || granted.User.ID != alice.ID || granted.Scope != apitoken.ScopeRead {
		t.Fatalf("authenticate after a foreign revoke = %+v, %v; want alice with read access", granted, err)
	}
	listed, err := service.List(ctx, alice.ID)
	if err != nil || len(listed) != 1 || listed[0].LastUsedAt == nil {
		t.Fatalf("alice's tokens = %+v, %v; want one token with last_used_at", listed, err)
	}

	if err := service.Revoke(ctx, alice.ID, token.ID); err != nil {
		t.Fatalf("revoke by owner: %v", err)
	}
	if _, err := service.Authenticate(ctx, raw); !errors.Is(err, apitoken.ErrUnauthorized) {
		t.Fatalf("authenticate after revoke err = %v, want ErrUnauthorized", err)
	}

	lifetime := 30 * 24 * time.Hour
	second, secondRaw, err := service.Create(ctx, alice.ID, apitoken.NewToken{Name: "ci", Lifetime: lifetime, Scope: apitoken.ScopeReadWrite})
	if err != nil || second.Scope != apitoken.ScopeReadWrite {
		t.Fatalf("create second token = %+v, %v", second, err)
	}
	if granted, err := service.Authenticate(ctx, secondRaw); err != nil || granted.Scope != apitoken.ScopeReadWrite {
		t.Fatalf("authenticate an unexpired read and write token = %+v, %v", granted, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE api_tokens SET expires_at = now() - interval '1 second' WHERE id = $1`, second.ID); err != nil {
		t.Fatalf("expire token: %v", err)
	}
	if _, err := service.Authenticate(ctx, secondRaw); !errors.Is(err, apitoken.ErrUnauthorized) {
		t.Fatalf("authenticate an expired token err = %v, want ErrUnauthorized", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE api_tokens SET expires_at = now() + interval '1 day' WHERE id = $1`, second.ID); err != nil {
		t.Fatalf("extend expiry: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET deactivated_at = now() WHERE id = $1`, alice.ID); err != nil {
		t.Fatalf("deactivate alice: %v", err)
	}
	if _, err := service.Authenticate(ctx, secondRaw); !errors.Is(err, apitoken.ErrUnauthorized) {
		t.Fatalf("authenticate token %d of a deactivated user err = %v, want ErrUnauthorized", second.ID, err)
	}
}

func TestATokenCreatedWhileItsOwnerIsDisabledIsRefused(t *testing.T) {
	pool := testdatabase.Migrated(t)
	ctx := t.Context()
	owner := seedViewer(t, pool, "alice@example.com")
	disabling, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer disabling.Rollback(ctx)
	if _, err := disabling.Exec(ctx, `UPDATE users SET deactivated_at = now() WHERE id = $1`, owner); err != nil {
		t.Fatal(err)
	}

	created := make(chan error, 1)
	go func() {
		_, err := storagepostgres.NewAPITokenRepository(pool).Create(ctx, apitoken.Token{UserID: owner, Name: "late", TokenPrefix: "late", Scope: apitoken.ScopeRead})
		created <- err
	}()
	deadline := time.Now().Add(10 * time.Second)
	for waiting := false; !waiting; {
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%INSERT INTO api_tokens%' AND pid <> pg_backend_pid())`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatal("creating a token does not wait for its owner's row")
		}
	}
	if err := disabling.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	if err := <-created; !errors.Is(err, apitoken.ErrNotFound) {
		t.Errorf("creating the token = %v, want not found", err)
	}
}
