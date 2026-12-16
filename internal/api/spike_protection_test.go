package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/spike"
)

type stubSpikeProtectionService struct {
	SpikeProtectionService
	status     spike.Status
	lastUpdate *spike.Override
}

func (s *stubSpikeProtectionService) Get(context.Context, int64) (spike.Status, error) {
	return s.status, nil
}

func (s *stubSpikeProtectionService) Update(_ context.Context, _ int64, override spike.Override) (spike.Status, error) {
	s.lastUpdate = &override
	if err := override.Validate(); err != nil {
		return spike.Status{}, err
	}
	return s.status, nil
}

func spikeProtectionHTTPRequest(method, body string) *http.Request {
	request := httptest.NewRequest(method, "/api/v1/projects/web/spike-protection", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.SetPathValue("slug", "web")
	return request.WithContext(access.ContextWithScope(request.Context(), access.Unrestricted()))
}

func newSpikeProtectionHandler(service SpikeProtectionService) *SpikeProtectionHandler {
	return NewSpikeProtectionHandler(service, &stubGroupingRuleProjects{project: project.Project{ID: 5}}, Options{})
}

func TestGetSpikeProtectionWireShape(t *testing.T) {
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	floor, baseline := 500, int64(87)
	service := &stubSpikeProtectionService{status: spike.Status{
		Override:       spike.Override{FloorPerHour: &floor},
		Defaults:       spike.Settings{Enabled: true, Multiplier: 10, FloorPerHour: 1000},
		Effective:      spike.Settings{Enabled: true, Multiplier: 10, FloorPerHour: 500},
		Baseline:       spike.Baseline{PerHour: 87.4, Known: true},
		LimitPerHour:   874,
		EventsInWindow: 900,
		Spikes: []spike.Record{{
			StartedAt: at, LastDroppedAt: at.Add(10 * time.Minute), Dropped: 26, LimitPerHour: 874, BaselinePerHour: &baseline,
		}},
		CheckedAt: at.Add(20 * time.Minute),
	}}
	recorder := httptest.NewRecorder()

	newSpikeProtectionHandler(service).Get(recorder, spikeProtectionHTTPRequest(http.MethodGet, ""))

	want := `{"enabled":null,"multiplier":null,"floor_per_hour":500,` +
		`"defaults":{"enabled":true,"multiplier":10,"floor_per_hour":1000},` +
		`"effective":{"enabled":true,"multiplier":10,"floor_per_hour":500},` +
		`"baseline_per_hour":87,"limit_per_hour":874,"events_last_hour":900,` +
		`"spikes":[{"started_at":"2026-12-05T10:00:00Z","last_dropped_at":"2026-12-05T10:10:00Z","ended_at":null,"active":true,` +
		`"dropped":26,"limit_per_hour":874,"baseline_per_hour":87}]}`
	if recorder.Code != http.StatusOK || strings.TrimSpace(recorder.Body.String()) != want {
		t.Fatalf("response = %d %s\nwant %s", recorder.Code, recorder.Body.String(), want)
	}
}

func TestUpdateSpikeProtectionStoresTheProjectValues(t *testing.T) {
	service := &stubSpikeProtectionService{}
	recorder := httptest.NewRecorder()

	newSpikeProtectionHandler(service).Update(recorder, spikeProtectionHTTPRequest(http.MethodPut, `{"enabled":false,"multiplier":20,"floor_per_hour":null}`))

	got := service.lastUpdate
	if recorder.Code != http.StatusOK || got == nil || got.Enabled == nil || *got.Enabled || got.Multiplier == nil || *got.Multiplier != 20 || got.FloorPerHour != nil {
		t.Fatalf("response = %d %s, service got %+v", recorder.Code, recorder.Body.String(), got)
	}
}

func TestUpdateSpikeProtectionRefusesAnOutOfRangeValue(t *testing.T) {
	recorder := httptest.NewRecorder()

	newSpikeProtectionHandler(&stubSpikeProtectionService{}).Update(recorder, spikeProtectionHTTPRequest(http.MethodPut, `{"multiplier":1}`))

	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "multiplier must be between 2 and 1000") {
		t.Fatalf("response = %d %s, want 400 naming the range", recorder.Code, recorder.Body.String())
	}
}
