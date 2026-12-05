package fixprompt

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDefaultTemplateIsValid(t *testing.T) {
	if err := Validate(DefaultTemplate); err != nil {
		t.Fatalf("default template is invalid: %v", err)
	}
}

func TestValidateRejectsBadTemplates(t *testing.T) {
	cases := []struct {
		name     string
		template string
		want     string
	}{
		{"empty", "  \n ", "template is empty"},
		{"unknown variable", "Fix {{title}} at {{ stacktrace }}", "unknown variable {{ stacktrace }}"},
		{"variable in another case", "{{Title}}", "unknown variable {{Title}}"},
		{"too long", strings.Repeat("ж", MaxTemplateRunes+1), "at most 8000 are allowed"},
		{"invalid UTF-8", "fix \xff", "not valid UTF-8"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := Validate(testCase.template)
			if !errors.Is(err, ErrInvalidTemplate) || !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("err = %v, want ErrInvalidTemplate mentioning %q", err, testCase.want)
			}
		})
	}
}

func TestValidateAcceptsATemplateAtTheLimit(t *testing.T) {
	if err := Validate(strings.Repeat("ж", MaxTemplateRunes-len("{{title}}")) + "{{title}}"); err != nil {
		t.Fatalf("err = %v", err)
	}
}

func TestRenderFillsVariablesAndMarksEmptyOnes(t *testing.T) {
	got := Render("Error: {{title}}\nRelease: {{ release }}\nRequest: {{request}}", map[Variable]string{
		VariableTitle:   "TypeError: boom",
		VariableRelease: "web@1.4.0",
		VariableRequest: "  ",
	})

	want := "Error: TypeError: boom\nRelease: web@1.4.0\nRequest: —"
	if got != want {
		t.Fatalf("Render = %q, want %q", got, want)
	}
}

func TestRenderDoesNotExpandVariablesInsideEventText(t *testing.T) {
	got := Render("{{title}} / {{digest_link}}", map[Variable]string{
		VariableTitle:      "boom {{digest_link}}",
		VariableDigestLink: "https://faultline.example.com/api/v1/digest-links/fl_dig_x",
	})

	want := "boom {{digest_link}} / https://faultline.example.com/api/v1/digest-links/fl_dig_x"
	if got != want {
		t.Fatalf("Render = %q, want %q", got, want)
	}
}

func TestRenderCapsThePrompt(t *testing.T) {
	got := Render("{{stack_trace}}", map[Variable]string{VariableStackTrace: strings.Repeat("a", MaxPromptRunes+10)})

	if utf8.RuneCountInString(got) != MaxPromptRunes || !strings.HasSuffix(got, "… prompt truncated") {
		t.Fatalf("len = %d, suffix = %q", utf8.RuneCountInString(got), got[len(got)-30:])
	}
}

func TestRenderKeepsAPromptAtTheCap(t *testing.T) {
	value := strings.Repeat("a", MaxPromptRunes)
	if got := Render("{{stack_trace}}", map[Variable]string{VariableStackTrace: value}); got != value {
		t.Fatalf("a prompt exactly at the cap was changed")
	}
}

func TestUsesFindsAVariableWithSpaces(t *testing.T) {
	if !Uses("see {{ digest_link }}", VariableDigestLink) {
		t.Fatalf("Uses missed {{ digest_link }}")
	}
	if Uses(DefaultTemplate, VariableDigestLink) {
		t.Fatalf("default template must not create a digest link on every copy")
	}
}
