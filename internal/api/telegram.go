package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/telegrambot"
)

const telegramPreferencesBodyLimit = 16 << 10

// TelegramLinkService is the caller's own Telegram link;
// *telegrambot.Linker satisfies it.
type TelegramLinkService interface {
	Status(ctx context.Context, userID int64) (telegrambot.Status, error)
	IssueCode(ctx context.Context, userID int64) (telegrambot.Code, error)
	Unlink(ctx context.Context, userID int64) error
	SetPreferences(ctx context.Context, userID int64, notifyAssigned bool, projectIDs []int64) error
}

// ProjectLister lists the projects a scope reaches; ProjectService satisfies
// it.
type ProjectLister interface {
	ListProjects(ctx context.Context, scope access.Scope) ([]project.Project, error)
}

// TelegramHandler serves the signed-in user's own Telegram link. Every route
// acts on the caller only.
type TelegramHandler struct {
	service     TelegramLinkService
	projects    ProjectLister
	reportError func(error)
}

func NewTelegramHandler(service TelegramLinkService, projects ProjectLister, options Options) *TelegramHandler {
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &TelegramHandler{service: service, projects: projects, reportError: reportError}
}

type telegramStatusResponse struct {
	Available   bool                  `json:"available"`
	BotUsername *string               `json:"bot_username"`
	Link        *telegramLinkResponse `json:"link"`
}

type telegramLinkResponse struct {
	TelegramUserID int64     `json:"telegram_user_id"`
	Username       string    `json:"username"`
	Name           string    `json:"name"`
	LinkedAt       time.Time `json:"linked_at"`
	NotifyAssigned bool      `json:"notify_assigned"`
	Projects       []string  `json:"projects"`
}

type telegramCodeResponse struct {
	Code        string    `json:"code"`
	DeepLink    *string   `json:"deep_link"`
	BotUsername *string   `json:"bot_username"`
	ExpiresAt   time.Time `json:"expires_at"`
}

type telegramPreferencesRequest struct {
	NotifyAssigned *bool    `json:"notify_assigned"`
	Projects       []string `json:"projects"`
}

func (h *TelegramHandler) Status(w http.ResponseWriter, r *http.Request) {
	h.writeStatus(w, r, "load telegram link")
}

func (h *TelegramHandler) IssueCode(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	code, err := h.service.IssueCode(r.Context(), user.ID)
	if errors.Is(err, telegrambot.ErrUnavailable) {
		writeError(w, http.StatusConflict, "no Telegram instance bot is configured on this server")
		return
	}
	if err != nil {
		h.reportError(fmt.Errorf("issue telegram link code: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusCreated, telegramCodeResponse{
		Code: code.Code, DeepLink: optionalString(code.DeepLink), BotUsername: optionalString(code.BotUsername), ExpiresAt: code.ExpiresAt,
	})
}

func (h *TelegramHandler) Unlink(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if err := h.service.Unlink(r.Context(), user.ID); err != nil {
		h.reportError(fmt.Errorf("unlink telegram: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetPreferences takes project slugs, and refuses one the caller cannot
// reach exactly like one that does not exist.
func (h *TelegramHandler) SetPreferences(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	var request telegramPreferencesRequest
	if err := decodeSingleJSON(w, r, telegramPreferencesBodyLimit, &request); err != nil || request.NotifyAssigned == nil || request.Projects == nil {
		writeError(w, http.StatusBadRequest, "notify_assigned and projects are required")
		return
	}
	reachable, ok := h.reachableProjects(w, r)
	if !ok {
		return
	}
	bySlug := make(map[string]int64, len(reachable))
	for _, current := range reachable {
		bySlug[current.Slug] = current.ID
	}
	projectIDs := make([]int64, 0, len(request.Projects))
	for _, slug := range request.Projects {
		id, found := bySlug[slug]
		if !found {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("unknown project %q", slug))
			return
		}
		projectIDs = append(projectIDs, id)
	}
	err := h.service.SetPreferences(r.Context(), user.ID, *request.NotifyAssigned, projectIDs)
	switch {
	case errors.Is(err, telegrambot.ErrNotLinked):
		writeError(w, http.StatusConflict, "link a Telegram account first")
		return
	case errors.Is(err, telegrambot.ErrTooManySubscriptions):
		writeError(w, http.StatusBadRequest, fmt.Sprintf("choose at most %d projects", telegrambot.MaxSubscriptions))
		return
	case err != nil:
		h.reportError(fmt.Errorf("set telegram preferences: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	h.writeStatus(w, r, "reload telegram link")
}

// writeStatus names only subscribed projects the caller still reaches: one
// taken away since is no longer sent either.
func (h *TelegramHandler) writeStatus(w http.ResponseWriter, r *http.Request, operation string) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	status, err := h.service.Status(r.Context(), user.ID)
	if err != nil {
		h.reportError(fmt.Errorf("%s: %w", operation, err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	response := telegramStatusResponse{Available: status.Available, BotUsername: optionalString(status.BotUsername)}
	if status.Link != nil {
		reachable, ok := h.reachableProjects(w, r)
		if !ok {
			return
		}
		subscribed := make(map[int64]bool, len(status.Link.ProjectIDs))
		for _, id := range status.Link.ProjectIDs {
			subscribed[id] = true
		}
		slugs := make([]string, 0, len(status.Link.ProjectIDs))
		for _, current := range reachable {
			if subscribed[current.ID] {
				slugs = append(slugs, current.Slug)
			}
		}
		response.Link = &telegramLinkResponse{
			TelegramUserID: status.Link.Account.ID, Username: status.Link.Account.Username, Name: status.Link.Account.Name,
			LinkedAt: status.Link.LinkedAt, NotifyAssigned: status.Link.NotifyAssigned, Projects: slugs,
		}
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *TelegramHandler) reachableProjects(w http.ResponseWriter, r *http.Request) ([]project.Project, bool) {
	scope, ok := scopeOrRefuse(w, r)
	if !ok {
		return nil, false
	}
	projects, err := h.projects.ListProjects(r.Context(), scope)
	if err != nil {
		h.reportError(fmt.Errorf("list projects for telegram: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return nil, false
	}
	return projects, true
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
