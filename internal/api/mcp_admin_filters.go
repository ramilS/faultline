package api

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ramilS/faultline/internal/inboundfilter"
	"github.com/ramilS/faultline/internal/spike"
)

func addInboundFilterTool(server *mcp.Server, tools mcpTools) {
	mcp.AddTool(server, &mcp.Tool{
		Name: "set_inbound_filters",
		Description: "Turn a project's built-in inbound filters on or off and add or remove its own filter rules. " +
			"An event a filter matches is dropped for good before it is stored: tell the user what a new filter will drop. " +
			"Filters you do not name stay as they are.",
		Annotations: destructiveTool(),
	}, tools.setInboundFilters)
}

func addSpikeProtectionTool(server *mcp.Server, tools mcpTools) {
	mcp.AddTool(server, &mcp.Tool{
		Name: "set_spike_protection",
		Description: "Change a project's spike protection, which drops error events above a limit derived from its usual hourly rate. " +
			"A field you omit stays as it is; reset returns all of them to the defaults for all projects.",
		Annotations: additiveTool(),
	}, tools.setSpikeProtection)
}

type mcpInboundRuleInput struct {
	Kind    string `json:"kind" jsonschema:"error_type, message, release, user_agent or environment"`
	Mode    string `json:"mode,omitempty" jsonschema:"glob (default): exact, prefix*, *suffix or *contains*, case-sensitive; or regex: RE2, matched anywhere"`
	Pattern string `json:"pattern"`
}

type mcpPresetsEdit struct {
	Enable  []string `json:"enable,omitempty" jsonschema:"script_error, browser_extensions or crawlers"`
	Disable []string `json:"disable,omitempty"`
}

type mcpInboundRulesEdit struct {
	Add    []mcpInboundRuleInput `json:"add,omitempty"`
	Remove []string              `json:"remove,omitempty" jsonschema:"rule ids from get_project_settings"`
}

type setInboundFiltersInput struct {
	Project string               `json:"project" jsonschema:"project slug from list_projects"`
	Presets *mcpPresetsEdit      `json:"presets,omitempty"`
	Rules   *mcpInboundRulesEdit `json:"rules,omitempty"`
}

func (input setInboundFiltersInput) edit() inboundfilter.Edit {
	var edit inboundfilter.Edit
	if input.Presets != nil {
		for _, id := range input.Presets.Enable {
			edit.EnablePresets = append(edit.EnablePresets, inboundfilter.PresetID(id))
		}
		for _, id := range input.Presets.Disable {
			edit.DisablePresets = append(edit.DisablePresets, inboundfilter.PresetID(id))
		}
	}
	if input.Rules != nil {
		edit.RemoveRuleIDs = input.Rules.Remove
		for _, rule := range input.Rules.Add {
			mode := inboundfilter.Mode(rule.Mode)
			if mode == "" {
				mode = inboundfilter.ModeGlob
			}
			edit.AddRules = append(edit.AddRules, inboundfilter.Rule{Kind: inboundfilter.Kind(rule.Kind), Mode: mode, Pattern: rule.Pattern})
		}
	}
	return edit
}

func (t mcpTools) setInboundFilters(ctx context.Context, _ *mcp.CallToolRequest, input setInboundFiltersInput) (*mcp.CallToolResult, mcpProjectChangeOutput, error) {
	edit := input.edit()
	if len(edit.EnablePresets)+len(edit.DisablePresets)+len(edit.AddRules)+len(edit.RemoveRuleIDs) == 0 {
		return mcpRefusal[mcpProjectChangeOutput](errors.New("nothing to update: name presets to enable or disable, or rules to add or remove"))
	}
	current, err := t.findProject(ctx, input.Project)
	if err != nil {
		return mcpRefusal[mcpProjectChangeOutput](err)
	}
	before, after, err := t.handler.dependencies.InboundFilters.Edit(ctx, current.ID, edit)
	if err != nil {
		return mcpRefusal[mcpProjectChangeOutput](t.settingsError("set inbound filters", err))
	}
	var changes changeLog
	changes.list("presets", presetNames(before.Presets), presetNames(after.Presets))
	changes.list("rules", inboundRuleNames(before.Rules), inboundRuleNames(after.Rules))
	link := t.links().settings(current.Slug, pageFilters)
	return mcpText(changes.report("inbound filters of "+projectLabel(current), link)), mcpProjectChangeOutput{Project: current.Slug, Changes: changes.orEmpty(), URL: link}, nil
}

func presetNames(ids []inboundfilter.PresetID) []string {
	names := make([]string, len(ids))
	for index, id := range ids {
		names[index] = string(id)
	}
	return names
}

func inboundRuleNames(rules []inboundfilter.Rule) []string {
	names := make([]string, len(rules))
	for index, rule := range rules {
		names[index] = inboundRuleName(rule)
	}
	return names
}

func inboundRuleName(rule inboundfilter.Rule) string {
	return fmt.Sprintf("%s %s %s (id %s)", rule.Kind, rule.Mode, rule.Pattern, rule.ID)
}

type setSpikeProtectionInput struct {
	Project      string `json:"project" jsonschema:"project slug from list_projects"`
	Enabled      *bool  `json:"enabled,omitempty"`
	Multiplier   *int   `json:"multiplier,omitempty" jsonschema:"how many times the usual hourly rate is accepted, 2-1000"`
	FloorPerHour *int   `json:"floor_per_hour,omitempty" jsonschema:"events per hour always accepted, however low the usual rate is"`
	Reset        bool   `json:"reset,omitempty" jsonschema:"return every setting to the default for all projects; send it alone"`
}

func (t mcpTools) setSpikeProtection(ctx context.Context, _ *mcp.CallToolRequest, input setSpikeProtectionInput) (*mcp.CallToolResult, mcpProjectChangeOutput, error) {
	edit := spike.Edit{Reset: input.Reset, Enabled: input.Enabled, Multiplier: input.Multiplier, FloorPerHour: input.FloorPerHour}
	if edit == (spike.Edit{}) {
		return mcpRefusal[mcpProjectChangeOutput](errors.New("nothing to update: set enabled, multiplier, floor_per_hour or reset"))
	}
	current, err := t.findProject(ctx, input.Project)
	if err != nil {
		return mcpRefusal[mcpProjectChangeOutput](err)
	}
	change, err := t.handler.dependencies.SpikeProtection.Edit(ctx, current.ID, edit)
	if err != nil {
		return mcpRefusal[mcpProjectChangeOutput](t.settingsError("set spike protection", err))
	}
	var changes changeLog
	changes.value("enabled", overrideText(change.Before.Enabled, change.Defaults.Enabled, onOff), overrideText(change.After.Enabled, change.Defaults.Enabled, onOff))
	changes.value("multiplier", overrideText(change.Before.Multiplier, change.Defaults.Multiplier, strconv.Itoa), overrideText(change.After.Multiplier, change.Defaults.Multiplier, strconv.Itoa))
	changes.value("floor per hour", overrideText(change.Before.FloorPerHour, change.Defaults.FloorPerHour, strconv.Itoa), overrideText(change.After.FloorPerHour, change.Defaults.FloorPerHour, strconv.Itoa))
	link := t.links().settings(current.Slug, pageFilters)
	return mcpText(changes.report("spike protection of "+projectLabel(current), link)), mcpProjectChangeOutput{Project: current.Slug, Changes: changes.orEmpty(), URL: link}, nil
}

func overrideText[T any](override *T, instanceDefault T, format func(T) string) string {
	if override == nil {
		return format(instanceDefault) + " (default for all projects)"
	}
	return format(*override)
}
