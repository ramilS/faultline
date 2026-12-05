package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/savedfilter"
)

const savedFilterBodyLimit = 8 << 10

type SavedFilterService interface {
	List(ctx context.Context, scope access.Scope, userID int64, slug string) ([]savedfilter.Filter, error)
	Create(ctx context.Context, scope access.Scope, userID int64, input savedfilter.Input) (savedfilter.Filter, error)
	Delete(ctx context.Context, userID, id int64) error
}

type SavedFilterHandler struct {
	service     SavedFilterService
	reportError func(error)
}

func NewSavedFilterHandler(service SavedFilterService, options Options) *SavedFilterHandler {
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &SavedFilterHandler{service: service, reportError: reportError}
}

type savedFilterAuthorResponse struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type savedFilterResponse struct {
	ID          int64                     `json:"id"`
	ProjectSlug *string                   `json:"project_slug"`
	Name        string                    `json:"name"`
	Query       string                    `json:"query"`
	Shared      bool                      `json:"shared"`
	Mine        bool                      `json:"mine"`
	Author      savedFilterAuthorResponse `json:"author"`
	CreatedAt   string                    `json:"created_at"`
}

type savedFiltersResponse struct {
	Filters []savedFilterResponse `json:"filters"`
}

type createSavedFilterRequest struct {
	Name   string `json:"name"`
	Query  string `json:"query"`
	Shared bool   `json:"shared"`
}

// List serves both the project's filters ({slug} set) and the every-project
// list's filters (no {slug}).
func (h *SavedFilterHandler) List(w http.ResponseWriter, r *http.Request) {
	user, scope, ok := h.caller(w, r)
	if !ok {
		return
	}
	filters, err := h.service.List(r.Context(), scope, user, r.PathValue("slug"))
	if errors.Is(err, savedfilter.ErrNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if err != nil {
		h.reportError(fmt.Errorf("list saved filters: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	items := make([]savedFilterResponse, 0, len(filters))
	for _, filter := range filters {
		items = append(items, toSavedFilterResponse(filter, user))
	}
	writeJSON(w, http.StatusOK, savedFiltersResponse{Filters: items})
}

// Create stores the dashboard's issue-list query string as it is: the
// dashboard owns that format (q, the all-time period marker), so the server
// checks only that it is a query string.
func (h *SavedFilterHandler) Create(w http.ResponseWriter, r *http.Request) {
	user, scope, ok := h.caller(w, r)
	if !ok {
		return
	}
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	var input createSavedFilterRequest
	if err := decodeSingleJSON(w, r, savedFilterBodyLimit, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid saved filter")
		return
	}
	if _, err := url.ParseQuery(input.Query); err != nil {
		writeError(w, http.StatusBadRequest, "invalid saved filter query")
		return
	}
	filter, err := h.service.Create(r.Context(), scope, user, savedfilter.Input{
		ProjectSlug: r.PathValue("slug"), Name: input.Name, Query: input.Query, Shared: input.Shared,
	})
	switch {
	case err == nil:
		writeJSON(w, http.StatusCreated, toSavedFilterResponse(filter, user))
	case errors.Is(err, savedfilter.ErrNotFound):
		writeError(w, http.StatusNotFound, "project not found")
	case errors.Is(err, savedfilter.ErrInvalidName):
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid name: 1 to %d characters, no control characters", savedfilter.MaxNameLength))
	case errors.Is(err, savedfilter.ErrInvalidQuery):
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid saved filter query: at most %d bytes", savedfilter.MaxQueryLength))
	case errors.Is(err, savedfilter.ErrSharedWithoutProject):
		writeError(w, http.StatusBadRequest, "only a project filter can be shared")
	case errors.Is(err, savedfilter.ErrDuplicateName):
		writeError(w, http.StatusConflict, "you already have a saved filter with this name here")
	default:
		h.reportError(fmt.Errorf("create saved filter: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func (h *SavedFilterHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid saved filter id")
		return
	}
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	err = h.service.Delete(r.Context(), user.ID, id)
	switch {
	case errors.Is(err, savedfilter.ErrNotFound):
		writeError(w, http.StatusNotFound, "saved filter not found")
	case err != nil:
		h.reportError(fmt.Errorf("delete saved filter: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *SavedFilterHandler) caller(w http.ResponseWriter, r *http.Request) (int64, access.Scope, bool) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return 0, access.Scope{}, false
	}
	if r.PathValue("slug") == "" {
		return user.ID, access.Scope{}, true
	}
	scope, ok := scopeOrRefuse(w, r)
	return user.ID, scope, ok
}

func toSavedFilterResponse(source savedfilter.Filter, viewerID int64) savedFilterResponse {
	var slug *string
	if source.ProjectSlug != "" {
		slug = &source.ProjectSlug
	}
	return savedFilterResponse{
		ID:          source.ID,
		ProjectSlug: slug,
		Name:        source.Name,
		Query:       source.Query,
		Shared:      source.Shared,
		Mine:        source.AuthorID == viewerID,
		Author:      savedFilterAuthorResponse{ID: source.AuthorID, Name: source.AuthorName},
		CreatedAt:   source.CreatedAt.Format(time.RFC3339),
	}
}
