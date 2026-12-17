package tracker

import (
	"fmt"
	"strings"
	"time"

	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/issuedigest"
	"github.com/ramilS/faultline/internal/outbound"
)

const (
	// maxTitleRunes is Jira's limit on a summary, the shortest of the trackers.
	maxTitleRunes      = 255
	maxStackTraceRunes = 12000
	minFenceLength     = 3
)

// Draft is the content of a task, before a provider puts it into its tracker's
// own shape.
type Draft struct {
	IssueID     int64
	IssueTitle  string
	IssueURL    string
	ProjectName string
	ProjectSlug string
	Level       string
	Culprit     string
	Environment string
	Release     string
	TimesSeen   int64
	UsersSeen   int64
	FirstSeen   time.Time
	LastSeen    time.Time
	StackTrace  string
}

func newDraft(detail issue.Detail, event *issue.EventDetail, projectName, issueURL string) Draft {
	sections := issuedigest.Describe(detail, event)
	return Draft{
		IssueID:     detail.Issue.ID,
		IssueTitle:  sections.Title,
		IssueURL:    issueURL,
		ProjectName: projectName,
		ProjectSlug: detail.Issue.ProjectSlug,
		Level:       sections.Level,
		Culprit:     sections.Culprit,
		Environment: sections.Environment,
		Release:     sections.Release,
		TimesSeen:   detail.Issue.TimesSeen,
		UsersSeen:   detail.Issue.UsersSeen,
		FirstSeen:   detail.Issue.FirstSeen,
		LastSeen:    detail.Issue.LastSeen,
		StackTrace:  outbound.Truncate(sections.StackTrace, maxStackTraceRunes),
	}
}

func (d Draft) title() string {
	return outbound.Truncate(outbound.OneLine("["+d.ProjectName+"] "+d.IssueTitle), maxTitleRunes)
}

type fact struct{ label, value string }

func (d Draft) facts() []fact {
	all := []fact{
		{"Project", d.ProjectName},
		{"Error", d.IssueTitle},
		{"Location", d.Culprit},
		{"Level", d.Level},
		{"Environment", d.Environment},
		{"Release", d.Release},
		{"Events", fmt.Sprintf("%d, affecting %d users", d.TimesSeen, d.UsersSeen)},
		{"First seen", d.FirstSeen.UTC().Format(time.RFC3339)},
		{"Last seen", d.LastSeen.UTC().Format(time.RFC3339)},
	}
	present := make([]fact, 0, len(all))
	for _, one := range all {
		if value := outbound.OneLine(one.value); value != "" {
			present = append(present, fact{one.label, value})
		}
	}
	return present
}

// markdown keeps everything an application reported inside code, where a
// tracker neither renders markup nor notifies an @mentioned user.
func (d Draft) markdown() string {
	var out strings.Builder
	for _, one := range d.facts() {
		fmt.Fprintf(&out, "- **%s:** %s\n", one.label, inlineCode(one.value))
	}
	if d.StackTrace != "" {
		fence := fenceFor(d.StackTrace, minFenceLength)
		fmt.Fprintf(&out, "\n%s\n%s\n%s\n", fence, d.StackTrace, fence)
	}
	if d.IssueURL != "" {
		fmt.Fprintf(&out, "\n[Open in Faultline](%s)\n", d.IssueURL)
	}
	return out.String()
}

func inlineCode(value string) string {
	fence := fenceFor(value, 1)
	if strings.HasPrefix(value, "`") || strings.HasSuffix(value, "`") {
		value = " " + value + " "
	}
	return fence + value + fence
}

func fenceFor(text string, minimum int) string {
	longest, run := 0, 0
	for _, character := range text {
		if character == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", max(minimum, longest+1))
}

// TemplateData is everything a body template can read. It holds only strings
// and numbers, so a template cannot reach a method or the secret.
type TemplateData struct {
	Title       string
	Body        string
	IssueID     int64
	IssueTitle  string
	IssueURL    string
	ProjectName string
	ProjectSlug string
	Level       string
	Culprit     string
	Environment string
	Release     string
	TimesSeen   int64
	UsersSeen   int64
	FirstSeen   string
	LastSeen    string
	StackTrace  string
}

func (d Draft) templateData() TemplateData {
	return TemplateData{
		Title:       d.title(),
		Body:        d.markdown(),
		IssueID:     d.IssueID,
		IssueTitle:  d.IssueTitle,
		IssueURL:    d.IssueURL,
		ProjectName: d.ProjectName,
		ProjectSlug: d.ProjectSlug,
		Level:       d.Level,
		Culprit:     d.Culprit,
		Environment: d.Environment,
		Release:     d.Release,
		TimesSeen:   d.TimesSeen,
		UsersSeen:   d.UsersSeen,
		FirstSeen:   d.FirstSeen.UTC().Format(time.RFC3339),
		LastSeen:    d.LastSeen.UTC().Format(time.RFC3339),
		StackTrace:  d.StackTrace,
	}
}

func sampleDraft(issueURL string) Draft {
	return Draft{
		IssueID:     7,
		IssueTitle:  `TypeError: "x" is undefined`,
		IssueURL:    issueURL,
		ProjectName: "Shop",
		ProjectSlug: "shop",
		Level:       "error",
		Culprit:     "render (app.js)",
		Environment: "production",
		Release:     "shop@2.4.0",
		TimesSeen:   128,
		UsersSeen:   17,
		FirstSeen:   time.Date(2026, time.January, 5, 9, 30, 0, 0, time.UTC),
		LastSeen:    time.Date(2026, time.January, 6, 14, 5, 0, 0, time.UTC),
		StackTrace:  "TypeError: \"x\" is undefined\n  at render (app.js:42)",
	}
}
