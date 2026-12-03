package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/ramilS/faultline/internal/apitoken"
	"github.com/ramilS/faultline/internal/auth"
)

const apiTokenBodyLimit = 16 << 10

type APITokenService interface {
	Create(ctx context.Context, userID int64, name string, lifetime *time.Duration) (apitoken.Token, string, error)
	List(ctx context.Context, userID int64) ([]apitoken.Token, error)
	Revoke(ctx context.Context, userID, tokenID int64) error
	Authenticate(ctx context.Context, raw string) (auth.User, error)
}

type APITokenHandler struct {
	service     APITokenService
	reportError func(error)
}

func NewAPITokenHandler(service APITokenService, options Options) *APITokenHandler {
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &APITokenHandler{service: service, reportError: reportError}
}

type apiTokenResponse struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	TokenPrefix string  `json:"token_prefix"`
	CreatedAt   string  `json:"created_at"`
	LastUsedAt  *string `json:"last_used_at"`
	ExpiresAt   *string `json:"expires_at"`
	RevokedAt   *string `json:"revoked_at"`
}

type apiTokensResponse struct {
	Tokens []apiTokenResponse `json:"tokens"`
}

type createAPITokenRequest struct {
	Name          string `json:"name"`
	ExpiresInDays *int   `json:"expires_in_days"`
}

const maximumAPITokenDays = int(apitoken.MaximumLifetime / (24 * time.Hour))

func (r createAPITokenRequest) lifetime() (*time.Duration, bool) {
	if r.ExpiresInDays == nil {
		return nil, true
	}
	if *r.ExpiresInDays < 1 || *r.ExpiresInDays > maximumAPITokenDays {
		return nil, false
	}
	lifetime := time.Duration(*r.ExpiresInDays) * 24 * time.Hour
	return &lifetime, true
}

type createAPITokenResponse struct {
	Token    apiTokenResponse `json:"token"`
	RawToken string           `json:"raw_token"`
}

func (h *APITokenHandler) List(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	tokens, err := h.service.List(r.Context(), user.ID)
	if err != nil {
		h.reportError(fmt.Errorf("list api tokens: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	items := make([]apiTokenResponse, 0, len(tokens))
	for _, token := range tokens {
		items = append(items, toAPITokenResponse(token))
	}
	writeJSON(w, http.StatusOK, apiTokensResponse{Tokens: items})
}

func (h *APITokenHandler) Create(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	var input createAPITokenRequest
	if err := decodeSingleJSON(w, r, apiTokenBodyLimit, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid api token")
		return
	}
	lifetime, ok := input.lifetime()
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid api token lifetime")
		return
	}
	token, raw, err := h.service.Create(r.Context(), user.ID, input.Name, lifetime)
	if errors.Is(err, apitoken.ErrInvalidName) || errors.Is(err, apitoken.ErrInvalidLifetime) {
		writeError(w, http.StatusBadRequest, "invalid api token")
		return
	}
	if err != nil {
		h.reportError(fmt.Errorf("create api token: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusCreated, createAPITokenResponse{Token: toAPITokenResponse(token), RawToken: raw})
}

func (h *APITokenHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	tokenID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || tokenID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid api token id")
		return
	}
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	err = h.service.Revoke(r.Context(), user.ID, tokenID)
	switch {
	case errors.Is(err, apitoken.ErrNotFound):
		writeError(w, http.StatusNotFound, "api token not found")
	case err != nil:
		h.reportError(fmt.Errorf("revoke api token: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func toAPITokenResponse(source apitoken.Token) apiTokenResponse {
	return apiTokenResponse{
		ID:          source.ID,
		Name:        source.Name,
		TokenPrefix: source.TokenPrefix,
		CreatedAt:   source.CreatedAt.Format(time.RFC3339),
		LastUsedAt:  formatOptionalTime(source.LastUsedAt),
		ExpiresAt:   formatOptionalTime(source.ExpiresAt),
		RevokedAt:   formatOptionalTime(source.RevokedAt),
	}
}
