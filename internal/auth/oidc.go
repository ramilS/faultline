package auth

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// Identity providers with a preset. The slug is stored in
// user_identities.provider, so a subject is unique per provider, and these two
// keep the values deployments configured before generic OIDC existed.
const (
	ProviderGoogle  = "google"
	ProviderZitadel = "zitadel"
)

const (
	googleIssuer              = "https://accounts.google.com"
	zitadelResourceOwnerScope = "urn:zitadel:iam:user:resourceowner"
	zitadelOrganizationClaim  = "urn:zitadel:iam:user:resourceowner:id"

	defaultEmailClaim         = "email"
	defaultEmailVerifiedClaim = "email_verified"
	defaultNameClaim          = "name"
	defaultGroupsClaim        = "groups"

	maxProviderScopes = 20
	maxAllowlistSize  = 100
)

var (
	ErrInvalidProvider = errors.New("invalid identity provider")

	providerSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	claimNamePattern    = regexp.MustCompile(`^[\x21-\x7e]{1,128}$`)
	scopePattern        = regexp.MustCompile(`^[\x21\x23-\x5b\x5d-\x7e]{1,128}$`)
)

type ClaimMapping struct {
	Email         string
	EmailVerified string
	Name          string
	Domain        string
	Groups        string
}

type ProviderSettings struct {
	Slug           string
	DisplayName    string
	Issuer         string
	ClientID       string
	ClientSecret   string
	Scopes         []string
	UseUserInfo    bool
	Claims         ClaimMapping
	AllowedDomains []string
	AllowedGroups  []string
	// LinkByEmail lets the first sign-in of an identity attach to an existing
	// member account with the same verified email. Off, such a sign-in is
	// refused: only an owner who trusts the provider's email claims for every
	// address it may assert should turn it on.
	LinkByEmail bool
}

func GoogleSettings(clientID, clientSecret string, domains []string) ProviderSettings {
	return ProviderSettings{
		Slug:           ProviderGoogle,
		DisplayName:    "Google",
		Issuer:         googleIssuer,
		ClientID:       clientID,
		ClientSecret:   clientSecret,
		Claims:         ClaimMapping{Domain: "hd"},
		AllowedDomains: domains,
		LinkByEmail:    true,
	}
}

// ZitadelSettings is the Zitadel preset: access is limited to the
// organizations owning the user. In the code flow Zitadel puts email and name
// into the ID token only when the application's "User Info inside ID Token"
// option is on, while userinfo returns them for the requested scopes
// regardless.
func ZitadelSettings(issuer, clientID, clientSecret string, organizations []string) ProviderSettings {
	return ProviderSettings{
		Slug:          ProviderZitadel,
		DisplayName:   "Zitadel",
		Issuer:        issuer,
		ClientID:      clientID,
		ClientSecret:  clientSecret,
		Scopes:        []string{zitadelResourceOwnerScope},
		UseUserInfo:   true,
		Claims:        ClaimMapping{Groups: zitadelOrganizationClaim},
		AllowedGroups: organizations,
		LinkByEmail:   true,
	}
}

func (s ProviderSettings) Normalized() ProviderSettings {
	normalized := s
	normalized.Slug = strings.ToLower(strings.TrimSpace(s.Slug))
	normalized.DisplayName = strings.TrimSpace(s.DisplayName)
	normalized.Issuer = strings.TrimSpace(s.Issuer)
	normalized.ClientID = strings.TrimSpace(s.ClientID)
	normalized.Scopes = cleanList(s.Scopes, strings.TrimSpace)
	normalized.Claims = ClaimMapping{
		Email:         strings.TrimSpace(s.Claims.Email),
		EmailVerified: strings.TrimSpace(s.Claims.EmailVerified),
		Name:          strings.TrimSpace(s.Claims.Name),
		Domain:        strings.TrimSpace(s.Claims.Domain),
		Groups:        strings.TrimSpace(s.Claims.Groups),
	}
	normalized.AllowedDomains = cleanList(s.AllowedDomains, func(value string) string {
		return strings.ToLower(strings.TrimSpace(value))
	})
	normalized.AllowedGroups = cleanList(s.AllowedGroups, strings.TrimSpace)
	return normalized
}

func cleanList(values []string, clean func(string) string) []string {
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		if value = clean(value); value != "" && !slices.Contains(cleaned, value) {
			cleaned = append(cleaned, value)
		}
	}
	return cleaned
}

