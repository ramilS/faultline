package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	resourcePath = "/mcp"

	requestLifetime      = 10 * time.Minute
	codeLifetime         = 60 * time.Second
	accessTokenLifetime  = time.Hour
	refreshTokenLifetime = 30 * 24 * time.Hour
	pendingClientMaxAge  = 24 * time.Hour
	maxPendingClients    = 10000
	maxUnclaimedRequests = 10000
	maxRequestQueryBytes = 8 << 10

	accessTokenMarker  = "fl_oat"
	refreshTokenMarker = "fl_ort"
	randomBytes        = 32
)

var randomPartLength = base64.RawURLEncoding.EncodedLen(randomBytes)

type Options struct {
	Issuer                   string
	WithoutMetadataDocuments bool
	Fetcher                  MetadataFetcher
	Random                   io.Reader
	Now                      func() time.Time
	ReportError              func(error)
}

type Service struct {
	repository        Repository
	fetcher           MetadataFetcher
	random            io.Reader
	now               func() time.Time
	reportError       func(error)
	issuer            string
	resource          string
	metadataDocuments bool
}

func NewService(repository Repository, options Options) *Service {
	random := options.Random
	if random == nil {
		random = rand.Reader
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	fetcher := options.Fetcher
	if fetcher == nil {
		fetcher = NewHTTPMetadataFetcher()
	}
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &Service{
		repository:        repository,
		fetcher:           fetcher,
		random:            random,
		now:               now,
		reportError:       reportError,
		issuer:            options.Issuer,
		resource:          options.Issuer + resourcePath,
		metadataDocuments: !options.WithoutMetadataDocuments,
	}
}

func (s *Service) Issuer() string                   { return s.issuer }
func (s *Service) Resource() string                 { return s.resource }
func (s *Service) MetadataDocumentsSupported() bool { return s.metadataDocuments }

type Refusal struct {
	Message     string
	RedirectURL string
}

type Consent struct {
	ClientName          string
	ClientHost          string
	Verified            bool
	RedirectHost        string
	RedirectHostDiffers bool
	LoopbackRedirect    bool
	RequestedWrite      bool
}

type Decision struct {
	Approve bool
	Access  AccessLevel
}

type authorization struct {
	client      Client
	redirectURI string
	redirect    *url.URL
	state       string
	challenge   string
	resource    string
	requested   []string
}

func (s *Service) StartRequest(ctx context.Context, rawQuery string) (string, error) {
	if rawQuery == "" || len(rawQuery) > maxRequestQueryBytes {
		return "", ErrInvalidRequest
	}
	if err := s.repository.DeleteExpired(ctx, s.now()); err != nil {
		return "", fmt.Errorf("delete expired oauth rows: %w", err)
	}
	if err := s.repository.EvictUnclaimedRequests(ctx, maxUnclaimedRequests-1); err != nil {
		return "", fmt.Errorf("evict unclaimed requests: %w", err)
	}
	raw, err := s.randomPart()
	if err != nil {
		return "", fmt.Errorf("generate request id: %w", err)
	}
	if err := s.repository.CreateRequest(ctx, Request{
		Hash:      sha256.Sum256([]byte(raw)),
		Query:     rawQuery,
		ExpiresAt: s.now().Add(requestLifetime).UTC(),
	}); err != nil {
		return "", fmt.Errorf("store authorization request: %w", err)
	}
	return raw, nil
}

func (s *Service) Describe(ctx context.Context, userID int64, requestID string) (Consent, *Refusal, error) {
	request, err := s.repository.ClaimRequest(ctx, sha256.Sum256([]byte(requestID)), userID, s.now())
	if errors.Is(err, ErrNotFound) {
		return Consent{}, nil, ErrRequestNotFound
	}
	if err != nil {
		return Consent{}, nil, fmt.Errorf("claim authorization request: %w", err)
	}
	validated, refusal, err := s.validateAuthorization(ctx, request.Query)
	if err != nil || refusal != nil {
		return Consent{}, refusal, err
	}
	return consentFor(validated), nil, nil
}

func consentFor(validated authorization) Consent {
	consent := Consent{
		ClientName:       validated.client.Name,
		Verified:         validated.client.Kind == ClientKindMetadataDocument,
		RedirectHost:     validated.redirect.Hostname(),
		LoopbackRedirect: isLoopbackRedirect(validated.redirect),
		RequestedWrite:   slices.Contains(validated.requested, ScopeWrite),
	}
	if consent.Verified {
		consent.ClientHost = ClientHost(validated.client)
		consent.RedirectHostDiffers = !consent.LoopbackRedirect && !strings.EqualFold(consent.ClientHost, consent.RedirectHost)
	}
	return consent
}

func (s *Service) Decide(ctx context.Context, userID int64, requestID string, decision Decision) (string, *Refusal, error) {
	var scope string
	if decision.Approve {
		granted, err := GrantScope(decision.Access)
		if err != nil {
			return "", nil, err
		}
		scope = granted
	}
	request, err := s.repository.ConsumeRequest(ctx, sha256.Sum256([]byte(requestID)), userID, s.now())
	if errors.Is(err, ErrNotFound) {
		return "", nil, ErrRequestNotFound
	}
	if err != nil {
		return "", nil, fmt.Errorf("consume authorization request: %w", err)
	}
	validated, refusal, err := s.validateAuthorization(ctx, request.Query)
	if err != nil {
		return "", nil, err
	}
	if refusal != nil {
		if refusal.RedirectURL != "" {
			return refusal.RedirectURL, nil, nil
		}
		return "", refusal, nil
	}
	if !decision.Approve {
		return s.errorRedirect(validated.redirect, validated.state, "access_denied", "the user denied access"), nil, nil
	}
	raw, err := s.randomPart()
	if err != nil {
		return "", nil, fmt.Errorf("generate authorization code: %w", err)
	}
	if err := s.repository.CreateCode(ctx, Code{
		Hash:          sha256.Sum256([]byte(raw)),
		ClientRowID:   validated.client.ID,
		UserID:        userID,
		RedirectURI:   validated.redirectURI,
		CodeChallenge: validated.challenge,
		Resource:      validated.resource,
		Scope:         scope,
		ExpiresAt:     s.now().Add(codeLifetime).UTC(),
	}); err != nil {
		return "", nil, fmt.Errorf("store authorization code: %w", err)
	}
	return s.redirectWith(validated.redirect, validated.state, "code", raw), nil, nil
}

func (s *Service) validateAuthorization(ctx context.Context, rawQuery string) (authorization, *Refusal, error) {
	values, ok := parseQuery(rawQuery)
	if !ok {
		return authorization{}, &Refusal{Message: "The authorization request is malformed."}, nil
	}
	if len(values["client_id"]) != 1 || values.Get("client_id") == "" {
		return authorization{}, &Refusal{Message: "The authorization request names no client."}, nil
	}
	client, refusal, err := s.resolveClient(ctx, values.Get("client_id"))
	if err != nil || refusal != nil {
		return authorization{}, refusal, err
	}
	redirectURI := values.Get("redirect_uri")
	if len(values["redirect_uri"]) != 1 || !redirectMatches(client.RedirectURIs, redirectURI) {
		return authorization{}, &Refusal{Message: "The redirect address is not registered for this client."}, nil
	}
	redirect, _ := parseRedirectURI(redirectURI)
	state := values.Get("state")
	refuse := func(code, description string) (authorization, *Refusal, error) {
		return authorization{}, &Refusal{RedirectURL: s.errorRedirect(redirect, state, code, description)}, nil
	}
	for _, key := range []string{"response_type", "state", "code_challenge", "code_challenge_method", "resource", "scope"} {
		if len(values[key]) > 1 {
			return refuse("invalid_request", key+" is repeated")
		}
	}
	if values.Get("response_type") != "code" {
		return refuse("unsupported_response_type", "only the code response type is supported")
	}
	challenge := values.Get("code_challenge")
	if values.Get("code_challenge_method") != "S256" || !validVerifierShape(challenge) {
		return refuse("invalid_request", "PKCE with code_challenge_method S256 is required")
	}
	resource := values.Get("resource")
	if resource == "" {
		resource = s.resource
	}
	if resource != s.resource {
		return refuse("invalid_target", "the only resource is "+s.resource)
	}
	return authorization{
		client:      client,
		redirectURI: redirectURI,
		redirect:    redirect,
		state:       state,
		challenge:   challenge,
		resource:    resource,
		requested:   strings.Fields(values.Get("scope")),
	}, nil, nil
}

func parseQuery(rawQuery string) (url.Values, bool) {
	values, err := url.ParseQuery(rawQuery)
	return values, err == nil
}

func (s *Service) resolveClient(ctx context.Context, clientID string) (Client, *Refusal, error) {
	if s.metadataDocuments && isMetadataDocumentClientID(clientID) {
		client, err := s.metadataClient(ctx, clientID)
		switch {
		case errors.Is(err, errClientMetadataUnfetched):
			s.reportError(err)
			return Client{}, &Refusal{Message: "Faultline could not fetch the client's metadata document."}, nil
		case errors.Is(err, errClientMetadataUnusable):
			return Client{}, &Refusal{Message: "The client's metadata document is not usable: " + strings.TrimPrefix(err.Error(), errClientMetadataUnusable.Error()+": ") + "."}, nil
		case err != nil:
			return Client{}, nil, fmt.Errorf("resolve client metadata: %w", err)
		}
		return client, nil, nil
	}
	client, err := s.repository.FindClient(ctx, clientID)
	if errors.Is(err, ErrNotFound) || (err == nil && client.Kind != ClientKindDynamic) {
		return Client{}, &Refusal{Message: "This client is not registered with Faultline."}, nil
	}
	if err != nil {
		return Client{}, nil, fmt.Errorf("find client: %w", err)
	}
	return client, nil, nil
}

func (s *Service) errorRedirect(redirect *url.URL, state, code, description string) string {
	target := *redirect
	query := target.Query()
	query.Set("error", code)
	query.Set("error_description", description)
	return s.finishRedirect(&target, query, state)
}

func (s *Service) redirectWith(redirect *url.URL, state, key, value string) string {
	target := *redirect
	query := target.Query()
	query.Set(key, value)
	return s.finishRedirect(&target, query, state)
}

func (s *Service) finishRedirect(target *url.URL, query url.Values, state string) string {
	if state != "" {
		query.Set("state", state)
	}
	query.Set("iss", s.issuer)
	target.RawQuery = query.Encode()
	return target.String()
}

// validVerifierShape checks the RFC 7636 §4.1 alphabet and length, which a
// code challenge in S256 form also satisfies.
func validVerifierShape(value string) bool {
	if len(value) < 43 || len(value) > 128 {
		return false
	}
	for index := range len(value) {
		character := value[index]
		isAlphanumeric := (character >= 'A' && character <= 'Z') || (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9')
		if !isAlphanumeric && !strings.ContainsRune("-._~", rune(character)) {
			return false
		}
	}
	return true
}

func verifierMatches(verifier, challenge string) bool {
	if !validVerifierShape(verifier) {
		return false
	}
	digest := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(digest[:])
	return subtle.ConstantTimeCompare([]byte(computed), []byte(challenge)) == 1
}

type TokenPair struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    time.Duration
	Scope        string
}

type CodeExchange struct {
	Code         string
	ClientID     string
	RedirectURI  string
	CodeVerifier string
	Resource     string
}

func (s *Service) ExchangeCode(ctx context.Context, exchange CodeExchange) (TokenPair, error) {
	if exchange.Code == "" || exchange.ClientID == "" || exchange.CodeVerifier == "" {
		return TokenPair{}, ErrInvalidRequest
	}
	if err := s.cleanup(ctx); err != nil {
		return TokenPair{}, err
	}
	record, err := s.repository.FindCode(ctx, sha256.Sum256([]byte(exchange.Code)))
	if errors.Is(err, ErrNotFound) {
		return TokenPair{}, ErrInvalidGrant
	}
	if err != nil {
		return TokenPair{}, fmt.Errorf("find authorization code: %w", err)
	}
	code := record.Code
	if code.RedeemedAt != nil {
		return TokenPair{}, s.revokeReplayedCode(ctx, code)
	}
	if !s.now().Before(code.ExpiresAt) || record.Client.ClientID != exchange.ClientID ||
		(exchange.RedirectURI != "" && exchange.RedirectURI != code.RedirectURI) ||
		(exchange.Resource != "" && exchange.Resource != code.Resource) ||
		!verifierMatches(exchange.CodeVerifier, code.CodeChallenge) || !record.User.IsActive() {
		return TokenPair{}, ErrInvalidGrant
	}
	tokens, pair, err := s.newTokens(code.Scope)
	if err != nil {
		return TokenPair{}, err
	}
	redeemed, err := s.repository.RedeemCode(ctx, code.ID, Grant{
		UserID:      code.UserID,
		ClientRowID: code.ClientRowID,
		Scope:       code.Scope,
		Resource:    code.Resource,
	}, tokens)
	if err != nil {
		return TokenPair{}, fmt.Errorf("redeem authorization code: %w", err)
	}
	if !redeemed {
		winner, err := s.repository.FindCode(ctx, code.Hash)
		if err != nil {
			return TokenPair{}, fmt.Errorf("find replayed authorization code: %w", err)
		}
		return TokenPair{}, s.revokeReplayedCode(ctx, winner.Code)
	}
	return pair, nil
}

func (s *Service) revokeReplayedCode(ctx context.Context, code Code) error {
	if code.GrantID != nil {
		if err := s.repository.RevokeGrant(ctx, *code.GrantID); err != nil {
			return fmt.Errorf("revoke grant of a replayed code: %w", err)
		}
	}
	return ErrInvalidGrant
}

type RefreshExchange struct {
	RefreshToken string
	ClientID     string
	Resource     string
}

func (s *Service) Refresh(ctx context.Context, exchange RefreshExchange) (TokenPair, error) {
	if exchange.RefreshToken == "" || exchange.ClientID == "" {
		return TokenPair{}, ErrInvalidRequest
	}
	if err := s.cleanup(ctx); err != nil {
		return TokenPair{}, err
	}
	record, err := s.findToken(ctx, exchange.RefreshToken, refreshTokenMarker, TokenKindRefresh)
	if errors.Is(err, ErrUnauthorized) {
		return TokenPair{}, ErrInvalidGrant
	}
	if err != nil {
		return TokenPair{}, err
	}
	if record.Token.SpentAt != nil {
		return TokenPair{}, s.revokeReplayed(ctx, record.Grant.ID)
	}
	if !s.now().Before(record.Token.ExpiresAt) || record.Grant.RevokedAt != nil ||
		record.Client.ClientID != exchange.ClientID || !record.User.IsActive() ||
		(exchange.Resource != "" && exchange.Resource != record.Grant.Resource) {
		return TokenPair{}, ErrInvalidGrant
	}
	spent, err := s.repository.SpendRefreshToken(ctx, record.Token.ID)
	if err != nil {
		return TokenPair{}, fmt.Errorf("spend refresh token: %w", err)
	}
	if !spent {
		return TokenPair{}, s.revokeReplayed(ctx, record.Grant.ID)
	}
	tokens, pair, err := s.newTokens(record.Grant.Scope)
	if err != nil {
		return TokenPair{}, err
	}
	for index := range tokens {
		tokens[index].GrantID = record.Grant.ID
	}
	if err := s.repository.CreateTokens(ctx, tokens); err != nil {
		return TokenPair{}, fmt.Errorf("create tokens: %w", err)
	}
	return pair, nil
}

func (s *Service) revokeReplayed(ctx context.Context, grantID int64) error {
	if err := s.repository.RevokeGrant(ctx, grantID); err != nil {
		return fmt.Errorf("revoke grant of a replayed refresh token: %w", err)
	}
	return ErrInvalidGrant
}

func (s *Service) Authenticate(ctx context.Context, raw string) (Access, error) {
	record, err := s.findToken(ctx, raw, accessTokenMarker, TokenKindAccess)
	if err != nil {
		return Access{}, err
	}
	if !s.now().Before(record.Token.ExpiresAt) || record.Grant.RevokedAt != nil ||
		record.Grant.Resource != s.resource || !record.User.IsActive() {
		return Access{}, ErrUnauthorized
	}
	if err := s.repository.TouchGrant(ctx, record.Grant.ID); err != nil {
		return Access{}, fmt.Errorf("touch grant: %w", err)
	}
	return Access{GrantID: record.Grant.ID, User: record.User, Scope: record.Grant.Scope}, nil
}

func IsAccessToken(raw string) bool {
	return strings.HasPrefix(raw, accessTokenMarker+"_")
}

func (s *Service) findToken(ctx context.Context, raw, marker string, kind TokenKind) (TokenRecord, error) {
	prefix, ok := parseToken(raw, marker)
	if !ok {
		return TokenRecord{}, ErrUnauthorized
	}
	record, err := s.repository.FindToken(ctx, prefix)
	if errors.Is(err, ErrNotFound) {
		return TokenRecord{}, ErrUnauthorized
	}
	if err != nil {
		return TokenRecord{}, fmt.Errorf("find oauth token: %w", err)
	}
	provided := sha256.Sum256([]byte(raw))
	if subtle.ConstantTimeCompare(provided[:], record.Token.Hash[:]) != 1 || record.Token.Kind != kind {
		return TokenRecord{}, ErrUnauthorized
	}
	return record, nil
}

func (s *Service) newTokens(scope string) ([]Token, TokenPair, error) {
	now := s.now().UTC()
	access, accessRaw, err := s.newToken(accessTokenMarker, TokenKindAccess, now.Add(accessTokenLifetime))
	if err != nil {
		return nil, TokenPair{}, err
	}
	refresh, refreshRaw, err := s.newToken(refreshTokenMarker, TokenKindRefresh, now.Add(refreshTokenLifetime))
	if err != nil {
		return nil, TokenPair{}, err
	}
	return []Token{access, refresh}, TokenPair{
		AccessToken:  accessRaw,
		RefreshToken: refreshRaw,
		ExpiresIn:    accessTokenLifetime,
		Scope:        scope,
	}, nil
}

func (s *Service) newToken(marker string, kind TokenKind, expiresAt time.Time) (Token, string, error) {
	prefix, err := s.randomPart()
	if err != nil {
		return Token{}, "", fmt.Errorf("generate token prefix: %w", err)
	}
	secret, err := s.randomPart()
	if err != nil {
		return Token{}, "", fmt.Errorf("generate token secret: %w", err)
	}
	raw := marker + "_" + prefix + "_" + secret
	return Token{Kind: kind, Prefix: prefix, Hash: sha256.Sum256([]byte(raw)), ExpiresAt: expiresAt}, raw, nil
}

func parseToken(raw, marker string) (string, bool) {
	rest, ok := strings.CutPrefix(raw, marker+"_")
	if !ok || len(rest) != randomPartLength*2+1 || rest[randomPartLength] != '_' {
		return "", false
	}
	prefix, secret := rest[:randomPartLength], rest[randomPartLength+1:]
	if !validRandomPart(prefix) || !validRandomPart(secret) {
		return "", false
	}
	return prefix, true
}

func validRandomPart(part string) bool {
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(part)
	return err == nil && len(decoded) == randomBytes
}

func (s *Service) randomPart() (string, error) {
	bytes := make([]byte, randomBytes)
	if _, err := io.ReadFull(s.random, bytes); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}

type Registration struct {
	RedirectURIs []string
	ClientName   string
}

func (s *Service) Register(ctx context.Context, registration Registration) (Client, error) {
	if err := checkRedirectURIs(registration.RedirectURIs); err != nil {
		return Client{}, err
	}
	if err := s.cleanup(ctx); err != nil {
		return Client{}, err
	}
	if err := s.repository.EvictPendingDynamicClients(ctx, maxPendingClients-1); err != nil {
		return Client{}, fmt.Errorf("evict pending clients: %w", err)
	}
	clientID, err := s.randomPart()
	if err != nil {
		return Client{}, fmt.Errorf("generate client id: %w", err)
	}
	redirect, _ := parseRedirectURI(registration.RedirectURIs[0])
	created, err := s.repository.CreateDynamicClient(ctx, Client{
		ClientID:     clientID,
		Kind:         ClientKindDynamic,
		Name:         clientName(registration.ClientName, redirect.Hostname()),
		RedirectURIs: registration.RedirectURIs,
	})
	if err != nil {
		return Client{}, fmt.Errorf("create client: %w", err)
	}
	return created, nil
}

func (s *Service) cleanup(ctx context.Context) error {
	now := s.now()
	if err := s.repository.DeleteExpired(ctx, now); err != nil {
		return fmt.Errorf("delete expired oauth rows: %w", err)
	}
	if err := s.repository.DeletePendingDynamicClients(ctx, now.Add(-pendingClientMaxAge)); err != nil {
		return fmt.Errorf("delete pending clients: %w", err)
	}
	return nil
}

func (s *Service) ListConnectedApps(ctx context.Context, userID int64) ([]ConnectedApp, error) {
	apps, err := s.repository.ListConnectedApps(ctx, userID, s.now())
	if err != nil {
		return nil, fmt.Errorf("list connected apps: %w", err)
	}
	return apps, nil
}

func (s *Service) RevokeConnectedApp(ctx context.Context, userID, grantID int64) error {
	if err := s.repository.RevokeUserGrant(ctx, userID, grantID); err != nil {
		return fmt.Errorf("revoke connected app: %w", err)
	}
	return nil
}

func ClientHost(client Client) string {
	if client.Kind != ClientKindMetadataDocument {
		return ""
	}
	parsed, err := url.Parse(client.ClientID)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}
