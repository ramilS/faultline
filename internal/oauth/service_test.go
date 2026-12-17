package oauth

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/auth"
)

const (
	testIssuer    = "https://faultline.example"
	testVerifier  = "verifier-0123456789-0123456789-0123456789-abcdef"
	testUserID    = int64(7)
	loopbackRedir = "http://127.0.0.1:53124/callback"
)

var testChallenge = func() string {
	digest := sha256.Sum256([]byte(testVerifier))
	return base64.RawURLEncoding.EncodeToString(digest[:])
}()

type harness struct {
	service    *Service
	repository *fakeRepository
	fetcher    *fakeFetcher
	now        time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{repository: newFakeRepository(), fetcher: &fakeFetcher{documents: map[string]string{}}, now: time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)}
	h.repository.users[testUserID] = auth.User{ID: testUserID, Email: "member@example.com", Role: auth.RoleMember}
	h.service = NewService(h.repository, Options{Issuer: testIssuer, Fetcher: h.fetcher, Now: func() time.Time { return h.now }})
	return h
}

func (h *harness) register(t *testing.T, redirectURIs ...string) Client {
	t.Helper()
	client, err := h.service.Register(t.Context(), Registration{RedirectURIs: redirectURIs, ClientName: "Test client"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	return client
}

func authorizeQuery(clientID, redirectURI string, overrides map[string]string) string {
	values := url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {redirectURI},
		"state":                 {"xyz"},
		"code_challenge":        {testChallenge},
		"code_challenge_method": {"S256"},
		"resource":              {testIssuer + "/mcp"},
		"scope":                 {"mcp:read offline_access"},
	}
	for key, value := range overrides {
		if value == "" {
			values.Del(key)
		} else {
			values.Set(key, value)
		}
	}
	return values.Encode()
}

func (h *harness) start(t *testing.T, query string) string {
	t.Helper()
	rid, err := h.service.StartRequest(t.Context(), query)
	if err != nil {
		t.Fatalf("StartRequest: %v", err)
	}
	return rid
}

func (h *harness) approve(t *testing.T, query string) *url.URL {
	t.Helper()
	redirect, refusal, err := h.service.Decide(t.Context(), testUserID, h.start(t, query), Decision{Approve: true, Access: AccessRead})
	if err != nil || refusal != nil {
		t.Fatalf("Decide = %q, %+v, %v", redirect, refusal, err)
	}
	parsed, err := url.Parse(redirect)
	if err != nil {
		t.Fatalf("parse redirect %q: %v", redirect, err)
	}
	return parsed
}

func (h *harness) exchange(t *testing.T, client Client) TokenPair {
	t.Helper()
	redirect := h.approve(t, authorizeQuery(client.ClientID, loopbackRedir, nil))
	pair, err := h.service.ExchangeCode(t.Context(), CodeExchange{
		Code: redirect.Query().Get("code"), ClientID: client.ClientID, RedirectURI: loopbackRedir, CodeVerifier: testVerifier, Resource: testIssuer + "/mcp",
	})
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}
	return pair
}

func TestRedirectMatching(t *testing.T) {
	cases := []struct {
		name       string
		registered string
		requested  string
		want       bool
	}{
		{"exact https", "https://app.example/cb", "https://app.example/cb", true},
		{"https on another port", "https://app.example/cb", "https://app.example:8443/cb", false},
		{"loopback on any port", "http://localhost/cb", "http://localhost:53124/cb", true},
		{"loopback ip on any port", "http://127.0.0.1:1000/cb", "http://127.0.0.1:2000/cb", true},
		{"ipv6 loopback on any port", "http://[::1]/cb", "http://[::1]:9/cb", true},
		{"loopback with another path", "http://localhost/cb", "http://localhost:53124/other", false},
		{"loopback with another host", "http://localhost/cb", "http://127.0.0.1:53124/cb", false},
		{"plain http elsewhere", "http://app.example/cb", "http://app.example/cb", false},
		{"custom scheme", "cursor://callback", "cursor://callback", false},
		{"fragment", "https://app.example/cb#x", "https://app.example/cb#x", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := redirectMatches([]string{testCase.registered}, testCase.requested); got != testCase.want {
				t.Fatalf("redirectMatches(%q, %q) = %v, want %v", testCase.registered, testCase.requested, got, testCase.want)
			}
		})
	}
}

