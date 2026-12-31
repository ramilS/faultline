package api

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ramilS/faultline/internal/markdown"
	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/tracker"
)

type mcpTracker struct {
	ID              int64            `json:"id"`
	Name            string           `json:"name"`
	Kind            string           `json:"kind"`
	Target          string           `json:"target"`
	HasSecret       bool             `json:"has_secret"`
	HasBodyTemplate bool             `json:"has_body_template"`
	HeaderNames     []string         `json:"header_names"`
	Settings        trackerSettings  `json:"settings"`
	Enabled         bool             `json:"enabled"`
	AllProjects     bool             `json:"all_projects"`
	Projects        mcpItems[string] `json:"projects"`
}

func toMCPTracker(integration tracker.Integration) mcpTracker {
	return mcpTracker{
		ID: integration.ID, Name: integration.Name, Kind: string(integration.Kind),
		Target: shownTrackerURL(integration.Kind, integration.Target), HasSecret: integration.HasSecret,
		HasBodyTemplate: integration.BodyTemplate != "", HeaderNames: append([]string{}, integration.HeaderNames...),
		Settings: toTrackerSettings(integration.Settings), Enabled: integration.Enabled,
		AllProjects: integration.AllProjects, Projects: wholeList(integration.Projects),
	}
}

func (i mcpTracker) withCutProjects() mcpTracker {
	i.Projects = i.Projects.cut()
	return i
}

// shownTrackerURL masks the URL of a custom tracker, which can be a webhook
// with its credential inside. tracker.Service accepts no query or password in
// the address of a known tracker.
func shownTrackerURL(kind tracker.Kind, target string) string {
	if kind == tracker.KindHTTP {
		return maskedURL(target)
	}
	return target
}

func trackerLabel(integration tracker.Integration) string {
	return fmt.Sprintf("tracker integration %s (id %d, %s at %s)", markdown.Inline(integration.Name), integration.ID, integration.Kind,
		markdown.Inline(shownTrackerURL(integration.Kind, integration.Target)))
}

type trackerSetting struct{ name, value string }

func textTrackerSettings(settings trackerSettings) []trackerSetting {
	return []trackerSetting{
		{"team", settings.Team},
		{"repository", settings.Repository},
		{"project in the tracker", settings.Project},
		{"issue type", settings.IssueType},
		{"email", settings.Email},
		{"method", settings.Method},
		{"id pointer", settings.IDPointer},
		{"url pointer", settings.URLPointer},
		{"url template", settings.URLTemplate},
	}
}

func (i mcpTracker) text() string {
	parts := []string{fmt.Sprintf("%s (id %d): %s at %s, %s", markdown.Inline(i.Name), i.ID, i.Kind, markdown.Inline(i.Target), onOff(i.Enabled))}
	for _, setting := range textTrackerSettings(i.Settings) {
		if setting.value != "" {
			parts = append(parts, setting.name+" "+markdown.Inline(setting.value))
		}
	}
	if len(i.Settings.Labels) > 0 {
		parts = append(parts, "labels "+inlineList(wholeList(i.Settings.Labels), noValue))
	}
	if i.AllProjects {
		parts = append(parts, "serves every project")
	} else if i.Projects.Total > 0 {
		parts = append(parts, "serves "+inlineList(i.Projects, noValue))
	}
	return strings.Join(parts, "; ")
}

type mcpTrackers struct {
	Integrations         mcpItems[mcpTracker] `json:"integrations"`
	InstanceIntegrations mcpItems[mcpTracker] `json:"instance_integrations"`
	URL                  string               `json:"url,omitempty"`
}

func (s mcpTrackers) lines() []string {
	lines := itemLines(s.Integrations, "no integration of its own", mcpTracker.text)
	if s.InstanceIntegrations.Total == 0 {
		return lines
	}
	return append(lines, itemLines(s.InstanceIntegrations, "", func(integration mcpTracker) string {
		return "integration for all projects " + integration.text()
	})...)
}

func (t mcpTools) trackerViews(ctx context.Context, scopeID int64) ([]mcpTracker, error) {
	integrations, err := t.handler.dependencies.Trackers.List(ctx, scopeID)
	if err != nil {
		return nil, err
	}
	return wholeMapped(integrations, toMCPTracker).Items, nil
}

func (t mcpTools) projectTrackers(ctx context.Context, current project.Project) (mcpTrackers, error) {
	own, err := t.trackerViews(ctx, current.ID)
	if err != nil {
		return mcpTrackers{}, err
	}
	instance, err := t.trackerViews(ctx, tracker.InstanceScope)
	if err != nil {
		return mcpTrackers{}, err
	}
	serving := slices.DeleteFunc(instance, func(integration mcpTracker) bool {
		return !integration.AllProjects && !slices.Contains(integration.Projects.Items, current.Slug)
	})
	return mcpTrackers{
		Integrations: wholeList(own), InstanceIntegrations: wholeList(serving), URL: t.links().settings(current.Slug, pageTrackers),
	}, nil
}
