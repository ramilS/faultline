package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/issue"
)

type changePersonResponse struct {
	ID   int64     `json:"id"`
	Name string    `json:"name"`
	Kind auth.Kind `json:"kind"`
}

type changeResponse struct {
	ID           int64                 `json:"id"`
	IssueID      int64                 `json:"issue_id"`
	Kind         issue.ChangeKind      `json:"kind"`
	Author       *changePersonResponse `json:"author"`
	Source       issue.ChangeSource    `json:"source"`
	APITokenID   *int64                `json:"api_token_id"`
	OAuthGrantID *int64                `json:"oauth_grant_id"`
	CreatedAt    string                `json:"created_at"`
	Before       any                   `json:"before"`
	After        any                   `json:"after"`
}

type changedStatusResponse struct {
	Status            issue.Status           `json:"status"`
	ResolvedInRelease *string                `json:"resolved_in_release"`
	IgnoreUntil       *changedIgnoreResponse `json:"ignore_until"`
}

type changedIgnoreResponse struct {
	Kind  issue.IgnoreKind `json:"kind"`
	Until *string          `json:"until"`
	Count *int64           `json:"count"`
}

type changedTitleResponse struct {
	Title string `json:"title"`
}

type changedAssigneeResponse struct {
	Assignee *changePersonResponse `json:"assignee"`
}

type mergedSourceResponse struct {
	MergedIssueID int64 `json:"merged_issue_id"`
}

type issueChangesResponse struct {
	Changes    []changeResponse `json:"changes"`
	NextBefore *int64           `json:"next_before"`
}

func (h *IssueHandler) IssueChanges(w http.ResponseWriter, r *http.Request) {
	id, ok := issueIDFromPath(w, r)
	if !ok {
		return
	}
	var before int64
	if raw := r.URL.Query().Get("before"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid before")
			return
		}
		before = parsed
	}
	scope, ok := scopeOrRefuse(w, r)
	if !ok {
		return
	}
	page, err := h.service.Changes(r.Context(), scope, id, before)
	if errors.Is(err, issue.ErrNotFound) {
		writeError(w, http.StatusNotFound, "issue not found")
		return
	}
	if err != nil {
		h.reportError(fmt.Errorf("issue changes: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	response := issueChangesResponse{Changes: make([]changeResponse, 0, len(page.Changes))}
	if page.NextBefore != 0 {
		response.NextBefore = &page.NextBefore
	}
	for _, change := range page.Changes {
		response.Changes = append(response.Changes, toChangeResponse(change))
	}
	writeJSON(w, http.StatusOK, response)
}

func toChangeResponse(change issue.Change) changeResponse {
	response := changeResponse{
		ID: change.ID, IssueID: change.IssueID, Kind: change.Kind, Author: toChangePerson(change.Author), Source: change.Source,
		APITokenID: change.APITokenID, OAuthGrantID: change.OAuthGrantID, CreatedAt: change.At.Format(time.RFC3339),
	}
	switch change.Kind {
	case issue.ChangeOfStatus:
		response.Before, response.After = toChangedStatus(change.Before), toChangedStatus(change.After)
	case issue.ChangeOfTitle:
		response.Before, response.After = changedTitleResponse{change.Before.Title}, changedTitleResponse{change.After.Title}
	case issue.ChangeOfAssignee:
		response.Before, response.After = changedAssigneeResponse{toChangePerson(change.Before.Assignee)}, changedAssigneeResponse{toChangePerson(change.After.Assignee)}
	case issue.ChangeByMerge:
		response.After = mergedSourceResponse{change.After.MergedIssueID}
	}
	return response
}

func toChangePerson(person *issue.ChangePerson) *changePersonResponse {
	if person == nil {
		return nil
	}
	return &changePersonResponse{ID: person.ID, Name: person.Name, Kind: person.Kind}
}

func toChangedStatus(state issue.ChangeState) changedStatusResponse {
	response := changedStatusResponse{Status: state.Status}
	if state.ResolvedInRelease != "" {
		response.ResolvedInRelease = &state.ResolvedInRelease
	}
	if ignore := toIgnoreUntilResponse(state.IgnoreUntil); ignore != nil {
		response.IgnoreUntil = &changedIgnoreResponse{Kind: state.IgnoreUntil.Kind, Until: ignore.Until, Count: ignore.Count}
	}
	return response
}
