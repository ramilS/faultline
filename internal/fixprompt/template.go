// Package fixprompt holds a project's "Fix with AI" prompt template and fills it from an issue's event.
package fixprompt

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	MaxTemplateRunes = 8000
	MaxPromptRunes   = 32000
	emptyValue       = "—"
	truncationMarker = "\n\n… prompt truncated"
)

var ErrInvalidTemplate = errors.New("invalid template")

type Variable string

const (
	VariableTitle       Variable = "title"
	VariableCulprit     Variable = "culprit"
	VariableLevel       Variable = "level"
	VariableMessage     Variable = "message"
	VariableStackTrace  Variable = "stack_trace"
	VariableTags        Variable = "tags"
	VariableRelease     Variable = "release"
	VariableEnvironment Variable = "environment"
	VariableRequest     Variable = "request"
	VariableBreadcrumbs Variable = "breadcrumbs"
	VariableIssueURL    Variable = "issue_url"
	VariableDigestLink  Variable = "digest_link"
)

type VariableInfo struct {
	Name        Variable `json:"name"`
	Description string   `json:"description"`
}

var variables = []VariableInfo{
	{VariableTitle, "Issue title, as the dashboard shows it"},
	{VariableCulprit, "Function or location the error is attributed to"},
	{VariableLevel, "Event level"},
	{VariableMessage, "Logged message of the event, if any"},
	{VariableStackTrace, "Exception chain with in-app frames, symbolicated, error site first"},
	{VariableTags, "Event tags as key=value pairs"},
	{VariableRelease, "Release the event came from"},
	{VariableEnvironment, "Environment the event came from"},
	{VariableRequest, "HTTP method and URL of the request, without the query string"},
	{VariableBreadcrumbs, "Last breadcrumbs before the error, oldest first"},
	{VariableIssueURL, "Link to the issue in Faultline (needs sign-in)"},
	{VariableDigestLink, "Temporary 24-hour link to the issue digest, readable without sign-in; a new link is created on every copy"},
}

const DefaultTemplate = `Fix this production error reported by Faultline in the codebase open in this workspace.

Error: {{title}}
Location: {{culprit}}
Level: {{level}} · Release: {{release}} · Environment: {{environment}}
Request: {{request}}

Stack trace (error site first, in-app frames):
{{stack_trace}}

Event tags: {{tags}}

Breadcrumbs (oldest first):
{{breadcrumbs}}

Find the root cause rather than only the line that threw. Explain it in two or three sentences, make the smallest change that fixes it, and add or update a test that fails without the fix. If the stack trace does not lead to code in this repository, say so instead of guessing.

Issue: {{issue_url}}`

var placeholder = regexp.MustCompile(`\{\{\s*([^{}]*?)\s*\}\}`)

func Variables() []VariableInfo {
	return slices.Clone(variables)
}

func Validate(template string) error {
	if strings.TrimSpace(template) == "" {
		return fmt.Errorf("%w: template is empty", ErrInvalidTemplate)
	}
	if !utf8.ValidString(template) {
		return fmt.Errorf("%w: template is not valid UTF-8", ErrInvalidTemplate)
	}
	if count := utf8.RuneCountInString(template); count > MaxTemplateRunes {
		return fmt.Errorf("%w: template has %d characters, at most %d are allowed", ErrInvalidTemplate, count, MaxTemplateRunes)
	}
	for _, match := range placeholder.FindAllStringSubmatch(template, -1) {
		if !isKnown(Variable(match[1])) {
			return fmt.Errorf("%w: unknown variable %s", ErrInvalidTemplate, match[0])
		}
	}
	return nil
}

func Uses(template string, variable Variable) bool {
	for _, match := range placeholder.FindAllStringSubmatch(template, -1) {
		if Variable(match[1]) == variable {
			return true
		}
	}
	return false
}

func Render(template string, values map[Variable]string) string {
	filled := placeholder.ReplaceAllStringFunc(template, func(token string) string {
		name := Variable(placeholder.FindStringSubmatch(token)[1])
		if !isKnown(name) {
			return token
		}
		if value := strings.TrimSpace(values[name]); value != "" {
			return value
		}
		return emptyValue
	})
	return capped(filled)
}

func isKnown(name Variable) bool {
	return slices.ContainsFunc(variables, func(info VariableInfo) bool { return info.Name == name })
}

func capped(prompt string) string {
	if utf8.RuneCountInString(prompt) <= MaxPromptRunes {
		return prompt
	}
	runes := []rune(prompt)
	return string(runes[:MaxPromptRunes-utf8.RuneCountInString(truncationMarker)]) + truncationMarker
}
