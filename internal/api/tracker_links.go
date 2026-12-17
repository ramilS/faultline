package api

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/tracker"
)

const trackerLinkBodyLimit = 4 << 10

// TrackerLinkHandler serves the tasks of one issue. Every route first reads the
// issue under the caller's scope.
type TrackerLinkHandler struct {
	service     TrackerService
	issues      IssueService
	reportError func(error)
}

func NewTrackerLinkHandler(service TrackerService, issues IssueService, options Options) *TrackerLinkHandler {
	return &TrackerLinkHandler{service: service, issues: issues, reportError: reportErrorOrDiscard(options)}
}

type trackerLinkResponse struct {
	ID              int64       `json:"id"`
	IntegrationID   *int64      `json:"integration_id"`
	IntegrationName string      `json:"integration_name"`
	Kind            string      `json:"kind"`
	Icon            trackerIcon `json:"icon"`
	ExternalID      string      `json:"external_id"`
	ExternalURL     string      `json:"external_url"`
	State           string      `json:"state"`
	Stale           bool        `json:"stale"`
	Merged          bool        `json:"merged"`
	CreatedAt       time.Time   `json:"created_at"`
}

func toTrackerLinkResponse(link tracker.Link) trackerLinkResponse {
	response := trackerLinkResponse{
		ID: link.ID, IntegrationName: link.IntegrationName, Kind: string(link.Kind), Icon: trackerIcon(link.Icon),
		ExternalID: link.ExternalID, ExternalURL: link.ExternalURL, State: string(link.State), Stale: link.Stale, Merged: link.Merged, CreatedAt: link.CreatedAt,
	}
	if link.IntegrationID != 0 {
		response.IntegrationID = &link.IntegrationID
	}
	return response
}

type trackerChoiceResponse struct {
	ID    int64       `json:"id"`
	Name  string      `json:"name"`
	Kind  string      `json:"kind"`
	Icon  trackerIcon `json:"icon"`
	Scope string      `json:"scope"`
}

func toTrackerChoiceResponse(choice tracker.Choice) trackerChoiceResponse {
	scope := "project"
	if choice.Instance {
		scope = "instance"
	}
	return trackerChoiceResponse{ID: choice.ID, Name: choice.Name, Kind: string(choice.Kind), Icon: trackerIcon(choice.Icon), Scope: scope}
}

type trackerLinksResponse struct {
	Links        []trackerLinkResponse   `json:"links"`
	Integrations []trackerChoiceResponse `json:"integrations"`
}

func (h *TrackerLinkHandler) List(w http.ResponseWriter, r *http.Request) {
	detail, ok := h.readableIssue(w, r)
	if !ok {
		return
	}
	links, choices, err := h.service.Links(r.Context(), detail.Issue.ID)
	if !h.applyError(w, "list tracker links", err) {
		return
	}
	response := trackerLinksResponse{Links: make([]trackerLinkResponse, 0, len(links)), Integrations: make([]trackerChoiceResponse, 0, len(choices))}
	for _, link := range links {
		response.Links = append(response.Links, toTrackerLinkResponse(link))
	}
	for _, choice := range choices {
		response.Integrations = append(response.Integrations, toTrackerChoiceResponse(choice))
	}
	writeJSON(w, http.StatusOK, response)
}

type createTaskRequest struct {
	IntegrationID int64 `json:"integration_id"`
}

func (h *TrackerLinkHandler) Create(w http.ResponseWriter, r *http.Request) {
	var request createTaskRequest
	if !declaredJSONBody(r) || decodeSingleJSON(w, r, trackerLinkBodyLimit, &request) != nil || request.IntegrationID <= 0 {
		writeError(w, http.StatusBadRequest, "integration_id is required")
		return
	}
	detail, ok := h.linkableIssue(w, r)
	if !ok {
		return
	}
	user, ok := signedInUser(w, r)
	if !ok {
		return
	}
	scope, ok := scopeOrRefuse(w, r)
	if !ok {
		return
	}
	event, err := digestEvent(r.Context(), h.issues, scope, detail.Issue.ID, nil)
	if !h.applyError(w, "load event for task", err) {
		return
	}
	link, err := h.service.CreateTask(r.Context(), detail, event, request.IntegrationID, user.ID)
	if failure, failed := errors.AsType[*tracker.CreateError](err); failed && user.Role != auth.RoleOwner {
		err = failure.ForMember()
	}
	if !h.applyError(w, "create task", err) {
		return
	}
	writeJSON(w, http.StatusCreated, toTrackerLinkResponse(link))
}

