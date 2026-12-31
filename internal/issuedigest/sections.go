package issuedigest

import (
	"strings"

	"github.com/ramilS/faultline/internal/issue"
)

type Sections struct {
	Title       string
	Culprit     string
	Level       string
	Message     string
	StackTrace  string
	Tags        string
	Release     string
	Environment string
	Request     string
	Breadcrumbs string
}

func Describe(detail issue.Detail, event *issue.EventDetail) Sections {
	source := detail.Issue
	sections := Sections{
		Title:   clip(preferred(source.DisplayTitle, source.Title)),
		Culprit: clip(preferred(source.DisplayCulprit, source.Culprit)),
		Level:   source.Level,
	}
	if event == nil {
		return sections
	}
	fields := readPayload(event.Payload)
	sections.Level = preferred(event.Level, source.Level)
	sections.Message = clip(event.Message)
	sections.Environment = clip(event.Environment)
	if event.Release != nil {
		sections.Release = clip(*event.Release)
	}
	sections.Request = clip(fields.request)
	sections.Tags = joinEventTags(fields.tags)
	if event.SymbolicatedException != nil {
		var trace strings.Builder
		writeExceptionChain(&trace, event.SymbolicatedException)
		sections.StackTrace = strings.TrimRight(trace.String(), "\n")
	}
	var crumbs strings.Builder
	writeBreadcrumbLines(&crumbs, fields.breadcrumbs)
	sections.Breadcrumbs = strings.TrimRight(crumbs.String(), "\n")
	return sections
}
