// Package inboundfilter decides which incoming events a project drops before
// grouping and storage: built-in presets against browser noise and the
// project's own rules.
package inboundfilter

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ramilS/faultline/internal/grouping"
)

const (
	MaxRules        = 50
	MaxPatternBytes = 512
)

var ErrInvalidConfig = errors.New("invalid inbound filter configuration")

type Kind string

const (
	KindErrorType   Kind = "error_type"
	KindMessage     Kind = "message"
	KindRelease     Kind = "release"
	KindUserAgent   Kind = "user_agent"
	KindEnvironment Kind = "environment"
)

var kinds = []Kind{KindErrorType, KindMessage, KindRelease, KindUserAgent, KindEnvironment}

type Mode string

const (
	// ModeGlob is the grouping-rule pattern grammar: exact, prefix*, *suffix
	// or *contains*, case-sensitive.
	ModeGlob Mode = "glob"
	// ModeRegex is an RE2 expression that matches anywhere in the value.
	ModeRegex Mode = "regex"
)

type Rule struct {
	ID      string `json:"id"`
	Kind    Kind   `json:"kind"`
	Mode    Mode   `json:"mode"`
	Pattern string `json:"pattern"`
}

type Config struct {
	Presets []PresetID
	Rules   []Rule
}

var ruleIDPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

// Normalize validates config and returns it with presets deduplicated in
// catalogue order, patterns trimmed and an id assigned to every new rule.
// Slices are never nil.
func Normalize(config Config) (Config, error) {
	presets, err := normalizePresets(config.Presets)
	if err != nil {
		return Config{}, err
	}
	if len(config.Rules) > MaxRules {
		return Config{}, fmt.Errorf("%w: more than %d rules", ErrInvalidConfig, MaxRules)
	}
	rules := make([]Rule, 0, len(config.Rules))
	seen := make(map[string]bool, len(config.Rules))
	for index, rule := range config.Rules {
		rule.Pattern = strings.TrimSpace(rule.Pattern)
		if rule.ID == "" {
			rule.ID = newRuleID()
		}
		if !ruleIDPattern.MatchString(rule.ID) || seen[rule.ID] {
			return Config{}, fmt.Errorf("%w: rule %d: id must be unique and 16 lowercase hex characters", ErrInvalidConfig, index+1)
		}
		seen[rule.ID] = true
		if _, err := compileRule(rule); err != nil {
			return Config{}, fmt.Errorf("%w: rule %d: %w", ErrInvalidConfig, index+1, err)
		}
		rules = append(rules, rule)
	}
	return Config{Presets: presets, Rules: rules}, nil
}

func normalizePresets(ids []PresetID) ([]PresetID, error) {
	for _, id := range ids {
		if !slices.ContainsFunc(catalogue, func(preset Preset) bool { return preset.ID == id }) {
			return nil, fmt.Errorf("%w: unknown preset %q", ErrInvalidConfig, id)
		}
	}
	normalized := make([]PresetID, 0, len(ids))
	for _, preset := range catalogue {
		if slices.Contains(ids, preset.ID) {
			normalized = append(normalized, preset.ID)
		}
	}
	return normalized, nil
}

func newRuleID() string {
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	return hex.EncodeToString(raw[:])
}

type compiledRule struct {
	key   string
	kind  Kind
	match func(string) bool
}

func compileRule(rule Rule) (compiledRule, error) {
	if !slices.Contains(kinds, rule.Kind) {
		return compiledRule{}, fmt.Errorf("unknown kind %q", rule.Kind)
	}
	if rule.Pattern == "" || len(rule.Pattern) > MaxPatternBytes {
		return compiledRule{}, fmt.Errorf("pattern must be 1-%d bytes", MaxPatternBytes)
	}
	compiled := compiledRule{key: RuleKey(rule.ID), kind: rule.Kind}
	switch rule.Mode {
	case ModeGlob:
		matcher, err := grouping.ParsePattern(rule.Pattern)
		if err != nil {
			return compiledRule{}, errors.New("pattern allows '*' only at its start and end")
		}
		if matcher.Pattern == "" {
			return compiledRule{}, errors.New("pattern must not match every value")
		}
		compiled.match = matcher.Match
	case ModeRegex:
		expression, err := regexp.Compile(rule.Pattern)
		if err != nil {
			return compiledRule{}, fmt.Errorf("pattern is not valid RE2: %w", err)
		}
		if expression.MatchString("") {
			return compiledRule{}, errors.New("pattern must not match an empty string")
		}
		compiled.match = expression.MatchString
	default:
		return compiledRule{}, fmt.Errorf("unknown mode %q", rule.Mode)
	}
	return compiled, nil
}

func PresetKey(id PresetID) string { return "preset:" + string(id) }

func RuleKey(id string) string { return "rule:" + id }

func (c Config) Keys() []string {
	keys := make([]string, 0, len(c.Presets)+len(c.Rules))
	for _, preset := range c.Presets {
		keys = append(keys, PresetKey(preset))
	}
	for _, rule := range c.Rules {
		keys = append(keys, RuleKey(rule.ID))
	}
	return keys
}
