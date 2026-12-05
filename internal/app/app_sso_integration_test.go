//go:build integration

package app

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/api"
	"github.com/ramilS/faultline/internal/auth"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

// fakeIssuer is a real OIDC issuer over HTTP: discovery, JWKS and a token
// endpoint signing RS256 ID tokens for whoever "signs in" next, with the
// nonce the authorization request carried.
type fakeIssuer struct {
	server *httptest.Server
	key    *rsa.PrivateKey

	mu       sync.Mutex
	nonce    string
	identity map[string]any
}

func newFakeIssuer(t *testing.T) *fakeIssuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	issuer := &fakeIssuer{key: key}
	mux := http.NewServeMux()
	issuer.server = httptest.NewServer(mux)
	t.Cleanup(issuer.server.Close)
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                issuer.server.URL,
			"authorization_endpoint":                issuer.server.URL + "/auth",
			"token_endpoint":                        issuer.server.URL + "/token",
			"jwks_uri":                              issuer.server.URL + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]any{{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if user, secret, ok := r.BasicAuth(); !ok || user != "corp-client" || secret != "corp-secret" {
			http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "a", "token_type": "Bearer", "id_token": issuer.idToken(t)})
	})
	return issuer
}

func (f *fakeIssuer) authorize(t *testing.T, location string, identity map[string]any) string {
	t.Helper()
	parsed, err := url.Parse(location)
	if err != nil || !strings.HasPrefix(location, f.server.URL+"/auth") {
		t.Fatalf("start redirected to %q, want the issuer's authorization endpoint", location)
	}
	if parsed.Query().Get("code_challenge_method") != "S256" || parsed.Query().Get("client_id") != "corp-client" {
		t.Fatalf("authorization request = %s, want PKCE S256 for corp-client", parsed.RawQuery)
	}
	f.mu.Lock()
	f.nonce, f.identity = parsed.Query().Get("nonce"), identity
	f.mu.Unlock()
	return parsed.Query().Get("state")
}

