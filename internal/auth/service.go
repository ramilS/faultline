// Package auth owns credential verification, session lifecycle, and user
// administration: password hashing and comparison, login rate limiting,
// session issue/refresh/revocation, and the role checks the HTTP and CLI
// layers consult.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const maxNameRunes = 100

const (
	// RFC 2606 reserves .invalid: no mailbox and no identity provider can own it.
	agentEmailDomain = "@agents.invalid"

	sessionTokenBytes       = 32
	sessionTouchInterval    = 5 * time.Minute
	sessionCreationAttempts = 3

	// SessionLifetime is how long a password sign-in's session stays valid.
	// Exported because internal/api derives the session cookie's MaxAge from
	// it: two independently maintained numbers would eventually disagree, and
	// a cookie outliving its session shows the user as signed in until the
	// next request 401s.
	SessionLifetime = 7 * 24 * time.Hour

	// SSOSessionLifetime is deliberately shorter than SessionLifetime. Without
	// SCIM, faultline learns nothing when an IdP account is disabled, so
	// session expiry is the only mechanism that actually revokes access.
	SSOSessionLifetime = 12 * time.Hour

	// dummyPasswordHash is a syntactically valid, fixed Argon2id hash used when
	// an email is unknown. Its value is deliberately unrelated to a real user.
	//nolint:gosec // G101: an all-zero placeholder hash, not a credential;
	// it exists so an unknown email costs the same time as a known one.
	dummyPasswordHash = "$argon2id$v=19$m=65536,t=3,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrInvalidSession     = errors.New("invalid session")
	ErrAuthenticationBusy = errors.New("authentication temporarily unavailable")

	// ErrSSONotConfigured is returned by LoginWithIdentity when the Service
	// was built without ServiceOptions.Identities. Exported so internal/api
	// can recognize it by identity (errors.Is) and report it as the wiring
	// bug it is, rather than relying on the convention that routes to
	// LoginWithIdentity only exist when SSO is configured.
	ErrSSONotConfigured = errors.New("sso not configured")

	// ErrEmailRequired, ErrEmailInvalid, ErrNameRequired, ErrNameTooLong and ErrNameInvalid report user-input
	// validation failures on account creation and rename. Exported so callers
	// (internal/api) can map them to a 400 by identity (errors.Is) instead of
	// matching message text.
	ErrEmailRequired = errors.New("email is required")
	ErrEmailInvalid  = errors.New("email is invalid")
	ErrNameRequired  = errors.New("name is required")
	ErrNameTooLong   = fmt.Errorf("name is longer than %d characters", maxNameRunes)
	ErrNameInvalid   = errors.New("name contains control or text direction characters")

	ErrAgentAccount = errors.New("an agent account cannot sign in or change its role")

	ErrPasswordSignInDisabled = errors.New("members sign in with single sign-on")
)