func TestVerifierMatches(t *testing.T) {
	if !verifierMatches(testVerifier, testChallenge) {
		t.Fatal("the S256 of the verifier must match")
	}
	if verifierMatches(testVerifier+"x", testChallenge) {
		t.Fatal("another verifier must not match")
	}
	if verifierMatches(testChallenge, testChallenge) {
		t.Fatal("the challenge itself (plain PKCE) must not match")
	}
	if verifierMatches("short", base64.RawURLEncoding.EncodeToString(func() []byte { d := sha256.Sum256([]byte("short")); return d[:] }())) {
		t.Fatal("a verifier under 43 characters must not match")
	}
}

func TestRegisterAcceptsOnlyHTTPSOrLoopbackRedirects(t *testing.T) {
	h := newHarness(t)
	for _, uris := range [][]string{{}, {"http://app.example/cb"}, {"cursor://cb"}, {"https://app.example/cb", "javascript:alert(1)"}} {
		if _, err := h.service.Register(t.Context(), Registration{RedirectURIs: uris}); !errors.Is(err, ErrInvalidRedirectURI) {
			t.Errorf("Register(%v) = %v, want ErrInvalidRedirectURI", uris, err)
		}
	}
	client := h.register(t, "http://localhost/cb", "https://app.example/cb")
	if client.Kind != ClientKindDynamic || client.Name != "Test client" || strings.HasPrefix(client.ClientID, "https://") {
		t.Fatalf("registered client = %+v", client)
	}
	if len(h.repository.evictedKeep) != 1 || h.repository.evictedKeep[0] != maxPendingClients-1 {
		t.Fatalf("eviction kept %v, want room for one more under %d", h.repository.evictedKeep, maxPendingClients)
	}
}

func TestAuthorizationRefusals(t *testing.T) {
	h := newHarness(t)
	client := h.register(t, "http://127.0.0.1/callback")
	pageCases := map[string]string{
		"unknown client":        authorizeQuery("nobody", loopbackRedir, nil),
		"no client":             authorizeQuery("", loopbackRedir, map[string]string{"client_id": ""}),
		"unregistered redirect": authorizeQuery(client.ClientID, "http://127.0.0.1:53124/elsewhere", nil),
		"missing redirect":      authorizeQuery(client.ClientID, loopbackRedir, map[string]string{"redirect_uri": ""}),
		"unfetchable cimd":      authorizeQuery("https://app.example/client.json", "https://app.example/cb", nil),
		"cimd without path":     authorizeQuery("https://app.example", "https://app.example/cb", nil),
	}
	for name, query := range pageCases {
		t.Run(name, func(t *testing.T) {
			_, refusal, err := h.service.Describe(t.Context(), testUserID, h.start(t, query))
			if err != nil || refusal == nil || refusal.RedirectURL != "" || refusal.Message == "" {
				t.Fatalf("Describe = %+v, %v; want a page refusal", refusal, err)
			}
		})
	}
	redirectCases := map[string]struct {
		overrides map[string]string
		wantError string
	}{
		"token response type":  {map[string]string{"response_type": "token"}, "unsupported_response_type"},
		"no code challenge":    {map[string]string{"code_challenge": ""}, "invalid_request"},
		"plain code challenge": {map[string]string{"code_challenge_method": "plain"}, "invalid_request"},
		"foreign resource":     {map[string]string{"resource": "https://other.example/mcp"}, "invalid_target"},
	}
	for name, testCase := range redirectCases {
		t.Run(name, func(t *testing.T) {
			_, refusal, err := h.service.Describe(t.Context(), testUserID, h.start(t, authorizeQuery(client.ClientID, loopbackRedir, testCase.overrides)))
			if err != nil || refusal == nil || refusal.RedirectURL == "" {
				t.Fatalf("Describe = %+v, %v; want a redirect refusal", refusal, err)
			}
			redirect, _ := url.Parse(refusal.RedirectURL)
			query := redirect.Query()
			if redirect.Host != "127.0.0.1:53124" || query.Get("error") != testCase.wantError || query.Get("state") != "xyz" || query.Get("iss") != testIssuer {
				t.Fatalf("redirect = %s, want error %s with state and iss", refusal.RedirectURL, testCase.wantError)
			}
		})
	}
}

