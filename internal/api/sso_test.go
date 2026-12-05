package api_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/api"
	"github.com/ramilS/faultline/internal/auth"
)

// flowStateCookie mirrors the JSON shape sso.go's unexported flowState
// encodes into the cookie. Declaring it here, independently of the
// production type, pins the cookie's wire shape: renaming a field in
// flowState without updating this struct breaks the test instead of both
// sides silently drifting together.
type flowStateCookie struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Provider string `json:"provider"`
	IssuedAt int64  `json:"issued_at"`
	Next     string `json:"next"`
	Invite   string `json:"invite"`
}

func decodeFlowStateCookie(t *testing.T, value string) flowStateCookie {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		t.Fatalf("cookie value is not base64url: %v", err)
	}
	var decoded flowStateCookie
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("cookie value is not JSON flow state: %v", err)
	}
	return decoded
}

type stubSSO struct {
	name             string
	allow            *auth.ProviderSettings
	linkByEmail      bool
	lastState        string
	lastNonce        string
	lastChallenge    string
	claims           auth.IdentityClaims
	exchangeErr      error
	exchanges        int
	exchangeDeadline time.Time
}

func (s *stubSSO) Name() string {
	if s.name == "" {
		return auth.ProviderGoogle
	}
	return s.name
}

func (s *stubSSO) Issuer() string { return "https://idp.example" }

func (s *stubSSO) LinkByEmail() bool { return s.linkByEmail }

func (s *stubSSO) Permit(claims auth.IdentityClaims) error {
	if s.allow == nil {
		return auth.ProviderSettings{AllowedDomains: []string{"example.com"}}.Permit(claims)
	}
	return s.allow.Permit(claims)
}

type stubProviders struct {
	providers []*stubSSO
	err       error
}

func providersOf(providers ...*stubSSO) *stubProviders { return &stubProviders{providers: providers} }

func (s *stubProviders) Providers(context.Context) ([]auth.ProviderSummary, error) {
	summaries := make([]auth.ProviderSummary, 0, len(s.providers))
	for _, provider := range s.providers {
		summaries = append(summaries, auth.ProviderSummary{Slug: provider.Name(), DisplayName: provider.Name()})
	}
	return summaries, nil
}

func (s *stubProviders) Provider(_ context.Context, slug string) (api.SSOService, error) {
	if s.err != nil {
		return nil, s.err
	}
	for _, provider := range s.providers {
		if provider.Name() == slug {
			return provider, nil
		}
	}
	return nil, auth.ErrNotFound
}

func (s *stubSSO) AuthCodeURL(state, nonce, challenge string) string {
	s.lastState, s.lastNonce, s.lastChallenge = state, nonce, challenge
	return "https://idp.example/auth?state=" + state
}

func (s *stubSSO) Exchange(ctx context.Context, _, _, _ string) (auth.IdentityClaims, error) {
	s.exchanges++
	s.exchangeDeadline, _ = ctx.Deadline()
	return s.claims, s.exchangeErr
}

type stubIdentityLogins struct {
	provider    string
	linkByEmail bool
	user        auth.User
	token       string
	err         error
	calls       int
	client      auth.SessionClient

	inviteToken string
	inviteCalls int
}

func (s *stubIdentityLogins) AcceptInviteWithIdentity(_ context.Context, token, provider string, _ auth.IdentityClaims, client auth.SessionClient) (auth.User, string, error) {
	s.inviteCalls++
	s.inviteToken = token
	s.provider = provider
	s.client = client
	return s.user, s.token, s.err
}

func (s *stubIdentityLogins) LoginWithIdentity(_ context.Context, source auth.IdentitySource, _ auth.IdentityClaims, client auth.SessionClient) (auth.User, string, error) {
	s.calls++
	s.provider = source.Provider
	s.linkByEmail = source.LinkByEmail
	s.client = client
	return s.user, s.token, s.err
}

