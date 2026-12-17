package apitoken

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/auth"
)

type fakeRepository struct {
	created    Token
	stored     Token
	user       auth.User
	findErr    error
	touchErr   error
	touchedID  int64
	findPrefix string
}

func (f *fakeRepository) Create(_ context.Context, token Token) (Token, error) {
	f.created = token
	token.ID = 1
	return token, nil
}

func (f *fakeRepository) ListByUserID(context.Context, int64) ([]Token, error) { return nil, nil }

func (f *fakeRepository) Revoke(context.Context, int64, int64) error { return nil }

func (f *fakeRepository) FindByPrefix(_ context.Context, prefix string) (Token, auth.User, error) {
	f.findPrefix = prefix
	return f.stored, f.user, f.findErr
}

func (f *fakeRepository) Touch(_ context.Context, id int64) error {
	f.touchedID = id
	return f.touchErr
}

func issueToken(t *testing.T, random byte) (*fakeRepository, *Service, string) {
	t.Helper()
	repo := &fakeRepository{user: auth.User{ID: 7, Email: "alice@example.com", Role: auth.RoleMember}}
	service := NewService(repo, Options{Random: bytes.NewReader(bytes.Repeat([]byte{random}, 64))})
	created, raw, err := service.Create(t.Context(), 7, NewToken{Name: "  claude code  ", Scope: ScopeRead})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	repo.stored = created
	return repo, service, raw
}

func TestCreatePersistsOnlyTheHashAndDisclosesTheRawTokenOnce(t *testing.T) {
	repo, _, raw := issueToken(t, 7)

	if !strings.HasPrefix(raw, "fl_pat_") {
		t.Fatalf("raw token = %q, want fl_pat_ prefix", raw)
	}
	if repo.created.TokenHash != sha256.Sum256([]byte(raw)) || repo.created.UserID != 7 || repo.created.Name != "claude code" {
		t.Fatalf("persisted token = %+v", repo.created)
	}
	if !strings.Contains(raw, repo.created.TokenPrefix) {
		t.Fatalf("raw token %q does not carry its lookup prefix %q", raw, repo.created.TokenPrefix)
	}
}

func TestCreateRejectsBlankAndOverlongNames(t *testing.T) {
	service := NewService(&fakeRepository{}, Options{})
	for _, name := range []string{"", "   ", strings.Repeat("x", 101)} {
		if _, _, err := service.Create(t.Context(), 7, NewToken{Name: name, Scope: ScopeRead}); !errors.Is(err, ErrInvalidName) {
			t.Errorf("Create(%q) err = %v, want ErrInvalidName", name, err)
		}
	}
	if _, _, err := service.Create(t.Context(), 7, NewToken{Name: strings.Repeat("x", 100), Scope: ScopeRead}); err != nil {
		t.Errorf("Create(100 chars) err = %v, want nil", err)
	}
}

func TestAuthenticateReturnsTheTokenOwnerAndRecordsUse(t *testing.T) {
	repo, service, raw := issueToken(t, 0xff)

	access, err := service.Authenticate(t.Context(), raw)
	if err != nil || access.TokenID != 1 || access.User.ID != 7 || access.User.Email != "alice@example.com" || access.Scope != ScopeRead {
		t.Fatalf("Authenticate = %+v, %v", access, err)
	}
	if repo.findPrefix != repo.stored.TokenPrefix || repo.touchedID != repo.stored.ID {
		t.Fatalf("looked up %q, touched %d; want %q, %d", repo.findPrefix, repo.touchedID, repo.stored.TokenPrefix, repo.stored.ID)
	}
}

func TestTokenScopeIsStoredAndReturnedOnAuthentication(t *testing.T) {
	repo := &fakeRepository{user: auth.User{ID: 7, Email: "alice@example.com", Role: auth.RoleMember}}
	service := NewService(repo, Options{})
	created, raw, err := service.Create(t.Context(), 7, NewToken{Name: "assistant", Scope: ScopeReadWrite})
	if err != nil || repo.created.Scope != ScopeReadWrite {
		t.Fatalf("Create = %+v, %v; persisted scope %q", created, err, repo.created.Scope)
	}
	repo.stored = created
	access, err := service.Authenticate(t.Context(), raw)
	if err != nil || !access.Scope.AllowsWrite() {
		t.Fatalf("Authenticate = %+v, %v; want write access", access, err)
	}
	for _, invalid := range []Scope{"", "write", "root"} {
		if _, _, err := service.Create(t.Context(), 7, NewToken{Name: "x", Scope: invalid}); !errors.Is(err, ErrInvalidScope) {
			t.Errorf("Create(scope %q) err = %v, want ErrInvalidScope", invalid, err)
		}
	}
}

