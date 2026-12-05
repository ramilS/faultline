package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/auth"
)

func newLoginMFAHandler(service *authServiceStub, limiterless bool) *AuthHandler {
	limiter := newTestLimiter()
	if limiterless {
		limiter = nil
	}
	return NewAuthHandler(service, limiter, &scopeResolverStub{scope: access.Unrestricted()}, Options{CookieSecure: true})
}

func secondFactorRequest(code, challenge string) *http.Request {
	request := requestWithOrigin(http.MethodPost, "/api/v1/auth/login/mfa", `{"code":"`+code+`"}`)
	request.Header.Set("Content-Type", "application/json")
	if challenge != "" {
		request.AddCookie(&http.Cookie{Name: MFAChallengeCookieName, Value: challenge})
	}
	return request
}

func responseCookie(t *testing.T, recorder *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

func TestLoginAsksForTheSecondFactorWithoutASession(t *testing.T) {
	service := &authServiceStub{loginUser: auth.User{ID: 1}, loginChallenge: "challenge-token"}
	recorder := httptest.NewRecorder()

	newLoginMFAHandler(service, false).Login(recorder, validLoginRequest())

	if recorder.Code != http.StatusOK || strings.TrimSpace(recorder.Body.String()) != `{"mfa_required":true}` {
		t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
	}
	if session := responseCookie(t, recorder, SessionCookieName); session != nil {
		t.Fatalf("session cookie set before the second factor: %+v", session)
	}
	challenge := responseCookie(t, recorder, MFAChallengeCookieName)
	if challenge == nil || challenge.Value != "challenge-token" || challenge.Path != "/api/v1/auth/login" ||
		!challenge.HttpOnly || !challenge.Secure || challenge.SameSite != http.SameSiteStrictMode ||
		challenge.MaxAge != int(auth.MFAChallengeLifetime/time.Second) {
		t.Fatalf("challenge cookie = %+v", challenge)
	}
}

func TestLoginMFAIssuesTheSessionAndClearsTheChallenge(t *testing.T) {
	service := &authServiceStub{mfaUser: auth.User{ID: 1, Email: "a@example.com", Name: "A", Role: auth.RoleMember}, mfaToken: "session-token"}
	recorder := httptest.NewRecorder()

	newLoginMFAHandler(service, false).LoginMFA(recorder, secondFactorRequest("123456", "challenge-token"))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	var body map[string]map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil || body["user"]["email"] != "a@example.com" {
		t.Fatalf("body = %s", recorder.Body.String())
	}
	if session := responseCookie(t, recorder, SessionCookieName); session == nil || session.Value != "session-token" {
		t.Fatalf("session cookie = %+v", session)
	}
	if challenge := responseCookie(t, recorder, MFAChallengeCookieName); challenge == nil || challenge.MaxAge >= 0 {
		t.Fatalf("challenge cookie = %+v, want it cleared", challenge)
	}
	if service.mfaChallenges[0] != "challenge-token" || service.mfaCodes[0] != "123456" {
		t.Fatalf("service got challenge %q, code %q", service.mfaChallenges, service.mfaCodes)
	}
}

func TestLoginMFAMapsOutcomes(t *testing.T) {
	for _, test := range []struct {
		name          string
		challenge     string
		err           error
		status        int
		message       string
		clearsCookie  bool
		reachesServer bool
	}{
		{"no challenge cookie", "", nil, http.StatusGone, "sign-in expired", false, false},
		{"wrong code", "c", auth.ErrInvalidMFACode, http.StatusUnauthorized, "invalid code", false, true},
		{"expired challenge", "c", auth.ErrMFAChallengeExpired, http.StatusGone, "sign-in expired", true, true},
		{"throttled", "c", &auth.MFAThrottledError{RetryAfter: 11 * time.Second}, http.StatusTooManyRequests, "too many attempts", false, true},
		{"internal", "c", errors.New("database secret"), http.StatusInternalServerError, "internal server error", false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			service := &authServiceStub{mfaErr: test.err}
			recorder := httptest.NewRecorder()

			newLoginMFAHandler(service, false).LoginMFA(recorder, secondFactorRequest("123456", test.challenge))

			assertJSONError(t, recorder, test.status, test.message)
			if (len(service.mfaCodes) == 1) != test.reachesServer {
				t.Fatalf("service calls = %d", len(service.mfaCodes))
			}
			cleared := responseCookie(t, recorder, MFAChallengeCookieName)
			if (cleared != nil && cleared.MaxAge < 0) != test.clearsCookie {
				t.Fatalf("challenge cookie = %+v, want cleared %v", cleared, test.clearsCookie)
			}
			if session := responseCookie(t, recorder, SessionCookieName); session != nil {
				t.Fatalf("session cookie set on failure: %+v", session)
			}
			if test.status == http.StatusTooManyRequests && recorder.Header().Get("Retry-After") != "11" {
				t.Fatalf("Retry-After = %q, want 11", recorder.Header().Get("Retry-After"))
			}
		})
	}
}

