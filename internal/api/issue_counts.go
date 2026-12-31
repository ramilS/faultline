package api

import (
	"fmt"
	"net/http"
)

type projectIssueCountsResponse struct {
	ProjectSlug string `json:"project_slug"`
	Unresolved  int64  `json:"unresolved_14d"`
	New         int64  `json:"new_24h"`
}

type issueCountsResponse struct {
	Projects []projectIssueCountsResponse `json:"projects"`
}

func (h *IssueHandler) IssueCounts(w http.ResponseWriter, r *http.Request) {
	scope, ok := scopeOrRefuse(w, r)
	if !ok {
		return
	}
	counts, err := h.service.ProjectCounts(r.Context(), scope)
	if err != nil {
		h.reportError(fmt.Errorf("issue counts: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	items := make([]projectIssueCountsResponse, 0, len(counts))
	for _, current := range counts {
		items = append(items, projectIssueCountsResponse(current))
	}
	writeJSON(w, http.StatusOK, issueCountsResponse{Projects: items})
}
