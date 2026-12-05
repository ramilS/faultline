//go:build integration

package app

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/api"
	"github.com/ramilS/faultline/internal/auth"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

type ssoOnlyApp struct {
	mfaApp
	memberID int64
}

func startServerWithMembersSSOOnly(t *testing.T, membersSSOOnly bool) ssoOnlyApp {
	t.Helper()
	pool := testdatabase.Migrated(t)
	repositories := storagepostgres.NewAuthRepository(pool)
	factors := storagepostgres.NewMFARepository(pool)
	limiter := auth.NewLoginLimiter(nil)
	seed := auth.NewService(repositories.Users, repositories.Sessions, auth.ServiceOptions{})
	if _, err := seed.CreateUser(t.Context(), "owner@example.com", "Owner", mfaPassword, auth.RoleOwner); err != nil {
		t.Fatalf("create owner: %v", err)
	}
	member, err := seed.CreateUser(t.Context(), "member@example.com", "Member", mfaPassword, auth.RoleMember)
	if err != nil {
		t.Fatalf("create member: %v", err)
	}
	options := auth.ServiceOptions{MFA: factors, MFALimiter: limiter, Identities: repositories.Identities, MembersUseSSOOnly: membersSSOOnly}
	authService := auth.NewService(repositories.Users, repositories.Sessions, options)
	handler := New(Dependencies{
		Database:              pool,
		AuthService:           authService,
		UserAdminService:      auth.NewAdministration(repositories.Users, repositories.Sessions, options),
		AccountSessionService: auth.NewAccountSessions(repositories.SessionDirectory, nil),
		MFAService:            auth.NewMFA(repositories.Users, repositories.Sessions, factors, options),
		LoginLimiter:          limiter,
		ScopeResolver:         access.NewResolver(storagepostgres.NewAccessRepository(pool)),
		SSOHandler:            api.NewSSOHandler(stubSSOProviders{}, authService, nil, api.Options{}),
		SSOProviders:          stubSSOProviders{},
		MembersUseSSOOnly:     membersSSOOnly,
		ReportError:           func(err error) { t.Errorf("server reported: %v", err) },
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return ssoOnlyApp{server: server, memberID: member.ID}
}

func TestMembersSSOOnlyRefusesMemberPasswordsAndKeepsTheOwners(t *testing.T) {
	app := startServerWithMembersSSOOnly(t, true)

	member := app.passwordStep(t, "member@example.com")
	wrongPassword := app.send(t, http.MethodPost, "/api/v1/auth/login", `{"email":"member@example.com","password":"not the password"}`)
	unknown := app.send(t, http.MethodPost, "/api/v1/auth/login", `{"email":"nobody@example.com","password":"`+mfaPassword+`"}`)
	for name, response := range map[string]mfaResponse{"member": member, "wrong password": wrongPassword, "unknown": unknown} {
		if response.status != http.StatusUnauthorized || string(response.body) != `{"error":"invalid credentials"}`+"\n" || response.cookie(api.SessionCookieName) != nil {
			t.Fatalf("%s login = %d %s, want the generic 401", name, response.status, response.body)
		}
	}

	owner := signIn(t, app.server, "owner@example.com", mfaPassword)
	reset := app.send(t, http.MethodPost, "/api/v1/users/"+strconv.FormatInt(app.memberID, 10)+"/password", `{"password":"a-new-password-12"}`, owner)
	if reset.status != http.StatusForbidden || string(reset.body) != `{"error":"members sign in with single sign-on"}`+"\n" {
		t.Fatalf("owner resets a member's password = %d %s", reset.status, reset.body)
	}
	if changed := app.send(t, http.MethodPost, "/api/v1/auth/password", `{"current_password":"`+mfaPassword+`","new_password":"a-new-password-12"}`, owner); changed.status != http.StatusNoContent {
		t.Fatalf("owner changes own password = %d %s", changed.status, changed.body)
	}

	providers := app.send(t, http.MethodGet, "/api/v1/auth/providers", "")
	if string(providers.body) != `{"sso":{"enabled":true,"provider":"google","providers":[{"slug":"google","name":"Google"}],"required_for_members":true},"mcp_oauth":{"enabled":false}}`+"\n" {
		t.Fatalf("providers = %s", providers.body)
	}
}

func TestWithoutMembersSSOOnlyAMemberSignsInWithAPassword(t *testing.T) {
	app := startServerWithMembersSSOOnly(t, false)

	signIn(t, app.server, "member@example.com", mfaPassword)
	providers := app.send(t, http.MethodGet, "/api/v1/auth/providers", "")
	if string(providers.body) != `{"sso":{"enabled":true,"provider":"google","providers":[{"slug":"google","name":"Google"}]},"mcp_oauth":{"enabled":false}}`+"\n" {
		t.Fatalf("providers = %s", providers.body)
	}
}