// Clock supplies wall-clock time to authentication policy.
type Clock interface {
	Now() time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

type ServiceOptions struct {
	Clock   Clock
	Entropy io.Reader
	// ReportError receives operational detail an operator needs but a caller
	// must never see: a failed background cleanup, or a refused identity
	// link. Leave it nil to discard them.
	ReportError func(error)
	// Identities resolves identity-provider subjects to accounts for
	// LoginWithIdentity. Leave it nil when a deployment has no SSO provider
	// configured; LoginWithIdentity is simply never called in that case.
	Identities IdentityRepository
	// PasswordVerificationLimit sizes a fresh, disposable
	// passwordVerificationGate for this instance alone. Leave it zero in
	// production: Service and Administration must share one gate (see
	// verification_gate.go), and this field exists only so a test can give
	// one instance its own small, deterministic bound.
	PasswordVerificationLimit int
	// MFA enables the second sign-in step for accounts with an enabled
	// factor. Leave it nil and Login always issues a session.
	MFA        MFARepository
	MFALimiter *LoginLimiter
	Audit      func(string)
	Invites    InviteRepository
	// MembersUseSSOOnly refuses password sign-in, password changes and
	// password accounts for members. Owners keep their password.
	MembersUseSSOOnly bool
	// verificationGate, when set, is the exact gate instance to use —
	// how a test proves two different Service/Administration instances
	// share one bound. Unexported: production code never needs to set it,
	// since resolveVerificationGate's default already shares one gate.
	verificationGate *passwordVerificationGate
}

type Service struct {
	users            UserRepository
	sessions         SessionRepository
	identities       IdentityRepository
	factors          MFARepository
	mfaLimiter       *LoginLimiter
	invites          InviteRepository
	membersSSOOnly   bool
	audit            func(string)
	clock            Clock
	entropy          io.Reader
	reportError      func(error)
	verifyPassword   func(string, string) (bool, error)
	verificationGate *passwordVerificationGate
}

func NewService(users UserRepository, sessions SessionRepository, options ServiceOptions) *Service {
	clock := options.Clock
	if clock == nil {
		clock = systemClock{}
	}
	entropy := options.Entropy
	if entropy == nil {
		entropy = rand.Reader
	}
	report := options.ReportError
	if report == nil {
		report = func(error) {}
	}
	audit := options.Audit
	if audit == nil {
		audit = func(string) {}
	}
	return &Service{
		users:            users,
		sessions:         sessions,
		identities:       options.Identities,
		factors:          options.MFA,
		mfaLimiter:       options.MFALimiter,
		invites:          options.Invites,
		membersSSOOnly:   options.MembersUseSSOOnly,
		audit:            audit,
		clock:            clock,
		entropy:          entropy,
		reportError:      report,
		verifyPassword:   VerifyPassword,
		verificationGate: resolveVerificationGate(options),
	}
}

func (s *Service) CreateUser(ctx context.Context, email, name, password string, role Role) (User, error) {
	email = NormalizeEmail(email)
	if err := validateEmail(email); err != nil {
		return User{}, err
	}
	name, err := displayName(name)
	if err != nil {
		return User{}, err
	}
	if err := ValidatePassword(password); err != nil {
		return User{}, err
	}
	role, err = ParseRole(string(role))
	if err != nil {
		return User{}, err
	}

	passwordHash, err := HashPassword(password, s.entropy)
	if err != nil {
		return User{}, fmt.Errorf("hash password: %w", err)
	}
	user, err := s.users.Create(ctx, NewUser{Email: email, Name: name, PasswordHash: passwordHash, Role: role})
	if err != nil {
		return User{}, fmt.Errorf("create user: %w", err)
	}
	return user, nil
}

func validateEmail(email string) error {
	if email == "" {
		return ErrEmailRequired
	}
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email {
		return ErrEmailInvalid
	}
	if IsAgentEmail(email) {
		return ErrEmailInvalid
	}
	return nil
}

func AgentEmail(id string) string {
	return "agent-" + id + agentEmailDomain
}

func IsAgentEmail(email string) bool {
	return strings.HasSuffix(NormalizeEmail(email), agentEmailDomain)
}

type LoginOutcome struct {
	User           User
	SessionToken   string
	ChallengeToken string
}

func (s *Service) Login(ctx context.Context, email, password string, client SessionClient) (LoginOutcome, error) {
	user, err := s.users.FindByEmail(ctx, NormalizeEmail(email))
	passwordHash := user.PasswordHash
	unknownUser := false
	if errors.Is(err, ErrNotFound) {
		unknownUser = true
		passwordHash = dummyPasswordHash
	} else if err != nil {
		return LoginOutcome{}, fmt.Errorf("find user: %w", err)
	}
	// An SSO-provisioned account stores SQL NULL, which reads back empty.
	// Substituting the dummy hash keeps its cost identical to an unknown
	// email's; `unknownUser` then refuses it after verification.
	if passwordHash == "" {
		unknownUser = true
		passwordHash = dummyPasswordHash
	}

	passwordOK, verifyErr := s.verifyLoginPassword(passwordHash, password)
	if errors.Is(verifyErr, ErrAuthenticationBusy) {
		return LoginOutcome{}, ErrAuthenticationBusy
	}
	// Checked after verification rather than before, so a deactivated account
	// costs the same time as an active one with a wrong password. Returning
	// early on !IsActive() would make deactivation observable by timing.
	if unknownUser || verifyErr != nil || !passwordOK || !user.IsActive() || !passwordAllowed(user.Role, s.membersSSOOnly) {
		return LoginOutcome{}, ErrInvalidCredentials
	}

	required, err := s.mfaRequired(ctx, user.ID)
	if err != nil {
		return LoginOutcome{}, err
	}
	if required {
		challenge, err := s.issueMFAChallenge(ctx, user.ID)
		if err != nil {
			return LoginOutcome{}, err
		}
		return LoginOutcome{User: user, ChallengeToken: challenge}, nil
	}
	token, err := s.issueSession(ctx, user, SessionLifetime, client)
	if err != nil {
		return LoginOutcome{}, err
	}
	return LoginOutcome{User: user, SessionToken: token}, nil
}

func passwordAllowed(role Role, membersSSOOnly bool) bool {
	return !membersSSOOnly || role == RoleOwner
}

func (s *Service) verifyLoginPassword(passwordHash, password string) (bool, error) {
	return s.verificationGate.verify(s.verifyPassword, passwordHash, password)
}

// IdentitySource is the provider an identity signed in through: its slug
// keys user_identities, and LinkByEmail says whether a first sign-in may
// attach to an existing account with the same email.
type IdentitySource struct {
	Provider    string
	LinkByEmail bool
}

// LoginWithIdentity signs in the account behind an identity-provider subject,
// creating it on first sign-in. The caller has already applied the provider's
// access policy: this method trusts claims and does not re-check them.
func (s *Service) LoginWithIdentity(ctx context.Context, source IdentitySource, claims IdentityClaims, client SessionClient) (User, string, error) {
	if s.identities == nil {
		return User{}, "", ErrSSONotConfigured
	}
	user, err := s.resolveIdentity(ctx, source, claims)
	if err != nil {
		return User{}, "", err
	}
	if !user.IsActive() {
		return User{}, "", ErrInvalidCredentials
	}
	token, err := s.issueSession(ctx, user, SSOSessionLifetime, client)
	if err != nil {
		return User{}, "", err
	}
	return user, token, nil
}

// resolveIdentity finds the account behind an identity: by subject first,
// then by the email claim (which links the identity to a pre-existing
// account, so a team already using passwords can move to SSO), and failing
// both by provisioning a new member.
//
// The email fallback runs only for a provider with LinkByEmail: with several
// providers, any of them could otherwise assert a member's address and take
// over that account. It also stops at owner accounts: it refuses with
// ErrInvalidCredentials so the caller's response stays generic, and reports
// the refusal for the operator. A member link risks one scoped account; an
// owner link is total control of the deployment handed to whoever holds that
// mailbox, on a claim Google itself says not to use as a primary identifier.
func (s *Service) resolveIdentity(ctx context.Context, source IdentitySource, claims IdentityClaims) (User, error) {
	provider := source.Provider
	user, err := s.identities.FindUserBySubject(ctx, provider, claims.Subject)
	if err == nil {
		return user, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return User{}, fmt.Errorf("find identity: %w", err)
	}

	email := NormalizeEmail(claims.Email)
	existing, err := s.users.FindByEmail(ctx, email)
	switch {
	case err == nil:
		if !source.LinkByEmail {
			s.reportError(fmt.Errorf(
				"sso: refused %s subject %q: account %d already uses its email and the provider "+
					"does not link existing accounts by email; turn on link by email for this "+
					"provider if it is trusted to assert that address",
				provider, claims.Subject, existing.ID))
			return User{}, ErrInvalidCredentials
		}
		if existing.IsAgent() {
			s.reportError(fmt.Errorf("sso: refused to link %s subject %q to agent %d", provider, claims.Subject, existing.ID))
			return User{}, ErrInvalidCredentials
		}
		if existing.IsOwner() {
			s.reportError(fmt.Errorf(
				"sso: refused to link %s subject %q to owner account %q (id %d): "+
					"linking matches on the email claim, which providers such as Google document as "+
					"neither unique to an account nor stable over time, so whoever controls that "+
					"mailbox would obtain an owner session; owners sign in with a password, "+
					"which this deployment retains, and SSO is for member accounts. To give "+
					"this person SSO access, give them a separate member account",
				provider, claims.Subject, existing.Email, existing.ID))
			return User{}, ErrInvalidCredentials
		}
		if linkErr := s.identities.Link(ctx, provider, claims.Subject, existing.ID); linkErr != nil {
			if errors.Is(linkErr, ErrConflict) {
				retried, findErr := s.identities.FindUserBySubject(ctx, provider, claims.Subject)
				if findErr != nil {
					return User{}, fmt.Errorf("find identity after link conflict: %w", findErr)
				}
				return retried, nil
			}
			return User{}, fmt.Errorf("link identity: %w", linkErr)
		}
		return existing, nil
	case errors.Is(err, ErrNotFound):
	default:
		return User{}, fmt.Errorf("find user: %w", err)
	}

	if IsAgentEmail(email) {
		s.reportError(fmt.Errorf("sso: refused %s subject %q: its email is in the domain reserved for agents", provider, claims.Subject))
		return User{}, ErrInvalidCredentials
	}

	created, err := s.identities.CreateWithIdentity(ctx, provider, claims.Subject, NewIdentityUser{
		Email: email,
		Name:  identityName(claims),
		Role:  RoleMember,
	})
	if errors.Is(err, ErrConflict) {
		retried, findErr := s.identities.FindUserBySubject(ctx, provider, claims.Subject)
		if findErr != nil {
			return User{}, fmt.Errorf("find identity after create conflict: %w", findErr)
		}
		return retried, nil
	}
	if err != nil {
		return User{}, fmt.Errorf("provision identity: %w", err)
	}
	return created, nil
}

// altersOutput matches what a terminal or a line of text would act on rather
// than show: control characters and the marks that reverse text direction.
func altersOutput(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
}

// PrintableName drops the characters displayName refuses, for a name that did
// not go through it: from an identity provider, or stored by an older version.
func PrintableName(name string) string {
	return strings.Map(func(r rune) rune {
		if altersOutput(r) {
			return -1
		}
		return r
	}, name)
}

func displayName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", ErrNameRequired
	}
	if utf8.RuneCountInString(name) > maxNameRunes {
		return "", ErrNameTooLong
	}
	if PrintableName(name) != name {
		return "", ErrNameInvalid
	}
	return name, nil
}

