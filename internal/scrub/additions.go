package scrub

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

type Additions struct {
	Rules       []Rule
	ExtraFields []string
}

func (s *Service) Add(ctx context.Context, projectID int64, additions Additions) (before, after Config, err error) {
	before, after, err = s.repository.Edit(ctx, projectID, func(current Config) (Config, error) {
		widened := current
		widened.Rules = appendNewRules(current.Rules, additions.Rules)
		widened.ExtraFields = slices.Concat(current.ExtraFields, additions.ExtraFields)
		return widened.Normalize()
	})
	if err != nil {
		return Config{}, Config{}, fmt.Errorf("add data scrubbing: %w", err)
	}
	return before, after, nil
}

func (s *Service) AddGlobal(ctx context.Context, rules []Rule) (before, after []Rule, err error) {
	before, after, err = s.repository.EditGlobalRules(ctx, func(current []Rule) ([]Rule, error) {
		return NormalizeRules(appendNewRules(current, rules))
	})
	if err != nil {
		return nil, nil, fmt.Errorf("add global scrubbing rules: %w", err)
	}
	return before, after, nil
}

func appendNewRules(current, added []Rule) []Rule {
	rules := slices.Clone(current)
	for _, rule := range added {
		rule.Name = strings.TrimSpace(rule.Name)
		rule.Description = strings.TrimSpace(rule.Description)
		sameEffect := func(existing Rule) bool {
			existing.AfterBuiltIns = rule.AfterBuiltIns
			return existing == rule
		}
		if !slices.ContainsFunc(rules, sameEffect) {
			rules = append(rules, rule)
		}
	}
	return rules
}
