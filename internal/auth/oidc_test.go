package auth_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/auth"
)

type testIDP struct {
	server          *httptest.Server
	key             *rsa.PrivateKey
	claims          map[string]any
	userinfo        map[string]any
	discoveryIssuer string
}

func newTestIDP(t *testing.T, claims map[string]any) *testIDP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	idp := &testIDP{key: key, claims: claims}
	mux := http.NewServeMux()
	idp.server = httptest.NewServer(mux)
	t.Cleanup(idp.server.Close)

	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		issuer := idp.server.URL
		if idp.discoveryIssuer != "" {
			issuer = idp.discoveryIssuer
		}
		writeJSON(w, map[string]any{
			"issuer":                                issuer,
			"authorization_endpoint":                idp.server.URL + "/auth",
			"token_endpoint":                        idp.server.URL + "/token",
			"jwks_uri":                              idp.server.URL + "/jwks",
			"userinfo_endpoint":                     idp.server.URL + "/userinfo",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"keys": []map[string]any{{
			"kty": "RSA",
			"alg": "RS256",
			"use": "sig",
			"kid": "test-key",
			"n":   base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		writeJSON(w, idp.userinfo)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"access_token": "access",
			"token_type":   "Bearer",
			"id_token":     idp.signIDToken(t),
		})
	})
	return idp
}

func writeJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}

func (idp *testIDP) signIDToken(t *testing.T) string {
	t.Helper()
	header := map[string]any{"alg": "RS256", "kid": "test-key", "typ": "JWT"}
	claims := map[string]any{
		"iss": idp.server.URL,
		"aud": "client",
		"exp": time.Now().Add(time.Hour).Unix(),
		"iat": time.Now().Unix(),
	}
	maps.Copy(claims, idp.claims)

	segment := func(value any) string {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("marshal jwt segment: %v", err)
		}
		return base64.RawURLEncoding.EncodeToString(encoded)
	}
	signingInput := segment(header) + "." + segment(claims)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, idp.key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign id token: %v", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func newProvider(t *testing.T, idp *testIDP) *auth.OIDCProvider {
	t.Helper()
	settings := auth.GoogleSettings("client", "secret", []string{"example.com"})
	settings.Issuer = idp.server.URL
	return connect(t, settings)
}

func newZitadelProvider(t *testing.T, idp *testIDP) *auth.OIDCProvider {
	t.Helper()
	return connect(t, auth.ZitadelSettings(idp.server.URL, "client", "secret", []string{"312"}))
}

func genericSettings(idp *testIDP) auth.ProviderSettings {
	return auth.ProviderSettings{
		Slug: "corp", DisplayName: "Corp", Issuer: idp.server.URL, ClientID: "client", ClientSecret: "secret",
		AllowedGroups: []string{"engineering"},
	}
}

func connect(t *testing.T, settings auth.ProviderSettings) *auth.OIDCProvider {
	t.Helper()
	provider, err := auth.NewOIDCProvider(context.Background(), settings, "https://faultline.example/cb")
	if err != nil {
		t.Fatalf("NewOIDCProvider() error = %v", err)
	}
	return provider
}

func TestExchangeReturnsClaims(t *testing.T) {
	idp := newTestIDP(t, map[string]any{
		"sub": "sub-1", "email": "person@example.com", "email_verified": true,
		"hd": "example.com", "name": "Person", "nonce": "nonce-1",
	})
	provider := newProvider(t, idp)

	claims, err := provider.Exchange(context.Background(), "code", "verifier", "nonce-1")
	if err != nil {
		t.Fatalf("Exchange() error = %v", err)
	}
	if claims.Subject != "sub-1" || claims.Domain != "example.com" || !claims.EmailVerified || claims.Name != "Person" {
		t.Fatalf("claims = %+v", claims)
	}
}

func TestGoogleDomainComesFromTheHostedDomainClaimOnly(t *testing.T) {
	idp := newTestIDP(t, map[string]any{
		"sub": "sub-1", "email": "person@example.com", "email_verified": true, "nonce": "nonce-1",
	})
	provider := newProvider(t, idp)

	claims, err := provider.Exchange(context.Background(), "code", "verifier", "nonce-1")
	if err != nil {
		t.Fatalf("Exchange() error = %v", err)
	}
	if claims.Domain != "" {
		t.Fatalf("domain = %q, want empty: a personal account has no hd, whatever its address", claims.Domain)
	}
	if err := provider.Permit(claims); !errors.Is(err, auth.ErrIdentityRejected) {
		t.Fatalf("Permit() error = %v, want ErrIdentityRejected", err)
	}
}