// identityName falls back to the address when the provider sends no name;
// users.name is NOT NULL and an empty display name is worse than a duplicate.
func identityName(claims IdentityClaims) string {
	name := []rune(strings.TrimSpace(PrintableName(claims.Name)))
	if len(name) > 0 {
		return strings.TrimSpace(string(name[:min(len(name), maxNameRunes)]))
	}
	return NormalizeEmail(claims.Email)
}

// issueSession mints a new session token for user, valid for lifetime. Both
// the password and SSO login paths call this; only the lifetime differs.
func (s *Service) issueSession(ctx context.Context, user User, lifetime time.Duration, client SessionClient) (string, error) {
	if user.IsAgent() {
		return "", ErrInvalidCredentials
	}
	now := s.clock.Now()
	userAgent := client.storedUserAgent()
	for range sessionCreationAttempts {
		token, hash, err := newOpaqueToken(s.entropy)
		if err != nil {
			return "", fmt.Errorf("generate session token: %w", err)
		}
		session := NewSession{
			UserID:     user.ID,
			TokenHash:  hash,
			CreatedAt:  now,
			ExpiresAt:  now.Add(lifetime),
			LastSeenAt: now,
			UserAgent:  userAgent,
		}
		if err := s.sessions.Create(ctx, session); err != nil {
			if errors.Is(err, ErrConflict) {
				continue
			}
			return "", fmt.Errorf("create session: %w", err)
		}
		s.cleanupExpired(ctx, now)
		return token, nil
	}
	return "", errors.New("create session: token conflicts exhausted")
}

