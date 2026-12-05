package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	RecoveryCodeCount          = 10
	recoveryCodeLength         = 10
	recoveryCodeAlphabet       = "abcdefghijklmnopqrstuvwxyz234567"
	MFAChallengeLifetime       = 5 * time.Minute
	maxMFAChallengeFailures    = 5
	recoveryCodeGroupSeparator = "-"
)

var (
	ErrInvalidMFACode      = errors.New("invalid two-factor code")
	ErrMFAChallengeExpired = errors.New("two-factor sign-in expired")
	ErrMFAAlreadyEnabled   = errors.New("two-factor authentication is already enabled")
	ErrMFANotEnabled       = errors.New("two-factor authentication is not enabled")
	ErrMFANotPending       = errors.New("no two-factor enrollment in progress")
	ErrMFAUnavailable      = errors.New("two-factor authentication needs a password account")
	ErrSelfMFAReset        = errors.New("cannot reset own two-factor authentication")
)

type MFAThrottledError struct {
	RetryAfter time.Duration
}

func (e *MFAThrottledError) Error() string {
	return fmt.Sprintf("too many two-factor attempts, retry after %s", e.RetryAfter)
}

type MFAState struct {
	Secret       []byte
	Enabled      bool
	LastUsedStep int64
}

type NewMFAChallenge struct {
	TokenHash [32]byte
	UserID    int64
	ExpiresAt time.Time
}

type MFAChallenge struct {
	UserID         int64
	FailedAttempts int
	ExpiresAt      time.Time
}

type MFARepository interface {
	// Find returns ErrNotFound when the user has neither an enabled factor
	// nor an enrollment in progress.
	Find(ctx context.Context, userID int64) (MFAState, error)
	// SavePending starts or restarts an enrollment with secret. It returns
	// ErrConflict when the factor is already enabled.
	SavePending(ctx context.Context, userID int64, secret []byte) error
	// Enable turns a pending enrollment on, records step as used and stores
	// the recovery code hashes, in one transaction. It returns ErrConflict
	// when no enrollment is pending or step is not newer than the last used.
	Enable(ctx context.Context, userID, step int64, recoveryCodeHashes [][32]byte, now time.Time) error
	// ClaimStep records step as used for an enabled factor, reporting false
	// when step is not newer than the last used one: the replay guard.
	ClaimStep(ctx context.Context, userID, step int64) (bool, error)
	ConsumeRecoveryCode(ctx context.Context, userID int64, hash [32]byte, now time.Time) (bool, error)
	ReplaceRecoveryCodes(ctx context.Context, userID int64, hashes [][32]byte) error
	CountUnusedRecoveryCodes(ctx context.Context, userID int64) (int, error)
	// Delete removes the factor, its recovery codes and the user's pending
	// sign-in challenges, reporting whether a factor existed.
	Delete(ctx context.Context, userID int64) (bool, error)
	CreateChallenge(ctx context.Context, challenge NewMFAChallenge) error
	FindChallenge(ctx context.Context, tokenHash [32]byte) (MFAChallenge, error)
	// RecordChallengeFailure returns the failure count after the increment.
	RecordChallengeFailure(ctx context.Context, tokenHash [32]byte) (int, error)
	// ConsumeChallenge deletes the challenge, reporting whether it existed.
	ConsumeChallenge(ctx context.Context, tokenHash [32]byte) (bool, error)
	DeleteExpiredChallenges(ctx context.Context, now time.Time) error
}

type MFAStatus struct {
	Available              bool
	Enabled                bool
	RecoveryCodesRemaining int
}

type MFAEnrollment struct {
	Secret string
	URI    string
}

type MFA struct {
	users            UserRepository
	sessions         SessionRepository
	factors          MFARepository
	clock            Clock
	entropy          io.Reader
	audit            func(string)
	membersSSOOnly   bool
	verifyPassword   func(string, string) (bool, error)
	verificationGate *passwordVerificationGate
}

func NewMFA(users UserRepository, sessions SessionRepository, factors MFARepository, options ServiceOptions) *MFA {
	clock := options.Clock
	if clock == nil {
		clock = systemClock{}
	}
	entropy := options.Entropy
	if entropy == nil {
		entropy = rand.Reader
	}
	audit := options.Audit
	if audit == nil {
		audit = func(string) {}
	}
	return &MFA{
		users:            users,
		sessions:         sessions,
		factors:          factors,
		clock:            clock,
		entropy:          entropy,
		audit:            audit,
		membersSSOOnly:   options.MembersUseSSOOnly,
		verifyPassword:   VerifyPassword,
		verificationGate: resolveVerificationGate(options),
	}
}

