package inboundfilter

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ramilS/faultline/internal/listedit"
)

type Edit struct {
	EnablePresets  []PresetID
	DisablePresets []PresetID
	AddRules       []Rule
	RemoveRuleIDs  []string
}

func (s *Service) Edit(ctx context.Context, projectID int64, edit Edit) (before, after Config, err error) {
	before, after, err = s.repository.Edit(ctx, projectID, edit.applyTo)
	if err != nil {
		return Config{}, Config{}, fmt.Errorf("edit inbound filters: %w", err)
	}
	return before, after, nil
}

func (e Edit) applyTo(current Config) (Config, error) {
	if _, err := normalizePresets(e.DisablePresets); err != nil {
		return Config{}, err
	}
	presets, err := listedit.Apply(current.Presets, e.EnablePresets, e.DisablePresets)
	if err != nil {
		return Config{}, fmt.Errorf("%w: presets: %w", ErrInvalidConfig, err)
	}
	for _, id := range e.RemoveRuleIDs {
		if !slices.ContainsFunc(current.Rules, func(rule Rule) bool { return rule.ID == id }) {
			return Config{}, fmt.Errorf("%w: the project has no rule with id %q", ErrInvalidConfig, id)
		}
	}
	rules := slices.DeleteFunc(slices.Clone(current.Rules), func(rule Rule) bool { return slices.Contains(e.RemoveRuleIDs, rule.ID) })
	for _, added := range e.AddRules {
		added.Pattern = strings.TrimSpace(added.Pattern)
		if !slices.ContainsFunc(rules, added.filtersTheSame) {
			rules = append(rules, added)
		}
	}
	return Normalize(Config{Presets: presets, Rules: rules})
}

func (r Rule) filtersTheSame(other Rule) bool {
	return r.Kind == other.Kind && r.Mode == other.Mode && r.Pattern == other.Pattern
}
