// Package oauth is the authorization server for the MCP endpoint.
package oauth

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ramilS/faultline/internal/auth"
)

const (
	ScopeRead  = "mcp:read"
	ScopeWrite = "mcp:write"
	ScopeAdmin = "mcp:admin"
)

func SupportedScopes() []string {
	return []string{ScopeRead, ScopeWrite, ScopeAdmin}
}

type AccessLevel string

const (
	AccessRead      AccessLevel = "read"
	AccessReadWrite AccessLevel = "read_write"
	AccessAdmin     AccessLevel = "admin"
)

func GrantScope(level AccessLevel) (string, error) {
	switch level {
	case AccessRead:
		return ScopeRead, nil
	case AccessReadWrite:
		return ScopeRead + " " + ScopeWrite, nil
	case AccessAdmin:
		return ScopeAdmin, nil
	default:
		return "", ErrInvalidAccess
	}
}

type Access struct {
	GrantID int64
	User    auth.User
	Scope   string
}

func (a Access) IsAdmin() bool {
	return slices.Contains(strings.Fields(a.Scope), ScopeAdmin)
}

func (a Access) CanWrite() bool {
	return !a.IsAdmin() && slices.Contains(strings.Fields(a.Scope), ScopeWrite)
}

var (
	ErrNotFound                = errors.New("not found")
	ErrUnauthorized            = errors.New("unauthorized")
	ErrRequestNotFound         = errors.New("authorization request not found")
	ErrInvalidAccess           = errors.New("invalid access level")
	ErrInvalidRequest          = errors.New("invalid_request")
	ErrInvalidGrant            = errors.New("invalid_grant")
	ErrInvalidRedirectURI      = errors.New("invalid_redirect_uri")
	ErrUnsupportedGrantType    = errors.New("unsupported_grant_type")
	errClientMetadataUnusable  = errors.New("client metadata document is unusable")
	errClientMetadataUnfetched = errors.New("client metadata document could not be fetched")
)

type ClientKind string

const (
	ClientKindMetadataDocument ClientKind = "cimd"
	ClientKindDynamic          ClientKind = "dcr"
)

type Client struct {
	ID           int64
	ClientID     string
	Kind         ClientKind
	Name         string
	RedirectURIs []string
	FetchedAt    *time.Time
	CreatedAt    time.Time
}

type Request struct {
	ID        int64
	Hash      [32]byte
	UserID    *int64
	Query     string
	ExpiresAt time.Time
}

type Code struct {
	ID            int64
	Hash          [32]byte
	ClientRowID   int64
	UserID        int64
	RedirectURI   string
	CodeChallenge string
	Resource      string
	Scope         string
	ExpiresAt     time.Time
	RedeemedAt    *time.Time
	GrantID       *int64
}

type Grant struct {
	ID          int64
	UserID      int64
	ClientRowID int64
	Scope       string
	Resource    string
	CreatedAt   time.Time
	LastUsedAt  *time.Time
	RevokedAt   *time.Time
}

type TokenKind string

const (
	TokenKindAccess  TokenKind = "access"
	TokenKindRefresh TokenKind = "refresh"
)

type Token struct {
	ID        int64
	GrantID   int64
	Kind      TokenKind
	Prefix    string
	Hash      [32]byte
	ExpiresAt time.Time
	SpentAt   *time.Time
}

type CodeRecord struct {
	Code   Code
	Client Client
	User   auth.User
}

type TokenRecord struct {
	Token  Token
	Grant  Grant
	Client Client
	User   auth.User
}

type ConnectedApp struct {
	GrantID    int64
	Client     Client
	Scope      string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

type Repository interface {
	FindClient(ctx context.Context, clientID string) (Client, error)
	SaveMetadataClient(ctx context.Context, client Client) (Client, error)
	CreateDynamicClient(ctx context.Context, client Client) (Client, error)
	DeletePendingDynamicClients(ctx context.Context, createdBefore time.Time) error
	EvictPendingDynamicClients(ctx context.Context, keep int) error

	CreateRequest(ctx context.Context, request Request) error
	EvictUnclaimedRequests(ctx context.Context, keep int) error
	ClaimRequest(ctx context.Context, hash [32]byte, userID int64, now time.Time) (Request, error)
	ConsumeRequest(ctx context.Context, hash [32]byte, userID int64, now time.Time) (Request, error)

	CreateCode(ctx context.Context, code Code) error
	FindCode(ctx context.Context, hash [32]byte) (CodeRecord, error)
	RedeemCode(ctx context.Context, codeID int64, grant Grant, tokens []Token) (bool, error)

	FindToken(ctx context.Context, prefix string) (TokenRecord, error)
	SpendRefreshToken(ctx context.Context, tokenID int64) (bool, error)
	CreateTokens(ctx context.Context, tokens []Token) error
	TouchGrant(ctx context.Context, grantID int64) error

	RevokeGrant(ctx context.Context, grantID int64) error
	RevokeUserGrant(ctx context.Context, userID, grantID int64) error
	ListConnectedApps(ctx context.Context, userID int64, now time.Time) ([]ConnectedApp, error)

	DeleteExpired(ctx context.Context, now time.Time) error
}
