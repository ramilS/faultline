package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/outbound"
	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/tracker"
)

const trackerIntegrationBodyLimit = 32 << 10

// TrackerService is the tracker behavior required by the HTTP layer;
// *tracker.Service satisfies it.
type TrackerService interface {
	List(ctx context.Context, projectID int64) ([]tracker.Integration, error)
	Create(ctx context.Context, projectID int64, input tracker.IntegrationInput) (tracker.Integration, error)
	Update(ctx context.Context, projectID, integrationID int64, input tracker.IntegrationInput) (tracker.Integration, error)
	EditIntegration(ctx context.Context, projectID, integrationID int64, edit tracker.IntegrationEdit) (before, after tracker.Integration, err error)
	Delete(ctx context.Context, projectID, integrationID int64) error
	Preview(ctx context.Context, projectID, integrationID int64) (tracker.Preview, error)
	Links(ctx context.Context, issueID int64) ([]tracker.Link, []tracker.Choice, error)
	CreateTask(ctx context.Context, detail issue.Detail, event *issue.EventDetail, integrationID, userID int64) (tracker.Link, error)
	AttachTask(ctx context.Context, issueID, integrationID, userID int64, taskURL string) (tracker.Link, error)
	Unlink(ctx context.Context, issueID, linkID int64) error
}

// TrackerIntegrationHandler serves a project's tracker integrations, or the
// instance-wide ones. Every route is owner-only.
type TrackerIntegrationHandler struct {
	service     TrackerService
	projects    ProjectResolver
	instance    bool
	reportError func(error)
}

func NewTrackerIntegrationHandler(service TrackerService, projects ProjectResolver, options Options) *TrackerIntegrationHandler {
	return &TrackerIntegrationHandler{service: service, projects: projects, reportError: reportErrorOrDiscard(options)}
}

func NewInstanceTrackerIntegrationHandler(service TrackerService, options Options) *TrackerIntegrationHandler {
	return &TrackerIntegrationHandler{service: service, instance: true, reportError: reportErrorOrDiscard(options)}
}

func (h *TrackerIntegrationHandler) scopeID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	if h.instance {
		return tracker.InstanceScope, true
	}
	resolved, ok := resolveProjectInScope(w, r, access.Unrestricted(), r.PathValue("slug"), h.projects, h.reportError)
	return resolved.ID, ok
}

type trackerIcon struct {
	Name  string `json:"name,omitempty"`
	Color string `json:"color,omitempty"`
}

type trackerSettings struct {
	Team        string      `json:"team,omitempty"`
	Repository  string      `json:"repository,omitempty"`
	Project     string      `json:"project,omitempty"`
	IssueType   string      `json:"issue_type,omitempty"`
	Email       string      `json:"email,omitempty"`
	Labels      []string    `json:"labels,omitempty"`
	Method      string      `json:"method,omitempty"`
	IDPointer   string      `json:"id_pointer,omitempty"`
	URLPointer  string      `json:"url_pointer,omitempty"`
	URLTemplate string      `json:"url_template,omitempty"`
	Icon        trackerIcon `json:"icon,omitzero"`
}

func toTrackerSettings(settings tracker.Settings) trackerSettings {
	return trackerSettings{
		Team: settings.Team, Repository: settings.Repository, Project: settings.Project, IssueType: settings.IssueType,
		Email: settings.Email, Labels: settings.Labels, Method: settings.Method, IDPointer: settings.IDPointer,
		URLPointer: settings.URLPointer, URLTemplate: settings.URLTemplate, Icon: trackerIcon(settings.Icon),
	}
}

func (s trackerSettings) settings() tracker.Settings {
	return tracker.Settings{
		Team: s.Team, Repository: s.Repository, Project: s.Project, IssueType: s.IssueType,
		Email: s.Email, Labels: s.Labels, Method: s.Method, IDPointer: s.IDPointer,
		URLPointer: s.URLPointer, URLTemplate: s.URLTemplate, Icon: tracker.Icon(s.Icon),
	}
}

type trackerIntegrationResponse struct {
	ID           int64           `json:"id"`
	Name         string          `json:"name"`
	Kind         string          `json:"kind"`
	Target       string          `json:"target"`
	HasSecret    bool            `json:"has_secret"`
	HeaderNames  []string        `json:"header_names"`
	BodyTemplate string          `json:"body_template"`
	Settings     trackerSettings `json:"settings"`
	Enabled      bool            `json:"enabled"`
	AllProjects  bool            `json:"all_projects"`
	Projects     []string        `json:"projects"`
	CreatedAt    time.Time       `json:"created_at"`
}

func toTrackerIntegrationResponse(integration tracker.Integration) trackerIntegrationResponse {
	return trackerIntegrationResponse{
		ID: integration.ID, Name: integration.Name, Kind: string(integration.Kind), Target: integration.Target,
		HasSecret: integration.HasSecret, HeaderNames: append([]string{}, integration.HeaderNames...),
		BodyTemplate: integration.BodyTemplate, Settings: toTrackerSettings(integration.Settings), Enabled: integration.Enabled,
		AllProjects: integration.AllProjects, Projects: append([]string{}, integration.Projects...), CreatedAt: integration.CreatedAt,
	}
}

type trackerIntegrationsResponse struct {
	Integrations []trackerIntegrationResponse `json:"integrations"`
}

