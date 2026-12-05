package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"
)

type fakeFactor struct {
	state     MFAState
	recovery  map[[32]byte]bool
	enabledAt time.Time
}

type fakeChallenge struct {
	MFAChallenge
}

// fakeMFA keeps the repository's conditional writes: Enable and ClaimStep only
// move forward, and a recovery code or a challenge is spent once.
type fakeMFA struct {
	factors    map[int64]*fakeFactor
	challenges map[[32]byte]*fakeChallenge
}

func newFakeMFA() *fakeMFA {
	return &fakeMFA{factors: map[int64]*fakeFactor{}, challenges: map[[32]byte]*fakeChallenge{}}
}

func (f *fakeMFA) Find(_ context.Context, userID int64) (MFAState, error) {
	factor, ok := f.factors[userID]
	if !ok {
		return MFAState{}, ErrNotFound
	}
	return factor.state, nil
}

func (f *fakeMFA) SavePending(_ context.Context, userID int64, secret []byte) error {
	if factor, ok := f.factors[userID]; ok && factor.state.Enabled {
		return ErrConflict
	}
	f.factors[userID] = &fakeFactor{state: MFAState{Secret: secret}}
	return nil
}

func (f *fakeMFA) Enable(_ context.Context, userID, step int64, hashes [][32]byte, now time.Time) error {
	factor, ok := f.factors[userID]
	if !ok || factor.state.Enabled || step <= factor.state.LastUsedStep {
		return ErrConflict
	}
	factor.state.Enabled, factor.state.LastUsedStep, factor.enabledAt = true, step, now
	factor.recovery = recoverySet(hashes)
	return nil
}

func (f *fakeMFA) ClaimStep(_ context.Context, userID, step int64) (bool, error) {
	factor, ok := f.factors[userID]
	if !ok || !factor.state.Enabled || step <= factor.state.LastUsedStep {
		return false, nil
	}
	factor.state.LastUsedStep = step
	return true, nil
}

func (f *fakeMFA) ConsumeRecoveryCode(_ context.Context, userID int64, hash [32]byte, _ time.Time) (bool, error) {
	factor, ok := f.factors[userID]
	if !ok || !factor.state.Enabled || !factor.recovery[hash] {
		return false, nil
	}
	factor.recovery[hash] = false
	return true, nil
}

func (f *fakeMFA) ReplaceRecoveryCodes(_ context.Context, userID int64, hashes [][32]byte) error {
	f.factors[userID].recovery = recoverySet(hashes)
	return nil
}

func (f *fakeMFA) CountUnusedRecoveryCodes(_ context.Context, userID int64) (int, error) {
	count := 0
	for _, unused := range f.factors[userID].recovery {
		if unused {
			count++
		}
	}
	return count, nil
}

func (f *fakeMFA) Delete(_ context.Context, userID int64) (bool, error) {
	_, existed := f.factors[userID]
	delete(f.factors, userID)
	for hash, challenge := range f.challenges {
		if challenge.UserID == userID {
			delete(f.challenges, hash)
		}
	}
	return existed, nil
}

func (f *fakeMFA) CreateChallenge(_ context.Context, challenge NewMFAChallenge) error {
	f.challenges[challenge.TokenHash] = &fakeChallenge{MFAChallenge{UserID: challenge.UserID, ExpiresAt: challenge.ExpiresAt}}
	return nil
}

func (f *fakeMFA) FindChallenge(_ context.Context, hash [32]byte) (MFAChallenge, error) {
	challenge, ok := f.challenges[hash]
	if !ok {
		return MFAChallenge{}, ErrNotFound
	}
	return challenge.MFAChallenge, nil
}

func (f *fakeMFA) RecordChallengeFailure(_ context.Context, hash [32]byte) (int, error) {
	challenge, ok := f.challenges[hash]
	if !ok {
		return 0, ErrNotFound
	}
	challenge.FailedAttempts++
	return challenge.FailedAttempts, nil
}

func (f *fakeMFA) ConsumeChallenge(_ context.Context, hash [32]byte) (bool, error) {
	_, ok := f.challenges[hash]
	delete(f.challenges, hash)
	return ok, nil
}

