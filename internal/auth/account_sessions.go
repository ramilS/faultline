package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const maxUserAgentBytes = 512

var ErrCurrentSession = errors.New("current session")

type SessionClient struct {
	UserAgent string
}

func (c SessionClient) storedUserAgent() string {
	agent := strings.ToValidUTF8(strings.TrimSpace(c.UserAgent), "")
	if len(agent) <= maxUserAgentBytes {
		return agent
	}
	return strings.ToValidUTF8(agent[:maxUserAgentBytes], "")
}

type SessionDirectory interface {
	ListActiveByUserID(ctx context.Context, userID int64, now time.Time) ([]Session, error)
	DeleteByIDForUser(ctx context.Context, userID, sessionID int64) error
	DeleteByUserIDExcept(ctx context.Context, userID int64, keep [32]byte) error
}

type AccountSessions struct {
	sessions SessionDirectory
	clock    Clock
}

func NewAccountSessions(sessions SessionDirectory, clock Clock) *AccountSessions {
	if clock == nil {
		clock = systemClock{}
	}
	return &AccountSessions{sessions: sessions, clock: clock}
}

func (a *AccountSessions) List(ctx context.Context, userID int64) ([]Session, error) {
	sessions, err := a.sessions.ListActiveByUserID(ctx, userID, a.clock.Now())
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	return sessions, nil
}

func (a *AccountSessions) Revoke(ctx context.Context, userID int64, current Session, sessionID int64) error {
	if sessionID == current.ID {
		return ErrCurrentSession
	}
	if err := a.sessions.DeleteByIDForUser(ctx, userID, sessionID); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

func (a *AccountSessions) RevokeOthers(ctx context.Context, userID int64, current Session) error {
	if err := a.sessions.DeleteByUserIDExcept(ctx, userID, current.TokenHash); err != nil {
		return fmt.Errorf("revoke other sessions: %w", err)
	}
	return nil
}
