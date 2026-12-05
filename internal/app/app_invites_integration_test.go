//go:build integration

package app

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/group"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

type inviteApp struct {
	mfaApp
	groupID int64
	groups  group.Repository
}

func startServerForInvites(t *testing.T) inviteApp {
	t.Helper()
	pool := testdatabase.Migrated(t)
	repositories := storagepostgres.NewAuthRepository(pool)
	factors := storagepostgres.NewMFARepository(pool)
	invites := storagepostgres.NewInviteRepository(pool)
	groups := storagepostgres.NewGroupRepository(pool)
	limiter := auth.NewLoginLimiter(nil)
	options := auth.ServiceOptions{MFA: factors, MFALimiter: limiter, Invites: invites}
	authService := auth.NewService(repositories.Users, repositories.Sessions, options)
	administration := auth.NewAdministration(repositories.Users, repositories.Sessions, options)
	if _, err := authService.CreateUser(t.Context(), "owner@example.com", "Owner", mfaPassword, auth.RoleOwner); err != nil {
		t.Fatalf("create owner: %v", err)
	}
	backend, err := groups.Create(t.Context(), group.NewGroup{Name: "backend"})
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	handler := New(Dependencies{
		Database:              pool,
		AuthService:           authService,
		UserAdminService:      administration,
		InviteAdminService:    administration,
		InviteAcceptService:   authService,
		AccountSessionService: auth.NewAccountSessions(repositories.SessionDirectory, nil),
		MFAService:            auth.NewMFA(repositories.Users, repositories.Sessions, factors, auth.ServiceOptions{}),
		LoginLimiter:          limiter,
		ScopeResolver:         access.NewResolver(storagepostgres.NewAccessRepository(pool)),
		ReportError:           func(err error) { t.Errorf("server reported: %v", err) },
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return inviteApp{server: server, groupID: backend.ID, groups: groups}
}

func (a inviteApp) createInvite(t *testing.T, owner *http.Cookie, email string) (int64, string) {
	t.Helper()
	created := a.send(t, http.MethodPost, "/api/v1/users/invites",
		`{"email":"`+email+`","group_id":`+strconv.FormatInt(a.groupID, 10)+`}`, owner)
	if created.status != http.StatusCreated {
		t.Fatalf("create invite = %d: %s", created.status, created.body)
	}
	var body struct {
		Invite struct {
			ID     int64  `json:"id"`
			Status string `json:"status"`
		} `json:"invite"`
		Path string `json:"path"`
	}
	decodeInto(t, created, &body)
	if body.Invite.Status != "pending" || !strings.HasPrefix(body.Path, "/invite/") {
		t.Fatalf("created invite = %s", created.body)
	}
	return body.Invite.ID, strings.TrimPrefix(body.Path, "/invite/")
}

func TestInviteLinkCreatesAMemberWhoCanSignIn(t *testing.T) {
	app := startServerForInvites(t)
	owner := signIn(t, app.server, "owner@example.com", mfaPassword)
	inviteID, token := app.createInvite(t, owner, "ann@example.com")

	lookup := app.send(t, http.MethodPost, "/api/v1/auth/invite", `{"token":"`+token+`"}`)
	if lookup.status != http.StatusOK || !strings.Contains(string(lookup.body), `"email":"ann@example.com"`) {
		t.Fatalf("lookup = %d: %s", lookup.status, lookup.body)
	}

	accepted := app.send(t, http.MethodPost, "/api/v1/auth/invite/accept",
		`{"token":"`+token+`","name":"Ann","password":"`+mfaPassword+`"}`)
	if accepted.status != http.StatusCreated || accepted.cookie("faultline_session") == nil {
		t.Fatalf("accept = %d: %s", accepted.status, accepted.body)
	}
	if !strings.Contains(string(accepted.body), `"role":"member"`) {
		t.Fatalf("accept body = %s", accepted.body)
	}
	me := app.send(t, http.MethodGet, "/api/v1/auth/me", "", accepted.cookie("faultline_session"))
	if me.status != http.StatusOK || !strings.Contains(string(me.body), `"email":"ann@example.com"`) {
		t.Fatalf("me = %d: %s", me.status, me.body)
	}
	signIn(t, app.server, "ann@example.com", mfaPassword)

	detail, err := app.groups.Find(t.Context(), app.groupID)
	if err != nil || len(detail.UserIDs) != 1 {
		t.Fatalf("group members = %v, %v", detail.UserIDs, err)
	}

	listed := app.send(t, http.MethodGet, "/api/v1/users/invites", "", owner)
	if listed.status != http.StatusOK || !strings.Contains(string(listed.body), `"id":`+strconv.FormatInt(inviteID, 10)) ||
		!strings.Contains(string(listed.body), `"status":"accepted"`) {
		t.Fatalf("list = %d: %s", listed.status, listed.body)
	}
}

func TestInviteLinkRefusals(t *testing.T) {
	app := startServerForInvites(t)
	owner := signIn(t, app.server, "owner@example.com", mfaPassword)
	accept := func(token string) mfaResponse {
		return app.send(t, http.MethodPost, "/api/v1/auth/invite/accept",
			`{"token":"`+token+`","name":"Someone","password":"`+mfaPassword+`"}`)
	}

	_, used := app.createInvite(t, owner, "used@example.com")
	if first := accept(used); first.status != http.StatusCreated {
		t.Fatalf("first accept = %d: %s", first.status, first.body)
	}
	if again := accept(used); again.status != http.StatusGone || again.cookie("faultline_session") != nil {
		t.Fatalf("second accept = %d: %s", again.status, again.body)
	}

	revokedID, revoked := app.createInvite(t, owner, "revoked@example.com")
	if response := app.send(t, http.MethodPost, "/api/v1/users/invites/"+strconv.FormatInt(revokedID, 10)+"/revoke", "", owner); response.status != http.StatusOK {
		t.Fatalf("revoke = %d: %s", response.status, response.body)
	}
	if response := accept(revoked); response.status != http.StatusGone {
		t.Fatalf("accept revoked = %d: %s", response.status, response.body)
	}
	if response := app.send(t, http.MethodPost, "/api/v1/auth/invite", `{"token":"`+revoked+`"}`); response.status != http.StatusGone {
		t.Fatalf("lookup revoked = %d: %s", response.status, response.body)
	}

	if response := app.send(t, http.MethodPost, "/api/v1/users/invites", `{"email":"owner@example.com"}`, owner); response.status != http.StatusConflict {
		t.Fatalf("invite an existing account = %d: %s", response.status, response.body)
	}

	member := signIn(t, app.server, "used@example.com", mfaPassword)
	if response := app.send(t, http.MethodPost, "/api/v1/users/invites", `{"email":"x@example.com"}`, member); response.status != http.StatusForbidden {
		t.Fatalf("member creates invite = %d: %s", response.status, response.body)
	}
}
