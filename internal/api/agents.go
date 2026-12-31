package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/ramilS/faultline/internal/agent"
	"github.com/ramilS/faultline/internal/apitoken"
)

const agentBodyLimit = 16 << 10

type AgentService interface {
	List(ctx context.Context) ([]agent.Agent, error)
	Create(ctx context.Context, actorID int64, name string, projectIDs []int64) (agent.Agent, error)
	IssueToken(ctx context.Context, actorID, agentID int64, input apitoken.NewToken) (apitoken.Token, string, error)
	RevokeToken(ctx context.Context, actorID, agentID, tokenID int64) error
}

type AgentHandler struct {
	service     AgentService
	reportError func(error)
}

func NewAgentHandler(service AgentService, options Options) *AgentHandler {
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &AgentHandler{service: service, reportError: reportError}
}

type agentProjectResponse struct {
	ID   int64  `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type agentResponse struct {
	ID            int64                  `json:"id"`
	Name          string                 `json:"name"`
	Email         string                 `json:"email"`
	CreatedAt     string                 `json:"created_at"`
	DeactivatedAt *string                `json:"deactivated_at"`
	Projects      []agentProjectResponse `json:"projects"`
	Tokens        []apiTokenResponse     `json:"tokens"`
}

type agentsResponse struct {
	Agents []agentResponse `json:"agents"`
}

type agentEnvelope struct {
	Agent agentResponse `json:"agent"`
}

type createAgentRequest struct {
	Name       string  `json:"name"`
	ProjectIDs []int64 `json:"project_ids"`
}

func (h *AgentHandler) List(w http.ResponseWriter, r *http.Request) {
	agents, err := h.service.List(r.Context())
	if !h.applyAgentError(w, "list agents", err) {
		return
	}
	items := make([]agentResponse, 0, len(agents))
	for _, current := range agents {
		items = append(items, toAgentResponse(current))
	}
	writeJSON(w, http.StatusOK, agentsResponse{Agents: items})
}

func (h *AgentHandler) Create(w http.ResponseWriter, r *http.Request) {
	actor, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var input createAgentRequest
	if !decodeAgentBody(w, r, &input) {
		return
	}
	created, err := h.service.Create(r.Context(), actor.ID, input.Name, input.ProjectIDs)
	if !h.applyAgentError(w, "create agent", err) {
		return
	}
	writeJSON(w, http.StatusCreated, agentEnvelope{Agent: toAgentResponse(created)})
}

func (h *AgentHandler) CreateToken(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	actor, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	agentID, ok := agentPathID(w, r, "id")
	if !ok {
		return
	}
	var input createAPITokenRequest
	if !decodeAgentBody(w, r, &input) {
		return
	}
	lifetime, ok := input.lifetime()
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid api token lifetime")
		return
	}
	token, raw, err := h.service.IssueToken(r.Context(), actor.ID, agentID, apitoken.NewToken{Name: input.Name, Lifetime: lifetime, Scope: input.scope()})
	if !h.applyAgentError(w, "issue agent token", err) {
		return
	}
	writeJSON(w, http.StatusCreated, createAPITokenResponse{Token: toAPITokenResponse(token), RawToken: raw})
}

func (h *AgentHandler) RevokeToken(w http.ResponseWriter, r *http.Request) {
	actor, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	agentID, ok := agentPathID(w, r, "id")
	if !ok {
		return
	}
	tokenID, ok := agentPathID(w, r, "token_id")
	if !ok {
		return
	}
	if !h.applyAgentError(w, "revoke agent token", h.service.RevokeToken(r.Context(), actor.ID, agentID, tokenID)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decodeAgentBody(w http.ResponseWriter, r *http.Request, target any) bool {
	if !declaredJSONBody(r) || decodeSingleJSON(w, r, agentBodyLimit, target) != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return false
	}
	return true
}

func agentPathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	return id, true
}

func (h *AgentHandler) applyAgentError(w http.ResponseWriter, operation string, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, agent.ErrNotFound):
		writeError(w, http.StatusNotFound, "agent not found")
	case errors.Is(err, apitoken.ErrNotFound):
		writeError(w, http.StatusNotFound, "api token not found")
	case errors.Is(err, agent.ErrDisabled):
		writeError(w, http.StatusConflict, "enable the agent before issuing a token")
	case errors.Is(err, agent.ErrInvalidName):
		writeError(w, http.StatusBadRequest, agent.ErrInvalidName.Error())
	case errors.Is(err, agent.ErrNoProjects):
		writeError(w, http.StatusBadRequest, "choose at least one project")
	case errors.Is(err, agent.ErrUnknownProject):
		writeError(w, http.StatusBadRequest, "unknown project id")
	case errors.Is(err, apitoken.ErrInvalidLifetime):
		writeError(w, http.StatusBadRequest, "invalid api token lifetime")
	case errors.Is(err, apitoken.ErrInvalidName), errors.Is(err, apitoken.ErrInvalidScope):
		writeError(w, http.StatusBadRequest, "invalid api token")
	default:
		h.reportError(fmt.Errorf("%s: %w", operation, err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
	return false
}

func toAgentResponse(source agent.Agent) agentResponse {
	projects := make([]agentProjectResponse, 0, len(source.Projects))
	for _, project := range source.Projects {
		projects = append(projects, agentProjectResponse(project))
	}
	tokens := make([]apiTokenResponse, 0, len(source.Tokens))
	for _, token := range source.Tokens {
		tokens = append(tokens, toAPITokenResponse(token))
	}
	return agentResponse{
		ID:            source.User.ID,
		Name:          source.User.Name,
		Email:         source.User.Email,
		CreatedAt:     source.User.CreatedAt.Format(time.RFC3339),
		DeactivatedAt: formatOptionalTime(source.User.DeactivatedAt),
		Projects:      projects,
		Tokens:        tokens,
	}
}