func TestExchangeRejectsTokensThatDoNotVerify(t *testing.T) {
	valid := map[string]any{"sub": "sub-1", "email": "person@example.com", "email_verified": true, "hd": "example.com", "nonce": "nonce-1"}
	cases := map[string]map[string]any{
		"mismatched nonce": {"nonce": "attacker-nonce"},
		"foreign issuer":   {"iss": "https://attacker.example"},
		"foreign audience": {"aud": "another-client"},
		"expired":          {"exp": time.Now().Add(-time.Hour).Unix()},
	}
	for name, override := range cases {
		t.Run(name, func(t *testing.T) {
			claims := maps.Clone(valid)
			maps.Copy(claims, override)
			idp := newTestIDP(t, claims)
			provider := newProvider(t, idp)

			if _, err := provider.Exchange(context.Background(), "code", "verifier", "nonce-1"); err == nil {
				t.Fatal("Exchange() accepted a token that must not verify")
			}
		})
	}
	t.Run("valid token", func(t *testing.T) {
		idp := newTestIDP(t, valid)
		if _, err := newProvider(t, idp).Exchange(context.Background(), "code", "verifier", "nonce-1"); err != nil {
			t.Fatalf("Exchange() error = %v", err)
		}
	})
}

func TestNewOIDCProviderRejectsADiscoveryDocumentForAnotherIssuer(t *testing.T) {
	idp := newTestIDP(t, map[string]any{"sub": "sub-1"})
	idp.discoveryIssuer = "https://attacker.example"

	if _, err := auth.NewOIDCProvider(context.Background(), genericSettings(idp), "https://faultline.example/cb"); err == nil {
		t.Fatal("NewOIDCProvider() accepted a discovery document naming another issuer")
	}
}

func TestAuthCodeURLCarriesPKCEAndNonce(t *testing.T) {
	idp := newTestIDP(t, map[string]any{"sub": "sub-1"})
	provider := newProvider(t, idp)

	url := provider.AuthCodeURL("state-1", "nonce-1", "challenge-1")
	for _, want := range []string{"state=state-1", "nonce=nonce-1", "code_challenge=challenge-1", "code_challenge_method=S256"} {
		if !strings.Contains(url, want) {
			t.Fatalf("AuthCodeURL() = %q, missing %q", url, want)
		}
	}
}

func TestZitadelExchangeReadsProfileAndOrganizationFromUserinfo(t *testing.T) {
	idp := newTestIDP(t, map[string]any{"sub": "sub-1", "nonce": "nonce-1"})
	idp.userinfo = map[string]any{
		"sub": "sub-1", "email": "person@example.com", "email_verified": true, "name": "Person",
		"urn:zitadel:iam:user:resourceowner:id": "312",
	}
	provider := newZitadelProvider(t, idp)

	claims, err := provider.Exchange(context.Background(), "code", "verifier", "nonce-1")
	if err != nil {
		t.Fatalf("Exchange() error = %v", err)
	}
	want := auth.IdentityClaims{Subject: "sub-1", Email: "person@example.com", EmailVerified: true, Domain: "example.com", Groups: []string{"312"}, Name: "Person"}
	if !reflect.DeepEqual(claims, want) {
		t.Fatalf("claims = %+v, want %+v", claims, want)
	}
	if err := provider.Permit(claims); err != nil {
		t.Fatalf("Permit() error = %v", err)
	}
}

func TestZitadelExchangeRejectsUserinfoForAnotherSubject(t *testing.T) {
	idp := newTestIDP(t, map[string]any{"sub": "sub-1", "nonce": "nonce-1"})
	idp.userinfo = map[string]any{
		"sub": "sub-2", "email": "other@example.com", "email_verified": true,
		"urn:zitadel:iam:user:resourceowner:id": "312",
	}
	provider := newZitadelProvider(t, idp)

	if _, err := provider.Exchange(context.Background(), "code", "verifier", "nonce-1"); err == nil {
		t.Fatal("Exchange() accepted userinfo describing a different subject than the id token")
	}
}