func (f *fakeMFA) DeleteExpiredChallenges(_ context.Context, now time.Time) error {
	for hash, challenge := range f.challenges {
		if !now.Before(challenge.ExpiresAt) {
			delete(f.challenges, hash)
		}
	}
	return nil
}

func recoverySet(hashes [][32]byte) map[[32]byte]bool {
	set := make(map[[32]byte]bool, len(hashes))
	for _, hash := range hashes {
		set[hash] = true
	}
	return set
}

const mfaTestPassword = "correct horse battery"

type mfaFixture struct {
	clock    *fakeClock
	users    *fakeUsers
	sessions *fakeSessions
	factors  *fakeMFA
	service  *Service
	mfa      *MFA
	audit    []string
}

func newMFAFixture(t *testing.T) *mfaFixture {
	t.Helper()
	hash, err := HashPassword(mfaTestPassword, rand.Reader)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	user := User{ID: 7, Email: "ann@example.com", Name: "Ann", PasswordHash: hash, Role: RoleMember}
	fixture := &mfaFixture{
		clock:    &fakeClock{now: serviceTestNow},
		users:    &fakeUsers{user: user, byID: map[int64]User{7: user}},
		sessions: &fakeSessions{},
		factors:  newFakeMFA(),
	}
	options := ServiceOptions{
		Clock:      fixture.clock,
		MFA:        fixture.factors,
		MFALimiter: NewLoginLimiter(fixture.clock),
		Audit:      func(event string) { fixture.audit = append(fixture.audit, event) },
	}
	fixture.service = NewService(fixture.users, fixture.sessions, options)
	fixture.mfa = NewMFA(fixture.users, fixture.sessions, fixture.factors, options)
	return fixture
}

func (f *mfaFixture) enroll(t *testing.T) ([]byte, []string) {
	t.Helper()
	if _, err := f.mfa.BeginEnrollment(t.Context(), 7, mfaTestPassword); err != nil {
		t.Fatalf("BeginEnrollment: %v", err)
	}
	secret := f.factors.factors[7].state.Secret
	codes, err := f.mfa.ConfirmEnrollment(t.Context(), 7, f.code(secret), [32]byte{})
	if err != nil {
		t.Fatalf("ConfirmEnrollment: %v", err)
	}
	f.advance()
	return secret, codes
}

func (f *mfaFixture) code(secret []byte) string {
	return totpCode(secret, totpStep(f.clock.now))
}

func (f *mfaFixture) advance() {
	f.clock.now = f.clock.now.Add(totpPeriod)
}

func (f *mfaFixture) challenge(t *testing.T) string {
	t.Helper()
	outcome, err := f.service.Login(t.Context(), "ann@example.com", mfaTestPassword, SessionClient{})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if outcome.ChallengeToken == "" || outcome.SessionToken != "" {
		t.Fatalf("Login outcome = %+v, want a challenge and no session", outcome)
	}
	return outcome.ChallengeToken
}

func TestLoginWithoutAnEnabledFactorIssuesASession(t *testing.T) {
	fixture := newMFAFixture(t)
	if _, err := fixture.mfa.BeginEnrollment(t.Context(), 7, mfaTestPassword); err != nil {
		t.Fatalf("BeginEnrollment: %v", err)
	}

	outcome, err := fixture.service.Login(t.Context(), "ann@example.com", mfaTestPassword, SessionClient{})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if outcome.SessionToken == "" || outcome.ChallengeToken != "" {
		t.Fatalf("outcome = %+v, want a session: a pending enrollment is not a factor", outcome)
	}
}

func TestLoginWithAnEnabledFactorIssuesAChallengeNotASession(t *testing.T) {
	fixture := newMFAFixture(t)
	fixture.enroll(t)

	fixture.challenge(t)

	if len(fixture.sessions.creates) != 0 {
		t.Fatalf("sessions created = %d, want 0 before the second factor", len(fixture.sessions.creates))
	}
}

