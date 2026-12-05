//go:build integration

package postgres_test

import (
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/group"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

func TestInviteRepository(t *testing.T) {
	pool := testdatabase.Migrated(t)
	ctx := t.Context()
	authRepositories := storagepostgres.NewAuthRepository(pool)
	invites := storagepostgres.NewInviteRepository(pool)
	groups := storagepostgres.NewGroupRepository(pool)
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

	owner, err := authRepositories.Users.Create(ctx, auth.NewUser{Email: "owner@example.com", Name: "Owner", PasswordHash: "hash", Role: auth.RoleOwner})
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	backend, err := groups.Create(ctx, group.NewGroup{Name: "backend"})
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	create := func(t *testing.T, token, email string, groupID *int64) auth.Invite {
		t.Helper()
		invite, err := invites.Create(ctx, auth.NewInvite{
			TokenHash: sha256.Sum256([]byte(token)),
			Email:     email,
			GroupID:   groupID,
			CreatedBy: owner.ID,
			ExpiresAt: now.Add(auth.DefaultInviteLifetime),
		})
		if err != nil {
			t.Fatalf("create invite: %v", err)
		}
		return invite
	}

	t.Run("accepting creates a member in the group and spends the invite", func(t *testing.T) {
		create(t, "password-token", "ann@example.com", &backend.ID)
		hash := sha256.Sum256([]byte("password-token"))
		if _, err := invites.FindPending(ctx, hash, now); err != nil {
			t.Fatalf("FindPending: %v", err)
		}
		user, err := invites.Accept(ctx, hash, now, auth.InviteAccount{Name: "Ann", PasswordHash: "argon-hash"})
		if err != nil {
			t.Fatalf("Accept: %v", err)
		}
		if user.Email != "ann@example.com" || user.Role != auth.RoleMember || user.Name != "Ann" {
			t.Fatalf("user = %+v", user)
		}
		stored, err := authRepositories.Users.FindByEmail(ctx, "ann@example.com")
		if err != nil || stored.PasswordHash != "argon-hash" {
			t.Fatalf("stored user = %+v, %v", stored, err)
		}
		detail, err := groups.Find(ctx, backend.ID)
		if err != nil || len(detail.UserIDs) != 1 || detail.UserIDs[0] != user.ID {
			t.Fatalf("group members = %+v, %v", detail.UserIDs, err)
		}
		if _, err := invites.Accept(ctx, hash, now, auth.InviteAccount{Name: "Again", PasswordHash: "x"}); !errors.Is(err, auth.ErrNotFound) {
			t.Fatalf("second Accept: %v, want ErrNotFound", err)
		}
		if _, err := invites.FindPending(ctx, hash, now); !errors.Is(err, auth.ErrNotFound) {
			t.Fatalf("FindPending after accept: %v, want ErrNotFound", err)
		}
	})

	t.Run("an identity account has no password and is linked", func(t *testing.T) {
		create(t, "sso-token", "bob@example.com", nil)
		user, err := invites.Accept(ctx, sha256.Sum256([]byte("sso-token")), now, auth.InviteAccount{Name: "Bob", Provider: auth.ProviderGoogle, Subject: "sub-bob"})
		if err != nil {
			t.Fatalf("Accept: %v", err)
		}
		linked, err := authRepositories.Identities.FindUserBySubject(ctx, auth.ProviderGoogle, "sub-bob")
		if err != nil || linked.ID != user.ID {
			t.Fatalf("identity = %+v, %v", linked, err)
		}
		stored, err := authRepositories.Users.FindByEmail(ctx, "bob@example.com")
		if err != nil || stored.PasswordHash != "" {
			t.Fatalf("stored user = %+v, %v", stored, err)
		}
	})

	t.Run("expired, revoked and taken-email invites are refused", func(t *testing.T) {
		create(t, "expired-token", "carol@example.com", nil)
		later := now.Add(auth.DefaultInviteLifetime)
		if _, err := invites.Accept(ctx, sha256.Sum256([]byte("expired-token")), later, auth.InviteAccount{Name: "C", PasswordHash: "x"}); !errors.Is(err, auth.ErrNotFound) {
			t.Fatalf("expired Accept: %v, want ErrNotFound", err)
		}

		revoked := create(t, "revoked-token", "dave@example.com", nil)
		if _, err := invites.Revoke(ctx, revoked.ID, now); err != nil {
			t.Fatalf("Revoke: %v", err)
		}
		if _, err := invites.Revoke(ctx, revoked.ID, now); !errors.Is(err, auth.ErrNotFound) {
			t.Fatalf("second Revoke: %v, want ErrNotFound", err)
		}
		if _, err := invites.Accept(ctx, sha256.Sum256([]byte("revoked-token")), now, auth.InviteAccount{Name: "D", PasswordHash: "x"}); !errors.Is(err, auth.ErrNotFound) {
			t.Fatalf("revoked Accept: %v, want ErrNotFound", err)
		}

		create(t, "taken-token", "owner@example.com", nil)
		if _, err := invites.Accept(ctx, sha256.Sum256([]byte("taken-token")), now, auth.InviteAccount{Name: "O", PasswordHash: "x"}); !errors.Is(err, auth.ErrConflict) {
			t.Fatalf("taken email Accept: %v, want ErrConflict", err)
		}
		if _, err := invites.FindPending(ctx, sha256.Sum256([]byte("taken-token")), now); err != nil {
			t.Fatalf("a failed accept must leave the invite pending: %v", err)
		}
	})

	t.Run("an unknown group is refused and a deleted group is dropped", func(t *testing.T) {
		missing := int64(999999)
		_, err := invites.Create(ctx, auth.NewInvite{TokenHash: sha256.Sum256([]byte("no-group")), Email: "eve@example.com", GroupID: &missing, ExpiresAt: now.Add(time.Hour)})
		if !errors.Is(err, auth.ErrInviteGroupNotFound) {
			t.Fatalf("Create with unknown group: %v, want ErrInviteGroupNotFound", err)
		}
		temporary, err := groups.Create(ctx, group.NewGroup{Name: "temporary"})
		if err != nil {
			t.Fatalf("create group: %v", err)
		}
		invite := create(t, "dropped-group", "frank@example.com", &temporary.ID)
		if err := groups.Delete(ctx, temporary.ID); err != nil {
			t.Fatalf("delete group: %v", err)
		}
		listed, err := invites.List(ctx)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if listed[0].ID != invite.ID || listed[0].GroupID != nil {
			t.Fatalf("newest invite = %+v, want %d without a group", listed[0], invite.ID)
		}
		if _, err := invites.Accept(ctx, sha256.Sum256([]byte("dropped-group")), now, auth.InviteAccount{Name: "F", PasswordHash: "x"}); err != nil {
			t.Fatalf("Accept after group deletion: %v", err)
		}
	})
}