// trackerIntegrationRequest serves create and update. On update, omitting
// secret or headers, or a header's value, keeps the stored one.
type trackerIntegrationRequest struct {
	Name         string                      `json:"name"`
	Kind         string                      `json:"kind"`
	Target       string                      `json:"target"`
	Secret       *string                     `json:"secret"`
	Headers      []notificationHeaderRequest `json:"headers"`
	BodyTemplate string                      `json:"body_template"`
	Settings     trackerSettings             `json:"settings"`
	Enabled      *bool                       `json:"enabled"`
	AllProjects  bool                        `json:"all_projects"`
	Projects     []string                    `json:"projects"`
}

func decodeTrackerIntegration(w http.ResponseWriter, r *http.Request) (tracker.IntegrationInput, bool) {
	var request trackerIntegrationRequest
	if !declaredJSONBody(r) || decodeSingleJSON(w, r, trackerIntegrationBodyLimit, &request) != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return tracker.IntegrationInput{}, false
	}
	if request.Enabled == nil {
		writeError(w, http.StatusBadRequest, "enabled is required")
		return tracker.IntegrationInput{}, false
	}
	var headers []outbound.HeaderInput
	if request.Headers != nil {
		headers = make([]outbound.HeaderInput, 0, len(request.Headers))
		for _, header := range request.Headers {
			headers = append(headers, outbound.HeaderInput(header))
		}
	}
	return tracker.IntegrationInput{
		Name: request.Name, Kind: tracker.Kind(request.Kind), Target: request.Target, Secret: request.Secret, Headers: headers,
		BodyTemplate: request.BodyTemplate, Settings: request.Settings.settings(), Enabled: *request.Enabled,
		AllProjects: request.AllProjects, Projects: request.Projects,
	}, true
}

func (h *TrackerIntegrationHandler) List(w http.ResponseWriter, r *http.Request) {
	scopeID, ok := h.scopeID(w, r)
	if !ok {
		return
	}
	integrations, err := h.service.List(r.Context(), scopeID)
	if !h.applyError(w, "list tracker integrations", err) {
		return
	}
	items := make([]trackerIntegrationResponse, 0, len(integrations))
	for _, integration := range integrations {
		items = append(items, toTrackerIntegrationResponse(integration))
	}
	writeJSON(w, http.StatusOK, trackerIntegrationsResponse{Integrations: items})
}

func (h *TrackerIntegrationHandler) Create(w http.ResponseWriter, r *http.Request) {
	input, ok := decodeTrackerIntegration(w, r)
	if !ok {
		return
	}
	scopeID, ok := h.scopeID(w, r)
	if !ok {
		return
	}
	created, err := h.service.Create(r.Context(), scopeID, input)
	if !h.applyError(w, "create tracker integration", err) {
		return
	}
	writeJSON(w, http.StatusCreated, toTrackerIntegrationResponse(created))
}

func (h *TrackerIntegrationHandler) Update(w http.ResponseWriter, r *http.Request) {
	integrationID, ok := trackerIDFromPath(w, r, "id")
	if !ok {
		return
	}
	input, ok := decodeTrackerIntegration(w, r)
	if !ok {
		return
	}
	scopeID, ok := h.scopeID(w, r)
	if !ok {
		return
	}
	updated, err := h.service.Update(r.Context(), scopeID, integrationID, input)
	if !h.applyError(w, "update tracker integration", err) {
		return
	}
	writeJSON(w, http.StatusOK, toTrackerIntegrationResponse(updated))
}

func (h *TrackerIntegrationHandler) Delete(w http.ResponseWriter, r *http.Request) {
	integrationID, ok := trackerIDFromPath(w, r, "id")
	if !ok {
		return
	}
	scopeID, ok := h.scopeID(w, r)
	if !ok {
		return
	}
	if !h.applyError(w, "delete tracker integration", h.service.Delete(r.Context(), scopeID, integrationID)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type trackerPreviewResponse struct {
	Method string `json:"method"`
	URL    string `json:"url"`
	Body   string `json:"body"`
}

func (h *TrackerIntegrationHandler) Preview(w http.ResponseWriter, r *http.Request) {
	integrationID, ok := trackerIDFromPath(w, r, "id")
	if !ok {
		return
	}
	scopeID, ok := h.scopeID(w, r)
	if !ok {
		return
	}
	preview, err := h.service.Preview(r.Context(), scopeID, integrationID)
	if !h.applyError(w, "preview tracker integration", err) {
		return
	}
	writeJSON(w, http.StatusOK, trackerPreviewResponse(preview))
}

func (h *TrackerIntegrationHandler) applyError(w http.ResponseWriter, operation string, err error) bool {
	if err == nil {
		return true
	}
	if rejected, ok := errors.AsType[*tracker.ValidationError](err); ok {
		writeError(w, http.StatusBadRequest, rejected.Message)
		return false
	}
	switch {
	case errors.Is(err, tracker.ErrTooManyIntegrations):
		writeError(w, http.StatusBadRequest, fmt.Sprintf("at most %d tracker integrations", tracker.MaxIntegrations))
	case errors.Is(err, tracker.ErrDuplicateIntegration):
		writeError(w, http.StatusConflict, "another tracker integration already has this name")
	case errors.Is(err, tracker.ErrUnknownProject):
		writeError(w, http.StatusBadRequest, "projects lists a project that does not exist")
	case errors.Is(err, tracker.ErrIntegrationNotFound):
		writeError(w, http.StatusNotFound, "tracker integration not found")
	case errors.Is(err, project.ErrNotFound):
		writeError(w, http.StatusNotFound, "project not found")
	default:
		h.reportError(fmt.Errorf("%s: %w", operation, err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
	return false
}

func trackerIDFromPath(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	return id, true
}
