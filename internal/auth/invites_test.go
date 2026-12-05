package auth_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/auth"
)

type fakeInvites struct {
	byHash   map[[32]byte]*auth.Invite
	accepted []auth.InviteAccount
}

func (r *fakeInvites) Create(_ context.Context, input auth.NewInvite) (auth.Invite, error) {
	if r.byHash == nil {
		r.byHash = map[[32]byte]*auth.Invite{}
	}
	invite := auth.Invite{ID: int64(len(r.byHash) + 1), Email: input.Email, GroupID: input.GroupID, ExpiresAt: input.ExpiresAt}
	r.byHash[input.TokenHash] = &invite
	return invite, nil
}

func (r *fakeInvites) List(context.Context) ([]auth.Invite, error) {
	invites := make([]auth.Invite, 0, len(r.byHash))
	for _, invite := range r.byHash {
		invites = append(invites, *invite)
	}
	return invites, nil
}

func (r *fakeInvites) Revoke(_ context.Context, id int64, at time.Time) (auth.Invite, error) {
	for _, invite := range r.byHash {
		if invite.ID == id && invite.AcceptedAt == nil && invite.RevokedAt == nil {
			invite.RevokedAt = &at
			return *invite, nil
		}
	}
	return auth.Invite{}, auth.ErrNotFound
}

func (r *fakeInvites) FindPending(_ context.Context, hash [32]byte, now time.Time) (auth.Invite, error) {
	invite, ok := r.byHash[hash]
	if !ok || invite.AcceptedAt != nil || invite.RevokedAt != nil || !now.Before(invite.ExpiresAt) {
		return auth.Invite{}, auth.ErrNotFound
	}
	return *invite, nil
}

func (r *fakeInvites) Accept(ctx context.Context, hash [32]byte, now time.Time, account auth.InviteAccount) (auth.User, error) {
	invite, err := r.FindPending(ctx, hash, now)
	if err != nil {
		return auth.User{}, err
	}
	r.byHash[hash].AcceptedAt = &now
	r.accepted = append(r.accepted, account)
	return auth.User{ID: 42, Email: invite.Email, Name: account.Name, Role: auth.RoleMember}, nil
}

type fixedClock struct{ now time.Time }

func (c *fixedClock) Now() time.Time { return c.now }

type inviteFixture struct {
	clock    *fixedClock
	users    *fakeUserRepository
	invites  *fakeInvites
	admin    *auth.Administration
	service  *auth.Service
	sessions *fakeSessionRepository
}

func newInviteFixture() inviteFixture {
	clock := &fixedClock{now: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)}
	users := &fakeUserRepository{byID: map[int64]auth.User{1: {ID: 1, Email: "owner@example.com", Name: "Owner", Role: auth.RoleOwner}}}
	invites := &fakeInvites{}
	sessions := &fakeSessionRepository{}
	options := auth.ServiceOptions{Clock: clock, Invites: invites, Entropy: bytes.NewReader(bytes.Repeat([]byte{7}, 4096))}
	return inviteFixture{
		clock:    clock,
		users:    users,
		invites:  invites,
		admin:    auth.NewAdministration(users, sessions, options),
		service:  auth.NewService(users, sessions, options),
		sessions: sessions,
	}
}

func TestCreateInviteDefaultsToSevenDaysAndStoresOnlyTheTokenHash(t *testing.T) {
	fixture := newInviteFixture()
	invite, token, err := fixture.admin.CreateInvite(t.Context(), 1, " Ann@Example.com ", nil, 0)
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	if invite.Email != "ann@example.com" || invite.Status != auth.InvitePending {
		t.Fatalf("invite = %+v", invite)
	}
	if want := fixture.clock.now.Add(7 * 24 * time.Hour); !invite.ExpiresAt.Equal(want) {
		t.Fatalf("ExpiresAt = %s, want %s", invite.ExpiresAt, want)
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		t.Fatalf("token is not base64url: %v", err)
	}
	if _, ok := fixture.invites.byHash[sha256.Sum256(raw)]; !ok {
		t.Fatal("the stored key must be the SHA-256 of the token")
	}
	for hash := range fixture.invites.byHash {
		if bytes.Contains(hash[:], raw) {
			t.Fatal("the raw token must not be stored")
		}
	}
}

func TestCreateInviteRefusals(t *testing.T) {
	cases := map[string]struct {
		email    string
		lifetime time.Duration
		want     error
	}{
		"existing account":    {email: "owner@example.com", want: auth.ErrConflict},
		"invalid email":       {email: "not an email", want: auth.ErrEmailInvalid},
		"lifetime too short":  {email: "ann@example.com", lifetime: time.Minute, want: auth.ErrInviteLifetime},
		"lifetime over limit": {email: "ann@example.com", lifetime: 31 * 24 * time.Hour, want: auth.ErrInviteLifetime},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			fixture := newInviteFixture()
			if _, _, err := fixture.admin.CreateInvite(t.Context(), 1, testCase.email, nil, testCase.lifetime); !errors.Is(err, testCase.want) {
				t.Fatalf("CreateInvite = %v, want %v", err, testCase.want)
			}
			if len(fixture.invites.byHash) != 0 {
				t.Fatal("a refused invite must not be stored")
			}
		})
	}
}