type attachTaskRequest struct {
	URL           string `json:"url"`
	IntegrationID int64  `json:"integration_id"`
}

func (h *TrackerLinkHandler) Attach(w http.ResponseWriter, r *http.Request) {
	var request attachTaskRequest
	if !declaredJSONBody(r) || decodeSingleJSON(w, r, trackerLinkBodyLimit, &request) != nil || request.IntegrationID < 0 {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	detail, ok := h.linkableIssue(w, r)
	if !ok {
		return
	}
	user, ok := signedInUser(w, r)
	if !ok {
		return
	}
	link, err := h.service.AttachTask(r.Context(), detail.Issue.ID, request.IntegrationID, user.ID, request.URL)
	if !h.applyError(w, "attach task", err) {
		return
	}
	writeJSON(w, http.StatusCreated, toTrackerLinkResponse(link))
}

func (h *TrackerLinkHandler) Delete(w http.ResponseWriter, r *http.Request) {
	linkID, ok := trackerIDFromPath(w, r, "link_id")
	if !ok {
		return
	}
	detail, ok := h.readableIssue(w, r)
	if !ok {
		return
	}
	if !h.applyError(w, "unlink task", h.service.Unlink(r.Context(), detail.Issue.ID, linkID)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *TrackerLinkHandler) readableIssue(w http.ResponseWriter, r *http.Request) (issue.Detail, bool) {
	id, ok := issueIDFromPath(w, r)
	if !ok {
		return issue.Detail{}, false
	}
	scope, ok := scopeOrRefuse(w, r)
	if !ok {
		return issue.Detail{}, false
	}
	detail, err := h.issues.IssueDetail(r.Context(), scope, id)
	if !h.applyError(w, "load issue for tracker links", err) {
		return issue.Detail{}, false
	}
	return detail, true
}

// linkableIssue also refuses a merged issue, whose tasks belong to the target.
func (h *TrackerLinkHandler) linkableIssue(w http.ResponseWriter, r *http.Request) (issue.Detail, bool) {
	detail, ok := h.readableIssue(w, r)
	if ok && detail.Issue.MergedIntoID != nil {
		writeError(w, http.StatusConflict, fmt.Sprintf("issue was merged into %d", *detail.Issue.MergedIntoID))
		return issue.Detail{}, false
	}
	return detail, ok
}

func signedInUser(w http.ResponseWriter, r *http.Request) (auth.User, bool) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
	}
	return user, ok
}

// taskFailureResponse explains a task the tracker did not confirm. may_exist
// tells the dashboard to offer attaching it instead of only trying again.
type taskFailureResponse struct {
	Error    string `json:"error"`
	Reply    string `json:"reply"`
	MayExist bool   `json:"may_exist"`
}

type taskConflictResponse struct {
	Error string              `json:"error"`
	Link  trackerLinkResponse `json:"link"`
}

func (h *TrackerLinkHandler) applyError(w http.ResponseWriter, operation string, err error) bool {
	if err == nil {
		return true
	}
	if existing, ok := errors.AsType[*tracker.LinkExistsError](err); ok {
		writeJSON(w, http.StatusConflict, taskConflictResponse{Error: existing.Error(), Link: toTrackerLinkResponse(existing.Link)})
		return false
	}
	if failure, ok := errors.AsType[*tracker.CreateError](err); ok {
		writeJSON(w, http.StatusBadGateway, taskFailureResponse{Error: failure.Error(), Reply: failure.Reply, MayExist: failure.MayExist})
		return false
	}
	switch {
	case errors.Is(err, issue.ErrNotFound), errors.Is(err, tracker.ErrIssueNotFound):
		writeError(w, http.StatusNotFound, "issue not found")
	case errors.Is(err, tracker.ErrIntegrationNotFound):
		writeError(w, http.StatusNotFound, "tracker integration not found")
	case errors.Is(err, tracker.ErrLinkNotFound):
		writeError(w, http.StatusNotFound, "task link not found")
	case errors.Is(err, tracker.ErrLinkPending):
		writeError(w, http.StatusConflict, "the task is still being created; try again in a minute")
	case errors.Is(err, tracker.ErrInvalidURL):
		writeError(w, http.StatusBadRequest, "url must be an absolute http or https URL")
	default:
		h.reportError(fmt.Errorf("%s: %w", operation, err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
	return false
}