func TestRequestIsBoundToTheFirstUserWhoOpensIt(t *testing.T) {
	h := newHarness(t)
	client := h.register(t, "http://127.0.0.1/callback")
	rid := h.start(t, authorizeQuery(client.ClientID, loopbackRedir, nil))
	if _, _, err := h.service.Describe(t.Context(), testUserID, rid); err != nil {
		t.Fatalf("Describe by the first user: %v", err)
	}
	if _, _, err := h.service.Describe(t.Context(), testUserID+1, rid); !errors.Is(err, ErrRequestNotFound) {
		t.Fatalf("Describe by another user = %v, want ErrRequestNotFound", err)
	}
	if _, _, err := h.service.Decide(t.Context(), testUserID+1, rid, Decision{Approve: true, Access: AccessRead}); !errors.Is(err, ErrRequestNotFound) {
		t.Fatalf("Decide by another user = %v, want ErrRequestNotFound", err)
	}
	h.now = h.now.Add(requestLifetime)
	if _, _, err := h.service.Describe(t.Context(), testUserID, rid); !errors.Is(err, ErrRequestNotFound) {
		t.Fatalf("Describe after expiry = %v, want ErrRequestNotFound", err)
	}
}

func TestDenyRedirectsWithAccessDenied(t *testing.T) {
	h := newHarness(t)
	client := h.register(t, "http://127.0.0.1/callback")
	rid := h.start(t, authorizeQuery(client.ClientID, loopbackRedir, nil))
	redirect, refusal, err := h.service.Decide(t.Context(), testUserID, rid, Decision{})
	if err != nil || refusal != nil {
		t.Fatalf("Decide(deny) = %+v, %v", refusal, err)
	}
	parsed, _ := url.Parse(redirect)
	if parsed.Query().Get("error") != "access_denied" || parsed.Query().Get("state") != "xyz" || parsed.Query().Get("iss") != testIssuer || parsed.Query().Has("code") {
		t.Fatalf("deny redirect = %s", redirect)
	}
	if len(h.repository.codes) != 0 {
		t.Fatal("a denial issued a code")
	}
	if _, _, err := h.service.Decide(t.Context(), testUserID, rid, Decision{Approve: true, Access: AccessRead}); !errors.Is(err, ErrRequestNotFound) {
		t.Fatalf("a decided request can be decided again: %v", err)
	}
}

func TestCodeFlowIssuesReadOnlyTokens(t *testing.T) {
	h := newHarness(t)
	client := h.register(t, "http://127.0.0.1/callback")
	redirect := h.approve(t, authorizeQuery(client.ClientID, loopbackRedir, nil))
	if redirect.Query().Get("state") != "xyz" || redirect.Query().Get("iss") != testIssuer || redirect.Query().Get("code") == "" {
		t.Fatalf("approval redirect = %s", redirect)
	}
	pair, err := h.service.ExchangeCode(t.Context(), CodeExchange{Code: redirect.Query().Get("code"), ClientID: client.ClientID, RedirectURI: loopbackRedir, CodeVerifier: testVerifier})
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}
	if pair.Scope != ScopeRead || !strings.HasPrefix(pair.AccessToken, "fl_oat_") || !strings.HasPrefix(pair.RefreshToken, "fl_ort_") || pair.ExpiresIn != time.Hour {
		t.Fatalf("pair = %+v", pair)
	}
	if h.repository.grants[0].Scope != ScopeRead || h.repository.grants[0].Resource != testIssuer+"/mcp" {
		t.Fatalf("grant = %+v", h.repository.grants[0])
	}
	access, err := h.service.Authenticate(t.Context(), pair.AccessToken)
	if err != nil || access.User.ID != testUserID || access.CanWrite() {
		t.Fatalf("Authenticate = %+v, %v", access, err)
	}
	if _, err := h.service.Authenticate(t.Context(), pair.RefreshToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("a refresh token authenticated at /mcp: %v", err)
	}
	h.now = h.now.Add(time.Hour)
	if _, err := h.service.Authenticate(t.Context(), pair.AccessToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("an access token outlived its hour: %v", err)
	}
}