func (f *fakeIssuer) idToken(t *testing.T) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	claims := map[string]any{"iss": f.server.URL, "aud": "corp-client", "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "nonce": f.nonce}
	maps.Copy(claims, f.identity)
	segment := func(value any) string {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Errorf("marshal: %v", err)
		}
		return base64.RawURLEncoding.EncodeToString(encoded)
	}
	input := segment(map[string]any{"alg": "RS256", "kid": "k", "typ": "JWT"}) + "." + segment(claims)
	digest := sha256.Sum256([]byte(input))
	signature, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, digest[:])
	if err != nil {
		t.Errorf("sign: %v", err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(signature)
}

type ssoApp struct {
	server *httptest.Server
	client *http.Client
}

func startServerWithProviderDirectory(t *testing.T) ssoApp {
	t.Helper()
	pool := testdatabase.Migrated(t)
	repositories := storagepostgres.NewAuthRepository(pool)
	options := auth.ServiceOptions{Identities: repositories.Identities}
	authService := auth.NewService(repositories.Users, repositories.Sessions, options)
	if _, err := authService.CreateUser(t.Context(), "owner@example.com", "Owner", mfaPassword, auth.RoleOwner); err != nil {
		t.Fatalf("create owner: %v", err)
	}
	directory := auth.NewProviderDirectory(nil, storagepostgres.NewOIDCProviderRepository(pool), "http://127.0.0.1/api/v1/auth/sso/callback", auth.DirectoryOptions{})
	providers := api.DirectoryProviders(directory)
	limiter := auth.NewLoginLimiter(nil)
	handler := New(Dependencies{
		Database:                  pool,
		AuthService:               authService,
		UserAdminService:          auth.NewAdministration(repositories.Users, repositories.Sessions, options),
		AccountSessionService:     auth.NewAccountSessions(repositories.SessionDirectory, nil),
		LoginLimiter:              limiter,
		ScopeResolver:             access.NewResolver(storagepostgres.NewAccessRepository(pool)),
		SSOHandler:                api.NewSSOHandler(providers, authService, limiter, api.Options{}),
		SSOProviders:              providers,
		SSOProviderAdministration: directory,
		ReportError:               func(error) {},
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return ssoApp{server: server, client: client}
}

type ssoResponse struct {
	mfaResponse
	location string
}

func (a ssoApp) do(t *testing.T, method, path, body string, cookies ...*http.Cookie) ssoResponse {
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
	response, err := a.client.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read %s %s: %v", method, path, err)
	}
	return ssoResponse{
		mfaResponse{status: response.StatusCode, body: data, cookies: response.Cookies()},
		response.Header.Get("Location"),
	}
}

func (a ssoApp) signInWithIdentity(t *testing.T, issuer *fakeIssuer, identity map[string]any) ssoResponse {
	t.Helper()
	start := a.do(t, http.MethodGet, "/api/v1/auth/sso/start?provider=corp", "")
	flow := start.cookie("faultline_sso_state")
	if start.status != http.StatusFound || flow == nil {
		t.Fatalf("start = %d %s, want a redirect with a flow cookie", start.status, start.body)
	}
	state := issuer.authorize(t, start.location, identity)
	return a.do(t, http.MethodGet, "/api/v1/auth/sso/callback?code=c&state="+url.QueryEscape(state), "", flow)
}

func TestOwnerAddsAProviderAndAMemberSignsInThroughIt(t *testing.T) {
	app := startServerWithProviderDirectory(t)
	issuer := newFakeIssuer(t)
	owner := signIn(t, app.server, "owner@example.com", mfaPassword)

	created := app.do(t, http.MethodPost, "/api/v1/settings/sso-providers",
		`{"slug":"corp","name":"Corp","issuer":"`+issuer.server.URL+`","client_id":"corp-client","client_secret":"corp-secret","allowed_domains":["corp.example"]}`, owner)
	if created.status != http.StatusCreated || strings.Contains(string(created.body), "corp-secret") {
		t.Fatalf("create = %d %s, want 201 without the secret", created.status, created.body)
	}
	listed := app.do(t, http.MethodGet, "/api/v1/settings/sso-providers", "", owner)
	if listed.status != http.StatusOK || strings.Contains(string(listed.body), "corp-secret") || !strings.Contains(string(listed.body), `"client_secret_set":true`) {
		t.Fatalf("list = %d %s", listed.status, listed.body)
	}
	public := app.do(t, http.MethodGet, "/api/v1/auth/providers", "")
	if string(public.body) != `{"sso":{"enabled":true,"provider":"corp","providers":[{"slug":"corp","name":"Corp"}]},"mcp_oauth":{"enabled":false}}`+"\n" {
		t.Fatalf("providers = %s", public.body)
	}

	signedIn := app.signInWithIdentity(t, issuer, map[string]any{"sub": "person-1", "email": "person@corp.example", "email_verified": true, "name": "Person"})
	session := signedIn.cookie(api.SessionCookieName)
	if signedIn.status != http.StatusFound || session == nil {
		t.Fatalf("callback = %d %s, want a redirect with a session", signedIn.status, signedIn.body)
	}
	me := app.do(t, http.MethodGet, "/api/v1/auth/me", "", session)
	if me.status != http.StatusOK || !strings.Contains(string(me.body), `"email":"person@corp.example"`) || !strings.Contains(string(me.body), `"role":"member"`) {
		t.Fatalf("me = %d %s, want the provisioned member", me.status, me.body)
	}
}

func TestProviderSignInRefusesForeignAccountsAndForeignMembers(t *testing.T) {
	app := startServerWithProviderDirectory(t)
	issuer := newFakeIssuer(t)
	owner := signIn(t, app.server, "owner@example.com", mfaPassword)
	if created := app.do(t, http.MethodPost, "/api/v1/settings/sso-providers",
		`{"slug":"corp","name":"Corp","issuer":"`+issuer.server.URL+`","client_id":"corp-client","client_secret":"corp-secret","allowed_domains":["corp.example"]}`, owner); created.status != http.StatusCreated {
		t.Fatalf("create = %d %s", created.status, created.body)
	}
	member := app.do(t, http.MethodPost, "/api/v1/users", `{"email":"member@corp.example","name":"Member","password":"`+mfaPassword+`","role":"member"}`, owner)
	if member.status != http.StatusCreated {
		t.Fatalf("create member = %d %s", member.status, member.body)
	}

	cases := map[string]map[string]any{
		"foreign domain":                        {"sub": "outsider", "email": "outsider@other.example", "email_verified": true},
		"unverified email":                      {"sub": "unverified", "email": "new@corp.example", "email_verified": false},
		"existing member without link by email": {"sub": "takeover", "email": "member@corp.example", "email_verified": true},
	}
	for name, identity := range cases {
		t.Run(name, func(t *testing.T) {
			refused := app.signInWithIdentity(t, issuer, identity)
			if refused.status != http.StatusForbidden || string(refused.body) != `{"error":"this account is not allowed to sign in"}`+"\n" || refused.cookie(api.SessionCookieName) != nil {
				t.Fatalf("callback = %d %s, want the generic refusal and no session", refused.status, refused.body)
			}
		})
	}

	nonOwner := app.do(t, http.MethodGet, "/api/v1/settings/sso-providers", "", signIn(t, app.server, "member@corp.example", mfaPassword))
	if nonOwner.status != http.StatusForbidden {
		t.Fatalf("member lists providers = %d %s, want 403", nonOwner.status, nonOwner.body)
	}
}
