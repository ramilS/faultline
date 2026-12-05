package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/ramilS/faultline/internal/auth"
)

const (
	ssoStateCookieName   = "faultline_sso_state"
	ssoStatePath         = "/api/v1/auth/sso"
	ssoStateMaxAge       = 600
	ssoRandomBytes       = 32
	maxNextPathLength    = 512
	maxInviteTokenLength = 64
	ssoClockSkew         = time.Minute

	// ssoExchangeTimeout bounds the callback's outbound token exchange.
	// Callback is the only unauthenticated route that blocks on egress, and
	// the request context carries no deadline of its own — httpserver sets
	// only ReadHeaderTimeout — so without this a blackholed route to the
	// provider pins one goroutine and one socket per callback for as long as
	// the network takes to give up.
	ssoExchangeTimeout = 10 * time.Second
)

// SSOService performs the OIDC authorization-code flow for one provider:
// building its authorization URL, exchanging a returned code for verified
// identity claims, and applying its access policy to them.
type SSOService interface {
	Name() string
	Issuer() string
	LinkByEmail() bool
	Permit(auth.IdentityClaims) error
	AuthCodeURL(state, nonce, challenge string) string
	Exchange(ctx context.Context, code, verifier, nonce string) (auth.IdentityClaims, error)
}

// SSOProviders resolves the providers a sign-in may use. Provider returns
// auth.ErrNotFound for an unknown slug and auth.ErrProviderUnavailable when
// the provider cannot be reached.
type SSOProviders interface {
	Providers(ctx context.Context) ([]auth.ProviderSummary, error)
	Provider(ctx context.Context, slug string) (SSOService, error)
}

// DirectoryProviders adapts *auth.ProviderDirectory to SSOProviders.
func DirectoryProviders(directory *auth.ProviderDirectory) SSOProviders {
	return directoryProviders{directory: directory}
}

type directoryProviders struct{ directory *auth.ProviderDirectory }

func (d directoryProviders) Providers(ctx context.Context) ([]auth.ProviderSummary, error) {
	return d.directory.Providers(ctx)
}

func (d directoryProviders) Provider(ctx context.Context, slug string) (SSOService, error) {
	provider, err := d.directory.Provider(ctx, slug)
	if err != nil {
		return nil, err
	}
	return provider, nil
}

// IdentityLoginService signs in the account behind a verified identity,
// provisioning or linking one as needed.
type IdentityLoginService interface {
	LoginWithIdentity(ctx context.Context, source auth.IdentitySource, claims auth.IdentityClaims, client auth.SessionClient) (auth.User, string, error)
	AcceptInviteWithIdentity(ctx context.Context, token, provider string, claims auth.IdentityClaims, client auth.SessionClient) (auth.User, string, error)
}

// SSOHandler serves the corporate single sign-on flow for every configured
// provider. All of them share one callback URL: the flow cookie records which
// provider the attempt started with.
type SSOHandler struct {
	providers    SSOProviders
	logins       IdentityLoginService
	limiter      *auth.LoginLimiter
	cookieSecure bool
	reportError  func(error)
	now          func() time.Time
}

// NewSSOHandler builds an SSOHandler. limiter bounds how often one client
// address can make Callback's outbound token exchange; pass the same
// instance the password login path uses, or nil to leave the callback
// unlimited. A nil options.ReportError defaults to a no-op, matching
// NewAuthHandler.
func NewSSOHandler(providers SSOProviders, logins IdentityLoginService, limiter *auth.LoginLimiter, options Options) *SSOHandler {
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &SSOHandler{
		providers:    providers,
		logins:       logins,
		limiter:      limiter,
		cookieSecure: options.CookieSecure,
		reportError:  reportError,
		now:          time.Now,
	}
}

// flowState is the anti-forgery material for one sign-in attempt. It is
// serialized as one cookie value: state guards against CSRF on the OIDC
// callback, nonce binds the returned ID token to this flow, and verifier is
// the PKCE secret whose SHA-256 (the challenge) is what the provider is
// shown — the cookie carries the verifier, never the challenge, since the
// callback needs the value the challenge cannot be reversed into. IssuedAt
// lets the callback refuse a stale attempt itself instead of trusting the
// browser to drop the cookie after its MaxAge.
type flowState struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Provider string `json:"provider"`
	IssuedAt int64  `json:"issued_at"`
	Next     string `json:"next,omitempty"`
	Invite   string `json:"invite,omitempty"`
}

