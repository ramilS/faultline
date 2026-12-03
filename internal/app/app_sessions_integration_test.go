//go:build integration

package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/auth"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

const (
	sessionsPassword = "correct horse battery"
	laptopAgent      = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/131.0 Safari/537.36"
	phoneAgent       = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) Version/18.1 Mobile/15E148 Safari/604.1"
)

type sessionsFixture struct {
	server *httptest.Server
	pool   *pgxpool.Pool
}

func startServerForSessions(t *testing.T) sessionsFixture {
	t.Helper()
	pool := testdatabase.Migrated(t)
	authRepositories := storagepostgres.NewAuthRepository(pool)
	authService := auth.NewService(authRepositories.Users, authRepositories.Sessions, auth.ServiceOptions{})
	for _, email := range []string{"alice@example.com", "bob@example.com"} {
		if _, err := authService.CreateUser(t.Context(), email, email, sessionsPassword, auth.RoleMember); err != nil {
			t.Fatalf("create %s: %v", email, err)
		}
	}
	handler := New(Dependencies{
		Database:              pool,
		AuthService:           authService,
		UserAdminService:      auth.NewAdministration(authRepositories.Users, authRepositories.Sessions, auth.ServiceOptions{}),
		AccountSessionService: auth.NewAccountSessions(authRepositories.SessionDirectory, nil),
		LoginLimiter:          auth.NewLoginLimiter(nil),
		ScopeResolver:         access.NewResolver(storagepostgres.NewAccessRepository(pool)),
		ReportError:           func(err error) { t.Errorf("server reported: %v", err) },
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return sessionsFixture{server: server, pool: pool}
}

func (f sessionsFixture) call(t *testing.T, method, path string, cookie *http.Cookie) (int, []byte) {
	t.Helper()
	request, err := http.NewRequest(method, f.server.URL+path, http.NoBody)
	if err != nil {
		t.Fatalf("build %s %s: %v", method, path, err)
	}
	request.Header.Set("Origin", f.server.URL)
	request.AddCookie(cookie)
	response, err := f.server.Client().Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			t.Errorf("close body: %v", closeErr)
		}
	}()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read %s %s: %v", method, path, err)
	}
	return response.StatusCode, body
}

func (f sessionsFixture) listSessions(t *testing.T, cookie *http.Cookie) []map[string]any {
	t.Helper()
	status, body := f.call(t, http.MethodGet, "/api/v1/auth/sessions", cookie)
	if status != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/sessions = %d: %s", status, body)
	}
	var envelope map[string][]map[string]any
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("decode sessions: %v: %s", err, body)
	}
	return envelope["sessions"]
}

func sessionWithAgent(t *testing.T, sessions []map[string]any, userAgent string) map[string]any {
	t.Helper()
	for _, session := range sessions {
		if session["user_agent"] == userAgent {
			return session
		}
	}
	t.Fatalf("no session with user_agent %q in %v", userAgent, sessions)
	return nil
}

func sessionPath(session map[string]any) string {
	return "/api/v1/auth/sessions/" + strconv.FormatInt(int64(session["id"].(float64)), 10)
}

func (f sessionsFixture) assertSignedIn(t *testing.T, cookie *http.Cookie, want bool, who string) {
	t.Helper()
	status, _ := f.call(t, http.MethodGet, "/api/v1/auth/me", cookie)
	wantStatus := http.StatusUnauthorized
	if want {
		wantStatus = http.StatusOK
	}
	if status != wantStatus {
		t.Fatalf("%s GET /api/v1/auth/me = %d, want %d", who, status, wantStatus)
	}
}

func TestOwnSessionsAreListedAndAnotherDeviceIsSignedOut(t *testing.T) {
	fixture := startServerForSessions(t)
	laptop := signInFrom(t, fixture.server, "alice@example.com", sessionsPassword, laptopAgent)
	phone := signInFrom(t, fixture.server, "alice@example.com", sessionsPassword, phoneAgent)
	signInFrom(t, fixture.server, "bob@example.com", sessionsPassword, laptopAgent)

	sessions := fixture.listSessions(t, laptop)
	if len(sessions) != 2 {
		t.Fatalf("alice sees %d sessions, want her own 2: %v", len(sessions), sessions)
	}
	for _, key := range []string{"id", "user_agent", "created_at", "last_seen_at", "expires_at", "current"} {
		if _, ok := sessions[0][key]; !ok {
			t.Fatalf("session is missing %q: %v", key, sessions[0])
		}
	}
	if _, ok := sessions[0]["token_hash"]; ok {
		t.Fatalf("session exposes token_hash: %v", sessions[0])
	}
	if current := sessionWithAgent(t, sessions, laptopAgent)["current"]; current != true {
		t.Fatalf("laptop session current = %v, want true", current)
	}
	phoneSession := sessionWithAgent(t, sessions, phoneAgent)
	if phoneSession["current"] != false {
		t.Fatalf("phone session current = %v, want false", phoneSession["current"])
	}

	if status, body := fixture.call(t, http.MethodDelete, sessionPath(phoneSession), laptop); status != http.StatusNoContent {
		t.Fatalf("DELETE phone session = %d, want 204: %s", status, body)
	}

	fixture.assertSignedIn(t, phone, false, "revoked phone")
	fixture.assertSignedIn(t, laptop, true, "laptop")
}

func TestAnotherUsersSessionAndTheCurrentOneCannotBeRevokedById(t *testing.T) {
	fixture := startServerForSessions(t)
	alice := signInFrom(t, fixture.server, "alice@example.com", sessionsPassword, laptopAgent)
	bob := signInFrom(t, fixture.server, "bob@example.com", sessionsPassword, phoneAgent)
	bobSession := fixture.listSessions(t, bob)[0]

	status, body := fixture.call(t, http.MethodDelete, sessionPath(bobSession), alice)
	if status != http.StatusNotFound || string(body) != `{"error":"session not found"}`+"\n" {
		t.Fatalf("alice DELETE bob's session = %d %s, want 404 session not found", status, body)
	}
	fixture.assertSignedIn(t, bob, true, "bob")

	aliceSession := fixture.listSessions(t, alice)[0]
	if status, body := fixture.call(t, http.MethodDelete, sessionPath(aliceSession), alice); status != http.StatusConflict {
		t.Fatalf("DELETE current session = %d, want 409: %s", status, body)
	}
	fixture.assertSignedIn(t, alice, true, "alice")
}

func TestRevokeOthersKeepsOnlyTheCurrentSessionOfTheCaller(t *testing.T) {
	fixture := startServerForSessions(t)
	laptop := signInFrom(t, fixture.server, "alice@example.com", sessionsPassword, laptopAgent)
	phone := signInFrom(t, fixture.server, "alice@example.com", sessionsPassword, phoneAgent)
	bob := signInFrom(t, fixture.server, "bob@example.com", sessionsPassword, phoneAgent)

	if status, body := fixture.call(t, http.MethodPost, "/api/v1/auth/sessions/revoke-others", laptop); status != http.StatusNoContent {
		t.Fatalf("POST revoke-others = %d, want 204: %s", status, body)
	}

	fixture.assertSignedIn(t, phone, false, "alice's phone")
	fixture.assertSignedIn(t, laptop, true, "alice's laptop")
	fixture.assertSignedIn(t, bob, true, "bob")
}
