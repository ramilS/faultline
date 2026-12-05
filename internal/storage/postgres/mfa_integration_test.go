//go:build integration

package postgres_test

import (
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/auth"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

func TestMFARepository(t *testing.T) {
	pool := testdatabase.Migrated(t)
	ctx := t.Context()
	users := storagepostgres.NewAuthRepository(pool).Users
	factors := storagepostgres.NewMFARepository(pool)
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

	newUser := func(t *testing.T, email string) int64 {
		t.Helper()
		user, err := users.Create(ctx, auth.NewUser{Email: email, Name: email, PasswordHash: "hash", Role: auth.RoleMember})
		if err != nil {
			t.Fatalf("create %s: %v", email, err)
		}
		return user.ID
	}
	codes := func(values ...string) [][32]byte {
		hashes := make([][32]byte, 0, len(values))
		for _, value := range values {
			hashes = append(hashes, sha256.Sum256([]byte(value)))
		}
		return hashes
	}

	t.Run("enrollment stays pending until enabled, then cannot be replaced", func(t *testing.T) {
		id := newUser(t, "enroll@example.com")
		if _, err := factors.Find(ctx, id); !errors.Is(err, auth.ErrNotFound) {
			t.Fatalf("Find before enrollment: %v, want ErrNotFound", err)
		}
		if err := factors.SavePending(ctx, id, []byte("first")); err != nil {
			t.Fatalf("SavePending: %v", err)
		}
		if err := factors.SavePending(ctx, id, []byte("second")); err != nil {
			t.Fatalf("SavePending again: %v", err)
		}
		state, err := factors.Find(ctx, id)
		if err != nil || state.Enabled || string(state.Secret) != "second" || state.LastUsedStep != 0 {
			t.Fatalf("pending state = %+v, %v", state, err)
		}

		if err := factors.Enable(ctx, id, 100, codes("a", "b"), now); err != nil {
			t.Fatalf("Enable: %v", err)
		}
		if err := factors.Enable(ctx, id, 101, codes("c"), now); !errors.Is(err, auth.ErrConflict) {
			t.Fatalf("second Enable: %v, want ErrConflict", err)
		}
		if err := factors.SavePending(ctx, id, []byte("third")); !errors.Is(err, auth.ErrConflict) {
			t.Fatalf("SavePending over an enabled factor: %v, want ErrConflict", err)
		}
		state, err = factors.Find(ctx, id)
		if err != nil || !state.Enabled || string(state.Secret) != "second" || state.LastUsedStep != 100 {
			t.Fatalf("enabled state = %+v, %v", state, err)
		}
		if count, err := factors.CountUnusedRecoveryCodes(ctx, id); err != nil || count != 2 {
			t.Fatalf("recovery codes = %d, %v; want 2", count, err)
		}
	})

	t.Run("a step is claimed once and only forward", func(t *testing.T) {
		id := newUser(t, "steps@example.com")
		if claimed, err := factors.ClaimStep(ctx, id, 5); err != nil || claimed {
			t.Fatalf("claim without a factor = %v, %v", claimed, err)
		}
		_ = factors.SavePending(ctx, id, []byte("secret"))
		if claimed, _ := factors.ClaimStep(ctx, id, 5); claimed {
			t.Fatal("claimed a step on a pending factor")
		}
		if err := factors.Enable(ctx, id, 10, codes("x"), now); err != nil {
			t.Fatalf("Enable: %v", err)
		}
		for _, test := range []struct {
			step int64
			want bool
		}{{10, false}, {9, false}, {11, true}, {11, false}, {12, true}} {
			if claimed, err := factors.ClaimStep(ctx, id, test.step); err != nil || claimed != test.want {
				t.Fatalf("ClaimStep(%d) = %v, %v; want %v", test.step, claimed, err, test.want)
			}
		}
	})

	t.Run("a recovery code is spent once and replacing them voids the old set", func(t *testing.T) {
		id := newUser(t, "recovery@example.com")
		_ = factors.SavePending(ctx, id, []byte("secret"))
		if err := factors.Enable(ctx, id, 1, codes("one", "two"), now); err != nil {
			t.Fatalf("Enable: %v", err)
		}
		one := sha256.Sum256([]byte("one"))
		if spent, err := factors.ConsumeRecoveryCode(ctx, id, one, now); err != nil || !spent {
			t.Fatalf("first use = %v, %v", spent, err)
		}
		if spent, _ := factors.ConsumeRecoveryCode(ctx, id, one, now); spent {
			t.Fatal("recovery code spent twice")
		}
		other := newUser(t, "other@example.com")
		if spent, _ := factors.ConsumeRecoveryCode(ctx, other, sha256.Sum256([]byte("two")), now); spent {
			t.Fatal("another user's recovery code was accepted")
		}
		if err := factors.ReplaceRecoveryCodes(ctx, id, codes("three")); err != nil {
			t.Fatalf("ReplaceRecoveryCodes: %v", err)
		}
		if spent, _ := factors.ConsumeRecoveryCode(ctx, id, sha256.Sum256([]byte("two")), now); spent {
			t.Fatal("a replaced recovery code still works")
		}
		if count, _ := factors.CountUnusedRecoveryCodes(ctx, id); count != 1 {
			t.Fatalf("unused codes = %d, want 1", count)
		}
	})

	t.Run("challenges count failures, are consumed once and die with the factor", func(t *testing.T) {
		id := newUser(t, "challenge@example.com")
		_ = factors.SavePending(ctx, id, []byte("secret"))
		_ = factors.Enable(ctx, id, 1, codes("r"), now)
		live := sha256.Sum256([]byte("live"))
		expired := sha256.Sum256([]byte("expired"))
		kept := sha256.Sum256([]byte("kept"))
		for hash, expires := range map[[32]byte]time.Time{live: now.Add(time.Minute), expired: now, kept: now.Add(time.Minute)} {
			if err := factors.CreateChallenge(ctx, auth.NewMFAChallenge{TokenHash: hash, UserID: id, ExpiresAt: expires}); err != nil {
				t.Fatalf("CreateChallenge: %v", err)
			}
		}
		if err := factors.CreateChallenge(ctx, auth.NewMFAChallenge{TokenHash: live, UserID: id, ExpiresAt: now}); !errors.Is(err, auth.ErrConflict) {
			t.Fatalf("duplicate token: %v, want ErrConflict", err)
		}
		for want := 1; want <= 2; want++ {
			if failures, err := factors.RecordChallengeFailure(ctx, live); err != nil || failures != want {
				t.Fatalf("RecordChallengeFailure = %d, %v; want %d", failures, err, want)
			}
		}
		if challenge, err := factors.FindChallenge(ctx, live); err != nil || challenge.UserID != id || challenge.FailedAttempts != 2 || !challenge.ExpiresAt.Equal(now.Add(time.Minute)) {
			t.Fatalf("FindChallenge = %+v, %v", challenge, err)
		}
		if err := factors.DeleteExpiredChallenges(ctx, now); err != nil {
			t.Fatalf("DeleteExpiredChallenges: %v", err)
		}
		if _, err := factors.FindChallenge(ctx, expired); !errors.Is(err, auth.ErrNotFound) {
			t.Fatalf("expired challenge survived: %v", err)
		}
		if consumed, _ := factors.ConsumeChallenge(ctx, live); !consumed {
			t.Fatal("ConsumeChallenge = false")
		}
		if consumed, _ := factors.ConsumeChallenge(ctx, live); consumed {
			t.Fatal("challenge consumed twice")
		}
		if existed, err := factors.Delete(ctx, id); err != nil || !existed {
			t.Fatalf("Delete = %v, %v", existed, err)
		}
		if _, err := factors.FindChallenge(ctx, kept); !errors.Is(err, auth.ErrNotFound) {
			t.Fatalf("challenge survived the factor's deletion: %v", err)
		}
		if count, _ := factors.CountUnusedRecoveryCodes(ctx, id); count != 0 {
			t.Fatalf("recovery codes survived the factor's deletion: %d", count)
		}
		if existed, _ := factors.Delete(ctx, id); existed {
			t.Fatal("Delete reported a factor twice")
		}
	})

	t.Run("the roster reports who has an enabled factor", func(t *testing.T) {
		enabled := newUser(t, "roster-on@example.com")
		pending := newUser(t, "roster-pending@example.com")
		_ = factors.SavePending(ctx, enabled, []byte("s"))
		_ = factors.Enable(ctx, enabled, 1, codes("q"), now)
		_ = factors.SavePending(ctx, pending, []byte("s"))

		roster, err := users.List(ctx)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		seen := map[int64]bool{}
		for _, user := range roster {
			seen[user.ID] = user.MFAEnabled
		}
		if !seen[enabled] || seen[pending] {
			t.Fatalf("MFAEnabled enabled=%v pending=%v, want true and false", seen[enabled], seen[pending])
		}
	})
}