func TestCodeExchangeMismatches(t *testing.T) {
	cases := map[string]func(*CodeExchange, Client){
		"wrong verifier": func(e *CodeExchange, _ Client) { e.CodeVerifier = testVerifier + "x" },
		"wrong resource": func(e *CodeExchange, _ Client) { e.Resource = "https://other.example/mcp" },
		"wrong redirect": func(e *CodeExchange, _ Client) { e.RedirectURI = "http://127.0.0.1:1/callback" },
		"another client": func(e *CodeExchange, other Client) { e.ClientID = other.ClientID },
		"expired":        func(*CodeExchange, Client) {},
		"inactive user":  func(*CodeExchange, Client) {},
		"unknown code":   func(e *CodeExchange, _ Client) { e.Code = "nope" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			client := h.register(t, "http://127.0.0.1/callback")
			other := h.register(t, "http://127.0.0.1/callback")
			redirect := h.approve(t, authorizeQuery(client.ClientID, loopbackRedir, nil))
			exchange := CodeExchange{Code: redirect.Query().Get("code"), ClientID: client.ClientID, RedirectURI: loopbackRedir, CodeVerifier: testVerifier}
			mutate(&exchange, other)
			switch name {
			case "expired":
				h.now = h.now.Add(codeLifetime)
			case "inactive user":
				deactivated := h.now
				user := h.repository.users[testUserID]
				user.DeactivatedAt = &deactivated
				h.repository.users[testUserID] = user
			}
			if _, err := h.service.ExchangeCode(t.Context(), exchange); !errors.Is(err, ErrInvalidGrant) {
				t.Fatalf("ExchangeCode = %v, want ErrInvalidGrant", err)
			}
			if len(h.repository.grants) != 0 {
				t.Fatal("a refused exchange created a grant")
			}
		})
	}
}

func TestCodeReplayRevokesItsGrant(t *testing.T) {
	h := newHarness(t)
	client := h.register(t, "http://127.0.0.1/callback")
	redirect := h.approve(t, authorizeQuery(client.ClientID, loopbackRedir, nil))
	exchange := CodeExchange{Code: redirect.Query().Get("code"), ClientID: client.ClientID, CodeVerifier: testVerifier}
	pair, err := h.service.ExchangeCode(t.Context(), exchange)
	if err != nil {
		t.Fatalf("first exchange: %v", err)
	}
	if _, err := h.service.ExchangeCode(t.Context(), exchange); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("second exchange = %v, want ErrInvalidGrant", err)
	}
	if _, err := h.service.Authenticate(t.Context(), pair.AccessToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("the first exchange's access token still works: %v", err)
	}
	if _, err := h.service.Refresh(t.Context(), RefreshExchange{RefreshToken: pair.RefreshToken, ClientID: client.ClientID}); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("the first exchange's refresh token still works: %v", err)
	}
}