func TestCompleteMFALoginWithAnAuthenticatorCodeIssuesASession(t *testing.T) {
	fixture := newMFAFixture(t)
	secret, _ := fixture.enroll(t)
	token := fixture.challenge(t)

	user, session, err := fixture.service.CompleteMFALogin(t.Context(), token, fixture.code(secret), SessionClient{UserAgent: "Firefox"})
	if err != nil {
		t.Fatalf("CompleteMFALogin: %v", err)
	}
	if user.ID != 7 || session == "" || user.PasswordHash != "" {
		t.Fatalf("CompleteMFALogin = %+v, %q", user, session)
	}
	if len(fixture.sessions.creates) != 1 || fixture.sessions.creates[0].ExpiresAt != fixture.clock.now.Add(SessionLifetime) {
		t.Fatalf("session creates = %+v", fixture.sessions.creates)
	}
	if _, _, err := fixture.service.CompleteMFALogin(t.Context(), token, fixture.code(secret), SessionClient{}); !errors.Is(err, ErrMFAChallengeExpired) {
		t.Fatalf("reusing the challenge: error = %v, want ErrMFAChallengeExpired", err)
	}
}

func TestCompleteMFALoginRejectsACodeReplayedWithinItsStep(t *testing.T) {
	fixture := newMFAFixture(t)
	secret, _ := fixture.enroll(t)
	code := fixture.code(secret)
	if _, _, err := fixture.service.CompleteMFALogin(t.Context(), fixture.challenge(t), code, SessionClient{}); err != nil {
		t.Fatalf("first use: %v", err)
	}

	_, _, err := fixture.service.CompleteMFALogin(t.Context(), fixture.challenge(t), code, SessionClient{})
	if !errors.Is(err, ErrInvalidMFACode) {
		t.Fatalf("replay: error = %v, want ErrInvalidMFACode", err)
	}

	fixture.advance()
	if _, _, err := fixture.service.CompleteMFALogin(t.Context(), fixture.challenge(t), fixture.code(secret), SessionClient{}); err != nil {
		t.Fatalf("next step's code: %v", err)
	}
}

func TestCompleteMFALoginSpendsARecoveryCodeOnce(t *testing.T) {
	fixture := newMFAFixture(t)
	_, codes := fixture.enroll(t)
	typed := " " + strings.ToUpper(codes[3]) + " "

	if _, _, err := fixture.service.CompleteMFALogin(t.Context(), fixture.challenge(t), typed, SessionClient{}); err != nil {
		t.Fatalf("first use: %v", err)
	}
	_, _, err := fixture.service.CompleteMFALogin(t.Context(), fixture.challenge(t), codes[3], SessionClient{})
	if !errors.Is(err, ErrInvalidMFACode) {
		t.Fatalf("second use: error = %v, want ErrInvalidMFACode", err)
	}
	if remaining, _ := fixture.factors.CountUnusedRecoveryCodes(t.Context(), 7); remaining != RecoveryCodeCount-1 {
		t.Fatalf("remaining codes = %d, want %d", remaining, RecoveryCodeCount-1)
	}
}

func TestCompleteMFALoginEndsTheChallengeAfterFiveWrongCodes(t *testing.T) {
	fixture := newMFAFixture(t)
	secret, _ := fixture.enroll(t)
	token := fixture.challenge(t)

	for attempt := 1; attempt <= maxMFAChallengeFailures; attempt++ {
		_, _, err := fixture.service.CompleteMFALogin(t.Context(), token, "000000", SessionClient{})
		want := ErrInvalidMFACode
		if attempt == maxMFAChallengeFailures {
			want = ErrMFAChallengeExpired
		}
		if !errors.Is(err, want) {
			t.Fatalf("attempt %d: error = %v, want %v", attempt, err, want)
		}
	}
	fixture.clock.now = fixture.clock.now.Add(time.Minute)
	if _, _, err := fixture.service.CompleteMFALogin(t.Context(), token, fixture.code(secret), SessionClient{}); !errors.Is(err, ErrMFAChallengeExpired) {
		t.Fatalf("right code after exhaustion: error = %v, want ErrMFAChallengeExpired", err)
	}
}

