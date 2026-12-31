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

const (
	inviteBodyLimit   = 16 << 10
	invitePathPrefix  = "/invite/"
	maxInviteLifetime = int(auth.MaximumInviteLifetime / (24 * time.Hour))
)

type InviteAdminService interface {
	CreateInvite(ctx context.Context, actorID int64, email string, groupID *int64, lifetime time.Duration) (auth.Invite, string, error)
	ListInvites(ctx context.Context) ([]auth.Invite, error)
	RevokeInvite(ctx context.Context, id int64) (auth.Invite, error)
}

type InviteAcceptService interface {
	LookupInvite(ctx context.Context, token string) (auth.Invite, error)
	AcceptInvite(ctx context.Context, token, name, password string, client auth.SessionClient) (auth.User, string, error)
}

type InviteHandler struct {
	admin        InviteAdminService
	accept       InviteAcceptService
	limiter      *auth.LoginLimiter
	cookieSecure bool
	reportError  func(error)
}

// NewInviteHandler serves owner-side invite administration and the public
// acceptance routes. limiter throttles the public routes per client address;
// pass the instance the sign-in routes use.
func NewInviteHandler(admin InviteAdminService, accept InviteAcceptService, limiter *auth.LoginLimiter, options Options) *InviteHandler {
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &InviteHandler{admin: admin, accept: accept, limiter: limiter, cookieSecure: options.CookieSecure, reportError: reportError}
}

type inviteResponse struct {
	ID         int64   `json:"id"`
	Email      string  `json:"email"`
	GroupID    *int64  `json:"group_id"`
	Status     string  `json:"status"`
	CreatedAt  string  `json:"created_at"`
	ExpiresAt  string  `json:"expires_at"`
	AcceptedAt *string `json:"accepted_at"`
	RevokedAt  *string `json:"revoked_at"`
}

type invitesResponse struct {
	Invites []inviteResponse `json:"invites"`
}

type inviteEnvelope struct {
	Invite inviteResponse `json:"invite"`
}

type createdInviteResponse struct {
	Invite inviteResponse `json:"invite"`
	Path   string         `json:"path"`
}

type createInviteRequest struct {
	Email         string `json:"email"`
	GroupID       *int64 `json:"group_id"`
	ExpiresInDays *int   `json:"expires_in_days"`
}

type inviteTokenRequest struct {
	Token string `json:"token"`
}