func TestCodeReplayRacingTheFirstExchangeRevokesItsGrant(t *testing.T) {
	h := newHarness(t)
	client := h.register(t, "http://127.0.0.1/callback")
	redirect := h.approve(t, authorizeQuery(client.ClientID, loopbackRedir, nil))
	exchange := CodeExchange{Code: redirect.Query().Get("code"), ClientID: client.ClientID, CodeVerifier: testVerifier}
	var first TokenPair
	h.repository.raceWinner = func(int64) {
		pair, err := h.service.ExchangeCode(t.Context(), exchange)
		if err != nil {
			t.Fatalf("winning exchange: %v", err)
		}
		first = pair
	}
	if _, err := h.service.ExchangeCode(t.Context(), exchange); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("losing exchange = %v, want ErrInvalidGrant", err)
	}
	if _, err := h.service.Authenticate(t.Context(), first.AccessToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("the winning exchange's access token survived the race: %v", err)
	}
}

func TestStartRequestBoundsUnclaimedRequests(t *testing.T) {
	h := newHarness(t)
	h.start(t, "client_id=x")
	if len(h.repository.requestKeep) != 1 || h.repository.requestKeep[0] != maxUnclaimedRequests-1 {
		t.Fatalf("eviction kept %v, want room for one more under %d", h.repository.requestKeep, maxUnclaimedRequests)
	}
}

func TestRefreshRotates(t *testing.T) {
	h := newHarness(t)
	client := h.register(t, "http://127.0.0.1/callback")
	other := h.register(t, "http://127.0.0.1/callback")
	first := h.exchange(t, client)

	if _, err := h.service.Refresh(t.Context(), RefreshExchange{RefreshToken: first.RefreshToken, ClientID: other.ClientID}); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("refresh by another client = %v, want ErrInvalidGrant", err)
	}
	if _, err := h.service.Refresh(t.Context(), RefreshExchange{RefreshToken: first.RefreshToken, ClientID: client.ClientID, Resource: "https://other.example/mcp"}); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("refresh for another resource = %v, want ErrInvalidGrant", err)
	}
	h.now = h.now.Add(29 * 24 * time.Hour)
	second, err := h.service.Refresh(t.Context(), RefreshExchange{RefreshToken: first.RefreshToken, ClientID: client.ClientID, Resource: testIssuer + "/mcp"})
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if second.RefreshToken == first.RefreshToken || second.AccessToken == first.AccessToken {
		t.Fatal("refresh did not rotate both tokens")
	}
	if _, err := h.service.Authenticate(t.Context(), second.AccessToken); err != nil {
		t.Fatalf("the rotated access token does not work: %v", err)
	}
	h.now = h.now.Add(29 * 24 * time.Hour)
	if _, err := h.service.Refresh(t.Context(), RefreshExchange{RefreshToken: second.RefreshToken, ClientID: client.ClientID}); err != nil {
		t.Fatalf("a refresh token 29 days after its own issue: %v", err)
	}
}

func TestRefreshTokenExpiresThirtyDaysAfterIssue(t *testing.T) {
	h := newHarness(t)
	client := h.register(t, "http://127.0.0.1/callback")
	pair := h.exchange(t, client)
	h.now = h.now.Add(refreshTokenLifetime)
	if _, err := h.service.Refresh(t.Context(), RefreshExchange{RefreshToken: pair.RefreshToken, ClientID: client.ClientID}); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("Refresh after 30 days = %v, want ErrInvalidGrant", err)
	}
}

func TestRefreshReplayRevokesTheGrant(t *testing.T) {
	h := newHarness(t)
	client := h.register(t, "http://127.0.0.1/callback")
	first := h.exchange(t, client)
	second, err := h.service.Refresh(t.Context(), RefreshExchange{RefreshToken: first.RefreshToken, ClientID: client.ClientID})
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if _, err := h.service.Refresh(t.Context(), RefreshExchange{RefreshToken: first.RefreshToken, ClientID: client.ClientID}); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("replayed refresh = %v, want ErrInvalidGrant", err)
	}
	if _, err := h.service.Authenticate(t.Context(), second.AccessToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("an access token of the replayed grant still works: %v", err)
	}
	if _, err := h.service.Refresh(t.Context(), RefreshExchange{RefreshToken: second.RefreshToken, ClientID: client.ClientID}); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("the newest refresh token of the replayed grant still works: %v", err)
	}
}