func TestCompleteMFALoginRefusesAnExpiredChallenge(t *testing.T) {
	fixture := newMFAFixture(t)
	secret, _ := fixture.enroll(t)
	token := fixture.challenge(t)

	fixture.clock.now = fixture.clock.now.Add(MFAChallengeLifetime)
	if _, _, err := fixture.service.CompleteMFALogin(t.Context(), token, fixture.code(secret), SessionClient{}); !errors.Is(err, ErrMFAChallengeExpired) {
		t.Fatalf("error = %v, want ErrMFAChallengeExpired", err)
	}
}

func TestCompleteMFALoginRefusesAnUnknownOrMalformedChallenge(t *testing.T) {
	fixture := newMFAFixture(t)
	secret, _ := fixture.enroll(t)
	for _, token := range []string{"", "not-a-token", strings.Repeat("A", 43)} {
		if _, _, err := fixture.service.CompleteMFALogin(t.Context(), token, fixture.code(secret), SessionClient{}); !errors.Is(err, ErrMFAChallengeExpired) {
			t.Fatalf("token %q: error = %v, want ErrMFAChallengeExpired", token, err)
		}
	}
}

func TestCompleteMFALoginIsThrottledPerAccountAcrossChallenges(t *testing.T) {
	fixture := newMFAFixture(t)
	fixture.enroll(t)

	var throttled *MFAThrottledError
	for attempt := 0; attempt < 10 && throttled == nil; attempt++ {
		_, _, err := fixture.service.CompleteMFALogin(t.Context(), fixture.challenge(t), "000000", SessionClient{})
		errors.As(err, &throttled)
	}
	if throttled == nil || throttled.RetryAfter <= 0 {
		t.Fatalf("throttled = %+v, want a retry delay once the account's budget is spent", throttled)
	}
}

func TestCompleteMFALoginRefusesADeactivatedAccount(t *testing.T) {
	fixture := newMFAFixture(t)
	secret, _ := fixture.enroll(t)
	token := fixture.challenge(t)
	deactivated := fixture.users.byID[7]
	deactivatedAt := fixture.clock.now
	deactivated.DeactivatedAt = &deactivatedAt
	fixture.users.byID[7] = deactivated

	if _, _, err := fixture.service.CompleteMFALogin(t.Context(), token, fixture.code(secret), SessionClient{}); !errors.Is(err, ErrMFAChallengeExpired) {
		t.Fatalf("error = %v, want ErrMFAChallengeExpired", err)
	}
	if len(fixture.sessions.creates) != 0 {
		t.Fatalf("sessions created = %d, want 0", len(fixture.sessions.creates))
	}
}

func TestBeginEnrollmentRefusals(t *testing.T) {
	t.Run("wrong password", func(t *testing.T) {
		fixture := newMFAFixture(t)
		if _, err := fixture.mfa.BeginEnrollment(t.Context(), 7, "wrong password!"); !errors.Is(err, ErrCurrentPasswordMismatch) {
			t.Fatalf("error = %v, want ErrCurrentPasswordMismatch", err)
		}
	})
	t.Run("account without a password", func(t *testing.T) {
		fixture := newMFAFixture(t)
		sso := fixture.users.byID[7]
		sso.PasswordHash = ""
		fixture.users.byID[7] = sso
		if _, err := fixture.mfa.BeginEnrollment(t.Context(), 7, mfaTestPassword); !errors.Is(err, ErrMFAUnavailable) {
			t.Fatalf("error = %v, want ErrMFAUnavailable", err)
		}
	})
	t.Run("already enabled", func(t *testing.T) {
		fixture := newMFAFixture(t)
		secret, _ := fixture.enroll(t)
		if _, err := fixture.mfa.BeginEnrollment(t.Context(), 7, mfaTestPassword); !errors.Is(err, ErrMFAAlreadyEnabled) {
			t.Fatalf("error = %v, want ErrMFAAlreadyEnabled", err)
		}
		if !bytes.Equal(fixture.factors.factors[7].state.Secret, secret) {
			t.Fatal("the enabled secret was replaced")
		}
	})
}

