//go:build integration

package app

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/api"
	"github.com/ramilS/faultline/internal/auth"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

const mfaPassword = "correct horse battery"

type mfaApp struct {
	server  *httptest.Server
	aliceID int64
}

func startServerForMFA(t *testing.T) mfaApp {
	t.Helper()
	pool := testdatabase.Migrated(t)
	repositories := storagepostgres.NewAuthRepository(pool)
	factors := storagepostgres.NewMFARepository(pool)
	limiter := auth.NewLoginLimiter(nil)
	authService := auth.NewService(repositories.Users, repositories.Sessions, auth.ServiceOptions{MFA: factors, MFALimiter: limiter})
	alice, err := authService.CreateUser(t.Context(), "alice@example.com", "Alice", mfaPassword, auth.RoleMember)
	if err != nil {
		t.Fatalf("create alice: %v", err)
	}
	if _, err := authService.CreateUser(t.Context(), "owner@example.com", "Owner", mfaPassword, auth.RoleOwner); err != nil {
		t.Fatalf("create owner: %v", err)
	}
	handler := New(Dependencies{
		Database:              pool,
		AuthService:           authService,
		UserAdminService:      auth.NewAdministration(repositories.Users, repositories.Sessions, auth.ServiceOptions{}),
		AccountSessionService: auth.NewAccountSessions(repositories.SessionDirectory, nil),
		MFAService:            auth.NewMFA(repositories.Users, repositories.Sessions, factors, auth.ServiceOptions{}),
		LoginLimiter:          limiter,
		ScopeResolver:         access.NewResolver(storagepostgres.NewAccessRepository(pool)),
		ReportError:           func(err error) { t.Errorf("server reported: %v", err) },
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return mfaApp{server: server, aliceID: alice.ID}
}

type mfaResponse struct {
	status  int
	body    []byte
	cookies []*http.Cookie
}

func (r mfaResponse) cookie(name string) *http.Cookie {
	for _, cookie := range r.cookies {
		if cookie.Name == name && cookie.MaxAge >= 0 {
			return cookie
		}
	}
	return nil
}

func (a mfaApp) send(t *testing.T, method, path, body string, cookies ...*http.Cookie) mfaResponse {
	t.Helper()
	request, err := http.NewRequest(method, a.server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("build %s %s: %v", method, path, err)
	}
	request.Header.Set("Origin", a.server.URL)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response, err := a.server.Client().Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			t.Errorf("close body: %v", closeErr)
		}
	}()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read %s %s: %v", method, path, err)
	}
	return mfaResponse{status: response.StatusCode, body: data, cookies: response.Cookies()}
}

func authenticatorCode(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		t.Fatalf("decode secret %q: %v", secret, err)
	}
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(at.Unix()/30))
	mac := hmac.New(sha1.New, key)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[offset:])&0x7fffffff)%1_000_000)
}

func decodeInto(t *testing.T, response mfaResponse, target any) {
	t.Helper()
	if err := json.Unmarshal(response.body, target); err != nil {
		t.Fatalf("decode %s: %v", response.body, err)
	}
}

func (a mfaApp) passwordStep(t *testing.T, email string) mfaResponse {
	t.Helper()
	return a.send(t, http.MethodPost, "/api/v1/auth/login", `{"email":"`+email+`","password":"`+mfaPassword+`"}`)
}

func (a mfaApp) enrollAlice(t *testing.T) (string, []string) {
	t.Helper()
	session := signIn(t, a.server, "alice@example.com", mfaPassword)
	setup := a.send(t, http.MethodPost, "/api/v1/auth/mfa/setup", `{"password":"`+mfaPassword+`"}`, session)
	if setup.status != http.StatusOK {
		t.Fatalf("setup = %d: %s", setup.status, setup.body)
	}
	var enrollment struct {
		Secret     string `json:"secret"`
		OTPAuthURI string `json:"otpauth_uri"`
	}
	decodeInto(t, setup, &enrollment)
	if !strings.HasPrefix(enrollment.OTPAuthURI, "otpauth://totp/Faultline:alice@example.com?") {
		t.Fatalf("otpauth_uri = %q", enrollment.OTPAuthURI)
	}
	enable := a.send(t, http.MethodPost, "/api/v1/auth/mfa/enable", `{"code":"`+authenticatorCode(t, enrollment.Secret, time.Now())+`"}`, session)
	if enable.status != http.StatusOK {
		t.Fatalf("enable = %d: %s", enable.status, enable.body)
	}
	var codes struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	decodeInto(t, enable, &codes)
	if len(codes.RecoveryCodes) != auth.RecoveryCodeCount {
		t.Fatalf("recovery codes = %v", codes.RecoveryCodes)
	}
	return enrollment.Secret, codes.RecoveryCodes
}

