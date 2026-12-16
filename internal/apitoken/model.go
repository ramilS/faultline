// Package apitoken defines personal API tokens: bearer credentials that act as
// the user who created them, for clients that cannot hold a browser session.
package apitoken

import (
	"context"
	"errors"
	"time"

	"github.com/ramilS/faultline/internal/auth"
)

var (
	ErrNotFound        = errors.New("not found")
	ErrUnauthorized    = errors.New("unauthorized")
	ErrInvalidName     = errors.New("invalid token name")
	ErrInvalidLifetime = errors.New("invalid token lifetime")
	ErrInvalidScope    = errors.New("invalid token scope")
)

type Scope string

const (
	ScopeRead      Scope = "read"
	ScopeReadWrite Scope = "read_write"
	ScopeAdmin     Scope = "admin"
)

func (s Scope) Valid() bool {
	return s == ScopeRead || s == ScopeReadWrite || s == ScopeAdmin
}

func (s Scope) AllowsWrite() bool {
	return s == ScopeReadWrite
}

type Access struct {
	TokenID int64
	User    auth.User
	Scope   Scope
}

type Token struct {
	ID          int64
	UserID      int64
	Name        string
	TokenPrefix string
	TokenHash   [32]byte
	Scope       Scope
	CreatedAt   time.Time
	LastUsedAt  *time.Time
	ExpiresAt   *time.Time
	RevokedAt   *time.Time
}

type Repository interface {
	Create(context.Context, Token) (Token, error)
	ListByUserID(context.Context, int64) ([]Token, error)
	Revoke(ctx context.Context, userID, tokenID int64) error
	FindByPrefix(context.Context, string) (Token, auth.User, error)
	Touch(context.Context, int64) error
}

func (t Token) expiredAt(now time.Time) bool {
	return t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)
}