func (s ProviderSettings) Validate() error {
	switch {
	case !providerSlugPattern.MatchString(s.Slug):
		return fmt.Errorf("%w: slug must be 1-32 lowercase letters, digits or dashes", ErrInvalidProvider)
	case s.DisplayName == "" || len(s.DisplayName) > 64:
		return fmt.Errorf("%w: name must be 1-64 characters", ErrInvalidProvider)
	case s.ClientID == "" || len(s.ClientID) > 512:
		return fmt.Errorf("%w: client id is required", ErrInvalidProvider)
	case s.ClientSecret == "" || len(s.ClientSecret) > 1024:
		return fmt.Errorf("%w: client secret is required", ErrInvalidProvider)
	case len(s.AllowedDomains) == 0 && len(s.AllowedGroups) == 0:
		return fmt.Errorf("%w: allow at least one domain or group", ErrInvalidProvider)
	case len(s.AllowedDomains) > maxAllowlistSize || len(s.AllowedGroups) > maxAllowlistSize:
		return fmt.Errorf("%w: at most %d allowed domains and groups each", ErrInvalidProvider, maxAllowlistSize)
	case len(s.Scopes) > maxProviderScopes:
		return fmt.Errorf("%w: at most %d scopes", ErrInvalidProvider, maxProviderScopes)
	}
	if err := SecureURL(s.Issuer); err != nil {
		return fmt.Errorf("%w: issuer %w", ErrInvalidProvider, err)
	}
	for _, scope := range s.Scopes {
		if !scopePattern.MatchString(scope) {
			return fmt.Errorf("%w: scope %q is not a valid scope token", ErrInvalidProvider, scope)
		}
	}
	for _, claim := range []string{s.Claims.Email, s.Claims.EmailVerified, s.Claims.Name, s.Claims.Domain, s.Claims.Groups} {
		if claim != "" && !claimNamePattern.MatchString(claim) {
			return fmt.Errorf("%w: claim name %q is not valid", ErrInvalidProvider, claim)
		}
	}
	for _, list := range [][]string{s.AllowedDomains, s.AllowedGroups} {
		for _, entry := range list {
			if len(entry) > 256 {
				return fmt.Errorf("%w: allowlist entries are at most 256 characters", ErrInvalidProvider)
			}
		}
	}
	return nil
}

// SecureURL rejects a credential-bearing URL that is not https. The
// authorization code and the client secret both travel to the issuer's
// endpoints. Loopback is exempt: a provider may be reached at
// http://localhost during development.
func SecureURL(value string) error {
	parsed, err := url.Parse(value)
	if err != nil {
		return errors.New("is not a valid URL")
	}
	if parsed.Host == "" {
		return errors.New("must include a host")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("must not carry credentials, a query or a fragment")
	}
	if parsed.Scheme == "https" {
		return nil
	}
	host := parsed.Hostname()
	if parsed.Scheme == "http" && (host == "localhost" || host == "127.0.0.1" || host == "::1") {
		return nil
	}
	return errors.New("must use https (http is permitted only for localhost)")
}

func (s ProviderSettings) Permit(claims IdentityClaims) error {
	if err := requireVerifiedEmail(claims); err != nil {
		return err
	}
	if len(s.AllowedDomains) == 0 && len(s.AllowedGroups) == 0 {
		return fmt.Errorf("%w: provider has no allowlist", ErrIdentityRejected)
	}
	if len(s.AllowedDomains) > 0 {
		domain := strings.ToLower(strings.TrimSpace(claims.Domain))
		if domain == "" {
			return fmt.Errorf("%w: no domain", ErrIdentityRejected)
		}
		if !slices.ContainsFunc(s.AllowedDomains, func(allowed string) bool {
			return domain == strings.ToLower(strings.TrimSpace(allowed))
		}) {
			return fmt.Errorf("%w: domain not allowed", ErrIdentityRejected)
		}
	}
	if len(s.AllowedGroups) > 0 {
		if !slices.ContainsFunc(claims.Groups, func(group string) bool {
			group = strings.TrimSpace(group)
			return group != "" && slices.ContainsFunc(s.AllowedGroups, func(allowed string) bool {
				return group == strings.TrimSpace(allowed)
			})
		}) {
			return fmt.Errorf("%w: no allowed group", ErrIdentityRejected)
		}
	}
	return nil
}

// OIDCProvider performs the authorization-code flow and returns the verified
// claims of an identity. Verification — signature, issuer, audience, expiry —
// is go-oidc's; this type adds the nonce comparison and claim extraction.
type OIDCProvider struct {
	settings  ProviderSettings
	discovery *oidc.Provider
	config    oauth2.Config
	verifier  *oidc.IDTokenVerifier
}

