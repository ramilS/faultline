package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/ramilS/faultline/internal/inboundfilter"
	"github.com/ramilS/faultline/internal/project"
)

const inboundFiltersBodyLimit = 64 << 10

type InboundFilterService interface {
	Get(ctx context.Context, projectID int64) (inboundfilter.Overview, error)
	Update(ctx context.Context, projectID int64, config inboundfilter.Config) (inboundfilter.Overview, error)
	Edit(ctx context.Context, projectID int64, edit inboundfilter.Edit) (before, after inboundfilter.Config, err error)
}

type InboundFilterHandler struct {
	service     InboundFilterService
	projects    ProjectResolver
	reportError func(error)
}

func NewInboundFilterHandler(service InboundFilterService, projects ProjectResolver, options Options) *InboundFilterHandler {
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &InboundFilterHandler{service: service, projects: projects, reportError: reportError}
}

type inboundFilterDrops struct {
	Dropped       int64      `json:"dropped"`
	LastDroppedAt *time.Time `json:"last_dropped_at"`
}

type inboundFilterPresetView struct {
	inboundfilter.Preset
	Enabled bool `json:"enabled"`
	inboundFilterDrops
}

type inboundFilterRuleView struct {
	inboundfilter.Rule
	inboundFilterDrops
}

type inboundFiltersView struct {
	Presets []inboundFilterPresetView `json:"presets"`
	Rules   []inboundFilterRuleView   `json:"rules"`
}

type updateInboundFiltersRequest struct {
	Presets []inboundfilter.PresetID `json:"presets"`
	Rules   []inboundfilter.Rule     `json:"rules"`
}

func (h *InboundFilterHandler) Get(w http.ResponseWriter, r *http.Request) {
	scope, ok := scopeOrRefuse(w, r)
	if !ok {
		return
	}
	resolved, ok := resolveProjectInScope(w, r, scope, r.PathValue("slug"), h.projects, h.reportError)
	if !ok {
		return
	}
	overview, err := h.service.Get(r.Context(), resolved.ID)
	if errors.Is(err, project.ErrNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if err != nil {
		h.reportError(fmt.Errorf("get inbound filters: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, toInboundFiltersView(overview))
}

func (h *InboundFilterHandler) Update(w http.ResponseWriter, r *http.Request) {
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	var input updateInboundFiltersRequest
	if err := decodeSingleJSON(w, r, inboundFiltersBodyLimit, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if input.Presets == nil || input.Rules == nil {
		writeError(w, http.StatusBadRequest, "presets and rules are both required")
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
	overview, err := h.service.Update(r.Context(), resolved.ID, inboundfilter.Config{Presets: input.Presets, Rules: input.Rules})
	switch {
	case errors.Is(err, inboundfilter.ErrInvalidConfig):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, project.ErrNotFound):
		writeError(w, http.StatusNotFound, "project not found")
	case err != nil:
		h.reportError(fmt.Errorf("update inbound filters: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	default:
		writeJSON(w, http.StatusOK, toInboundFiltersView(overview))
	}
}

func toInboundFiltersView(overview inboundfilter.Overview) inboundFiltersView {
	presets := inboundfilter.Presets()
	view := inboundFiltersView{
		Presets: make([]inboundFilterPresetView, 0, len(presets)),
		Rules:   make([]inboundFilterRuleView, 0, len(overview.Config.Rules)),
	}
	enabled := make(map[inboundfilter.PresetID]bool, len(overview.Config.Presets))
	for _, id := range overview.Config.Presets {
		enabled[id] = true
	}
	for _, preset := range presets {
		view.Presets = append(view.Presets, inboundFilterPresetView{
			Preset:             preset,
			Enabled:            enabled[preset.ID],
			inboundFilterDrops: dropsView(overview.Drops[inboundfilter.PresetKey(preset.ID)]),
		})
	}
	for _, rule := range overview.Config.Rules {
		view.Rules = append(view.Rules, inboundFilterRuleView{
			Rule:               rule,
			inboundFilterDrops: dropsView(overview.Drops[inboundfilter.RuleKey(rule.ID)]),
		})
	}
	return view
}

func dropsView(stat inboundfilter.DropStat) inboundFilterDrops {
	if stat.Dropped == 0 {
		return inboundFilterDrops{}
	}
	return inboundFilterDrops{Dropped: stat.Dropped, LastDroppedAt: &stat.LastDroppedAt}
}
