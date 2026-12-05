package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/fixprompt"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/issuedigest"
	"github.com/ramilS/faultline/internal/project"
)

const (
	fixPromptBodyLimit       = 64 << 10
	fixPromptDigestLinkTTL   = "24h"
	previewDigestLinkExample = "<temporary digest link, created when the prompt is copied>"
)

type FixPromptService interface {
	Get(ctx context.Context, projectID int64) (fixprompt.Setting, error)
	Update(ctx context.Context, projectID int64, template *string) (fixprompt.Setting, error)
}

type FixPromptHandler struct {
	service     FixPromptService
	projects    ProjectResolver
	issues      IssueService
	links       DigestLinkService
	publicURL   string
	reportError func(error)
}

func NewFixPromptHandler(service FixPromptService, projects ProjectResolver, issues IssueService, links DigestLinkService, publicURL string, options Options) *FixPromptHandler {
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &FixPromptHandler{service: service, projects: projects, issues: issues, links: links, publicURL: publicURL, reportError: reportError}
}

type fixPromptView struct {
	Template          string                   `json:"template"`
	DefaultTemplate   string                   `json:"default_template"`
	Custom            bool                     `json:"custom"`
	Variables         []fixprompt.VariableInfo `json:"variables"`
	MaxTemplateLength int                      `json:"max_template_length"`
}

type updateFixPromptRequest struct {
	Template json.RawMessage `json:"template"`
}

type previewFixPromptRequest struct {
	Template string `json:"template"`
}

type fixPromptPreviewResponse struct {
	Prompt  *string `json:"prompt"`
	IssueID *int64  `json:"issue_id"`
}

func (h *FixPromptHandler) Get(w http.ResponseWriter, r *http.Request) {
	resolved, ok := h.resolveProject(w, r)
	if !ok {
		return
	}
	setting, err := h.service.Get(r.Context(), resolved.ID)
	if !h.writeSettingError(w, "get fix prompt", err) {
		return
	}
	writeJSON(w, http.StatusOK, toFixPromptView(setting))
}

