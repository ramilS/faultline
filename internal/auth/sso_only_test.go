package auth_test

import (
	"context"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/ramilS/faultline/internal/auth"
)

const ssoOnlyPassword = "the-real-one-12"

func ssoOnlyUsers(t *testing.T) *fakeUserRepository {
	t.Helper()
	hash, err := auth.HashPassword(ssoOnlyPassword, rand.Reader)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	return &fakeUserRepository{byID: map[int64]auth.User{
		1: {ID: 1, Email: "owner@example.com", PasswordHash: hash, Role: auth.RoleOwner},
		5: {ID: 5, Email: "member@example.com", PasswordHash: hash, Role: auth.RoleMember},
	}}
}

func TestPasswordSignInByRoleWhenMembersUseSSOOnly(t *testing.T) {
	cases := map[string]struct {
		membersSSOOnly bool
		email          string
		wantErr        error
	}{
		"member refused":           {membersSSOOnly: true, email: "member@example.com", wantErr: auth.ErrInvalidCredentials},
		"owner keeps the password": {membersSSOOnly: true, email: "owner@example.com"},
		"member without switch":    {membersSSOOnly: false, email: "member@example.com"},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			service := auth.NewService(ssoOnlyUsers(t), &fakeSessionRepository{}, auth.ServiceOptions{MembersUseSSOOnly: testCase.membersSSOOnly})
			outcome, err := service.Login(t.Context(), testCase.email, ssoOnlyPassword, auth.SessionClient{})
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("Login = %v, want %v", err, testCase.wantErr)
			}
			if (testCase.wantErr == nil) != (outcome.SessionToken != "") {
				t.Fatalf("session token issued = %v, want %v", outcome.SessionToken != "", testCase.wantErr == nil)
			}
		})
	}
}

func TestPasswordWritesByRoleWhenMembersUseSSOOnly(t *testing.T) {
	cases := map[string]struct {
		run     func(admin *auth.Administration) error
		wantErr error
	}{
		"member changes own password": {
			run: func(admin *auth.Administration) error {
				return admin.ChangeOwnPassword(t.Context(), 5, ssoOnlyPassword, "a-new-password-12", actingSession)
			},
			wantErr: auth.ErrPasswordSignInDisabled,
		},
		"owner changes own password": {
			run: func(admin *auth.Administration) error {
				return admin.ChangeOwnPassword(t.Context(), 1, ssoOnlyPassword, "a-new-password-12", actingSession)
			},
		},
		"owner sets a member's password": {
			run:     func(admin *auth.Administration) error { return admin.SetPassword(t.Context(), 5, "a-new-password-12") },
			wantErr: auth.ErrPasswordSignInDisabled,
		},
		"owner creates a password member": {
			run: func(admin *auth.Administration) error {
				_, err := admin.Create(t.Context(), "new@example.com", "New", "a-new-password-12", auth.RoleMember)
				return err
			},
			wantErr: auth.ErrPasswordSignInDisabled,
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			users := ssoOnlyUsers(t)
			admin := auth.NewAdministration(users, &fakeSessionRepository{}, auth.ServiceOptions{MembersUseSSOOnly: true})
			if err := testCase.run(admin); !errors.Is(err, testCase.wantErr) {
				t.Fatalf("err = %v, want %v", err, testCase.wantErr)
			}
			wantWrites := 0
			if testCase.wantErr == nil {
				wantWrites = 1
			}
			if users.passwordWrites != wantWrites || (testCase.wantErr != nil && len(users.created) != 0) {
				t.Fatalf("passwordWrites = %d, created = %d", users.passwordWrites, len(users.created))
			}
		})
	}
}

type enrollmentOnlyFactors struct {
	auth.MFARepository
}

func (enrollmentOnlyFactors) Find(context.Context, int64) (auth.MFAState, error) {
	return auth.MFAState{}, auth.ErrNotFound
}

func (enrollmentOnlyFactors) SavePending(context.Context, int64, []byte) error { return nil }

func TestTwoFactorIsUnavailableToAMemberWhenMembersUseSSOOnly(t *testing.T) {
	cases := map[string]struct {
		id            int64
		wantAvailable bool
	}{
		"member": {id: 5},
		"owner":  {id: 1, wantAvailable: true},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			factors := &enrollmentOnlyFactors{}
			mfa := auth.NewMFA(ssoOnlyUsers(t), &fakeSessionRepository{}, factors, auth.ServiceOptions{MembersUseSSOOnly: true})
			status, err := mfa.Status(t.Context(), testCase.id)
			if err != nil || status.Available != testCase.wantAvailable {
				t.Fatalf("Status = %+v, %v; want available %v", status, err, testCase.wantAvailable)
			}
			_, err = mfa.BeginEnrollment(t.Context(), testCase.id, ssoOnlyPassword)
			if testCase.wantAvailable != (err == nil) || (!testCase.wantAvailable && !errors.Is(err, auth.ErrMFAUnavailable)) {
				t.Fatalf("BeginEnrollment = %v", err)
			}
		})
	}
}

func TestInviteAcceptanceWhenMembersUseSSOOnly(t *testing.T) {
	fixture := newInviteFixture()
	_, token, err := fixture.admin.CreateInvite(t.Context(), 1, "ann@example.com", nil, 0)
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	service := auth.NewService(fixture.users, fixture.sessions, auth.ServiceOptions{Clock: fixture.clock, Invites: fixture.invites, MembersUseSSOOnly: true})

	if _, _, err := service.AcceptInvite(t.Context(), token, "Ann", "correct horse battery", auth.SessionClient{}); !errors.Is(err, auth.ErrPasswordSignInDisabled) {
		t.Fatalf("AcceptInvite = %v, want ErrPasswordSignInDisabled", err)
	}
	claims := auth.IdentityClaims{Subject: "sub-ann", Email: "ann@example.com", Name: "Ann"}
	if _, _, err := service.AcceptInviteWithIdentity(t.Context(), token, auth.ProviderGoogle, claims, auth.SessionClient{}); err != nil {
		t.Fatalf("AcceptInviteWithIdentity = %v, want the SSO path to stay open", err)
	}
}
