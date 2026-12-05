package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/ramilS/faultline/internal/alloweddomains"
	"github.com/ramilS/faultline/internal/project"
)

type allowedDomainsRequest struct {
	AllowedDomains []string `json:"allowed_domains"`
}

func (h *ProjectHandler) UpdateAllowedDomains(w http.ResponseWriter, r *http.Request) {
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	var input allowedDomainsRequest
	if err := decodeSingleJSON(w, r, projectBodyLimit, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if input.AllowedDomains == nil {
		writeError(w, http.StatusBadRequest, "allowed_domains is required")
		return
	}
	updated, err := h.service.UpdateAllowedDomains(r.Context(), r.PathValue("slug"), input.AllowedDomains)
	h.writeProjectUpdate(w, "update allowed domains", updated, err, alloweddomains.ErrInvalid)
}

type eventRateLimitRequest struct {
	EventRateLimitPerMinute json.RawMessage `json:"event_rate_limit_per_minute"`
}

func (h *ProjectHandler) UpdateEventRateLimit(w http.ResponseWriter, r *http.Request) {
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	var input eventRateLimitRequest
	if err := decodeSingleJSON(w, r, projectBodyLimit, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if input.EventRateLimitPerMinute == nil {
		writeError(w, http.StatusBadRequest, "event_rate_limit_per_minute is required; null removes the limit")
		return
	}
	var perMinute *int
	if err := json.Unmarshal(input.EventRateLimitPerMinute, &perMinute); err != nil {
		writeError(w, http.StatusBadRequest, project.ErrInvalidEventRateLimit.Error())
		return
	}
	updated, err := h.service.UpdateEventRateLimit(r.Context(), r.PathValue("slug"), perMinute)
	h.writeProjectUpdate(w, "update event rate limit", updated, err, project.ErrInvalidEventRateLimit)
}

// writeProjectUpdate answers a project settings update, mapping invalid, a
// validation error of the setting, to 400 with its message.
func (h *ProjectHandler) writeProjectUpdate(w http.ResponseWriter, operation string, updated project.Project, err, invalid error) {
	switch {
	case errors.Is(err, invalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, project.ErrNotFound):
		writeError(w, http.StatusNotFound, "project not found")
	case err != nil:
		h.reportError(fmt.Errorf("%s: %w", operation, err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	default:
		writeJSON(w, http.StatusOK, projectEnvelope{Project: toProjectResponse(updated)})
	}
}

func nonNilDomains(domains []string) []string {
	if domains == nil {
		return []string{}
	}
	return domains
}