func TestSSOStartRedirectsAndSetsOneStateCookie(t *testing.T) {
	provider := &stubSSO{}
	handler := api.NewSSOHandler(providersOf(provider), &stubIdentityLogins{}, nil, api.Options{CookieSecure: true})

	recorder := httptest.NewRecorder()
	handler.Start(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/start", http.NoBody))

	if recorder.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", recorder.Code)
	}
	if !strings.HasPrefix(recorder.Header().Get("Location"), "https://idp.example/auth") {
		t.Fatalf("Location = %q", recorder.Header().Get("Location"))
	}
	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("set %d cookies, want 1", len(cookies))
	}
	cookie := cookies[0]
	if !cookie.HttpOnly || !cookie.Secure {
		t.Fatalf("cookie must be HttpOnly and Secure: %+v", cookie)
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("SameSite = %v, want Lax", cookie.SameSite)
	}
	if cookie.Path != "/api/v1/auth/sso" {
		t.Fatalf("Path = %q, want the flow's own path", cookie.Path)
	}
	if provider.lastNonce == "" || provider.lastChallenge == "" {
		t.Fatalf("nonce = %q, challenge = %q, both must be minted", provider.lastNonce, provider.lastChallenge)
	}

	decoded := decodeFlowStateCookie(t, cookie.Value)
	if decoded.Verifier == provider.lastChallenge {
		t.Fatal("the cookie carries the PKCE challenge; it must carry the verifier, which the challenge is derived from")
	}
	wantChallenge := sha256.Sum256([]byte(decoded.Verifier))
	if provider.lastChallenge != base64.RawURLEncoding.EncodeToString(wantChallenge[:]) {
		t.Fatalf("challenge = %q, want SHA-256(verifier) = %q", provider.lastChallenge, base64.RawURLEncoding.EncodeToString(wantChallenge[:]))
	}
	if decoded.State != provider.lastState {
		t.Fatalf("cookie state = %q, redirect state = %q", decoded.State, provider.lastState)
	}
	if decoded.Nonce != provider.lastNonce {
		t.Fatalf("cookie nonce = %q, redirect nonce = %q", decoded.Nonce, provider.lastNonce)
	}
}

func TestSSOStartMintsFreshValuesEachTime(t *testing.T) {
	provider := &stubSSO{}
	handler := api.NewSSOHandler(providersOf(provider), &stubIdentityLogins{}, nil, api.Options{})

	handler.Start(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/start", http.NoBody))
	firstState, firstNonce, firstChallenge := provider.lastState, provider.lastNonce, provider.lastChallenge
	handler.Start(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/start", http.NoBody))

	if firstState == provider.lastState || firstState == "" {
		t.Fatalf("state was reused across sign-ins: %q", firstState)
	}
	if firstNonce == provider.lastNonce || firstNonce == "" {
		t.Fatalf("nonce was reused across sign-ins: %q", firstNonce)
	}
	if firstChallenge == provider.lastChallenge || firstChallenge == "" {
		t.Fatalf("PKCE challenge was reused across sign-ins: %q", firstChallenge)
	}
}

func startFlow(t *testing.T, handler *api.SSOHandler) *http.Cookie {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.Start(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/start", http.NoBody))
	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("Start set %d cookies, want 1", len(cookies))
	}
	return cookies[0]
}

func TestSSOCallbackSignsInAndClearsFlowCookie(t *testing.T) {
	provider := &stubSSO{claims: auth.IdentityClaims{
		Subject: "sub-1", Email: "person@example.com", EmailVerified: true, Domain: "example.com",
	}}
	logins := &stubIdentityLogins{token: "session-token"}
	handler := api.NewSSOHandler(providersOf(provider), logins, nil, api.Options{})
	cookie := startFlow(t, handler)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/callback?code=abc&state="+provider.lastState, http.NoBody)
	request.AddCookie(cookie)
	request.Header.Set("User-Agent", "Mozilla/5.0 Safari/605.1")
	recorder := httptest.NewRecorder()
	handler.Callback(recorder, request)

	if recorder.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", recorder.Code)
	}
	if logins.client.UserAgent != "Mozilla/5.0 Safari/605.1" {
		t.Fatalf("login client = %+v, want the callback request's User-Agent", logins.client)
	}
	var session, flow *http.Cookie
	for _, set := range recorder.Result().Cookies() {
		switch set.Name {
		case api.SessionCookieName:
			session = set
		case "faultline_sso_state":
			flow = set
		}
	}
	if session == nil || session.Value != "session-token" {
		t.Fatalf("session cookie = %+v", session)
	}
	// Written as the literal number of seconds in 12 hours, deliberately not
	// as auth.SSOSessionLifetime/time.Second: deriving it from the same
	// constant the handler uses would make this assertion unable to fail. A
	// cookie that outlives its session shows the user as signed in until the
	// next request 401s.
	if session.MaxAge != 12*60*60 {
		t.Fatalf("session cookie MaxAge = %d, want 43200 (12h, the SSO session lifetime)", session.MaxAge)
	}
	if session.Path != "/" || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie attributes = %+v", session)
	}
	if flow == nil || flow.MaxAge >= 0 {
		t.Fatalf("the flow cookie must be cleared, got %+v", flow)
	}
	if logins.calls != 1 {
		t.Fatalf("LoginWithIdentity called %d times, want 1", logins.calls)
	}
}