func TestBeginEnrollmentReturnsTheSecretAndItsURI(t *testing.T) {
	fixture := newMFAFixture(t)

	enrollment, err := fixture.mfa.BeginEnrollment(t.Context(), 7, mfaTestPassword)
	if err != nil {
		t.Fatalf("BeginEnrollment: %v", err)
	}
	stored := fixture.factors.factors[7].state
	if stored.Enabled || len(stored.Secret) != totpSecretBytes {
		t.Fatalf("stored state = %+v, want a pending 20-byte secret", stored)
	}
	if enrollment.Secret != totpSecretEncoding.EncodeToString(stored.Secret) || enrollment.URI != totpURI("ann@example.com", stored.Secret) {
		t.Fatalf("enrollment = %+v", enrollment)
	}
}

func TestConfirmEnrollmentNeedsACodeFromTheNewSecret(t *testing.T) {
	fixture := newMFAFixture(t)
	if _, err := fixture.mfa.BeginEnrollment(t.Context(), 7, mfaTestPassword); err != nil {
		t.Fatalf("BeginEnrollment: %v", err)
	}

	if _, err := fixture.mfa.ConfirmEnrollment(t.Context(), 7, "000000", [32]byte{}); !errors.Is(err, ErrInvalidMFACode) {
		t.Fatalf("wrong code: error = %v, want ErrInvalidMFACode", err)
	}
	if fixture.factors.factors[7].state.Enabled {
		t.Fatal("factor enabled by a wrong code")
	}

	if len(fixture.sessions.keptOnRevoke) != 0 {
		t.Fatal("a refused confirmation revoked sessions")
	}
	codes, err := fixture.mfa.ConfirmEnrollment(t.Context(), 7, fixture.code(fixture.factors.factors[7].state.Secret), [32]byte{9})
	if err != nil {
		t.Fatalf("ConfirmEnrollment: %v", err)
	}
	if !fixture.factors.factors[7].state.Enabled {
		t.Fatal("factor not enabled")
	}
	if len(fixture.sessions.keptOnRevoke) != 1 || fixture.sessions.keptOnRevoke[0] != [32]byte{9} {
		t.Fatalf("revocations kept %x, want only the confirming session spared", fixture.sessions.keptOnRevoke)
	}
	format := regexp.MustCompile(`^[a-z2-7]{5}-[a-z2-7]{5}$`)
	seen := map[string]bool{}
	for _, code := range codes {
		if !format.MatchString(code) || seen[code] {
			t.Fatalf("recovery codes = %v, want %d distinct xxxxx-xxxxx codes", codes, RecoveryCodeCount)
		}
		seen[code] = true
	}
	if len(codes) != RecoveryCodeCount {
		t.Fatalf("recovery codes = %d, want %d", len(codes), RecoveryCodeCount)
	}
}

func TestConfirmEnrollmentWithoutAPendingEnrollmentIsRefused(t *testing.T) {
	fixture := newMFAFixture(t)
	if _, err := fixture.mfa.ConfirmEnrollment(t.Context(), 7, "123456", [32]byte{}); !errors.Is(err, ErrMFANotPending) {
		t.Fatalf("error = %v, want ErrMFANotPending", err)
	}
}

func TestRegenerateRecoveryCodesTakesAnAuthenticatorCodeOnly(t *testing.T) {
	fixture := newMFAFixture(t)
	secret, old := fixture.enroll(t)

	if _, err := fixture.mfa.RegenerateRecoveryCodes(t.Context(), 7, old[0]); !errors.Is(err, ErrInvalidMFACode) {
		t.Fatalf("recovery code: error = %v, want ErrInvalidMFACode", err)
	}
	fresh, err := fixture.mfa.RegenerateRecoveryCodes(t.Context(), 7, fixture.code(secret))
	if err != nil {
		t.Fatalf("RegenerateRecoveryCodes: %v", err)
	}
	if len(fresh) != RecoveryCodeCount {
		t.Fatalf("codes = %d", len(fresh))
	}
	fixture.advance()
	if _, _, err := fixture.service.CompleteMFALogin(t.Context(), fixture.challenge(t), old[1], SessionClient{}); !errors.Is(err, ErrInvalidMFACode) {
		t.Fatalf("old code after regeneration: error = %v, want ErrInvalidMFACode", err)
	}
	if _, _, err := fixture.service.CompleteMFALogin(t.Context(), fixture.challenge(t), fresh[0], SessionClient{}); err != nil {
		t.Fatalf("new code: %v", err)
	}
}

