package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/inboundfilter"
	"github.com/ramilS/faultline/internal/project"
)

type stubInboundFilterService struct {
	InboundFilterService
	overview    inboundfilter.Overview
	err         error
	updateCalls int
	lastUpdate  inboundfilter.Config
}

func (s *stubInboundFilterService) Get(context.Context, int64) (inboundfilter.Overview, error) {
	return s.overview, s.err
}

func (s *stubInboundFilterService) Update(_ context.Context, _ int64, config inboundfilter.Config) (inboundfilter.Overview, error) {
	s.updateCalls++
	s.lastUpdate = config
	if s.err != nil {
		return inboundfilter.Overview{}, s.err
	}
	normalized, err := inboundfilter.Normalize(config)
	if err != nil {
		return inboundfilter.Overview{}, err
	}
	return inboundfilter.Overview{Config: normalized}, nil
}

func inboundFiltersRequest(method, body string) *http.Request {
	request := httptest.NewRequest(method, "/api/v1/projects/web/inbound-filters", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.SetPathValue("slug", "web")
	return request.WithContext(access.ContextWithScope(request.Context(), access.Unrestricted()))
}

func newInboundFilterHandler(service InboundFilterService, projects ProjectResolver, reported *errorRecorder) *InboundFilterHandler {
	return NewInboundFilterHandler(service, projects, Options{ReportError: func(err error) { reported.err = err }})
}

func TestGetInboundFiltersListsEveryPresetWithDropCounts(t *testing.T) {
	droppedAt := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	service := &stubInboundFilterService{overview: inboundfilter.Overview{
		Config: inboundfilter.Config{
			Presets: []inboundfilter.PresetID{inboundfilter.PresetCrawlers},
			Rules:   []inboundfilter.Rule{{ID: "0123456789abcdef", Kind: inboundfilter.KindRelease, Mode: inboundfilter.ModeGlob, Pattern: "web@1.*"}},
		},
		Drops: map[string]inboundfilter.DropStat{
			"preset:crawlers":       {Dropped: 3, LastDroppedAt: droppedAt},
			"rule:0123456789abcdef": {Dropped: 1, LastDroppedAt: droppedAt},
		},
	}}
	var reported errorRecorder
	recorder := httptest.NewRecorder()
	newInboundFilterHandler(service, &stubGroupingRuleProjects{project: project.Project{ID: 5}}, &reported).
		Get(recorder, inboundFiltersRequest(http.MethodGet, ""))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	var body struct {
		Presets []map[string]any `json:"presets"`
		Rules   []map[string]any `json:"rules"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Presets) != 3 {
		t.Fatalf("presets = %v, want the whole catalogue", body.Presets)
	}
	byID := map[string]map[string]any{}
	for _, preset := range body.Presets {
		byID[preset["id"].(string)] = preset
		for _, key := range []string{"name", "description", "enabled", "dropped", "last_dropped_at"} {
			if _, ok := preset[key]; !ok {
				t.Fatalf("preset %v has no %q", preset, key)
			}
		}
	}
	crawlers, scriptError := byID["crawlers"], byID["script_error"]
	if crawlers["enabled"] != true || crawlers["dropped"] != float64(3) || crawlers["last_dropped_at"] != "2026-12-05T10:00:00Z" {
		t.Fatalf("crawlers = %v", crawlers)
	}
	if scriptError["enabled"] != false || scriptError["dropped"] != float64(0) || scriptError["last_dropped_at"] != nil {
		t.Fatalf("script_error = %v", scriptError)
	}
	want := map[string]any{"id": "0123456789abcdef", "kind": "release", "mode": "glob", "pattern": "web@1.*", "dropped": float64(1), "last_dropped_at": "2026-12-05T10:00:00Z"}
	if len(body.Rules) != 1 || len(body.Rules[0]) != len(want) {
		t.Fatalf("rules = %v", body.Rules)
	}
	for key, value := range want {
		if body.Rules[0][key] != value {
			t.Fatalf("rule %q = %v, want %v", key, body.Rules[0][key], value)
		}
	}
}

func TestUpdateInboundFiltersStoresTheConfig(t *testing.T) {
	service := &stubInboundFilterService{}
	var reported errorRecorder
	recorder := httptest.NewRecorder()
	newInboundFilterHandler(service, &stubGroupingRuleProjects{project: project.Project{ID: 5}}, &reported).
		Update(recorder, inboundFiltersRequest(http.MethodPut, `{"presets":["script_error"],"rules":[{"kind":"message","mode":"regex","pattern":"^boom"}]}`))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if len(service.lastUpdate.Presets) != 1 || service.lastUpdate.Presets[0] != inboundfilter.PresetScriptError ||
		len(service.lastUpdate.Rules) != 1 || service.lastUpdate.Rules[0].Pattern != "^boom" {
		t.Fatalf("stored %+v", service.lastUpdate)
	}
	if !strings.Contains(recorder.Body.String(), `"kind":"message","mode":"regex","pattern":"^boom"`) {
		t.Fatalf("body = %s", recorder.Body.String())
	}
}

func TestUpdateInboundFiltersRefusals(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		err    error
		status int
	}{
		{"missing rules", `{"presets":[]}`, nil, http.StatusBadRequest},
		{"missing presets", `{"rules":[]}`, nil, http.StatusBadRequest},
		{"invalid regex", `{"presets":[],"rules":[{"kind":"message","mode":"regex","pattern":"("}]}`, nil, http.StatusBadRequest},
		{"unknown preset", `{"presets":["everything"],"rules":[]}`, nil, http.StatusBadRequest},
		{"project gone", `{"presets":[],"rules":[]}`, project.ErrNotFound, http.StatusNotFound},
		{"store down", `{"presets":[],"rules":[]}`, context.DeadlineExceeded, http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var reported errorRecorder
			recorder := httptest.NewRecorder()
			newInboundFilterHandler(&stubInboundFilterService{err: tc.err}, &stubGroupingRuleProjects{project: project.Project{ID: 5}}, &reported).
				Update(recorder, inboundFiltersRequest(http.MethodPut, tc.body))
			if recorder.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, tc.status, recorder.Body.String())
			}
			if tc.status == http.StatusInternalServerError && !errors.Is(reported.err, tc.err) {
				t.Fatalf("reported = %v", reported.err)
			}
		})
	}
}
