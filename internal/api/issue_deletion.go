package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/ramilS/faultline/internal/issue"
)

type deleteIssuesResponse struct {
	Deleted int `json:"deleted"`
}

type deleteMatchingIssuesResponse struct {
	Deleted int  `json:"deleted"`
	HasMore bool `json:"has_more"`
}

func (h *IssueHandler) DeleteIssue(w http.ResponseWriter, r *http.Request) {
	id, ok := issueIDFromPath(w, r)
	if !ok {
		return
	}
	scope, ok := scopeOrRefuse(w, r)
	if !ok {
		return
	}
	if !h.applyDeleteError(w, h.service.DeleteIssue(r.Context(), scope, id)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *IssueHandler) DeleteIssues(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query()["id"]
	ids := make([]int64, 0, len(raw))
	for _, value := range raw {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid issue id")
			return
		}
		ids = append(ids, id)
	}
	scope, ok := scopeOrRefuse(w, r)
	if !ok {
		return
	}
	deleted, err := h.service.DeleteIssues(r.Context(), scope, ids)
	if !h.applyDeleteError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, deleteIssuesResponse{Deleted: deleted})
}

// DeleteMatchingIssues refuses an id parameter: ignoring it would turn a
// selection meant for DeleteIssues into a delete of every matching issue.
func (h *IssueHandler) DeleteMatchingIssues(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("id") {
		writeError(w, http.StatusBadRequest, "invalid issue filters")
		return
	}
	user, hasSession := UserFromContext(r.Context())
	filters, err := parseListFilters(r, user.Email, hasSession)
	if errors.Is(err, errAssignedMeRequiresSession) {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid issue filters")
		return
	}
	scope, ok := scopeOrRefuse(w, r)
	if !ok {
		return
	}
	filters.Scope = scope
	filters.ViewerID = user.ID
	result, err := h.service.DeleteMatching(r.Context(), filters)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, deleteMatchingIssuesResponse{Deleted: result.Deleted, HasMore: result.HasMore})
	case errors.Is(err, issue.ErrNotFound):
		writeError(w, http.StatusNotFound, "project not found")
	case errors.Is(err, issue.ErrInvalidSelection), errors.Is(err, issue.ErrInvalidWindow):
		writeError(w, http.StatusBadRequest, "invalid issue filters")
	default:
		h.reportError(fmt.Errorf("delete matching issues: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func (h *IssueHandler) applyDeleteError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, issue.ErrNotFound):
		writeError(w, http.StatusNotFound, "issue not found")
	case errors.Is(err, issue.ErrInvalidSelection):
		writeError(w, http.StatusBadRequest, "invalid issue selection")
	default:
		h.reportError(fmt.Errorf("delete issues: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
	return false
}
