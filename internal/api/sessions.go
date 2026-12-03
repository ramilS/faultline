package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/ramilS/faultline/internal/auth"
)

type AccountSessionService interface {
	List(ctx context.Context, userID int64) ([]auth.Session, error)
	Revoke(ctx context.Context, userID int64, current auth.Session, sessionID int64) error
	RevokeOthers(ctx context.Context, userID int64, current auth.Session) error
}

type SessionHandler struct {
	service     AccountSessionService
	reportError func(error)
}

func NewSessionHandler(service AccountSessionService, options Options) *SessionHandler {
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &SessionHandler{service: service, reportError: reportError}
}

type sessionResponse struct {
	ID         int64  `json:"id"`
	UserAgent  string `json:"user_agent"`
	CreatedAt  string `json:"created_at"`
	LastSeenAt string `json:"last_seen_at"`
	ExpiresAt  string `json:"expires_at"`
	Current    bool   `json:"current"`
}

type sessionsResponse struct {
	Sessions []sessionResponse `json:"sessions"`
}

func (h *SessionHandler) List(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	user, current, ok := h.actingSession(w, r, "list sessions")
	if !ok {
		return
	}
	sessions, err := h.service.List(r.Context(), user.ID)
	if err != nil {
		h.reportError(fmt.Errorf("list sessions: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	items := make([]sessionResponse, 0, len(sessions))
	for _, session := range sessions {
		items = append(items, sessionResponse{
			ID:         session.ID,
			UserAgent:  session.UserAgent,
			CreatedAt:  session.CreatedAt.UTC().Format(time.RFC3339),
			LastSeenAt: session.LastSeenAt.UTC().Format(time.RFC3339),
			ExpiresAt:  session.ExpiresAt.UTC().Format(time.RFC3339),
			Current:    session.ID == current.ID,
		})
	}
	writeJSON(w, http.StatusOK, sessionsResponse{Sessions: items})
}

func (h *SessionHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	sessionID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || sessionID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	user, current, ok := h.actingSession(w, r, "revoke session")
	if !ok {
		return
	}
	err = h.service.Revoke(r.Context(), user.ID, current, sessionID)
	switch {
	case errors.Is(err, auth.ErrCurrentSession):
		writeError(w, http.StatusConflict, "sign out to end the current session")
	case errors.Is(err, auth.ErrNotFound):
		writeError(w, http.StatusNotFound, "session not found")
	case err != nil:
		h.reportError(fmt.Errorf("revoke session: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *SessionHandler) RevokeOthers(w http.ResponseWriter, r *http.Request) {
	user, current, ok := h.actingSession(w, r, "revoke other sessions")
	if !ok {
		return
	}
	if err := h.service.RevokeOthers(r.Context(), user.ID, current); err != nil {
		h.reportError(fmt.Errorf("revoke other sessions: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *SessionHandler) actingSession(w http.ResponseWriter, r *http.Request, operation string) (auth.User, auth.Session, bool) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return auth.User{}, auth.Session{}, false
	}
	current, ok := SessionFromContext(r.Context())
	if !ok {
		h.reportError(fmt.Errorf("%s: request carries no session", operation))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return auth.User{}, auth.Session{}, false
	}
	return user, current, true
}
