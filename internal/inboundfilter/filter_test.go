package inboundfilter

import (
	"errors"
	"strings"
	"testing"
)

func TestRuleKinds(t *testing.T) {
	cases := []struct {
		name string
		rule Rule
		hit  Event
		miss Event
	}{
		{
			name: "error type glob",
			rule: Rule{Kind: KindErrorType, Mode: ModeGlob, Pattern: "Chunk*"},
			hit:  Event{ExceptionTypes: []string{"TypeError", "ChunkLoadError"}},
			miss: Event{ExceptionTypes: []string{"TypeError"}, Message: "ChunkLoadError"},
		},
		{
			name: "message substring",
			rule: Rule{Kind: KindMessage, Mode: ModeGlob, Pattern: "*ResizeObserver loop*"},
			hit:  Event{Message: "ResizeObserver loop limit exceeded"},
			miss: Event{Message: "resizeobserver loop limit exceeded"},
		},
		{
			name: "message regex on exception value",
			rule: Rule{Kind: KindMessage, Mode: ModeRegex, Pattern: `(?i)^network ?error`},
			hit:  Event{ExceptionValues: []string{"NetworkError when attempting to fetch resource."}},
			miss: Event{ExceptionValues: []string{"Failed: NetworkError"}},
		},
		{
			name: "release exact",
			rule: Rule{Kind: KindRelease, Mode: ModeGlob, Pattern: "web@1.0.0"},
			hit:  Event{Release: "web@1.0.0"},
			miss: Event{Release: "web@1.0.01"},
		},
		{
			name: "user agent regex",
			rule: Rule{Kind: KindUserAgent, Mode: ModeRegex, Pattern: `MSIE [6-9]\.`},
			hit:  Event{UserAgent: "Mozilla/4.0 (compatible; MSIE 8.0; Windows NT 6.1)"},
			miss: Event{UserAgent: "Mozilla/5.0 (Windows NT 10.0) Chrome/120.0"},
		},
		{
			name: "environment suffix",
			rule: Rule{Kind: KindEnvironment, Mode: ModeGlob, Pattern: "*-preview"},
			hit:  Event{Environment: "pr-42-preview"},
			miss: Event{Environment: "production"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			filter := mustCompile(t, Config{Rules: []Rule{tc.rule}})
			key, dropped := filter.Match(tc.hit)
			if !dropped || !strings.HasPrefix(key, "rule:") {
				t.Fatalf("hit: Match = %q, %v", key, dropped)
			}
			if _, dropped := filter.Match(tc.miss); dropped {
				t.Fatal("miss was dropped")
			}
		})
	}
}

func TestRuleNeverMatchesAbsentField(t *testing.T) {
	filter := mustCompile(t, Config{Rules: []Rule{{Kind: KindRelease, Mode: ModeGlob, Pattern: "*1.0*"}}})
	if _, dropped := filter.Match(Event{Message: "1.0"}); dropped {
		t.Fatal("a release rule dropped an event without a release")
	}
}

func TestMatchReportsFirstFilterKey(t *testing.T) {
	normalized, err := Normalize(Config{
		Presets: []PresetID{PresetCrawlers},
		Rules: []Rule{
			{ID: "00000000000000aa", Kind: KindEnvironment, Mode: ModeGlob, Pattern: "staging"},
			{ID: "00000000000000bb", Kind: KindEnvironment, Mode: ModeGlob, Pattern: "stag*"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	filter, err := Compile(normalized)
	if err != nil {
		t.Fatal(err)
	}
	if key, _ := filter.Match(Event{Environment: "staging"}); key != "rule:00000000000000aa" {
		t.Fatalf("key = %q", key)
	}
	if key, _ := filter.Match(Event{Environment: "staging", UserAgent: "Googlebot/2.1"}); key != "preset:crawlers" {
		t.Fatalf("key = %q", key)
	}
}

func TestNilFilterDropsNothing(t *testing.T) {
	var filter *Filter
	if _, dropped := filter.Match(Event{Message: "Script error."}); dropped {
		t.Fatal("nil filter dropped an event")
	}
}

func TestNormalize(t *testing.T) {
	normalized, err := Normalize(Config{
		Presets: []PresetID{PresetCrawlers, PresetScriptError, PresetCrawlers},
		Rules:   []Rule{{Kind: KindMessage, Mode: ModeGlob, Pattern: "  boom  "}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(normalized.Presets) != 2 || normalized.Presets[0] != PresetScriptError || normalized.Presets[1] != PresetCrawlers {
		t.Fatalf("presets = %v", normalized.Presets)
	}
	rule := normalized.Rules[0]
	if rule.Pattern != "boom" || !ruleIDPattern.MatchString(rule.ID) {
		t.Fatalf("rule = %+v", rule)
	}
	again, err := Normalize(normalized)
	if err != nil || again.Rules[0].ID != rule.ID {
		t.Fatalf("an existing id was not kept: %+v, %v", again, err)
	}
	empty, err := Normalize(Config{})
	if err != nil || empty.Presets == nil || empty.Rules == nil {
		t.Fatalf("empty = %+v, %v", empty, err)
	}
}

func TestNormalizeRefusesInvalidConfig(t *testing.T) {
	valid := Rule{Kind: KindMessage, Mode: ModeGlob, Pattern: "boom"}
	tooMany := make([]Rule, MaxRules+1)
	for index := range tooMany {
		tooMany[index] = valid
	}
	withKind := func(kind Kind) Rule { rule := valid; rule.Kind = kind; return rule }
	withMode := func(mode Mode, pattern string) Rule { return Rule{Kind: KindMessage, Mode: mode, Pattern: pattern} }
	cases := map[string]Config{
		"unknown preset":    {Presets: []PresetID{"everything"}},
		"unknown kind":      {Rules: []Rule{withKind("logger")}},
		"unknown mode":      {Rules: []Rule{withMode("sql", "boom")}},
		"blank pattern":     {Rules: []Rule{withMode(ModeGlob, "   ")}},
		"long pattern":      {Rules: []Rule{withMode(ModeGlob, strings.Repeat("a", MaxPatternBytes+1))}},
		"inner wildcard":    {Rules: []Rule{withMode(ModeGlob, "a*b")}},
		"match-all glob":    {Rules: []Rule{withMode(ModeGlob, "*")}},
		"invalid regex":     {Rules: []Rule{withMode(ModeRegex, "(")}},
		"empty-match regex": {Rules: []Rule{withMode(ModeRegex, ".*")}},
		"malformed id":      {Rules: []Rule{{ID: "Not-An-Id", Kind: KindMessage, Mode: ModeGlob, Pattern: "x"}}},
		"duplicate id":      {Rules: []Rule{{ID: "0123456789abcdef", Kind: KindMessage, Mode: ModeGlob, Pattern: "x"}, {ID: "0123456789abcdef", Kind: KindMessage, Mode: ModeGlob, Pattern: "y"}}},
		"too many rules":    {Rules: tooMany},
	}
	for name, config := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Normalize(config); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("Normalize error = %v, want ErrInvalidConfig", err)
			}
		})
	}
}

func TestConfigKeys(t *testing.T) {
	config := Config{Presets: []PresetID{PresetScriptError}, Rules: []Rule{{ID: "0123456789abcdef"}}}
	keys := config.Keys()
	if len(keys) != 2 || keys[0] != "preset:script_error" || keys[1] != "rule:0123456789abcdef" {
		t.Fatalf("keys = %v", keys)
	}
}