type acceptInviteRequest struct {
	Token    string `json:"token"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

type invitationResponse struct {
	Email     string `json:"email"`
	ExpiresAt string `json:"expires_at"`
}

func (h *InviteHandler) List(w http.ResponseWriter, r *http.Request) {
	invites, err := h.admin.ListInvites(r.Context())
	if !h.applyInviteError(w, "list invites", err) {
		return
	}
	items := make([]inviteResponse, 0, len(invites))
	for _, invite := range invites {
		items = append(items, toInviteResponse(invite))
	}
	writeJSON(w, http.StatusOK, invitesResponse{Invites: items})
}

func (h *InviteHandler) Create(w http.ResponseWriter, r *http.Request) {
	actor, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	var input createInviteRequest
	if err := decodeSingleJSON(w, r, inviteBodyLimit, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	var lifetime time.Duration
	if input.ExpiresInDays != nil {
		if *input.ExpiresInDays < 1 || *input.ExpiresInDays > maxInviteLifetime {
			writeError(w, http.StatusBadRequest, "expires_in_days must be between 1 and "+strconv.Itoa(maxInviteLifetime))
			return
		}
		lifetime = time.Duration(*input.ExpiresInDays) * 24 * time.Hour
	}
	invite, token, err := h.admin.CreateInvite(r.Context(), actor.ID, input.Email, input.GroupID, lifetime)
	if !h.applyInviteError(w, "create invite", err) {
		return
	}
	writeJSON(w, http.StatusCreated, createdInviteResponse{Invite: toInviteResponse(invite), Path: invitePathPrefix + token})
}

func (h *InviteHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid invite id")
		return
	}
	invite, err := h.admin.RevokeInvite(r.Context(), id)
	if !h.applyInviteError(w, "revoke invite", err) {
		return
	}
	writeJSON(w, http.StatusOK, inviteEnvelope{Invite: toInviteResponse(invite)})
}

// Lookup reports the address a pending invite was issued for. The token is
// read from the body, not the path, so it stays out of access logs.
func (h *InviteHandler) Lookup(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	var input inviteTokenRequest
	if !h.readPublicRequest(w, r, &input) {
		return
	}
	invite, err := h.accept.LookupInvite(r.Context(), input.Token)
	if !h.applyInviteError(w, "look up invite", err) {
		return
	}
	writeJSON(w, http.StatusOK, invitationResponse{Email: invite.Email, ExpiresAt: invite.ExpiresAt.UTC().Format(time.RFC3339)})
}

func (h *InviteHandler) Accept(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	var input acceptInviteRequest
	if !h.readPublicRequest(w, r, &input) {
		return
	}
	user, token, err := h.accept.AcceptInvite(r.Context(), input.Token, input.Name, input.Password, auth.SessionClient{UserAgent: r.UserAgent()})
	if !h.applyInviteError(w, "accept invite", err) {
		return
	}
	setSessionCookie(w, token, sessionCookieMaxAge(auth.SessionLifetime), h.cookieSecure)
	writeJSON(w, http.StatusCreated, authResponse{User: userResponse{ID: user.ID, Email: user.Email, Name: user.Name, Role: string(user.Role)}})
}

func (h *InviteHandler) readPublicRequest(w http.ResponseWriter, r *http.Request, output any) bool {
	if !SameOrigin(r) {
		writeError(w, http.StatusForbidden, "origin not allowed")
		return false
	}
	if h.limiter != nil {
		if allowed, retry := h.limiter.AllowAddress(r.RemoteAddr); !allowed {
			writeRetryAfter(w, retry)
			writeError(w, http.StatusTooManyRequests, "too many attempts")
			return false
		}
	}
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return false
	}
	if err := decodeSingleJSON(w, r, inviteBodyLimit, output); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return false
	}
	return true
}

func (h *InviteHandler) applyInviteError(w http.ResponseWriter, operation string, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, auth.ErrInviteInvalid):
		writeError(w, http.StatusGone, "this invite is invalid or has expired")
	case errors.Is(err, auth.ErrPasswordSignInDisabled):
		writeError(w, http.StatusForbidden, "members sign in with single sign-on")
	case errors.Is(err, auth.ErrInviteGroupNotFound):
		writeError(w, http.StatusBadRequest, "group not found")
	case errors.Is(err, auth.ErrInviteLifetime):
		writeError(w, http.StatusBadRequest, "invalid invite lifetime")
	case errors.Is(err, auth.ErrNotFound):
		writeError(w, http.StatusNotFound, "invite not found")
	case errors.Is(err, auth.ErrConflict):
		writeError(w, http.StatusConflict, "email already in use")
	case errors.Is(err, auth.ErrPasswordTooShort):
		writeError(w, http.StatusBadRequest, "password must be at least 12 characters")
	case errors.Is(err, auth.ErrNameTooLong), errors.Is(err, auth.ErrNameInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case isUserValidationError(err):
		writeError(w, http.StatusBadRequest, "invalid user")
	default:
		h.reportError(fmt.Errorf("%s: %w", operation, err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
	return false
}

func toInviteResponse(invite auth.Invite) inviteResponse {
	return inviteResponse{
		ID:         invite.ID,
		Email:      invite.Email,
		GroupID:    invite.GroupID,
		Status:     string(invite.Status),
		CreatedAt:  invite.CreatedAt.UTC().Format(time.RFC3339),
		ExpiresAt:  invite.ExpiresAt.UTC().Format(time.RFC3339),
		AcceptedAt: formatOptionalTime(invite.AcceptedAt),
		RevokedAt:  formatOptionalTime(invite.RevokedAt),
	}
}