// Start begins a sign-in attempt with the provider named by ?provider=, or
// the first configured one when it is absent: it mints fresh state, nonce and
// PKCE verifier, stores them in a short-lived cookie scoped to the flow's own
// path, and redirects the caller to the identity provider.
func (h *SSOHandler) Start(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	provider, ok := h.startProvider(w, r)
	if !ok {
		return
	}
	flow, err := newFlowState()
	if err != nil {
		h.reportError(fmt.Errorf("sso start: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	flow.Provider = provider.Name()
	flow.IssuedAt = h.now().Unix()
	flow.Next = safeNextPath(r.URL.Query().Get("next"))
	if invite := r.URL.Query().Get("invite"); len(invite) <= maxInviteTokenLength {
		flow.Invite = invite
	}
	encoded, err := json.Marshal(flow)
	if err != nil {
		h.reportError(fmt.Errorf("sso start: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	//nolint:gosec // G124: Secure follows FAULTLINE_COOKIE_SECURE, true unless a plain-http deployment turns it off explicitly.
	http.SetCookie(w, &http.Cookie{
		Name:     ssoStateCookieName,
		Value:    base64.RawURLEncoding.EncodeToString(encoded),
		Path:     ssoStatePath,
		MaxAge:   ssoStateMaxAge,
		Secure:   h.cookieSecure,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	challenge := sha256.Sum256([]byte(flow.Verifier))
	//nolint:gosec // G710: ?provider= only selects among configured providers; the target is that provider's discovered authorization endpoint.
	http.Redirect(w, r, provider.AuthCodeURL(flow.State, flow.Nonce, base64.RawURLEncoding.EncodeToString(challenge[:])), http.StatusFound)
}

func (h *SSOHandler) startProvider(w http.ResponseWriter, r *http.Request) (SSOService, bool) {
	slug := r.URL.Query().Get("provider")
	if slug == "" {
		summaries, err := h.providers.Providers(r.Context())
		if err != nil {
			h.reportError(fmt.Errorf("sso start: %w", err))
			writeError(w, http.StatusInternalServerError, "internal server error")
			return nil, false
		}
		if len(summaries) == 0 {
			writeError(w, http.StatusNotFound, "single sign-on is not configured")
			return nil, false
		}
		slug = summaries[0].Slug
	}
	provider, err := h.providers.Provider(r.Context(), slug)
	switch {
	case errors.Is(err, auth.ErrNotFound):
		writeError(w, http.StatusNotFound, "unknown sign-in provider")
		return nil, false
	case errors.Is(err, auth.ErrProviderUnavailable):
		h.reportError(fmt.Errorf("sso start %q: %w", slug, err))
		writeError(w, http.StatusServiceUnavailable, "the identity provider is unavailable; try again later")
		return nil, false
	case err != nil:
		h.reportError(fmt.Errorf("sso start %q: %w", slug, err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return nil, false
	}
	return provider, true
}

// Callback completes a sign-in attempt. It clears the flow cookie before any
// validation so a rejected attempt leaves nothing replayable, then checks the
// state and its age, resolves the provider the attempt started with, checks
// the RFC 9207 iss parameter when the provider sends one, exchanges the code
// for verified claims, applies the provider's access policy, and only then
// signs the caller in. A flow-level rejection (bad, missing or expired
// cookie, mismatched state or issuer, empty code, failed exchange) returns
// "sign-in could not be verified"; an account-level rejection (foreign
// hosted domain or organization, unverified email, deactivated account, or an identity
// refused because it would link into an owner account) returns "this
// account is not allowed to sign in". Those account-level reasons are
// indistinguishable from each other in both the response and its status
// code, which is what prevents a caller from enumerating who belongs to the
// organization — reaching that message at all already requires a real
// provider grant for the caller's own account.
//
// The exchange is rate-limited per client address and given its own
// deadline, because it is the only outbound call this codebase makes from an
// unauthenticated route; a caller over the limit gets 429 with Retry-After,
// exactly as the password path does.
func (h *SSOHandler) Callback(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	flow, ok := h.readFlowState(r)
	h.clearFlowCookie(w)
	if !ok {
		writeError(w, http.StatusForbidden, "sign-in could not be verified")
		return
	}
	if subtle.ConstantTimeCompare([]byte(flow.State), []byte(r.URL.Query().Get("state"))) != 1 {
		writeError(w, http.StatusForbidden, "sign-in could not be verified")
		return
	}
	issued := time.Unix(flow.IssuedAt, 0)
	if now := h.now(); now.Sub(issued) > ssoStateMaxAge*time.Second || issued.Sub(now) > ssoClockSkew {
		writeError(w, http.StatusForbidden, "sign-in could not be verified")
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		writeError(w, http.StatusForbidden, "sign-in could not be verified")
		return
	}
	// Checked after the cheap local checks: resolving the provider and the
	// exchange are the only parts of this route that leave the process, and
	// the client address is the only actor signal a callback carries.
	if h.limiter != nil {
		if allowed, retry := h.limiter.AllowAddress(r.RemoteAddr); !allowed {
			writeRetryAfter(w, retry)
			writeError(w, http.StatusTooManyRequests, "too many sign-in attempts")
			return
		}
	}
	provider, err := h.providers.Provider(r.Context(), flow.Provider)
	if err != nil {
		h.reportError(fmt.Errorf("sso callback provider %q: %w", flow.Provider, err))
		writeError(w, http.StatusForbidden, "sign-in could not be verified")
		return
	}
	if issuer := r.URL.Query().Get("iss"); issuer != "" && issuer != provider.Issuer() {
		h.reportError(fmt.Errorf("sso callback for %q carried issuer %q", flow.Provider, issuer))
		writeError(w, http.StatusForbidden, "sign-in could not be verified")
		return
	}
	exchangeCtx, cancel := context.WithTimeout(r.Context(), ssoExchangeTimeout)
	defer cancel()
	claims, err := provider.Exchange(exchangeCtx, code, flow.Verifier, flow.Nonce)
	if err != nil {
		h.reportError(fmt.Errorf("sso exchange with %q: %w", provider.Name(), err))
		writeError(w, http.StatusForbidden, "sign-in could not be verified")
		return
	}
	if err := provider.Permit(claims); err != nil {
		h.reportError(fmt.Errorf("sso permit for %q: %w", provider.Name(), err))
		writeError(w, http.StatusForbidden, "this account is not allowed to sign in")
		return
	}
	client := auth.SessionClient{UserAgent: r.UserAgent()}
	var token string
	if flow.Invite != "" {
		_, token, err = h.logins.AcceptInviteWithIdentity(r.Context(), flow.Invite, provider.Name(), claims, client)
	} else {
		source := auth.IdentitySource{Provider: provider.Name(), LinkByEmail: provider.LinkByEmail()}
		_, token, err = h.logins.LoginWithIdentity(r.Context(), source, claims, client)
	}
	switch {
	case errors.Is(err, auth.ErrInviteInvalid):
		writeError(w, http.StatusGone, "this invite is invalid or has expired")
		return
	case errors.Is(err, auth.ErrInviteEmailMismatch):
		writeError(w, http.StatusForbidden, "this invite was issued for another email address")
		return
	case flow.Invite != "" && errors.Is(err, auth.ErrConflict):
		writeError(w, http.StatusConflict, "an account with this email already exists; sign in instead")
		return
	}
	if errors.Is(err, auth.ErrInvalidCredentials) {
		writeError(w, http.StatusForbidden, "this account is not allowed to sign in")
		return
	}
	// A deployment that serves this route with no identity repository behind
	// it is misconfigured, not a caller error. Recognized by identity so the
	// operator gets that said, instead of a bare "sso login" wrap that reads
	// like a database failure.
	if errors.Is(err, auth.ErrSSONotConfigured) {
		h.reportError(fmt.Errorf("sso callback reached a login service with no identity repository: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if err != nil {
		h.reportError(fmt.Errorf("sso login: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	setSessionCookie(w, token, sessionCookieMaxAge(auth.SSOSessionLifetime), h.cookieSecure)
	destination := "/"
	if next := safeNextPath(flow.Next); next != "" {
		destination = next
	}
	http.Redirect(w, r, destination, http.StatusFound)
}

// safeNextPath mirrors web/src/lib/nextPath.ts: it returns raw when it is a
// same-origin absolute path and "" otherwise.
func safeNextPath(raw string) string {
	if raw == "" || len(raw) > maxNextPathLength {
		return ""
	}
	for index := range len(raw) {
		if raw[index] < 0x20 || raw[index] == 0x7f {
			return ""
		}
	}
	for _, candidate := range []string{raw, path.Clean(raw)} {
		normalised := strings.ReplaceAll(candidate, "\\", "/")
		if !strings.HasPrefix(normalised, "/") || strings.HasPrefix(normalised, "//") {
			return ""
		}
	}
	return raw
}

// readFlowState reads and decodes the flow cookie set by Start. It reports
// ok=false for a missing cookie, malformed encoding, or any empty field —
// each treated as an unverifiable sign-in attempt.
func (h *SSOHandler) readFlowState(r *http.Request) (flowState, bool) {
	cookie, err := r.Cookie(ssoStateCookieName)
	if err != nil {
		return flowState{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		return flowState{}, false
	}
	var flow flowState
	if err := json.Unmarshal(raw, &flow); err != nil {
		return flowState{}, false
	}
	if flow.State == "" || flow.Nonce == "" || flow.Verifier == "" || flow.Provider == "" {
		return flowState{}, false
	}
	return flow, true
}

// clearFlowCookie expires the flow cookie so a failed or completed attempt
// cannot be replayed.
func (h *SSOHandler) clearFlowCookie(w http.ResponseWriter) {
	//nolint:gosec // G124: Secure follows FAULTLINE_COOKIE_SECURE, true unless a plain-http deployment turns it off explicitly.
	http.SetCookie(w, &http.Cookie{
		Name:     ssoStateCookieName,
		Value:    "",
		Path:     ssoStatePath,
		MaxAge:   -1,
		Secure:   h.cookieSecure,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func newFlowState() (flowState, error) {
	values := make([]string, 3)
	for index := range values {
		raw := make([]byte, ssoRandomBytes)
		if _, err := io.ReadFull(rand.Reader, raw); err != nil {
			return flowState{}, fmt.Errorf("generate flow state: %w", err)
		}
		values[index] = base64.RawURLEncoding.EncodeToString(raw)
	}
	return flowState{State: values[0], Nonce: values[1], Verifier: values[2]}, nil
}