func TestTwoFactorEnrollmentMakesThePasswordSignInTwoStep(t *testing.T) {
	app := startServerForMFA(t)
	secret, _ := app.enrollAlice(t)

	first := app.passwordStep(t, "alice@example.com")
	if first.status != http.StatusOK || strings.TrimSpace(string(first.body)) != `{"mfa_required":true}` {
		t.Fatalf("password step = %d: %s", first.status, first.body)
	}
	if first.cookie(api.SessionCookieName) != nil {
		t.Fatal("password step set a session cookie")
	}
	challenge := first.cookie(api.MFAChallengeCookieName)
	if challenge == nil {
		t.Fatal("password step set no challenge cookie")
	}
	if me := app.send(t, http.MethodGet, "/api/v1/auth/me", "", &http.Cookie{Name: api.SessionCookieName, Value: challenge.Value}); me.status != http.StatusUnauthorized {
		t.Fatalf("challenge token used as a session: GET /me = %d", me.status)
	}

	wrong := app.send(t, http.MethodPost, "/api/v1/auth/login/mfa", `{"code":"000000"}`, challenge)
	if wrong.status != http.StatusUnauthorized || wrong.cookie(api.SessionCookieName) != nil {
		t.Fatalf("wrong code = %d: %s", wrong.status, wrong.body)
	}

	nextStep := authenticatorCode(t, secret, time.Now().Add(30*time.Second))
	second := app.send(t, http.MethodPost, "/api/v1/auth/login/mfa", `{"code":"`+nextStep+`"}`, challenge)
	session := second.cookie(api.SessionCookieName)
	if second.status != http.StatusOK || session == nil {
		t.Fatalf("code step = %d: %s", second.status, second.body)
	}
	if me := app.send(t, http.MethodGet, "/api/v1/auth/me", "", session); me.status != http.StatusOK {
		t.Fatalf("GET /me after the second step = %d", me.status)
	}

	replayChallenge := app.passwordStep(t, "alice@example.com").cookie(api.MFAChallengeCookieName)
	if replay := app.send(t, http.MethodPost, "/api/v1/auth/login/mfa", `{"code":"`+nextStep+`"}`, replayChallenge); replay.status != http.StatusUnauthorized {
		t.Fatalf("replayed code = %d: %s", replay.status, replay.body)
	}
}

func TestARecoveryCodeSignsInOnce(t *testing.T) {
	app := startServerForMFA(t)
	_, recovery := app.enrollAlice(t)
	challenge := app.passwordStep(t, "alice@example.com").cookie(api.MFAChallengeCookieName)

	spent := app.send(t, http.MethodPost, "/api/v1/auth/login/mfa", `{"code":"`+strings.ToUpper(recovery[0])+`"}`, challenge)
	session := spent.cookie(api.SessionCookieName)
	if spent.status != http.StatusOK || session == nil {
		t.Fatalf("recovery code = %d: %s", spent.status, spent.body)
	}
	if reused := app.send(t, http.MethodPost, "/api/v1/auth/login/mfa", `{"code":"`+recovery[0]+`"}`, challenge); reused.status != http.StatusGone {
		t.Fatalf("spent challenge = %d, want 410", reused.status)
	}
	again := app.passwordStep(t, "alice@example.com").cookie(api.MFAChallengeCookieName)
	if reused := app.send(t, http.MethodPost, "/api/v1/auth/login/mfa", `{"code":"`+recovery[0]+`"}`, again); reused.status != http.StatusUnauthorized {
		t.Fatalf("spent recovery code = %d, want 401", reused.status)
	}

	status := app.send(t, http.MethodGet, "/api/v1/auth/mfa", "", session)
	if strings.TrimSpace(string(status.body)) != `{"available":true,"enabled":true,"recovery_codes_remaining":9}` {
		t.Fatalf("GET /auth/mfa = %d: %s", status.status, status.body)
	}
}

func TestOwnerResetsAnotherUsersTwoFactor(t *testing.T) {
	app := startServerForMFA(t)
	app.enrollAlice(t)
	owner := signIn(t, app.server, "owner@example.com", mfaPassword)

	roster := app.send(t, http.MethodGet, "/api/v1/users", "", owner)
	var users struct {
		Users []map[string]any `json:"users"`
	}
	decodeInto(t, roster, &users)
	for _, user := range users.Users {
		if want := user["email"] == "alice@example.com"; user["mfa_enabled"] != want {
			t.Fatalf("roster entry %v: mfa_enabled want %v", user, want)
		}
	}

	resetPath := "/api/v1/users/" + strconv.FormatInt(app.aliceID, 10) + "/mfa"
	if reset := app.send(t, http.MethodDelete, resetPath, "", owner); reset.status != http.StatusNoContent {
		t.Fatalf("owner reset = %d: %s", reset.status, reset.body)
	}
	if after := app.passwordStep(t, "alice@example.com"); after.cookie(api.SessionCookieName) == nil {
		t.Fatalf("password step after reset = %d: %s, want a session", after.status, after.body)
	}
	if again := app.send(t, http.MethodDelete, resetPath, "", owner); again.status != http.StatusConflict {
		t.Fatalf("second reset = %d, want 409", again.status)
	}
}