func (m *MFA) passwordUsable(user User) bool {
	return user.PasswordHash != "" && passwordAllowed(user.Role, m.membersSSOOnly)
}

func (m *MFA) Status(ctx context.Context, userID int64) (MFAStatus, error) {
	user, err := m.users.FindByID(ctx, userID)
	if err != nil {
		return MFAStatus{}, fmt.Errorf("find user: %w", err)
	}
	status := MFAStatus{Available: m.passwordUsable(user)}
	state, err := m.factors.Find(ctx, userID)
	if errors.Is(err, ErrNotFound) || (err == nil && !state.Enabled) {
		return status, nil
	}
	if err != nil {
		return MFAStatus{}, fmt.Errorf("find factor: %w", err)
	}
	remaining, err := m.factors.CountUnusedRecoveryCodes(ctx, userID)
	if err != nil {
		return MFAStatus{}, fmt.Errorf("count recovery codes: %w", err)
	}
	status.Enabled = true
	status.RecoveryCodesRemaining = remaining
	return status, nil
}

func (m *MFA) BeginEnrollment(ctx context.Context, userID int64, password string) (MFAEnrollment, error) {
	user, err := m.verifiedPasswordUser(ctx, userID, password)
	if err != nil {
		return MFAEnrollment{}, err
	}
	secret := make([]byte, totpSecretBytes)
	if _, err := io.ReadFull(m.entropy, secret); err != nil {
		return MFAEnrollment{}, fmt.Errorf("generate secret: %w", err)
	}
	if err := m.factors.SavePending(ctx, userID, secret); err != nil {
		if errors.Is(err, ErrConflict) {
			return MFAEnrollment{}, ErrMFAAlreadyEnabled
		}
		return MFAEnrollment{}, fmt.Errorf("save pending factor: %w", err)
	}
	return MFAEnrollment{Secret: totpSecretEncoding.EncodeToString(secret), URI: totpURI(user.Email, secret)}, nil
}

func (m *MFA) ConfirmEnrollment(ctx context.Context, userID int64, code string, keepSession [32]byte) ([]string, error) {
	state, err := m.factors.Find(ctx, userID)
	if errors.Is(err, ErrNotFound) || (err == nil && state.Enabled) {
		return nil, ErrMFANotPending
	}
	if err != nil {
		return nil, fmt.Errorf("find factor: %w", err)
	}
	step, ok := matchTOTP(state.Secret, normalizeTOTPInput(code), m.clock.Now())
	if !ok {
		return nil, ErrInvalidMFACode
	}
	codes, hashes, err := newRecoveryCodes(m.entropy)
	if err != nil {
		return nil, err
	}
	if err := m.factors.Enable(ctx, userID, step, hashes, m.clock.Now()); err != nil {
		if errors.Is(err, ErrConflict) {
			return nil, ErrInvalidMFACode
		}
		return nil, fmt.Errorf("enable factor: %w", err)
	}
	if err := m.sessions.DeleteByUserIDExcept(ctx, userID, keepSession); err != nil {
		return nil, fmt.Errorf("revoke other sessions: %w", err)
	}
	return codes, nil
}

func (m *MFA) RegenerateRecoveryCodes(ctx context.Context, userID int64, code string) ([]string, error) {
	if err := m.requireEnabled(ctx, userID); err != nil {
		return nil, err
	}
	ok, err := verifySecondFactor(ctx, m.factors, m.clock.Now(), userID, code, false)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrInvalidMFACode
	}
	codes, hashes, err := newRecoveryCodes(m.entropy)
	if err != nil {
		return nil, err
	}
	if err := m.factors.ReplaceRecoveryCodes(ctx, userID, hashes); err != nil {
		return nil, fmt.Errorf("replace recovery codes: %w", err)
	}
	return codes, nil
}

func (m *MFA) Disable(ctx context.Context, userID int64, password, code string) error {
	if _, err := m.verifiedPasswordUser(ctx, userID, password); err != nil {
		return err
	}
	if err := m.requireEnabled(ctx, userID); err != nil {
		return err
	}
	ok, err := verifySecondFactor(ctx, m.factors, m.clock.Now(), userID, code, true)
	if err != nil {
		return err
	}
	if !ok {
		return ErrInvalidMFACode
	}
	if _, err := m.factors.Delete(ctx, userID); err != nil {
		return fmt.Errorf("delete factor: %w", err)
	}
	return nil
}