func TestSSOCallbackReturnsToAValidatedNextPath(t *testing.T) {
	cases := map[string]struct {
		next         string
		wantLocation string
	}{
		"consent page":          {"/oauth/authorize?rid=abc", "/oauth/authorize?rid=abc"},
		"no next":               {"", "/"},
		"protocol-relative":     {"//evil.example/x", "/"},
		"backslash":             {"/\\evil.example", "/"},
		"dot then backslash":    {"/./\\evil.example", "/"},
		"dotdot then backslash": {"/../\\evil.example", "/"},
		"absolute url":          {"https://evil.example/", "/"},
		"control character":     {"/issues\nx", "/"},
		"longer than 512 chars": {"/" + strings.Repeat("a", 512), "/"},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			provider := &stubSSO{claims: auth.IdentityClaims{Subject: "sub-1", Email: "person@example.com", EmailVerified: true, Domain: "example.com"}}
			handler := api.NewSSOHandler(providersOf(provider), &stubIdentityLogins{token: "session-token"}, nil, api.Options{})
			start := httptest.NewRecorder()
			handler.Start(start, httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/start?next="+url.QueryEscape(testCase.next), http.NoBody))
			cookie := start.Result().Cookies()[0]
			wantStored := testCase.wantLocation
			if wantStored == "/" {
				wantStored = ""
			}
			if stored := decodeFlowStateCookie(t, cookie.Value).Next; stored != wantStored {
				t.Fatalf("flow cookie next = %q, want %q", stored, wantStored)
			}

			request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/callback?code=abc&state="+provider.lastState, http.NoBody)
			request.AddCookie(cookie)
			recorder := httptest.NewRecorder()
			handler.Callback(recorder, request)

			if recorder.Code != http.StatusFound || recorder.Header().Get("Location") != testCase.wantLocation {
				t.Fatalf("callback = %d to %q, want 302 to %q", recorder.Code, recorder.Header().Get("Location"), testCase.wantLocation)
			}
		})
	}
}

func TestSSOCallbackSignsInWithTheConfiguredProvider(t *testing.T) {
	cases := map[string]struct {
		provider string
		claims   auth.IdentityClaims
		allow    auth.ProviderSettings
		status   int
	}{
		"zitadel member organization": {
			auth.ProviderZitadel,
			auth.IdentityClaims{Subject: "sub-1", Email: "p@example.com", EmailVerified: true, Groups: []string{"org-1"}},
			auth.ProviderSettings{AllowedGroups: []string{"org-1"}},
			http.StatusFound,
		},
		"zitadel foreign organization": {
			auth.ProviderZitadel,
			auth.IdentityClaims{Subject: "sub-1", Email: "p@example.com", EmailVerified: true, Groups: []string{"org-2"}},
			auth.ProviderSettings{AllowedGroups: []string{"org-1"}},
			http.StatusForbidden,
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			provider := &stubSSO{name: testCase.provider, claims: testCase.claims, allow: &testCase.allow}
			logins := &stubIdentityLogins{token: "session-token"}
			handler := api.NewSSOHandler(providersOf(provider), logins, nil, api.Options{})
			cookie := startFlow(t, handler)

			request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/callback?code=abc&state="+provider.lastState, http.NoBody)
			request.AddCookie(cookie)
			recorder := httptest.NewRecorder()
			handler.Callback(recorder, request)

			if recorder.Code != testCase.status {
				t.Fatalf("status = %d, want %d; body = %s", recorder.Code, testCase.status, recorder.Body.String())
			}
			if testCase.status == http.StatusFound && logins.provider != auth.ProviderZitadel {
				t.Fatalf("identity stored under provider %q, want %q", logins.provider, auth.ProviderZitadel)
			}
			if testCase.status != http.StatusFound && logins.calls != 0 {
				t.Fatal("a refused organization reached LoginWithIdentity")
			}
		})
	}
}

