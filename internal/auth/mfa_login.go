package auth

import (
	"context"
	"errors"
	"fmt"
)

func (s *Service) mfaRequired(ctx context.Context, userID int64) (bool, error) {
	if s.factors == nil {
		return false, nil
	}
	state, err := s.factors.Find(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("find factor: %w", err)
	}
	return state.Enabled, nil
}

func (s *Service) issueMFAChallenge(ctx context.Context, userID int64) (string, error) {
	now := s.clock.Now()
	for range sessionCreationAttempts {
		token, hash, err := newOpaqueToken(s.entropy)
		if err != nil {
			return "", fmt.Errorf("generate challenge token: %w", err)
		}
		err = s.factors.CreateChallenge(ctx, NewMFAChallenge{TokenHash: hash, UserID: userID, ExpiresAt: now.Add(MFAChallengeLifetime)})
		if errors.Is(err, ErrConflict) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("create challenge: %w", err)
		}
		if err := s.factors.DeleteExpiredChallenges(ctx, now); err != nil {
			s.reportError(fmt.Errorf("delete expired two-factor challenges: %w", err))
		}
		return token, nil
	}
	return "", errors.New("create challenge: token conflicts exhausted")
}

func (s *Service) CompleteMFALogin(ctx context.Context, challengeToken, code string, client SessionClient) (User, string, error) {
	if s.factors == nil {
		return User{}, "", ErrMFAChallengeExpired
	}
	hash, err := TokenHash(challengeToken)
	if err != nil {
		return User{}, "", ErrMFAChallengeExpired
	}
	challenge, err := s.factors.FindChallenge(ctx, hash)
	if errors.Is(err, ErrNotFound) {
		return User{}, "", ErrMFAChallengeExpired
	}
	if err != nil {
		return User{}, "", fmt.Errorf("find challenge: %w", err)
	}
	now := s.clock.Now()
	if !now.Before(challenge.ExpiresAt) || challenge.FailedAttempts >= maxMFAChallengeFailures {
		return User{}, "", ErrMFAChallengeExpired
	}
	if s.mfaLimiter != nil {
		if allowed, retry := s.mfaLimiter.AllowMFA(challenge.UserID); !allowed {
			return User{}, "", &MFAThrottledError{RetryAfter: retry}
		}
	}
	user, err := s.users.FindByID(ctx, challenge.UserID)
	if err != nil {
		return User{}, "", fmt.Errorf("find user: %w", err)
	}
	if !user.IsActive() {
		return User{}, "", ErrMFAChallengeExpired
	}

	ok, err := verifySecondFactor(ctx, s.factors, now, user.ID, code, true)
	if err != nil {
		return User{}, "", err
	}
	if !ok {
		failures, err := s.factors.RecordChallengeFailure(ctx, hash)
		if errors.Is(err, ErrNotFound) {
			return User{}, "", ErrMFAChallengeExpired
		}
		if err != nil {
			return User{}, "", fmt.Errorf("record challenge failure: %w", err)
		}
		if failures >= maxMFAChallengeFailures {
			if _, err := s.factors.ConsumeChallenge(ctx, hash); err != nil {
				s.reportError(fmt.Errorf("delete exhausted two-factor challenge: %w", err))
			}
			return User{}, "", ErrMFAChallengeExpired
		}
		return User{}, "", ErrInvalidMFACode
	}

	consumed, err := s.factors.ConsumeChallenge(ctx, hash)
	if err != nil {
		return User{}, "", fmt.Errorf("consume challenge: %w", err)
	}
	if !consumed {
		return User{}, "", ErrMFAChallengeExpired
	}
	user.PasswordHash = ""
	token, err := s.issueSession(ctx, user, SessionLifetime, client)
	if err != nil {
		return User{}, "", err
	}
	return user, token, nil
}
