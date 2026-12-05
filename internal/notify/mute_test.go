package notify

import (
	"errors"
	"strings"
	"testing"
)

func TestExceptionType(t *testing.T) {
	cases := map[string]string{
		"TypeError: x is undefined":      "TypeError",
		"java.lang.NullPointerException": "java.lang.NullPointerException",
		"Foo::Bar: boom":                 "Foo::Bar",
		"Payment failed for order 42":    "",
		"Payment failed: card declined":  "",
		"":                               "",
		"System.InvalidOperationException: a: b: c": "System.InvalidOperationException",
	}
	for title, want := range cases {
		if got := ExceptionType(title); got != want {
			t.Errorf("ExceptionType(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestMuted(t *testing.T) {
	issue := Notification{
		Trigger: TriggerNew, Title: "ChunkLoadError: Loading chunk 7 failed", DisplayTitle: "Loading chunk 7 failed",
		Culprit: "webpack/runtime", DisplayCulprit: "app/router.ts in load",
	}
	cases := []struct {
		name  string
		rules []MuteRule
		want  bool
	}{
		{"no rules", nil, false},
		{"title", []MuteRule{{MuteTitle, "chunk \\d+ failed"}}, true},
		{"display title", []MuteRule{{MuteTitle, "^Loading chunk"}}, true},
		{"title case-sensitive by default", []MuteRule{{MuteTitle, "loading chunk"}}, false},
		{"title with an inline flag", []MuteRule{{MuteTitle, "(?i)loading chunk"}}, true},
		{"culprit", []MuteRule{{MuteCulprit, "^webpack/"}}, true},
		{"display culprit", []MuteRule{{MuteCulprit, "router\\.ts"}}, true},
		{"exception type", []MuteRule{{MuteExceptionType, "^ChunkLoadError$"}}, true},
		{"exception type does not search the message", []MuteRule{{MuteExceptionType, "chunk"}}, false},
		{"any rule of several", []MuteRule{{MuteTitle, "nope"}, {MuteCulprit, "webpack"}}, true},
		{"no rule matches", []MuteRule{{MuteTitle, "nope"}, {MuteCulprit, "nope"}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Muted(tc.rules, issue); got != tc.want {
				t.Errorf("Muted = %v, want %v", got, tc.want)
			}
		})
	}
	test := issue
	test.Trigger = TriggerTest
	if Muted([]MuteRule{{MuteTitle, "."}}, test) {
		t.Error("a test message was muted")
	}
}

func TestNormalizeMuteRules(t *testing.T) {
	rules, err := NormalizeMuteRules([]MuteRule{{MuteTitle, "  ^Timeout  "}})
	if err != nil || len(rules) != 1 || rules[0].Pattern != "^Timeout" {
		t.Fatalf("NormalizeMuteRules = %v, %v", rules, err)
	}
	if empty, err := NormalizeMuteRules(nil); err != nil || empty == nil {
		t.Errorf("NormalizeMuteRules(nil) = %v, %v; want an empty slice", empty, err)
	}
	many := make([]MuteRule, MaxMuteRules+1)
	for index := range many {
		many[index] = MuteRule{MuteTitle, "x"}
	}
	for name, tc := range map[string]struct {
		rules   []MuteRule
		message string
	}{
		"unknown field":   {[]MuteRule{{"message", "x"}}, "each mute rule must match"},
		"blank pattern":   {[]MuteRule{{MuteTitle, "  "}}, "each mute pattern must be"},
		"long pattern":    {[]MuteRule{{MuteTitle, strings.Repeat("a", maxMutePatternRunes+1)}}, "each mute pattern must be"},
		"invalid pattern": {[]MuteRule{{MuteCulprit, "(unclosed"}}, `mute pattern "(unclosed" is not a valid`},
		"too many":        {many, "at most 20 mute rules"},
	} {
		_, err := NormalizeMuteRules(tc.rules)
		invalid, ok := errors.AsType[*ValidationError](err)
		if !ok || !strings.HasPrefix(invalid.Message, tc.message) {
			t.Errorf("%s: NormalizeMuteRules = %v, want %q", name, err, tc.message)
		}
	}
}