func TestAcceptInviteCreatesAPasswordAccountAndSignsIn(t *testing.T) {
	fixture := newInviteFixture()
	_, token, err := fixture.admin.CreateInvite(t.Context(), 1, "ann@example.com", nil, 0)
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	user, session, err := fixture.service.AcceptInvite(t.Context(), token, "  Ann  ", "correct horse battery", auth.SessionClient{})
	if err != nil {
		t.Fatalf("AcceptInvite: %v", err)
	}
	if user.Email != "ann@example.com" || session == "" {
		t.Fatalf("user = %+v, session = %q", user, session)
	}
	account := fixture.invites.accepted[0]
	if account.Name != "Ann" || account.Provider != "" {
		t.Fatalf("account = %+v", account)
	}
	if ok, err := auth.VerifyPassword(account.PasswordHash, "correct horse battery"); err != nil || !ok {
		t.Fatalf("stored hash does not verify: %v, %v", ok, err)
	}
	if _, _, err := fixture.service.AcceptInvite(t.Context(), token, "Ann", "correct horse battery", auth.SessionClient{}); !errors.Is(err, auth.ErrInviteInvalid) {
		t.Fatalf("second AcceptInvite = %v, want ErrInviteInvalid", err)
	}
}

func TestAcceptInviteRefusals(t *testing.T) {
	cases := map[string]struct {
		prepare  func(fixture inviteFixture, token string) string
		name     string
		password string
		want     error
	}{
		"malformed token": {prepare: func(inviteFixture, string) string { return "nope" }, want: auth.ErrInviteInvalid},
		"unknown token": {prepare: func(inviteFixture, string) string {
			return base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
		}, want: auth.ErrInviteInvalid},
		"expired": {prepare: func(fixture inviteFixture, token string) string {
			fixture.clock.now = fixture.clock.now.Add(7 * 24 * time.Hour)
			return token
		}, want: auth.ErrInviteInvalid},
		"revoked": {prepare: func(fixture inviteFixture, token string) string {
			if _, err := fixture.admin.RevokeInvite(context.Background(), 1); err != nil {
				panic(err)
			}
			return token
		}, want: auth.ErrInviteInvalid},
		"blank name":     {name: " ", want: auth.ErrNameRequired},
		"short password": {password: "short", want: auth.ErrPasswordTooShort},
	}
	for caseName, testCase := range cases {
		t.Run(caseName, func(t *testing.T) {
			fixture := newInviteFixture()
			_, token, err := fixture.admin.CreateInvite(t.Context(), 1, "ann@example.com", nil, 0)
			if err != nil {
				t.Fatalf("CreateInvite: %v", err)
			}
			if testCase.prepare != nil {
				token = testCase.prepare(fixture, token)
			}
			name, password := "Ann", "correct horse battery"
			if testCase.name != "" {
				name = testCase.name
			}
			if testCase.password != "" {
				password = testCase.password
			}
			if _, _, err := fixture.service.AcceptInvite(t.Context(), token, name, password, auth.SessionClient{}); !errors.Is(err, testCase.want) {
				t.Fatalf("AcceptInvite = %v, want %v", err, testCase.want)
			}
			if len(fixture.invites.accepted) != 0 {
				t.Fatal("a refused acceptance must create no account")
			}
		})
	}
}

func TestAcceptInviteWithIdentityRequiresTheInvitedAddress(t *testing.T) {
	cases := map[string]struct {
		email string
		want  error
	}{
		"invited address":  {email: "ANN@example.com"},
		"another address":  {email: "bob@example.com", want: auth.ErrInviteEmailMismatch},
		"no address claim": {email: "", want: auth.ErrInviteEmailMismatch},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			fixture := newInviteFixture()
			_, token, err := fixture.admin.CreateInvite(t.Context(), 1, "ann@example.com", nil, 0)
			if err != nil {
				t.Fatalf("CreateInvite: %v", err)
			}
			claims := auth.IdentityClaims{Subject: "sub-ann", Email: testCase.email, Name: "Ann"}
			_, session, err := fixture.service.AcceptInviteWithIdentity(t.Context(), token, auth.ProviderGoogle, claims, auth.SessionClient{})
			if !errors.Is(err, testCase.want) {
				t.Fatalf("AcceptInviteWithIdentity = %v, want %v", err, testCase.want)
			}
			if testCase.want != nil {
				if len(fixture.invites.accepted) != 0 {
					t.Fatal("a refused acceptance must create no account")
				}
				return
			}
			account := fixture.invites.accepted[0]
			if session == "" || account.Provider != auth.ProviderGoogle || account.Subject != "sub-ann" || account.PasswordHash != "" {
				t.Fatalf("session = %q, account = %+v", session, account)
			}
		})
	}
}
