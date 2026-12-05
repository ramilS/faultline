package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	DefaultInviteLifetime = 7 * 24 * time.Hour
	MaximumInviteLifetime = 30 * 24 * time.Hour
)

var (
	ErrInviteInvalid        = errors.New("invite is invalid, used, revoked or expired")
	ErrInviteEmailMismatch  = errors.New("invite was issued for another email address")
	ErrInviteLifetime       = errors.New("invite lifetime is out of range")
	ErrInviteGroupNotFound  = errors.New("invite group not found")
	ErrInvitesNotConfigured = errors.New("invites not configured")
)

type InviteStatus string

const (
	InvitePending  InviteStatus = "pending"
	InviteAccepted InviteStatus = "accepted"
	InviteRevoked  InviteStatus = "revoked"
	InviteExpired  InviteStatus = "expired"
)

type Invite struct {
	ID         int64
	Email      string
	GroupID    *int64
	CreatedAt  time.Time
	ExpiresAt  time.Time
	AcceptedAt *time.Time
	RevokedAt  *time.Time
	Status     InviteStatus
}

func (i Invite) statusAt(now time.Time) InviteStatus {
	switch {
	case i.AcceptedAt != nil:
		return InviteAccepted
	case i.RevokedAt != nil:
		return InviteRevoked
	case !now.Before(i.ExpiresAt):
		return InviteExpired
	default:
		return InvitePending
	}
}

type NewInvite struct {
	TokenHash [32]byte
	Email     string
	GroupID   *int64
	CreatedBy int64
	ExpiresAt time.Time
}

// InviteAccount is the account an invite turns into. PasswordHash is empty
// for an identity-provider account; Provider and Subject are empty for a
// password account.
type InviteAccount struct {
	Name         string
	PasswordHash string
	Provider     string
	Subject      string
}

type InviteRepository interface {
	// Create returns ErrInviteGroupNotFound when GroupID names no group.
	Create(context.Context, NewInvite) (Invite, error)
	List(context.Context) ([]Invite, error)
	// Revoke returns ErrNotFound unless the invite exists and is neither
	// accepted nor revoked.
	Revoke(ctx context.Context, id int64, at time.Time) (Invite, error)
	// FindPending returns ErrNotFound unless the invite is pending at now.
	FindPending(ctx context.Context, tokenHash [32]byte, now time.Time) (Invite, error)
	// Accept creates the member account, its identity and group membership,
	// and marks the invite accepted, in one transaction that re-checks the
	// invite is pending at now (ErrNotFound otherwise). A taken email or
	// identity is ErrConflict.
	Accept(ctx context.Context, tokenHash [32]byte, now time.Time, account InviteAccount) (User, error)
}

func (a *Administration) CreateInvite(ctx context.Context, actorID int64, email string, groupID *int64, lifetime time.Duration) (Invite, string, error) {
	if a.invites == nil {
		return Invite{}, "", ErrInvitesNotConfigured
	}
	email = NormalizeEmail(email)
	if err := validateEmail(email); err != nil {
		return Invite{}, "", err
	}
	if lifetime == 0 {
		lifetime = DefaultInviteLifetime
	}
	if lifetime < time.Hour || lifetime > MaximumInviteLifetime {
		return Invite{}, "", ErrInviteLifetime
	}
	if _, err := a.users.FindByEmail(ctx, email); err == nil {
		return Invite{}, "", fmt.Errorf("create invite: %w", ErrConflict)
	} else if !errors.Is(err, ErrNotFound) {
		return Invite{}, "", fmt.Errorf("find user: %w", err)
	}
	token, hash, err := newOpaqueToken(a.entropy)
	if err != nil {
		return Invite{}, "", fmt.Errorf("generate invite token: %w", err)
	}
	invite, err := a.invites.Create(ctx, NewInvite{
		TokenHash: hash,
		Email:     email,
		GroupID:   groupID,
		CreatedBy: actorID,
		ExpiresAt: a.clock.Now().Add(lifetime),
	})
	if err != nil {
		return Invite{}, "", fmt.Errorf("create invite: %w", err)
	}
	invite.Status = invite.statusAt(a.clock.Now())
	return invite, token, nil
}

