package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/spike"
)

const spikeProtectionBodyLimit = 4 << 10

type SpikeProtectionService interface {
	Get(ctx context.Context, projectID int64) (spike.Status, error)
	Update(ctx context.Context, projectID int64, override spike.Override) (spike.Status, error)
	Edit(ctx context.Context, projectID int64, edit spike.Edit) (spike.Change, error)
}

type SpikeProtectionHandler struct {
	service     SpikeProtectionService
	projects    ProjectResolver
	reportError func(error)
}

func NewSpikeProtectionHandler(service SpikeProtectionService, projects ProjectResolver, options Options) *SpikeProtectionHandler {
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &SpikeProtectionHandler{service: service, projects: projects, reportError: reportError}
}

type spikeProtectionRequest struct {
	Enabled      *bool `json:"enabled"`
	Multiplier   *int  `json:"multiplier"`
	FloorPerHour *int  `json:"floor_per_hour"`
}

type spikeSettingsView struct {
	Enabled      bool `json:"enabled"`
	Multiplier   int  `json:"multiplier"`
	FloorPerHour int  `json:"floor_per_hour"`
}

type spikeView struct {
	StartedAt       time.Time  `json:"started_at"`
	LastDroppedAt   time.Time  `json:"last_dropped_at"`
	EndedAt         *time.Time `json:"ended_at"`
	Active          bool       `json:"active"`
	Dropped         int64      `json:"dropped"`
	LimitPerHour    int64      `json:"limit_per_hour"`
	BaselinePerHour *int64     `json:"baseline_per_hour"`
}

type spikeProtectionView struct {
	spikeProtectionRequest
	Defaults        spikeSettingsView `json:"defaults"`
	Effective       spikeSettingsView `json:"effective"`
	BaselinePerHour *int64            `json:"baseline_per_hour"`
	LimitPerHour    int64             `json:"limit_per_hour"`
	EventsLastHour  int64             `json:"events_last_hour"`
	Spikes          []spikeView       `json:"spikes"`
}

func (h *SpikeProtectionHandler) Get(w http.ResponseWriter, r *http.Request) {
	projectID, ok := h.resolve(w, r)
	if !ok {
		return
	}
	status, err := h.service.Get(r.Context(), projectID)
	h.write(w, "get spike protection", status, err)
}

func (h *SpikeProtectionHandler) Update(w http.ResponseWriter, r *http.Request) {
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	var input spikeProtectionRequest
	if err := decodeSingleJSON(w, r, spikeProtectionBodyLimit, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	projectID, ok := h.resolve(w, r)
	if !ok {
		return
	}
	status, err := h.service.Update(r.Context(), projectID, spike.Override{
		Enabled: input.Enabled, Multiplier: input.Multiplier, FloorPerHour: input.FloorPerHour,
	})
	h.write(w, "update spike protection", status, err)
}

func (h *SpikeProtectionHandler) resolve(w http.ResponseWriter, r *http.Request) (int64, bool) {
	scope, ok := scopeOrRefuse(w, r)
	if !ok {
		return 0, false
	}
	resolved, ok := resolveProjectInScope(w, r, scope, r.PathValue("slug"), h.projects, h.reportError)
	if !ok {
		return 0, false
	}
	return resolved.ID, true
}

func (h *SpikeProtectionHandler) write(w http.ResponseWriter, operation string, status spike.Status, err error) {
	switch {
	case errors.Is(err, spike.ErrInvalidSettings):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, project.ErrNotFound):
		writeError(w, http.StatusNotFound, "project not found")
	case err != nil:
		h.reportError(fmt.Errorf("%s: %w", operation, err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	default:
		writeJSON(w, http.StatusOK, toSpikeProtectionView(status))
	}
}

func toSpikeProtectionView(status spike.Status) spikeProtectionView {
	spikes := make([]spikeView, 0, len(status.Spikes))
	for _, record := range status.Spikes {
		spikes = append(spikes, spikeView{
			StartedAt: record.StartedAt, LastDroppedAt: record.LastDroppedAt, EndedAt: record.EndedAt,
			Active: record.Active(status.CheckedAt), Dropped: record.Dropped,
			LimitPerHour: record.LimitPerHour, BaselinePerHour: record.BaselinePerHour,
		})
	}
	return spikeProtectionView{
		Enabled:         status.Override.Enabled,
		Multiplier:      status.Override.Multiplier,
		FloorPerHour:    status.Override.FloorPerHour,
		Defaults:        spikeSettingsView(status.Defaults),
		Effective:       spikeSettingsView(status.Effective),
		BaselinePerHour: status.Baseline.RoundedPerHour(),
		LimitPerHour:    status.LimitPerHour,
		EventsLastHour:  status.EventsInWindow,
		Spikes:          spikes,
	}
}