func TestDeactivatedUserLosesTokens(t *testing.T) {
	h := newHarness(t)
	client := h.register(t, "http://127.0.0.1/callback")
	pair := h.exchange(t, client)
	deactivated := h.now
	user := h.repository.users[testUserID]
	user.DeactivatedAt = &deactivated
	h.repository.users[testUserID] = user
	if _, err := h.service.Authenticate(t.Context(), pair.AccessToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Authenticate = %v, want ErrUnauthorized", err)
	}
	if _, err := h.service.Refresh(t.Context(), RefreshExchange{RefreshToken: pair.RefreshToken, ClientID: client.ClientID}); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("Refresh = %v, want ErrInvalidGrant", err)
	}
}

func TestAuthenticateRefusesATokenForAnotherResource(t *testing.T) {
	h := newHarness(t)
	client := h.register(t, "http://127.0.0.1/callback")
	pair := h.exchange(t, client)
	moved := NewService(h.repository, Options{Issuer: "https://moved.example", Fetcher: h.fetcher, Now: func() time.Time { return h.now }})
	if _, err := moved.Authenticate(t.Context(), pair.AccessToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Authenticate on another resource = %v, want ErrUnauthorized", err)
	}
}

func TestMetadataDocumentClients(t *testing.T) {
	const documentURL = "https://app.example/client.json"
	cases := map[string]struct {
		document    string
		redirect    string
		wantRefusal bool
		wantDiffers bool
		wantLoop    bool
	}{
		"valid":               {`{"client_id":"` + documentURL + `","client_name":"App","redirect_uris":["https://app.example/cb","http://localhost/cb"]}`, "https://app.example/cb", false, false, false},
		"redirect elsewhere":  {`{"client_id":"` + documentURL + `","client_name":"App","redirect_uris":["https://evil.example/cb"]}`, "https://evil.example/cb", false, true, false},
		"loopback redirect":   {`{"client_id":"` + documentURL + `","client_name":"App","redirect_uris":["http://localhost/cb"]}`, "http://localhost:4000/cb", false, false, true},
		"client_id mismatch":  {`{"client_id":"https://other.example/client.json","redirect_uris":["https://app.example/cb"]}`, "https://app.example/cb", true, false, false},
		"no redirect_uris":    {`{"client_id":"` + documentURL + `"}`, "https://app.example/cb", true, false, false},
		"confidential client": {`{"client_id":"` + documentURL + `","redirect_uris":["https://app.example/cb"],"token_endpoint_auth_method":"client_secret_basic"}`, "https://app.example/cb", true, false, false},
		"custom scheme":       {`{"client_id":"` + documentURL + `","redirect_uris":["cursor://cb"]}`, "cursor://cb", true, false, false},
		"not json":            {`<html>`, "https://app.example/cb", true, false, false},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.fetcher.documents[documentURL] = testCase.document
			consent, refusal, err := h.service.Describe(t.Context(), testUserID, h.start(t, authorizeQuery(documentURL, testCase.redirect, nil)))
			if err != nil {
				t.Fatalf("Describe: %v", err)
			}
			if testCase.wantRefusal {
				if refusal == nil || refusal.RedirectURL != "" {
					t.Fatalf("refusal = %+v, want a page refusal", refusal)
				}
				return
			}
			if refusal != nil {
				t.Fatalf("refusal = %+v", refusal)
			}
			if consent.ClientName != "App" || consent.ClientHost != "app.example" || !consent.Verified ||
				consent.RedirectHostDiffers != testCase.wantDiffers || consent.LoopbackRedirect != testCase.wantLoop {
				t.Fatalf("consent = %+v", consent)
			}
		})
	}
}

