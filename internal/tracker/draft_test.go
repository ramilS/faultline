package tracker

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestMarkdownKeepsReportedTextInsideCode(t *testing.T) {
	draft := sampleDraft(sampleIssueURL)
	draft.IssueTitle = "@all `` **bold**\n# heading"
	draft.StackTrace = "at x\n```\n@channel"
	text := draft.markdown()
	if !strings.Contains(text, "- **Error:** ``` @all `` **bold** # heading ```\n") {
		t.Errorf("title left its code span:\n%s", text)
	}
	if !strings.Contains(text, "\n````\nat x\n```\n@channel\n````\n") {
		t.Errorf("stack trace left its fence:\n%s", text)
	}
	if !strings.HasSuffix(text, "[Open in Faultline]("+sampleIssueURL+")\n") {
		t.Errorf("no link back:\n%s", text)
	}
}

func TestMarkdownLeavesOutWhatIsUnknown(t *testing.T) {
	draft := sampleDraft("")
	draft.Environment, draft.StackTrace = "", ""
	text := draft.markdown()
	for _, absent := range []string{"Environment", "Open in Faultline", "```"} {
		if strings.Contains(text, absent) {
			t.Errorf("markdown mentions %q:\n%s", absent, text)
		}
	}
}

func TestTitleIsOneLineWithinTheLimit(t *testing.T) {
	draft := sampleDraft("")
	draft.IssueTitle = "first\nsecond " + strings.Repeat("я", 400)
	title := draft.title()
	if !strings.HasPrefix(title, "[Shop] first second я") || utf8.RuneCountInString(title) > maxTitleRunes {
		t.Fatalf("title = %q (%d runes)", title, utf8.RuneCountInString(title))
	}
}