func (a *Administration) ListInvites(ctx context.Context) ([]Invite, error) {
	if a.invites == nil {
		return nil, ErrInvitesNotConfigured
	}
	invites, err := a.invites.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list invites: %w", err)
	}
	now := a.clock.Now()
	listed := make([]Invite, 0, len(invites))
	for _, invite := range invites {
		invite.Status = invite.statusAt(now)
		listed = append(listed, invite)
	}
	return listed, nil
}

func (a *Administration) RevokeInvite(ctx context.Context, id int64) (Invite, error) {
	if a.invites == nil {
		return Invite{}, ErrInvitesNotConfigured
	}
	invite, err := a.invites.Revoke(ctx, id, a.clock.Now())
	if err != nil {
		return Invite{}, fmt.Errorf("revoke invite: %w", err)
	}
	invite.Status = InviteRevoked
	return invite, nil
}

func (s *Service) LookupInvite(ctx context.Context, token string) (Invite, error) {
	invite, _, err := s.pendingInvite(ctx, token)
	return invite, err
}

func (s *Service) pendingInvite(ctx context.Context, token string) (Invite, [32]byte, error) {
	if s.invites == nil {
		return Invite{}, [32]byte{}, ErrInvitesNotConfigured
	}
	hash, err := TokenHash(token)
	if err != nil {
		return Invite{}, [32]byte{}, ErrInviteInvalid
	}
	invite, err := s.invites.FindPending(ctx, hash, s.clock.Now())
	if errors.Is(err, ErrNotFound) {
		return Invite{}, [32]byte{}, ErrInviteInvalid
	}
	if err != nil {
		return Invite{}, [32]byte{}, fmt.Errorf("find invite: %w", err)
	}
	invite.Status = InvitePending
	return invite, hash, nil
}

// AcceptInvite creates a password account from a pending invite and signs it
// in. A new account has no second factor, so no challenge is issued.
func (s *Service) AcceptInvite(ctx context.Context, token, name, password string, client SessionClient) (User, string, error) {
	if !passwordAllowed(RoleMember, s.membersSSOOnly) {
		return User{}, "", ErrPasswordSignInDisabled
	}
	invite, hash, err := s.pendingInvite(ctx, token)
	if err != nil {
		return User{}, "", err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return User{}, "", ErrNameRequired
	}
	passwordHash, err := HashPassword(password, s.entropy)
	if err != nil {
		if errors.Is(err, ErrPasswordTooShort) || errors.Is(err, ErrPasswordInvalidUTF8) {
			return User{}, "", err
		}
		return User{}, "", fmt.Errorf("hash password: %w", err)
	}
	return s.acceptInvite(ctx, hash, invite, InviteAccount{Name: name, PasswordHash: passwordHash}, SessionLifetime, client)
}

// AcceptInviteWithIdentity creates an identity-provider account from a pending
// invite. The caller has applied the identity policy; the verified email claim
// must still be the address the invite was issued for, so a forwarded link
// cannot be redeemed by another account of the organization.
func (s *Service) AcceptInviteWithIdentity(ctx context.Context, token, provider string, claims IdentityClaims, client SessionClient) (User, string, error) {
	invite, hash, err := s.pendingInvite(ctx, token)
	if err != nil {
		return User{}, "", err
	}
	if NormalizeEmail(claims.Email) != invite.Email {
		return User{}, "", ErrInviteEmailMismatch
	}
	account := InviteAccount{Name: identityName(claims), Provider: provider, Subject: claims.Subject}
	return s.acceptInvite(ctx, hash, invite, account, SSOSessionLifetime, client)
}

func (s *Service) acceptInvite(ctx context.Context, hash [32]byte, invite Invite, account InviteAccount, lifetime time.Duration, client SessionClient) (User, string, error) {
	user, err := s.invites.Accept(ctx, hash, s.clock.Now(), account)
	if errors.Is(err, ErrNotFound) {
		return User{}, "", ErrInviteInvalid
	}
	if err != nil {
		return User{}, "", fmt.Errorf("accept invite %d: %w", invite.ID, err)
	}
	s.audit(fmt.Sprintf("invite %d accepted by user %d", invite.ID, user.ID))
	sessionToken, err := s.issueSession(ctx, user, lifetime, client)
	if err != nil {
		return User{}, "", err
	}
	return user, sessionToken, nil
}