func TestLoginMFARefusesCrossOriginAndMalformedRequests(t *testing.T) {
	crossOrigin := secondFactorRequest("123456", "c")
	crossOrigin.Header.Set("Origin", "https://evil.example")
	empty := secondFactorRequest("", "c")
	for name, request := range map[string]*http.Request{"cross origin": crossOrigin, "empty code": empty} {
		t.Run(name, func(t *testing.T) {
			service := &authServiceStub{}
			recorder := httptest.NewRecorder()
			newLoginMFAHandler(service, true).LoginMFA(recorder, request)
			if recorder.Code != http.StatusForbidden && recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d", recorder.Code)
			}
			if len(service.mfaCodes) != 0 {
				t.Fatal("service reached")
			}
		})
	}
}

type mfaServiceStub struct {
	err        error
	status     auth.MFAStatus
	enrollment auth.MFAEnrollment
	codes      []string
	keep       [32]byte
	resets     [][2]int64
}

func (s *mfaServiceStub) Status(context.Context, int64) (auth.MFAStatus, error) {
	return s.status, s.err
}
func (s *mfaServiceStub) BeginEnrollment(context.Context, int64, string) (auth.MFAEnrollment, error) {
	return s.enrollment, s.err
}
func (s *mfaServiceStub) ConfirmEnrollment(_ context.Context, _ int64, _ string, keep [32]byte) ([]string, error) {
	s.keep = keep
	return s.codes, s.err
}
func (s *mfaServiceStub) RegenerateRecoveryCodes(context.Context, int64, string) ([]string, error) {
	return s.codes, s.err
}
func (s *mfaServiceStub) Disable(context.Context, int64, string, string) error { return s.err }
func (s *mfaServiceStub) Reset(_ context.Context, actorID, userID int64) error {
	s.resets = append(s.resets, [2]int64{actorID, userID})
	return s.err
}

func mfaRequest(method, target, body string) *http.Request {
	request := requestWithOrigin(method, target, body)
	request.Header.Set("Content-Type", "application/json")
	ctx := ContextWithUser(request.Context(), auth.User{ID: 3, Role: auth.RoleOwner})
	return request.WithContext(ContextWithSession(ctx, auth.Session{ID: 9, TokenHash: [32]byte{1, 2, 3}}))
}

func TestMFAHandlerWireShapes(t *testing.T) {
	service := &mfaServiceStub{
		status:     auth.MFAStatus{Available: true, Enabled: true, RecoveryCodesRemaining: 4},
		enrollment: auth.MFAEnrollment{Secret: "SECRET", URI: "otpauth://totp/x"},
		codes:      []string{"aaaaa-bbbbb"},
	}
	handler := NewMFAHandler(service, newTestLimiter(), Options{})
	for _, test := range []struct {
		name   string
		serve  http.HandlerFunc
		body   string
		status int
		want   string
	}{
		{"status", handler.Status, "", http.StatusOK, `{"available":true,"enabled":true,"recovery_codes_remaining":4}`},
		{"setup", handler.BeginEnrollment, `{"password":"p"}`, http.StatusOK, `{"secret":"SECRET","otpauth_uri":"otpauth://totp/x"}`},
		{"enable", handler.ConfirmEnrollment, `{"code":"123456"}`, http.StatusOK, `{"recovery_codes":["aaaaa-bbbbb"]}`},
		{"regenerate", handler.RegenerateRecoveryCodes, `{"code":"123456"}`, http.StatusOK, `{"recovery_codes":["aaaaa-bbbbb"]}`},
		{"disable", handler.Disable, `{"password":"p","code":"123456"}`, http.StatusNoContent, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			test.serve(recorder, mfaRequest(http.MethodPost, "/api/v1/auth/mfa", test.body))
			if recorder.Code != test.status || strings.TrimSpace(recorder.Body.String()) != test.want {
				t.Fatalf("response = %d %s, want %d %s", recorder.Code, recorder.Body.String(), test.status, test.want)
			}
			if got := recorder.Header().Get("Cache-Control"); got != "private, no-store" {
				t.Fatalf("Cache-Control = %q", got)
			}
		})
	}
	if service.keep != [32]byte{1, 2, 3} {
		t.Fatalf("ConfirmEnrollment kept session %x, want the request's", service.keep)
	}
}

