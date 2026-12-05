package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/ramilS/faultline/internal/auth"
)

const mfaBodyLimit = 16 << 10

type MFAService interface {
	Status(ctx context.Context, userID int64) (auth.MFAStatus, error)
	BeginEnrollment(ctx context.Context, userID int64, password string) (auth.MFAEnrollment, error)
	ConfirmEnrollment(ctx context.Context, userID int64, code string, keepSession [32]byte) ([]string, error)
	RegenerateRecoveryCodes(ctx context.Context, userID int64, code string) ([]string, error)
	Disable(ctx context.Context, userID int64, password, code string) error
	Reset(ctx context.Context, actorID, userID int64) error
}

type MFAHandler struct {
	service     MFAService
	limiter     *auth.LoginLimiter
	reportError func(error)
}

func NewMFAHandler(service MFAService, limiter *auth.LoginLimiter, options Options) *MFAHandler {
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &MFAHandler{service: service, limiter: limiter, reportError: reportError}
}

type mfaStatusResponse struct {
	Available              bool `json:"available"`
	Enabled                bool `json:"enabled"`
	RecoveryCodesRemaining int  `json:"recovery_codes_remaining"`
}

type mfaPasswordRequest struct {
	Password string `json:"password"`
}

type mfaCodeRequest struct {
	Code string `json:"code"`
}

type mfaDisableRequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

type mfaEnrollmentResponse struct {
	Secret     string `json:"secret"`
	OTPAuthURI string `json:"otpauth_uri"`
}

type recoveryCodesResponse struct {
	RecoveryCodes []string `json:"recovery_codes"`
}

func (h *MFAHandler) Status(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	actor, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	status, err := h.service.Status(r.Context(), actor.ID)
	if !h.applyMFAError(w, "two-factor status", err) {
		return
	}
	writeJSON(w, http.StatusOK, mfaStatusResponse{
		Available:              status.Available,
		Enabled:                status.Enabled,
		RecoveryCodesRemaining: status.RecoveryCodesRemaining,
	})
}

func (h *MFAHandler) BeginEnrollment(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	actor, ok := h.throttledActor(w, r)
	if !ok {
		return
	}
	var input mfaPasswordRequest
	if !decodeMFABody(w, r, &input) {
		return
	}
	enrollment, err := h.service.BeginEnrollment(r.Context(), actor.ID, input.Password)
	if !h.applyMFAError(w, "begin two-factor enrollment", err) {
		return
	}
	writeJSON(w, http.StatusOK, mfaEnrollmentResponse{Secret: enrollment.Secret, OTPAuthURI: enrollment.URI})
}

func (h *MFAHandler) ConfirmEnrollment(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	actor, ok := h.throttledActor(w, r)
	if !ok {
		return
	}
	session, ok := SessionFromContext(r.Context())
	if !ok {
		h.reportError(errors.New("confirm two-factor enrollment: request carries no session"))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	var input mfaCodeRequest
	if !decodeMFABody(w, r, &input) {
		return
	}
	codes, err := h.service.ConfirmEnrollment(r.Context(), actor.ID, input.Code, session.TokenHash)
	if !h.applyMFAError(w, "confirm two-factor enrollment", err) {
		return
	}
	writeJSON(w, http.StatusOK, recoveryCodesResponse{RecoveryCodes: codes})
}

func (h *MFAHandler) RegenerateRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	actor, ok := h.throttledActor(w, r)
	if !ok {
		return
	}
	var input mfaCodeRequest
	if !decodeMFABody(w, r, &input) {
		return
	}
	codes, err := h.service.RegenerateRecoveryCodes(r.Context(), actor.ID, input.Code)
	if !h.applyMFAError(w, "regenerate recovery codes", err) {
		return
	}
	writeJSON(w, http.StatusOK, recoveryCodesResponse{RecoveryCodes: codes})
}

func (h *MFAHandler) Disable(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	actor, ok := h.throttledActor(w, r)
	if !ok {
		return
	}
	var input mfaDisableRequest
	if !decodeMFABody(w, r, &input) {
		return
	}
	err := h.service.Disable(r.Context(), actor.ID, input.Password, input.Code)
	if !h.applyMFAError(w, "disable two-factor", err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *MFAHandler) Reset(w http.ResponseWriter, r *http.Request) {
	id, ok := userIDFromPath(w, r)
	if !ok {
		return
	}
	actor, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	err := h.service.Reset(r.Context(), actor.ID, id)
	if !h.applyMFAError(w, "reset two-factor", err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *MFAHandler) throttledActor(w http.ResponseWriter, r *http.Request) (auth.User, bool) {
	actor, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return auth.User{}, false
	}
	if h.limiter != nil {
		if allowed, retry := h.limiter.AllowMFA(actor.ID); !allowed {
			writeRetryAfter(w, retry)
			writeError(w, http.StatusTooManyRequests, "too many attempts")
			return auth.User{}, false
		}
	}
	return actor, true
}

func decodeMFABody(w http.ResponseWriter, r *http.Request, output any) bool {
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return false
	}
	if err := decodeSingleJSON(w, r, mfaBodyLimit, output); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return false
	}
	return true
}

// applyMFAError never answers 401: the dashboard's sessionAwareFetch
// (web/src/apiClient.ts) treats any 401 as a dead session and signs out.
func (h *MFAHandler) applyMFAError(w http.ResponseWriter, operation string, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, auth.ErrAuthenticationBusy):
		w.Header().Set("Retry-After", "1")
		writeError(w, http.StatusTooManyRequests, "authentication temporarily unavailable")
	case errors.Is(err, auth.ErrCurrentPasswordMismatch):
		writeError(w, http.StatusForbidden, "current password is incorrect")
	case errors.Is(err, auth.ErrInvalidMFACode):
		writeError(w, http.StatusForbidden, "invalid code")
	case errors.Is(err, auth.ErrMFAAlreadyEnabled):
		writeError(w, http.StatusConflict, "two-factor authentication is already enabled")
	case errors.Is(err, auth.ErrMFANotEnabled):
		writeError(w, http.StatusConflict, "two-factor authentication is not enabled")
	case errors.Is(err, auth.ErrMFANotPending):
		writeError(w, http.StatusConflict, "no two-factor setup in progress")
	case errors.Is(err, auth.ErrMFAUnavailable):
		writeError(w, http.StatusBadRequest, "two-factor authentication needs a password; this account signs in with SSO")
	case errors.Is(err, auth.ErrSelfMFAReset):
		writeError(w, http.StatusBadRequest, "use POST /api/v1/auth/mfa/disable to turn off your own two-factor authentication")
	case errors.Is(err, auth.ErrNotFound):
		writeError(w, http.StatusNotFound, "user not found")
	default:
		h.reportError(fmt.Errorf("%s: %w", operation, err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
	return false
}