func TestAuthCodeURLRequestsTheConfiguredScopes(t *testing.T) {
	idp := newTestIDP(t, map[string]any{"sub": "sub-1"})
	scope := "urn%3Azitadel%3Aiam%3Auser%3Aresourceowner"

	if url := newZitadelProvider(t, idp).AuthCodeURL("s", "n", "c"); !strings.Contains(url, scope) {
		t.Fatalf("zitadel AuthCodeURL() = %q, missing the resourceowner scope", url)
	}
	if url := newProvider(t, idp).AuthCodeURL("s", "n", "c"); strings.Contains(url, scope) {
		t.Fatalf("google AuthCodeURL() = %q, carries a Zitadel scope", url)
	}
	settings := genericSettings(idp)
	settings.Scopes = []string{"groups", "offline_access"}
	if url := connect(t, settings).AuthCodeURL("s", "n", "c"); !strings.Contains(url, "scope=openid+email+profile+groups+offline_access") {
		t.Fatalf("generic AuthCodeURL() = %q, want the extra scopes after the standard ones", url)
	}
}

func TestGenericExchangeReadsMappedClaims(t *testing.T) {
	idp := newTestIDP(t, map[string]any{
		"sub": "sub-1", "nonce": "nonce-1", "mail": "Person@Corp.example", "mail_ok": "true",
		"display": "Person", "roles": []any{"engineering", 7, "ops"}, "email": "decoy@other.example",
	})
	settings := genericSettings(idp)
	settings.Claims = auth.ClaimMapping{Email: "mail", EmailVerified: "mail_ok", Name: "display", Groups: "roles"}
	provider := connect(t, settings)

	claims, err := provider.Exchange(context.Background(), "code", "verifier", "nonce-1")
	if err != nil {
		t.Fatalf("Exchange() error = %v", err)
	}
	want := auth.IdentityClaims{
		Subject: "sub-1", Email: "Person@Corp.example", EmailVerified: true, Name: "Person",
		Domain: "corp.example", Groups: []string{"engineering", "ops"},
	}
	if !reflect.DeepEqual(claims, want) {
		t.Fatalf("claims = %+v, want %+v", claims, want)
	}
}

func TestProviderSettingsValidate(t *testing.T) {
	valid := auth.ProviderSettings{
		Slug: "corp", DisplayName: "Corp", Issuer: "https://idp.example", ClientID: "client", ClientSecret: "secret",
		AllowedDomains: []string{"corp.example"},
	}
	mutate := func(change func(*auth.ProviderSettings)) auth.ProviderSettings {
		settings := valid
		change(&settings)
		return settings
	}
	cases := map[string]struct {
		settings auth.ProviderSettings
		valid    bool
	}{
		"valid":                {valid, true},
		"groups only":          {mutate(func(s *auth.ProviderSettings) { s.AllowedDomains, s.AllowedGroups = nil, []string{"eng"} }), true},
		"loopback http issuer": {mutate(func(s *auth.ProviderSettings) { s.Issuer = "http://localhost:8081" }), true},
		"no allowlist":         {mutate(func(s *auth.ProviderSettings) { s.AllowedDomains = nil }), false},
		"plaintext issuer":     {mutate(func(s *auth.ProviderSettings) { s.Issuer = "http://idp.example" }), false},
		"issuer with query":    {mutate(func(s *auth.ProviderSettings) { s.Issuer = "https://idp.example?x=1" }), false},
		"uppercase slug":       {mutate(func(s *auth.ProviderSettings) { s.Slug = "Corp" }), false},
		"slug with slash":      {mutate(func(s *auth.ProviderSettings) { s.Slug = "a/b" }), false},
		"missing secret":       {mutate(func(s *auth.ProviderSettings) { s.ClientSecret = "" }), false},
		"missing name":         {mutate(func(s *auth.ProviderSettings) { s.DisplayName = "" }), false},
		"scope with a space":   {mutate(func(s *auth.ProviderSettings) { s.Scopes = []string{"a b"} }), false},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			err := testCase.settings.Validate()
			if testCase.valid && err != nil {
				t.Fatalf("Validate() error = %v", err)
			}
			if !testCase.valid && !errors.Is(err, auth.ErrInvalidProvider) {
				t.Fatalf("Validate() error = %v, want ErrInvalidProvider", err)
			}
		})
	}
}