// assertFlowCookieCleared fails unless the response re-sets the flow cookie
// with a negative MaxAge on the same path Start used. A regression that ran
// clearFlowCookie only on the success path would defeat the anti-replay
// guarantee: a rejected attempt's cookie would still validate a retry. A
// cookie cleared on a different Path is equally useless — the browser keeps
// the original alive alongside it.
func assertFlowCookieCleared(t *testing.T, recorder *httptest.ResponseRecorder) {
	t.Helper()
	for _, set := range recorder.Result().Cookies() {
		if set.Name != "faultline_sso_state" {
			continue
		}
		if set.MaxAge >= 0 {
			t.Fatalf("flow cookie MaxAge = %d, want < 0 (cleared)", set.MaxAge)
		}
		if set.Path != "/api/v1/auth/sso" {
			t.Fatalf("flow cookie Path = %q, want %q (the path it was set with)", set.Path, "/api/v1/auth/sso")
		}
		return
	}
	t.Fatal("response did not clear the flow cookie")
}

func TestSSOCallbackRejectsMismatchedState(t *testing.T) {
	provider := &stubSSO{claims: auth.IdentityClaims{Subject: "sub-1", Email: "p@example.com", EmailVerified: true, Domain: "example.com"}}
	logins := &stubIdentityLogins{}
	handler := api.NewSSOHandler(providersOf(provider), logins, nil, api.Options{})
	cookie := startFlow(t, handler)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/callback?code=abc&state=forged", http.NoBody)
	request.AddCookie(cookie)
	recorder := httptest.NewRecorder()
	handler.Callback(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", recorder.Code)
	}
	if logins.calls != 0 {
		t.Fatal("a forged state reached the login service")
	}
	assertFlowCookieCleared(t, recorder)
}

func TestSSOCallbackRejectsMissingFlowCookie(t *testing.T) {
	provider := &stubSSO{}
	logins := &stubIdentityLogins{}
	handler := api.NewSSOHandler(providersOf(provider), logins, nil, api.Options{})

	recorder := httptest.NewRecorder()
	handler.Callback(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/callback?code=abc&state=whatever", http.NoBody))

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", recorder.Code)
	}
	if logins.calls != 0 {
		t.Fatal("a flow with no cookie reached the login service")
	}
}

func TestSSOCallbackRejectsForeignHostedDomain(t *testing.T) {
	provider := &stubSSO{claims: auth.IdentityClaims{
		Subject: "sub-1", Email: "person@other.example", EmailVerified: true, Domain: "other.example",
	}}
	logins := &stubIdentityLogins{}
	handler := api.NewSSOHandler(providersOf(provider), logins, nil, api.Options{})
	cookie := startFlow(t, handler)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/callback?code=abc&state="+provider.lastState, http.NoBody)
	request.AddCookie(cookie)
	recorder := httptest.NewRecorder()
	handler.Callback(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", recorder.Code)
	}
	if logins.calls != 0 {
		t.Fatal("a foreign hosted domain reached the login service")
	}
	assertFlowCookieCleared(t, recorder)
}

// TestSSOCallbackReportsAnUnconfiguredLoginService is what makes
// auth.ErrSSONotConfigured's export honest: the doc comment says internal/api
// recognizes it by identity, and this is the caller that does. The response
// stays a bare 500 — a misconfigured deployment must not be described to an
// unauthenticated caller — but the operator's report names the wiring bug.
func TestSSOCallbackReportsAnUnconfiguredLoginService(t *testing.T) {
	provider := &stubSSO{claims: auth.IdentityClaims{
		Subject: "sub-1", Email: "person@example.com", EmailVerified: true, Domain: "example.com",
	}}
	var reported []error
	handler := api.NewSSOHandler(providersOf(provider), &stubIdentityLogins{err: auth.ErrSSONotConfigured}, nil, api.Options{
		ReportError: func(err error) { reported = append(reported, err) },
	})
	cookie := startFlow(t, handler)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/callback?code=abc&state="+provider.lastState, http.NoBody)
	request.AddCookie(cookie)
	recorder := httptest.NewRecorder()
	handler.Callback(recorder, request)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", recorder.Code)
	}
	if len(reported) != 1 || !errors.Is(reported[0], auth.ErrSSONotConfigured) {
		t.Fatalf("reported = %v, want one error wrapping auth.ErrSSONotConfigured", reported)
	}
	if !strings.Contains(reported[0].Error(), "identity repository") {
		t.Fatalf("reported error = %q, want it to name the missing wiring", reported[0])
	}
}