// Reset takes actorID 0 from command.cliActorID: the host CLI has no account.
func (m *MFA) Reset(ctx context.Context, actorID, userID int64) error {
	if actorID == userID {
		return ErrSelfMFAReset
	}
	user, err := m.users.FindByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("find user: %w", err)
	}
	existed, err := m.factors.Delete(ctx, userID)
	if err != nil {
		return fmt.Errorf("delete factor: %w", err)
	}
	if !existed {
		return ErrMFANotEnabled
	}
	actor := "host CLI"
	if actorID != 0 {
		actor = fmt.Sprintf("user id %d", actorID)
	}
	m.audit(fmt.Sprintf("two-factor authentication reset for %s (id %d) by %s", user.Email, user.ID, actor))
	return nil
}

func (m *MFA) requireEnabled(ctx context.Context, userID int64) error {
	state, err := m.factors.Find(ctx, userID)
	if errors.Is(err, ErrNotFound) || (err == nil && !state.Enabled) {
		return ErrMFANotEnabled
	}
	if err != nil {
		return fmt.Errorf("find factor: %w", err)
	}
	return nil
}

func (m *MFA) verifiedPasswordUser(ctx context.Context, userID int64, password string) (User, error) {
	user, err := m.users.FindByID(ctx, userID)
	if err != nil {
		return User{}, fmt.Errorf("find user: %w", err)
	}
	if !m.passwordUsable(user) {
		return User{}, ErrMFAUnavailable
	}
	matches, err := m.verificationGate.verify(m.verifyPassword, user.PasswordHash, password)
	if errors.Is(err, ErrAuthenticationBusy) {
		return User{}, ErrAuthenticationBusy
	}
	if err != nil || !matches {
		return User{}, ErrCurrentPasswordMismatch
	}
	return user, nil
}

func verifySecondFactor(ctx context.Context, factors MFARepository, now time.Time, userID int64, code string, allowRecovery bool) (bool, error) {
	totp := normalizeTOTPInput(code)
	if isTOTPCode(totp) {
		state, err := factors.Find(ctx, userID)
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("find factor: %w", err)
		}
		if !state.Enabled {
			return false, nil
		}
		step, ok := matchTOTP(state.Secret, totp, now)
		if !ok {
			return false, nil
		}
		claimed, err := factors.ClaimStep(ctx, userID, step)
		if err != nil {
			return false, fmt.Errorf("claim step: %w", err)
		}
		return claimed, nil
	}
	if !allowRecovery {
		return false, nil
	}
	normalized, ok := normalizeRecoveryCode(code)
	if !ok {
		return false, nil
	}
	consumed, err := factors.ConsumeRecoveryCode(ctx, userID, sha256.Sum256([]byte(normalized)), now)
	if err != nil {
		return false, fmt.Errorf("consume recovery code: %w", err)
	}
	return consumed, nil
}

func normalizeTOTPInput(code string) string {
	return strings.ReplaceAll(strings.TrimSpace(code), " ", "")
}

func normalizeRecoveryCode(code string) (string, bool) {
	replacer := strings.NewReplacer(recoveryCodeGroupSeparator, "", " ", "")
	normalized := strings.ToLower(replacer.Replace(strings.TrimSpace(code)))
	if len(normalized) != recoveryCodeLength {
		return "", false
	}
	for _, character := range normalized {
		if !strings.ContainsRune(recoveryCodeAlphabet, character) {
			return "", false
		}
	}
	return normalized, true
}

func newRecoveryCodes(entropy io.Reader) ([]string, [][32]byte, error) {
	codes := make([]string, 0, RecoveryCodeCount)
	hashes := make([][32]byte, 0, RecoveryCodeCount)
	raw := make([]byte, recoveryCodeLength)
	for range RecoveryCodeCount {
		if _, err := io.ReadFull(entropy, raw); err != nil {
			return nil, nil, fmt.Errorf("generate recovery code: %w", err)
		}
		characters := make([]byte, recoveryCodeLength)
		for index, value := range raw {
			characters[index] = recoveryCodeAlphabet[value%byte(len(recoveryCodeAlphabet))]
		}
		half := recoveryCodeLength / 2
		codes = append(codes, string(characters[:half])+recoveryCodeGroupSeparator+string(characters[half:]))
		hashes = append(hashes, sha256.Sum256(characters))
	}
	return codes, hashes, nil
}