// NewOIDCProvider discovers the issuer's endpoints and JWKS via OIDC
// discovery and builds a provider ready to run the authorization-code flow.
// go-oidc refuses a discovery document whose issuer differs from the one
// configured.
func NewOIDCProvider(ctx context.Context, settings ProviderSettings, redirectURL string) (*OIDCProvider, error) {
	settings = settings.Normalized()
	if err := settings.Validate(); err != nil {
		return nil, err
	}
	discovery, err := oidc.NewProvider(ctx, settings.Issuer)
	if err != nil {
		return nil, fmt.Errorf("discover oidc provider: %w", err)
	}
	scopes := []string{oidc.ScopeOpenID, "email", "profile"}
	for _, scope := range settings.Scopes {
		if !slices.Contains(scopes, scope) {
			scopes = append(scopes, scope)
		}
	}
	return &OIDCProvider{
		settings:  settings,
		discovery: discovery,
		config: oauth2.Config{
			ClientID:     settings.ClientID,
			ClientSecret: settings.ClientSecret,
			RedirectURL:  redirectURL,
			Endpoint:     discovery.Endpoint(),
			Scopes:       scopes,
		},
		verifier: discovery.Verifier(&oidc.Config{ClientID: settings.ClientID}),
	}, nil
}

func (p *OIDCProvider) Name() string { return p.settings.Slug }

func (p *OIDCProvider) DisplayName() string { return p.settings.DisplayName }

func (p *OIDCProvider) Issuer() string { return p.settings.Issuer }

func (p *OIDCProvider) LinkByEmail() bool { return p.settings.LinkByEmail }

func (p *OIDCProvider) Permit(claims IdentityClaims) error { return p.settings.Permit(claims) }

// AuthCodeURL builds the authorization request URL for one sign-in attempt,
// carrying its state, nonce, and PKCE code challenge.
func (p *OIDCProvider) AuthCodeURL(state, nonce, challenge string) string {
	return p.config.AuthCodeURL(state,
		oidc.Nonce(nonce),
		oauth2.SetAuthURLParam("code_challenge", challenge),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"),
	)
}

// Exchange trades an authorization code for verified claims. It fails unless
// the ID token's nonce equals the one minted for this flow, which is what
// makes a stolen or replayed token useless.
func (p *OIDCProvider) Exchange(ctx context.Context, code, verifier, nonce string) (IdentityClaims, error) {
	token, err := p.config.Exchange(ctx, code, oauth2.SetAuthURLParam("code_verifier", verifier))
	if err != nil {
		return IdentityClaims{}, fmt.Errorf("exchange code: %w", err)
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return IdentityClaims{}, errors.New("token response carried no id_token")
	}
	idToken, err := p.verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return IdentityClaims{}, fmt.Errorf("verify id token: %w", err)
	}
	if idToken.Nonce != nonce {
		return IdentityClaims{}, errors.New("id token nonce does not match this sign-in")
	}
	claims := map[string]any{}
	if err := idToken.Claims(&claims); err != nil {
		return IdentityClaims{}, fmt.Errorf("decode id token claims: %w", err)
	}
	if p.settings.UseUserInfo {
		info, err := p.discovery.UserInfo(ctx, oauth2.StaticTokenSource(token))
		if err != nil {
			return IdentityClaims{}, fmt.Errorf("fetch userinfo: %w", err)
		}
		if info.Subject != idToken.Subject {
			return IdentityClaims{}, errors.New("userinfo subject does not match the id token")
		}
		extra := map[string]any{}
		if err := info.Claims(&extra); err != nil {
			return IdentityClaims{}, fmt.Errorf("decode userinfo claims: %w", err)
		}
		maps.Copy(claims, extra)
	}
	return p.settings.Claims.identity(idToken.Subject, claims), nil
}

func (m ClaimMapping) identity(subject string, claims map[string]any) IdentityClaims {
	email := stringClaim(claims, orDefault(m.Email, defaultEmailClaim))
	identity := IdentityClaims{
		Subject:       subject,
		Email:         email,
		EmailVerified: boolClaim(claims, orDefault(m.EmailVerified, defaultEmailVerifiedClaim)),
		Name:          stringClaim(claims, orDefault(m.Name, defaultNameClaim)),
		Groups:        listClaim(claims, orDefault(m.Groups, defaultGroupsClaim)),
	}
	if m.Domain != "" {
		identity.Domain = stringClaim(claims, m.Domain)
	} else if _, domain, found := strings.CutLast(email, "@"); found {
		identity.Domain = strings.ToLower(domain)
	}
	return identity
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func stringClaim(claims map[string]any, name string) string {
	value, _ := claims[name].(string)
	return value
}

// boolClaim accepts the string "true" as well: some providers serialize
// email_verified as a string.
func boolClaim(claims map[string]any, name string) bool {
	switch value := claims[name].(type) {
	case bool:
		return value
	case string:
		return value == "true"
	default:
		return false
	}
}

func listClaim(claims map[string]any, name string) []string {
	switch value := claims[name].(type) {
	case string:
		return []string{value}
	case []any:
		groups := make([]string, 0, len(value))
		for _, item := range value {
			if group, ok := item.(string); ok {
				groups = append(groups, group)
			}
		}
		return groups
	default:
		return nil
	}
}