// TestSSOCallbackBoundsTheExchangeDeadline pins the deadline on the one
// outbound call this codebase makes from an unauthenticated route. The
// request context carries none of its own, so without it a blackholed route
// to the provider holds a goroutine and a socket indefinitely.
func TestSSOCallbackBoundsTheExchangeDeadline(t *testing.T) {
	provider := &stubSSO{claims: auth.IdentityClaims{
		Subject: "sub-1", Email: "person@example.com", EmailVerified: true, Domain: "example.com",
	}}
	handler := api.NewSSOHandler(providersOf(provider), &stubIdentityLogins{token: "t"}, nil, api.Options{})
	cookie := startFlow(t, handler)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/callback?code=abc&state="+provider.lastState, http.NoBody)
	request.AddCookie(cookie)
	handler.Callback(httptest.NewRecorder(), request)

	if provider.exchangeDeadline.IsZero() {
		t.Fatal("Exchange received a context with no deadline")
	}
	remaining := time.Until(provider.exchangeDeadline)
	if remaining <= 0 || remaining > 10*time.Second {
		t.Fatalf("exchange deadline is %s away, want a positive bound of at most 10s", remaining)
	}
}

// TestSSOCallbackRateLimitsExchangesPerAddress covers the resource-exhaustion
// path: the callback is unauthenticated and blocks on egress, so without a
// limit one client can collect flow cookies from Start and pin a goroutine
// and a socket per callback. The limit is per address, so a second client is
// unaffected by the first exhausting its bucket.
func TestSSOCallbackRateLimitsExchangesPerAddress(t *testing.T) {
	provider := &stubSSO{claims: auth.IdentityClaims{
		Subject: "sub-1", Email: "person@example.com", EmailVerified: true, Domain: "example.com",
	}}
	limiter := auth.NewLoginLimiter(nil)
	handler := api.NewSSOHandler(providersOf(provider), &stubIdentityLogins{token: "t"}, limiter, api.Options{})

	attempt := func(remoteAddr string) *httptest.ResponseRecorder {
		cookie := startFlow(t, handler)
		request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/callback?code=abc&state="+provider.lastState, http.NoBody)
		request.RemoteAddr = remoteAddr
		request.AddCookie(cookie)
		recorder := httptest.NewRecorder()
		handler.Callback(recorder, request)
		return recorder
	}

	const burst = 5
	for index := range burst {
		if recorder := attempt("198.51.100.7:4000"); recorder.Code != http.StatusFound {
			t.Fatalf("attempt %d status = %d, want 302 within the burst allowance", index+1, recorder.Code)
		}
	}
	if provider.exchanges != burst {
		t.Fatalf("exchanges = %d, want %d", provider.exchanges, burst)
	}

	refused := attempt("198.51.100.7:4000")
	if refused.Code != http.StatusTooManyRequests {
		t.Fatalf("status past the allowance = %d, want 429", refused.Code)
	}
	if refused.Header().Get("Retry-After") == "" {
		t.Fatal("a 429 must carry Retry-After, as the password path does")
	}
	if provider.exchanges != burst {
		t.Fatalf("exchanges = %d, want %d — a refused callback must not reach the provider", provider.exchanges, burst)
	}

	if other := attempt("203.0.113.9:4000"); other.Code != http.StatusFound {
		t.Fatalf("second address status = %d, want 302 — the limit must be per address", other.Code)
	}
}