func TestMetadataDocumentIsCachedForADay(t *testing.T) {
	const documentURL = "https://app.example/client.json"
	h := newHarness(t)
	h.fetcher.documents[documentURL] = `{"client_id":"` + documentURL + `","redirect_uris":["https://app.example/cb"]}`
	query := authorizeQuery(documentURL, "https://app.example/cb", nil)
	for range 2 {
		if _, refusal, err := h.service.Describe(t.Context(), testUserID, h.start(t, query)); err != nil || refusal != nil {
			t.Fatalf("Describe = %+v, %v", refusal, err)
		}
	}
	if len(h.fetcher.fetched) != 1 {
		t.Fatalf("fetched %d times within a day, want 1", len(h.fetcher.fetched))
	}
	h.now = h.now.Add(metadataCacheFor)
	if _, _, err := h.service.Describe(t.Context(), testUserID, h.start(t, query)); err != nil {
		t.Fatalf("Describe: %v", err)
	}
	if len(h.fetcher.fetched) != 2 {
		t.Fatalf("fetched %d times after a day, want 2", len(h.fetcher.fetched))
	}
}

func TestUnfetchedMetadataDocumentIsReportedWithItsCause(t *testing.T) {
	const documentURL = "https://app.example/client.json"
	h := newHarness(t)
	var reported []error
	h.service = NewService(h.repository, Options{Issuer: testIssuer, Fetcher: h.fetcher, Now: func() time.Time { return h.now }, ReportError: func(err error) { reported = append(reported, err) }})

	_, refusal, err := h.service.Describe(t.Context(), testUserID, h.start(t, authorizeQuery(documentURL, "https://app.example/cb", nil)))
	if err != nil || refusal == nil || refusal.Message != "Faultline could not fetch the client's metadata document." {
		t.Fatalf("Describe = %+v, %v", refusal, err)
	}
	if len(reported) != 1 || !errors.Is(reported[0], errClientMetadataUnfetched) || !strings.Contains(reported[0].Error(), "connection refused") {
		t.Fatalf("reported = %v, want the fetch failure with its cause", reported)
	}
}

func TestWithoutMetadataDocumentsAnURLClientIDIsUnregistered(t *testing.T) {
	const documentURL = "https://app.example/client.json"
	h := newHarness(t)
	h.fetcher.documents[documentURL] = `{"client_id":"` + documentURL + `","redirect_uris":["https://app.example/cb"]}`
	h.service = NewService(h.repository, Options{Issuer: testIssuer, WithoutMetadataDocuments: true, Fetcher: h.fetcher, Now: func() time.Time { return h.now }})

	if h.service.MetadataDocumentsSupported() {
		t.Fatal("MetadataDocumentsSupported() = true")
	}
	_, refusal, err := h.service.Describe(t.Context(), testUserID, h.start(t, authorizeQuery(documentURL, "https://app.example/cb", nil)))
	if err != nil || refusal == nil || refusal.Message != "This client is not registered with Faultline." {
		t.Fatalf("Describe = %+v, %v", refusal, err)
	}
	if len(h.fetcher.fetched) != 0 {
		t.Fatalf("fetched %v, want no fetch", h.fetcher.fetched)
	}
	client := h.register(t, "http://127.0.0.1/callback")
	if _, refusal, err := h.service.Describe(t.Context(), testUserID, h.start(t, authorizeQuery(client.ClientID, loopbackRedir, nil))); err != nil || refusal != nil {
		t.Fatalf("Describe for a registered client = %+v, %v", refusal, err)
	}
}

func TestDynamicClientIsMarkedUnverified(t *testing.T) {
	h := newHarness(t)
	client := h.register(t, "http://127.0.0.1/callback")
	consent, refusal, err := h.service.Describe(t.Context(), testUserID, h.start(t, authorizeQuery(client.ClientID, loopbackRedir, nil)))
	if err != nil || refusal != nil {
		t.Fatalf("Describe = %+v, %v", refusal, err)
	}
	if consent.Verified || consent.ClientHost != "" || consent.ClientName != "Test client" || !consent.LoopbackRedirect || consent.RedirectHost != "127.0.0.1" {
		t.Fatalf("consent = %+v", consent)
	}
}