func TestMFAHandlerMapsErrors(t *testing.T) {
	for _, test := range []struct {
		err     error
		status  int
		message string
	}{
		{auth.ErrCurrentPasswordMismatch, http.StatusForbidden, "current password is incorrect"},
		{auth.ErrInvalidMFACode, http.StatusForbidden, "invalid code"},
		{auth.ErrMFAAlreadyEnabled, http.StatusConflict, "two-factor authentication is already enabled"},
		{auth.ErrMFANotEnabled, http.StatusConflict, "two-factor authentication is not enabled"},
		{auth.ErrMFANotPending, http.StatusConflict, "no two-factor setup in progress"},
		{auth.ErrMFAUnavailable, http.StatusBadRequest, "two-factor authentication needs a password; this account signs in with SSO"},
		{auth.ErrSelfMFAReset, http.StatusBadRequest, "use POST /api/v1/auth/mfa/disable to turn off your own two-factor authentication"},
		{auth.ErrNotFound, http.StatusNotFound, "user not found"},
		{auth.ErrAuthenticationBusy, http.StatusTooManyRequests, "authentication temporarily unavailable"},
		{errors.New("database secret"), http.StatusInternalServerError, "internal server error"},
	} {
		t.Run(test.message, func(t *testing.T) {
			var reported error
			handler := NewMFAHandler(&mfaServiceStub{err: test.err}, newTestLimiter(), Options{ReportError: func(err error) { reported = err }})
			recorder := httptest.NewRecorder()

			handler.Disable(recorder, mfaRequest(http.MethodPost, "/api/v1/auth/mfa/disable", `{"password":"p","code":"1"}`))

			assertJSONError(t, recorder, test.status, test.message)
			if (reported != nil) != (test.status == http.StatusInternalServerError) {
				t.Fatalf("reported = %v", reported)
			}
		})
	}
}

func TestMFAHandlerThrottlesCodeAttemptsPerUser(t *testing.T) {
	handler := NewMFAHandler(&mfaServiceStub{err: auth.ErrInvalidMFACode}, newTestLimiter(), Options{})
	for range 5 {
		handler.RegenerateRecoveryCodes(httptest.NewRecorder(), mfaRequest(http.MethodPost, "/", `{"code":"000000"}`))
	}
	recorder := httptest.NewRecorder()

	handler.RegenerateRecoveryCodes(recorder, mfaRequest(http.MethodPost, "/", `{"code":"000000"}`))

	assertJSONError(t, recorder, http.StatusTooManyRequests, "too many attempts")
	if got := recorder.Header().Get("Retry-After"); got == "" || got == "0" {
		t.Fatalf("Retry-After = %q", got)
	}
}

func TestMFAResetActsOnThePathUserAsTheSignedInOwner(t *testing.T) {
	service := &mfaServiceStub{}
	handler := NewMFAHandler(service, newTestLimiter(), Options{})
	request := mfaRequest(http.MethodDelete, "/api/v1/users/12/mfa", "")
	request.SetPathValue("id", "12")
	recorder := httptest.NewRecorder()

	handler.Reset(recorder, request)

	if recorder.Code != http.StatusNoContent || len(service.resets) != 1 || service.resets[0] != [2]int64{3, 12} {
		t.Fatalf("status = %d, resets = %v", recorder.Code, service.resets)
	}
}