func TestSSOCallbackAcceptsTheInviteTheFlowStartedWith(t *testing.T) {
	cases := map[string]struct {
		err          error
		wantStatus   int
		wantMessage  string
		wantLocation string
	}{
		"accepted":         {wantStatus: http.StatusFound, wantLocation: "/"},
		"spent invite":     {err: auth.ErrInviteInvalid, wantStatus: http.StatusGone, wantMessage: "this invite is invalid or has expired"},
		"another address":  {err: auth.ErrInviteEmailMismatch, wantStatus: http.StatusForbidden, wantMessage: "this invite was issued for another email address"},
		"existing account": {err: auth.ErrConflict, wantStatus: http.StatusConflict, wantMessage: "an account with this email already exists; sign in instead"},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			provider := &stubSSO{claims: auth.IdentityClaims{
				Subject: "sub-1", Email: "person@example.com", EmailVerified: true, Domain: "example.com",
			}}
			logins := &stubIdentityLogins{token: "session-token", err: testCase.err}
			handler := api.NewSSOHandler(providersOf(provider), logins, nil, api.Options{})
			start := httptest.NewRecorder()
			handler.Start(start, httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/start?invite=invite-token", http.NoBody))
			cookie := start.Result().Cookies()[0]
			if flow := decodeFlowStateCookie(t, cookie.Value); flow.Invite != "invite-token" {
				t.Fatalf("flow invite = %q, want invite-token", flow.Invite)
			}

			request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/callback?code=abc&state="+provider.lastState, http.NoBody)
			request.AddCookie(cookie)
			recorder := httptest.NewRecorder()
			handler.Callback(recorder, request)

			if recorder.Code != testCase.wantStatus {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, testCase.wantStatus, recorder.Body.String())
			}
			if logins.inviteCalls != 1 || logins.calls != 0 || logins.inviteToken != "invite-token" {
				t.Fatalf("invite calls = %d (token %q), login calls = %d", logins.inviteCalls, logins.inviteToken, logins.calls)
			}
			if testCase.wantLocation != "" && recorder.Header().Get("Location") != testCase.wantLocation {
				t.Fatalf("Location = %q", recorder.Header().Get("Location"))
			}
			if testCase.wantMessage != "" && !strings.Contains(recorder.Body.String(), `"error":"`+testCase.wantMessage+`"`) {
				t.Fatalf("body = %s", recorder.Body.String())
			}
		})
	}
}

func TestSSOStartUsesTheRequestedProvider(t *testing.T) {
	google := &stubSSO{name: "google"}
	corp := &stubSSO{name: "corp"}
	handler := api.NewSSOHandler(providersOf(google, corp), &stubIdentityLogins{}, nil, api.Options{})

	recorder := httptest.NewRecorder()
	handler.Start(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/start?provider=corp", http.NoBody))

	if recorder.Code != http.StatusFound || corp.lastState == "" || google.lastState != "" {
		t.Fatalf("status = %d, corp state = %q, google state = %q; want a redirect to corp only", recorder.Code, corp.lastState, google.lastState)
	}
	flow := decodeFlowStateCookie(t, recorder.Result().Cookies()[0].Value)
	if flow.Provider != "corp" {
		t.Fatalf("flow provider = %q, want corp", flow.Provider)
	}
	if age := time.Since(time.Unix(flow.IssuedAt, 0)); age < 0 || age > time.Minute {
		t.Fatalf("flow issued_at is %s old, want now", age)
	}
}

func TestSSOStartRefusesAProviderItCannotUse(t *testing.T) {
	cases := map[string]struct {
		providers  *stubProviders
		query      string
		wantStatus int
	}{
		"unknown provider":   {providersOf(&stubSSO{name: "google"}), "?provider=okta", http.StatusNotFound},
		"no provider at all": {providersOf(), "", http.StatusNotFound},
		"unreachable issuer": {&stubProviders{providers: []*stubSSO{{name: "corp"}}, err: auth.ErrProviderUnavailable}, "?provider=corp", http.StatusServiceUnavailable},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			handler := api.NewSSOHandler(testCase.providers, &stubIdentityLogins{}, nil, api.Options{})
			recorder := httptest.NewRecorder()
			handler.Start(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/start"+testCase.query, http.NoBody))

			if recorder.Code != testCase.wantStatus {
				t.Fatalf("status = %d, want %d", recorder.Code, testCase.wantStatus)
			}
			if len(recorder.Result().Cookies()) != 0 {
				t.Fatal("a refused start set a flow cookie")
			}
		})
	}
}