func TestScopeFollowsTheUsersChoice(t *testing.T) {
	cases := []struct {
		name            string
		requested       string
		access          AccessLevel
		wantRequested   bool
		wantScope       string
		wantWriteAccess bool
		wantAdmin       bool
	}{
		{name: "client asks for write, user grants it", requested: "mcp:read mcp:write", access: AccessReadWrite, wantRequested: true, wantScope: "mcp:read mcp:write", wantWriteAccess: true},
		{name: "client asks for write, user keeps read", requested: "mcp:read mcp:write", access: AccessRead, wantRequested: true, wantScope: "mcp:read"},
		{name: "client asks for read, user grants write", requested: "mcp:read", access: AccessReadWrite, wantScope: "mcp:read mcp:write", wantWriteAccess: true},
		{name: "user grants admin", requested: "mcp:read mcp:write mcp:admin", access: AccessAdmin, wantRequested: true, wantScope: "mcp:admin", wantAdmin: true},
		{name: "client asks for admin, user grants read", requested: "mcp:admin", access: AccessRead, wantScope: "mcp:read"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			h := newHarness(t)
			client := h.register(t, "http://127.0.0.1/callback")
			query := authorizeQuery(client.ClientID, loopbackRedir, map[string]string{"scope": testCase.requested})
			consent, refusal, err := h.service.Describe(t.Context(), testUserID, h.start(t, query))
			if err != nil || refusal != nil || consent.RequestedWrite != testCase.wantRequested {
				t.Fatalf("Describe = %+v, %+v, %v", consent, refusal, err)
			}
			redirectURL, refusal, err := h.service.Decide(t.Context(), testUserID, h.start(t, query), Decision{Approve: true, Access: testCase.access})
			if err != nil || refusal != nil {
				t.Fatalf("Decide = %q, %+v, %v", redirectURL, refusal, err)
			}
			redirect, err := url.Parse(redirectURL)
			if err != nil {
				t.Fatal(err)
			}
			pair, err := h.service.ExchangeCode(t.Context(), CodeExchange{Code: redirect.Query().Get("code"), ClientID: client.ClientID, CodeVerifier: testVerifier})
			if err != nil || pair.Scope != testCase.wantScope {
				t.Fatalf("ExchangeCode = %+v, %v", pair, err)
			}
			access, err := h.service.Authenticate(t.Context(), pair.AccessToken)
			if err != nil || access.CanWrite() != testCase.wantWriteAccess || access.IsAdmin() != testCase.wantAdmin || access.GrantID != h.repository.grants[0].ID {
				t.Fatalf("Authenticate = %+v, %v", access, err)
			}
			refreshed, err := h.service.Refresh(t.Context(), RefreshExchange{RefreshToken: pair.RefreshToken, ClientID: client.ClientID})
			if err != nil || refreshed.Scope != testCase.wantScope {
				t.Fatalf("Refresh = %+v, %v", refreshed, err)
			}
		})
	}
}

func TestUnknownAccessLeavesTheRequestPending(t *testing.T) {
	h := newHarness(t)
	client := h.register(t, "http://127.0.0.1/callback")
	rid := h.start(t, authorizeQuery(client.ClientID, loopbackRedir, nil))
	for _, level := range []AccessLevel{"", "root"} {
		if _, _, err := h.service.Decide(t.Context(), testUserID, rid, Decision{Approve: true, Access: level}); !errors.Is(err, ErrInvalidAccess) {
			t.Fatalf("Decide(access %q) = %v, want ErrInvalidAccess", level, err)
		}
	}
	if _, refusal, err := h.service.Decide(t.Context(), testUserID, rid, Decision{Approve: true, Access: AccessRead}); err != nil || refusal != nil {
		t.Fatalf("Decide after refused access levels = %+v, %v; want the request still usable", refusal, err)
	}
}
