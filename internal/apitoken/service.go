package apitoken

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	tokenMarker       = "fl_pat"
	tokenRandomBytes  = 32
	maximumNameLength = 100
	MaximumLifetime   = 365 * 24 * time.Hour
)

var tokenPartLength = base64.RawURLEncoding.EncodedLen(tokenRandomBytes)

type Options struct {
	Random io.Reader
	Now    func() time.Time
}

type Service struct {
	repository Repository
	random     io.Reader
	now        func() time.Time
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
	return &Service{repository: repository, random: random, now: now}
}

type NewToken struct {
	Name     string
	Lifetime *time.Duration
	Scope    Scope
}

func (s *Service) Create(ctx context.Context, userID int64, input NewToken) (Token, string, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" || utf8.RuneCountInString(name) > maximumNameLength {
		return Token{}, "", fmt.Errorf("%w: must be 1-%d characters", ErrInvalidName, maximumNameLength)
	}
	if !input.Scope.Valid() {
		return Token{}, "", fmt.Errorf("%w: must be %s, %s or %s", ErrInvalidScope, ScopeRead, ScopeReadWrite, ScopeAdmin)
	}
	var expiresAt *time.Time
	if lifetime := input.Lifetime; lifetime != nil {
		if *lifetime <= 0 || *lifetime > MaximumLifetime {
			return Token{}, "", fmt.Errorf("%w: must be positive and at most %s", ErrInvalidLifetime, MaximumLifetime)
		}
		at := s.now().Add(*lifetime).UTC()
		expiresAt = &at
	}
	prefix, err := randomPart(s.random)
	if err != nil {
		return Token{}, "", fmt.Errorf("generate token prefix: %w", err)
	}
	secret, err := randomPart(s.random)
	if err != nil {
		return Token{}, "", fmt.Errorf("generate token secret: %w", err)
	}
	raw := tokenMarker + "_" + prefix + "_" + secret
	created, err := s.repository.Create(ctx, Token{
		UserID:      userID,
		Name:        name,
		TokenPrefix: prefix,
		TokenHash:   sha256.Sum256([]byte(raw)),
		Scope:       input.Scope,
		ExpiresAt:   expiresAt,
	})
	if err != nil {
		return Token{}, "", fmt.Errorf("create api token: %w", err)
	}
	return created, raw, nil
}

func randomPart(random io.Reader) (string, error) {
	bytes := make([]byte, tokenRandomBytes)
	if _, err := io.ReadFull(random, bytes); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}

func (s *Service) List(ctx context.Context, userID int64) ([]Token, error) {
	tokens, err := s.repository.ListByUserID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list api tokens: %w", err)
	}
	return tokens, nil
}

func (s *Service) Revoke(ctx context.Context, userID, tokenID int64) error {
	if err := s.repository.Revoke(ctx, userID, tokenID); err != nil {
		return fmt.Errorf("revoke api token: %w", err)
	}
	return nil
}

func (s *Service) Authenticate(ctx context.Context, raw string) (Access, error) {
	prefix, ok := parseToken(raw)
	if !ok {
		return Access{}, ErrUnauthorized
	}
	token, user, err := s.repository.FindByPrefix(ctx, prefix)
	if errors.Is(err, ErrNotFound) {
		return Access{}, ErrUnauthorized
	}
	if err != nil {
		return Access{}, fmt.Errorf("find api token: %w", err)
	}
	providedHash := sha256.Sum256([]byte(raw))
	if subtle.ConstantTimeCompare(providedHash[:], token.TokenHash[:]) != 1 || token.RevokedAt != nil || !user.IsActive() || token.expiredAt(s.now()) {
		return Access{}, ErrUnauthorized
	}
	if err := s.repository.Touch(ctx, token.ID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return Access{}, ErrUnauthorized
		}
		return Access{}, fmt.Errorf("touch api token: %w", err)
	}
	return Access{TokenID: token.ID, User: user, Scope: token.Scope}, nil
}

func parseToken(raw string) (string, bool) {
	rest, ok := strings.CutPrefix(raw, tokenMarker+"_")
	if !ok {
		return "", false
	}
	if len(rest) != tokenPartLength*2+1 || rest[tokenPartLength] != '_' {
		return "", false
	}
	prefix, secret := rest[:tokenPartLength], rest[tokenPartLength+1:]
	if !validTokenPart(prefix) || !validTokenPart(secret) {
		return "", false
	}
	return prefix, true
}

func validTokenPart(part string) bool {
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(part)
	return err == nil && len(decoded) == tokenRandomBytes && base64.RawURLEncoding.EncodeToString(decoded) == part
}