func newOpaqueToken(entropy io.Reader) (string, [32]byte, error) {
	rawToken := make([]byte, sessionTokenBytes)
	if _, err := io.ReadFull(entropy, rawToken); err != nil {
		return "", [32]byte{}, err
	}
	return base64.RawURLEncoding.EncodeToString(rawToken), sha256.Sum256(rawToken), nil
}

func TokenHash(token string) ([32]byte, error) {
	var zero [32]byte
	rawToken, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(rawToken) != sessionTokenBytes || base64.RawURLEncoding.EncodeToString(rawToken) != token {
		return zero, ErrInvalidSession
	}
	return sha256.Sum256(rawToken), nil
}

// Authenticate resolves a raw session token to the session it names and the
// user that session belongs to. The Session is returned alongside the User
// because a handler may need to name the acting session itself — revoking a
// user's other sessions on a self-service password change has to spare the
// one making the request — and Session.TokenHash read back from the row is
// loaded data, not a value re-derived from the cookie by a later caller.
func (s *Service) Authenticate(ctx context.Context, token string) (Session, User, error) {
	hash, err := TokenHash(token)
	if err != nil {
		return Session{}, User{}, ErrInvalidSession
	}
	session, user, err := s.sessions.FindByTokenHash(ctx, hash)
	if errors.Is(err, ErrNotFound) {
		return Session{}, User{}, ErrInvalidSession
	}
	if err != nil {
		return Session{}, User{}, fmt.Errorf("find session: %w", err)
	}

	now := s.clock.Now()
	if !now.Before(session.ExpiresAt) {
		return Session{}, User{}, ErrInvalidSession
	}
	if elapsed := now.Sub(session.LastSeenAt); elapsed >= sessionTouchInterval {
		if err := s.sessions.Touch(ctx, hash, now); err != nil {
			if errors.Is(err, ErrNotFound) {
				return Session{}, User{}, ErrInvalidSession
			}
			return Session{}, User{}, fmt.Errorf("touch session: %w", err)
		}
	}
	return session, user, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	now := s.clock.Now()
	hash, err := TokenHash(token)
	if err == nil {
		if err := s.sessions.DeleteByTokenHash(ctx, hash); err != nil && !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("delete session: %w", err)
		}
	}
	s.cleanupExpired(ctx, now)
	return nil
}

func (s *Service) cleanupExpired(ctx context.Context, now time.Time) {
	if err := s.sessions.DeleteExpired(ctx, now); err != nil {
		s.reportError(fmt.Errorf("delete expired sessions: %w", err))
	}
}