func TestDisableNeedsThePasswordAndACode(t *testing.T) {
	fixture := newMFAFixture(t)
	secret, codes := fixture.enroll(t)

	if err := fixture.mfa.Disable(t.Context(), 7, "wrong password!", fixture.code(secret)); !errors.Is(err, ErrCurrentPasswordMismatch) {
		t.Fatalf("wrong password: error = %v", err)
	}
	if err := fixture.mfa.Disable(t.Context(), 7, mfaTestPassword, "000000"); !errors.Is(err, ErrInvalidMFACode) {
		t.Fatalf("wrong code: error = %v", err)
	}
	if _, ok := fixture.factors.factors[7]; !ok {
		t.Fatal("factor removed by a refused disable")
	}
	if err := fixture.mfa.Disable(t.Context(), 7, mfaTestPassword, codes[0]); err != nil {
		t.Fatalf("Disable with a recovery code: %v", err)
	}
	if _, ok := fixture.factors.factors[7]; ok {
		t.Fatal("factor kept after disable")
	}
	if err := fixture.mfa.Disable(t.Context(), 7, mfaTestPassword, codes[1]); !errors.Is(err, ErrMFANotEnabled) {
		t.Fatalf("second disable: error = %v, want ErrMFANotEnabled", err)
	}
}

func TestResetRemovesAnotherUsersFactorAndAuditsIt(t *testing.T) {
	fixture := newMFAFixture(t)
	fixture.enroll(t)
	token := fixture.challenge(t)

	if err := fixture.mfa.Reset(t.Context(), 7, 7); !errors.Is(err, ErrSelfMFAReset) {
		t.Fatalf("self reset: error = %v, want ErrSelfMFAReset", err)
	}
	if err := fixture.mfa.Reset(t.Context(), 1, 7); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	if len(fixture.audit) != 1 || fixture.audit[0] != "two-factor authentication reset for ann@example.com (id 7) by user id 1" {
		t.Fatalf("audit = %q", fixture.audit)
	}
	if _, err := fixture.factors.FindChallenge(t.Context(), mustTokenHash(t, token)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("pending challenge survived the reset: %v", err)
	}
	outcome, err := fixture.service.Login(t.Context(), "ann@example.com", mfaTestPassword, SessionClient{})
	if err != nil || outcome.SessionToken == "" {
		t.Fatalf("Login after reset = %+v, %v; want a session", outcome, err)
	}
	if err := fixture.mfa.Reset(t.Context(), 1, 7); !errors.Is(err, ErrMFANotEnabled) {
		t.Fatalf("second reset: error = %v, want ErrMFANotEnabled", err)
	}
}

func TestStatusReportsAvailabilityAndRemainingCodes(t *testing.T) {
	fixture := newMFAFixture(t)
	status, err := fixture.mfa.Status(t.Context(), 7)
	if err != nil || status != (MFAStatus{Available: true}) {
		t.Fatalf("before enrollment: %+v, %v", status, err)
	}
	fixture.enroll(t)
	status, err = fixture.mfa.Status(t.Context(), 7)
	if err != nil || status != (MFAStatus{Available: true, Enabled: true, RecoveryCodesRemaining: RecoveryCodeCount}) {
		t.Fatalf("after enrollment: %+v, %v", status, err)
	}
}

func mustTokenHash(t *testing.T, token string) [32]byte {
	t.Helper()
	hash, err := TokenHash(token)
	if err != nil {
		t.Fatalf("TokenHash: %v", err)
	}
	return hash
}