func TestAdminTokenKeepsItsScopeAndCannotWriteIssues(t *testing.T) {
	repo := &fakeRepository{user: auth.User{ID: 7, Role: auth.RoleOwner}}
	service := NewService(repo, Options{})
	created, raw, err := service.Create(t.Context(), 7, NewToken{Name: "setup", Scope: ScopeAdmin})
	if err != nil || repo.created.Scope != "admin" {
		t.Fatalf("Create = %+v, %v; persisted scope %q", created, err, repo.created.Scope)
	}
	repo.stored = created
	access, err := service.Authenticate(t.Context(), raw)
	if err != nil || access.Scope != ScopeAdmin || access.Scope.AllowsWrite() {
		t.Fatalf("Authenticate = %+v, %v; want admin without issue writes", access, err)
	}
}

func TestAuthenticateRefusesTokensThatMustNotAct(t *testing.T) {
	revokedAt := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		mutate func(repo *fakeRepository, raw string) string
	}{
		{"malformed", func(_ *fakeRepository, _ string) string { return "fl_pat_short" }},
		{"other marker", func(_ *fakeRepository, raw string) string { return strings.Replace(raw, "fl_pat_", "fl_art_", 1) }},
		{"unknown prefix", func(repo *fakeRepository, raw string) string { repo.findErr = ErrNotFound; return raw }},
		{"wrong secret", func(repo *fakeRepository, raw string) string {
			repo.stored.TokenHash = sha256.Sum256([]byte("other"))
			return raw
		}},
		{"revoked", func(repo *fakeRepository, raw string) string { repo.stored.RevokedAt = &revokedAt; return raw }},
		{"deactivated owner", func(repo *fakeRepository, raw string) string { repo.user.DeactivatedAt = &revokedAt; return raw }},
		{"deleted while in use", func(repo *fakeRepository, raw string) string { repo.touchErr = ErrNotFound; return raw }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			repo, service, raw := issueToken(t, 3)
			presented := testCase.mutate(repo, raw)
			if _, err := service.Authenticate(t.Context(), presented); !errors.Is(err, ErrUnauthorized) {
				t.Fatalf("Authenticate err = %v, want ErrUnauthorized", err)
			}
		})
	}
}

func TestAuthenticateSurfacesStorageFailuresAsErrors(t *testing.T) {
	repo, service, raw := issueToken(t, 5)
	repo.findErr = errors.New("connection reset")

	_, err := service.Authenticate(t.Context(), raw)
	if err == nil || errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Authenticate err = %v, want a storage error distinct from ErrUnauthorized", err)
	}
}

func TestCreateSetsExpiryFromTheLifetime(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	repo := &fakeRepository{}
	service := NewService(repo, Options{Now: func() time.Time { return now }})
	lifetime := 90 * 24 * time.Hour

	created, _, err := service.Create(t.Context(), 7, NewToken{Name: "ci", Lifetime: &lifetime, Scope: ScopeRead})
	if err != nil || created.ExpiresAt == nil || !created.ExpiresAt.Equal(now.Add(lifetime)) {
		t.Fatalf("Create = %+v, %v; want expiry %s", created, err, now.Add(lifetime))
	}
	if _, _, err := service.Create(t.Context(), 7, NewToken{Name: "forever", Scope: ScopeRead}); err != nil || repo.created.ExpiresAt != nil {
		t.Fatalf("Create without lifetime = %+v, %v; want no expiry", repo.created, err)
	}
	for _, invalid := range []time.Duration{0, -time.Hour, MaximumLifetime + time.Second} {
		if _, _, err := service.Create(t.Context(), 7, NewToken{Name: "ci", Lifetime: &invalid, Scope: ScopeRead}); !errors.Is(err, ErrInvalidLifetime) {
			t.Errorf("Create(lifetime %s) err = %v, want ErrInvalidLifetime", invalid, err)
		}
	}
	if _, _, err := service.Create(t.Context(), 7, NewToken{Name: "ci", Lifetime: new(MaximumLifetime), Scope: ScopeRead}); err != nil {
		t.Errorf("Create(maximum lifetime) err = %v, want nil", err)
	}
}

func TestAuthenticateRefusesATokenFromTheMomentItExpires(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	repo, _, raw := issueToken(t, 9)
	service := NewService(repo, Options{Now: func() time.Time { return now }})

	expiresAt := now.Add(time.Second)
	repo.stored.ExpiresAt = &expiresAt
	if _, err := service.Authenticate(t.Context(), raw); err != nil {
		t.Fatalf("Authenticate one second before expiry err = %v, want nil", err)
	}
	repo.stored.ExpiresAt = &now
	if _, err := service.Authenticate(t.Context(), raw); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Authenticate at expiry err = %v, want ErrUnauthorized", err)
	}
}