func TestSSOCallbackCompletesWithTheProviderTheFlowStartedWith(t *testing.T) {
	claims := auth.IdentityClaims{Subject: "sub-1", Email: "p@corp.example", EmailVerified: true, Domain: "corp.example"}
	google := &stubSSO{name: "google", claims: claims}
	corp := &stubSSO{name: "corp", claims: claims, linkByEmail: true, allow: &auth.ProviderSettings{AllowedDomains: []string{"corp.example"}}}
	logins := &stubIdentityLogins{token: "session-token"}
	handler := api.NewSSOHandler(providersOf(google, corp), logins, nil, api.Options{})
	start := httptest.NewRecorder()
	handler.Start(start, httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/start?provider=corp", http.NoBody))

	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/callback?code=abc&state="+corp.lastState, http.NoBody)
	request.AddCookie(start.Result().Cookies()[0])
	recorder := httptest.NewRecorder()
	handler.Callback(recorder, request)

	if recorder.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302: %s", recorder.Code, recorder.Body.String())
	}
	if corp.exchanges != 1 || google.exchanges != 0 {
		t.Fatalf("exchanges: corp %d, google %d; want the code redeemed at corp only", corp.exchanges, google.exchanges)
	}
	if logins.provider != "corp" || !logins.linkByEmail {
		t.Fatalf("login source = %q (link by email %v), want corp's", logins.provider, logins.linkByEmail)
	}
}

func forgedFlowCookie(t *testing.T, flow flowStateCookie) *http.Cookie {
	t.Helper()
	encoded, err := json.Marshal(flow)
	if err != nil {
		t.Fatalf("marshal flow: %v", err)
	}
	return &http.Cookie{Name: "faultline_sso_state", Value: base64.RawURLEncoding.EncodeToString(encoded)}
}

func TestSSOCallbackRejectsAStaleOrForeignFlow(t *testing.T) {
	fresh := flowStateCookie{State: "state-1", Nonce: "n", Verifier: "v", Provider: "google", IssuedAt: time.Now().Unix()}
	mutate := func(change func(*flowStateCookie)) flowStateCookie {
		flow := fresh
		change(&flow)
		return flow
	}
	cases := map[string]struct {
		flow       flowStateCookie
		query      string
		wantStatus int
	}{
		"fresh flow":              {fresh, "", http.StatusFound},
		"issuer matches":          {fresh, "&iss=" + url.QueryEscape("https://idp.example"), http.StatusFound},
		"expired state":           {mutate(func(f *flowStateCookie) { f.IssuedAt = time.Now().Add(-11 * time.Minute).Unix() }), "", http.StatusForbidden},
		"issued in the future":    {mutate(func(f *flowStateCookie) { f.IssuedAt = time.Now().Add(time.Hour).Unix() }), "", http.StatusForbidden},
		"no issue time":           {mutate(func(f *flowStateCookie) { f.IssuedAt = 0 }), "", http.StatusForbidden},
		"wrong issuer":            {fresh, "&iss=" + url.QueryEscape("https://attacker.example"), http.StatusForbidden},
		"provider no longer here": {mutate(func(f *flowStateCookie) { f.Provider = "deleted" }), "", http.StatusForbidden},
		"no provider recorded":    {mutate(func(f *flowStateCookie) { f.Provider = "" }), "", http.StatusForbidden},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			provider := &stubSSO{name: "google", claims: auth.IdentityClaims{Subject: "sub-1", Email: "p@example.com", EmailVerified: true, Domain: "example.com"}}
			logins := &stubIdentityLogins{token: "session-token"}
			handler := api.NewSSOHandler(providersOf(provider), logins, nil, api.Options{})

			request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/callback?code=abc&state=state-1"+testCase.query, http.NoBody)
			request.AddCookie(forgedFlowCookie(t, testCase.flow))
			recorder := httptest.NewRecorder()
			handler.Callback(recorder, request)

			if recorder.Code != testCase.wantStatus {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, testCase.wantStatus, recorder.Body.String())
			}
			assertFlowCookieCleared(t, recorder)
			if testCase.wantStatus == http.StatusFound {
				return
			}
			if provider.exchanges != 0 || logins.calls != 0 {
				t.Fatalf("exchanges = %d, logins = %d; a rejected flow must not reach the provider", provider.exchanges, logins.calls)
			}
			if !strings.Contains(recorder.Body.String(), "sign-in could not be verified") {
				t.Fatalf("body = %s", recorder.Body.String())
			}
		})
	}
}
