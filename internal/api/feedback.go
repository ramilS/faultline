package api

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/ramilS/faultline/internal/feedback"
	"github.com/ramilS/faultline/internal/issue"
)

type FeedbackHandler struct {
	feedback    feedback.Repository
	projects    ProjectResolver
	reportError func(error)
}

func NewFeedbackHandler(repository feedback.Repository, projects ProjectResolver, options Options) *FeedbackHandler {
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &FeedbackHandler{feedback: repository, projects: projects, reportError: reportError}
}

type feedbackResponse struct {
	ID           string  `json:"id"`
	EventID      *string `json:"event_id"`
	IssueID      *int64  `json:"issue_id"`
	ReceivedAt   string  `json:"received_at"`
	Source       string  `json:"source"`
	Name         *string `json:"name"`
	ContactEmail *string `json:"contact_email"`
	Message      string  `json:"message"`
	URL          *string `json:"url"`
	Environment  *string `json:"environment"`
	Release      *string `json:"release"`
}

type feedbackPageResponse struct {
	Feedback []feedbackResponse `json:"feedback"`
	Total    int64              `json:"total"`
}

func (h *FeedbackHandler) IssueFeedback(w http.ResponseWriter, r *http.Request) {
	id, ok := issueIDFromPath(w, r)
	if !ok {
		return
	}
	limit, ok := parseFacetLimit(w, r)
	if !ok {
		return
	}
	scope, ok := scopeOrRefuse(w, r)
	if !ok {
		return
	}
	page, err := h.feedback.IssueFeedback(r.Context(), scope, id, issue.NormalizeLimit(limit))
	if errors.Is(err, issue.ErrNotFound) {
		writeError(w, http.StatusNotFound, "issue not found")
		return
	}
	h.writePage(w, page, err)
}

func (h *FeedbackHandler) ProjectFeedback(w http.ResponseWriter, r *http.Request) {
	limit, ok := parseFacetLimit(w, r)
	if !ok {
		return
	}
	scope, ok := scopeOrRefuse(w, r)
	if !ok {
		return
	}
	resolved, ok := resolveProjectInScope(w, r, scope, r.PathValue("slug"), h.projects, h.reportError)
	if !ok {
		return
	}
	page, err := h.feedback.ProjectFeedback(r.Context(), resolved.ID, issue.NormalizeLimit(limit))
	h.writePage(w, page, err)
}

func (h *FeedbackHandler) writePage(w http.ResponseWriter, page feedback.Page, err error) {
	if err != nil {
		h.reportError(fmt.Errorf("user feedback: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	items := make([]feedbackResponse, 0, len(page.Items))
	for _, item := range page.Items {
		var eventID *string
		if item.AssociatedEventID != nil {
			id := item.AssociatedEventID.String()
			eventID = &id
		}
		items = append(items, feedbackResponse{
			ID:           item.FeedbackID.String(),
			EventID:      eventID,
			IssueID:      item.IssueID,
			ReceivedAt:   item.ReceivedAt.Format(time.RFC3339),
			Source:       item.Source,
			Name:         item.Name,
			ContactEmail: item.ContactEmail,
			Message:      item.Message,
			URL:          item.URL,
			Environment:  item.Environment,
			Release:      item.Release,
		})
	}
	writeJSON(w, http.StatusOK, feedbackPageResponse{Feedback: items, Total: page.Total})
}