func (h *FixPromptHandler) Update(w http.ResponseWriter, r *http.Request) {
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	var input updateFixPromptRequest
	if err := decodeSingleJSON(w, r, fixPromptBodyLimit, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	template, ok := templateFromRequest(input.Template)
	if !ok {
		writeError(w, http.StatusBadRequest, "template must be a string or null")
		return
	}
	resolved, ok := h.resolveProject(w, r)
	if !ok {
		return
	}
	setting, err := h.service.Update(r.Context(), resolved.ID, template)
	if errors.Is(err, fixprompt.ErrInvalidTemplate) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !h.writeSettingError(w, "update fix prompt", err) {
		return
	}
	writeJSON(w, http.StatusOK, toFixPromptView(setting))
}

func (h *FixPromptHandler) Preview(w http.ResponseWriter, r *http.Request) {
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	var input previewFixPromptRequest
	if err := decodeSingleJSON(w, r, fixPromptBodyLimit, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if err := fixprompt.Validate(input.Template); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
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
	page, err := h.issues.ListIssues(r.Context(), issue.ListFilters{ProjectSlug: resolved.Slug, Sort: issue.SortLastSeen, Limit: 1, Scope: scope})
	if err != nil {
		h.reportError(fmt.Errorf("fix prompt preview: list issues: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if len(page.Issues) == 0 {
		writeJSON(w, http.StatusOK, fixPromptPreviewResponse{})
		return
	}
	issueID := page.Issues[0].ID
	detail, event, err := loadDigestSubject(r.Context(), h.issues, scope, issueID, "")
	if err != nil {
		h.reportError(fmt.Errorf("fix prompt preview: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	prompt := fixprompt.Render(input.Template, h.promptValues(r, resolved.Slug, detail, event, previewDigestLinkExample))
	writeJSON(w, http.StatusOK, fixPromptPreviewResponse{Prompt: &prompt, IssueID: &issueID})
}

func (h *FixPromptHandler) IssuePrompt(w http.ResponseWriter, r *http.Request) {
	id, ok := issueIDFromPath(w, r)
	if !ok {
		return
	}
	scope, ok := scopeOrRefuse(w, r)
	if !ok {
		return
	}
	prompt, err := h.renderIssuePrompt(r, scope, id)
	if merged, isMerged := errors.AsType[mergedDigestError](err); isMerged {
		writeJSON(w, http.StatusOK, mergedIssueResponse{MergedIntoID: merged.mergedIntoID})
		return
	}
	switch {
	case errors.Is(err, errInvalidDigestEvent):
		writeError(w, http.StatusBadRequest, "invalid event id")
	case errors.Is(err, issue.ErrNotFound), errors.Is(err, project.ErrNotFound):
		writeError(w, http.StatusNotFound, "issue not found")
	case errors.Is(err, errDigestEventNotFound):
		writeError(w, http.StatusNotFound, "event not found")
	case err != nil:
		h.reportError(fmt.Errorf("fix prompt: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	default:
		writeDigest(w, prompt)
	}
}

func (h *FixPromptHandler) renderIssuePrompt(r *http.Request, scope access.Scope, issueID int64) (string, error) {
	detail, event, err := loadDigestSubject(r.Context(), h.issues, scope, issueID, r.URL.Query().Get("event"))
	if err != nil {
		return "", err
	}
	resolved, err := h.projects.FindProject(r.Context(), scope, detail.Issue.ProjectSlug)
	if err != nil {
		return "", fmt.Errorf("find project: %w", err)
	}
	setting, err := h.service.Get(r.Context(), resolved.ID)
	if err != nil {
		return "", err
	}
	digestLink := ""
	if fixprompt.Uses(setting.Template, fixprompt.VariableDigestLink) && h.links != nil {
		var createdBy *int64
		if user, hasSession := UserFromContext(r.Context()); hasSession {
			createdBy = &user.ID
		}
		raw, _, err := h.links.Create(r.Context(), scope, issueID, createdBy, fixPromptDigestLinkTTL)
		if err != nil {
			return "", fmt.Errorf("create digest link: %w", err)
		}
		digestLink = digestLinkURL(publicBaseURL(h.publicURL, r), raw)
	}
	return fixprompt.Render(setting.Template, h.promptValues(r, resolved.Slug, detail, event, digestLink)), nil
}

func (h *FixPromptHandler) promptValues(r *http.Request, slug string, detail issue.Detail, event *issue.EventDetail, digestLink string) map[fixprompt.Variable]string {
	sections := issuedigest.Describe(detail, event)
	issueURL := publicBaseURL(h.publicURL, r) + "/" + url.PathEscape(slug) + "/issues/" + strconv.FormatInt(detail.Issue.ID, 10)
	return map[fixprompt.Variable]string{
		fixprompt.VariableTitle:       sections.Title,
		fixprompt.VariableCulprit:     sections.Culprit,
		fixprompt.VariableLevel:       sections.Level,
		fixprompt.VariableMessage:     sections.Message,
		fixprompt.VariableStackTrace:  sections.StackTrace,
		fixprompt.VariableTags:        sections.Tags,
		fixprompt.VariableRelease:     sections.Release,
		fixprompt.VariableEnvironment: sections.Environment,
		fixprompt.VariableRequest:     sections.Request,
		fixprompt.VariableBreadcrumbs: sections.Breadcrumbs,
		fixprompt.VariableIssueURL:    issueURL,
		fixprompt.VariableDigestLink:  digestLink,
	}
}

func (h *FixPromptHandler) resolveProject(w http.ResponseWriter, r *http.Request) (project.Project, bool) {
	scope, ok := scopeOrRefuse(w, r)
	if !ok {
		return project.Project{}, false
	}
	return resolveProjectInScope(w, r, scope, r.PathValue("slug"), h.projects, h.reportError)
}

func (h *FixPromptHandler) writeSettingError(w http.ResponseWriter, operation string, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, project.ErrNotFound):
		writeError(w, http.StatusNotFound, "project not found")
	default:
		h.reportError(fmt.Errorf("%s: %w", operation, err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
	return false
}

func templateFromRequest(raw json.RawMessage) (*string, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	if string(raw) == jsonNull {
		return nil, true
	}
	var template string
	if err := json.Unmarshal(raw, &template); err != nil {
		return nil, false
	}
	return &template, true
}

func toFixPromptView(setting fixprompt.Setting) fixPromptView {
	return fixPromptView{
		Template:          setting.Template,
		DefaultTemplate:   fixprompt.DefaultTemplate,
		Custom:            setting.Custom,
		Variables:         fixprompt.Variables(),
		MaxTemplateLength: fixprompt.MaxTemplateRunes,
	}
}
