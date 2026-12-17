package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ramilS/faultline/internal/alloweddomains"
	"github.com/ramilS/faultline/internal/grouping"
	"github.com/ramilS/faultline/internal/inboundfilter"
	"github.com/ramilS/faultline/internal/listedit"
	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/scrub"
	"github.com/ramilS/faultline/internal/spike"
)

const mcpListLimit = 20

const (
	toolCreateProject             = "create_project"
	toolManageNotificationChannel = "manage_notification_channel"
	toolManageTrackerIntegration  = "manage_tracker_integration"
)

const (
	actionCreate = "create"
	actionUpdate = "update"
	actionDelete = "delete"
	actionMove   = "move"
	actionRevoke = "revoke"
	actionTest   = "test"

	actionPreview = "preview"
)

func addAdminTools(server *mcp.Server, tools mcpTools) {
	dependencies := tools.handler.dependencies
	addProjectTools(server, tools)
	if dependencies.InboundFilters != nil {
		addInboundFilterTool(server, tools)
	}
	if dependencies.SpikeProtection != nil {
		addSpikeProtectionTool(server, tools)
	}
	if dependencies.GroupingRules != nil {
		addGroupingRuleTool(server, tools)
	}
	if dependencies.DataScrubbing != nil && dependencies.GlobalDataScrubbing != nil {
		addDataScrubbingTools(server, tools)
	}
	if dependencies.Notifications != nil {
		addNotificationTools(server, tools)
	}
	if dependencies.Trackers != nil {
		addTrackerIntegrationTool(server, tools)
	}
	server.AddReceivingMiddleware(hideRefusedCredentials)
	if dependencies.GlobalDataScrubbing != nil && dependencies.Notifications != nil {
		addInstanceSettingsTool(server, tools)
		if dependencies.InboundFilters != nil && dependencies.SpikeProtection != nil && dependencies.GroupingRules != nil && dependencies.DataScrubbing != nil {
			addProjectSettingsTool(server, tools)
		}
	}
}

func additiveTool() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{DestructiveHint: new(false)}
}

func destructiveTool() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{DestructiveHint: new(true)}
}

func mcpText(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimSpace(text)}}}
}

func mcpRefusal[T any](err error) (*mcp.CallToolResult, T, error) {
	var none T
	return nil, none, err
}

var auditableSlug = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

func calledProject(tool string, arguments json.RawMessage) string {
	var named struct {
		Project string `json:"project"`
		Slug    string `json:"slug"`
	}
	if err := json.Unmarshal(arguments, &named); err != nil {
		return ""
	}
	slug := named.Project
	if tool == toolCreateProject {
		slug = named.Slug
	}
	if !auditableSlug.MatchString(slug) {
		return ""
	}
	return slug
}

var errProjectRequired = errors.New("project is required: a slug from list_projects")

func (t mcpTools) findProject(ctx context.Context, slug string) (project.Project, error) {
	if strings.TrimSpace(slug) == "" {
		return project.Project{}, errProjectRequired
	}
	found, err := t.handler.dependencies.Projects.FindProject(ctx, t.caller.scope, slug)
	if err != nil {
		return project.Project{}, t.settingsError("find project", err)
	}
	return found, nil
}

// settingsOwner returns the zero Project for the instance: its id equals
// notify.InstanceScope and tracker.InstanceScope.
func (t mcpTools) settingsOwner(ctx context.Context, slug string) (project.Project, string, error) {
	if slug == "" {
		return project.Project{}, "the instance", nil
	}
	current, err := t.findProject(ctx, slug)
	if err != nil {
		return project.Project{}, "", err
	}
	return current, projectLabel(current), nil
}

func (t mcpTools) settingsError(operation string, err error) error {
	switch {
	case errors.Is(err, project.ErrNotFound):
		return errors.New("project not found; list_projects names the projects")
	case errors.Is(err, project.ErrConflict):
		return errors.New("a project with this slug already exists; choose another slug or change that project")
	case errors.Is(err, project.ErrInvalidEventRateLimit):
		return fmt.Errorf("event_rate_limit_per_minute must be between 1 and %d, or 0 for no limit", project.MaxEventRateLimitPerMinute)
	case errors.Is(err, grouping.ErrRuleNotFound):
		return errors.New("grouping rule not found; get_project_settings lists the rules with their ids")
	case errors.Is(err, grouping.ErrTooManyRules):
		return fmt.Errorf("a project can have at most %d grouping rules; delete one first", grouping.MaxRulesPerProject)
	case errors.Is(err, grouping.ErrInvalidMatcher):
		return errors.New("invalid matcher: write <field>:<pattern>, where field is error.type, message, logger, tags.<key> or fingerprint. " +
			"Quote a pattern with spaces, use * only at its start or end, and give fingerprint 64 lowercase hex characters")
	case errors.Is(err, grouping.ErrInvalidTemplate):
		return errors.New("invalid template: write comma-separated parts, each a literal or {error.type}, {message}, {logger} or {tags.<key>}")
	case isRefusedSetting(err):
		return err
	default:
		return t.internal(operation, err)
	}
}

func isRefusedSetting(err error) bool {
	if _, ok := errors.AsType[*project.SourceLinksError](err); ok {
		return true
	}
	for _, refused := range []error{
		project.ErrInvalidProject, alloweddomains.ErrInvalid, inboundfilter.ErrInvalidConfig,
		spike.ErrInvalidSettings, spike.ErrResetWithSettings, scrub.ErrInvalidConfig,
	} {
		if errors.Is(err, refused) {
			return true
		}
	}
	return false
}

// dashboardLinks builds addresses of the dashboard's screens, whose paths are
// the routes of web/src/app/router.tsx. Without a public URL every link is "".
type dashboardLinks struct{ publicURL string }

const (
	pageGeneral        = "general"
	pageKeys           = "keys"
	pageGrouping       = "grouping"
	pageDataScrubbing  = "data-scrubbing"
	pageInboundFilters = "inbound-filters"
	pageNotifications  = "notifications"
	pageTrackers       = "trackers"
)

func (t mcpTools) links() dashboardLinks {
	return dashboardLinks{publicURL: strings.TrimRight(t.handler.dependencies.PublicURL, "/")}
}

func (l dashboardLinks) to(segments ...string) string {
	if l.publicURL == "" {
		return ""
	}
	escaped := make([]string, len(segments))
	for index, segment := range segments {
		escaped[index] = url.PathEscape(segment)
	}
	return l.publicURL + "/" + strings.Join(escaped, "/")
}

func (l dashboardLinks) settings(slug, page string) string {
	if slug == "" {
		return l.to("settings", page)
	}
	return l.to(slug, "settings", page)
}

func (l dashboardLinks) issue(slug string, id int64) string {
	if slug == "" || id == 0 {
		return ""
	}
	return l.to(slug, "issues", strconv.FormatInt(id, 10))
}

func (l dashboardLinks) event(slug string, issueID int64, eventID string) string {
	link := l.issue(slug, issueID)
	if link == "" {
		return ""
	}
	return link + "?" + url.Values{"event": {eventID}}.Encode()
}

func (l dashboardLinks) issueStream(slug string) string {
	return l.to(slug, "issues")
}

type mcpItems[T any] struct {
	Total int `json:"total"`
	Items []T `json:"items"`
}

func cutList[T any](items []T) mcpItems[T] {
	return wholeList(items).cut()
}

func cutMapped[S, T any](items []S, convert func(S) T) mcpItems[T] {
	return wholeMapped(items, convert).cut()
}

func wholeList[T any](items []T) mcpItems[T] {
	return mcpItems[T]{Total: len(items), Items: append(make([]T, 0, len(items)), items...)}
}

func wholeMapped[S, T any](items []S, convert func(S) T) mcpItems[T] {
	converted := make([]T, 0, len(items))
	for _, item := range items {
		converted = append(converted, convert(item))
	}
	return mcpItems[T]{Total: len(converted), Items: converted}
}

func (c mcpItems[T]) cut() mcpItems[T] {
	return mcpItems[T]{Total: c.Total, Items: c.Items[:min(len(c.Items), mcpListLimit)]}
}

func (c mcpItems[T]) more() string {
	if c.Total == len(c.Items) {
		return ""
	}
	return fmt.Sprintf("and %d more", c.Total-len(c.Items))
}

func inlineList(items mcpItems[string], none string) string {
	if items.Total == 0 {
		return none
	}
	quoted := make([]string, len(items.Items))
	for index, item := range items.Items {
		quoted[index] = inlineCode(item)
	}
	text := strings.Join(quoted, ", ")
	if more := items.more(); more != "" {
		text += " " + more
	}
	return text
}

func inlineCode(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	fence := "`"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	if fence == "`" {
		return fence + text + fence
	}
	return fence + " " + text + " " + fence
}

func codeBlock(text string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + "\n" + text + "\n" + fence
}

func bulletList(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return "- " + strings.Join(lines, "\n- ")
}

func linkLine(link string) string {
	if link == "" {
		return ""
	}
	return "\n\nCheck it in the dashboard: " + link
}

type mcpChange struct {
	Setting string            `json:"setting"`
	Before  string            `json:"before,omitempty"`
	After   string            `json:"after,omitempty"`
	Added   *mcpItems[string] `json:"added,omitempty"`
	Removed *mcpItems[string] `json:"removed,omitempty"`
}

type changeLog []mcpChange

const noValue = "none"

func (l *changeLog) value(setting, before, after string) {
	if before != after {
		*l = append(*l, mcpChange{Setting: setting, Before: orNone(before), After: orNone(after)})
	}
}

func (l *changeLog) flag(setting string, before, after bool) {
	l.value(setting, onOff(before), onOff(after))
}

func (l *changeLog) list(setting string, before, after []string) {
	added, removed := listedit.Diff(before, after)
	if len(added)+len(removed) == 0 {
		return
	}
	change := mcpChange{Setting: setting}
	if len(added) > 0 {
		change.Added = new(cutList(added))
	}
	if len(removed) > 0 {
		change.Removed = new(cutList(removed))
	}
	*l = append(*l, change)
}

func (l *changeLog) orEmpty() []mcpChange {
	return append([]mcpChange{}, *l...)
}

func (c mcpChange) text() string {
	if c.Added == nil && c.Removed == nil {
		return fmt.Sprintf("%s: %s → %s", c.Setting, inlineCode(c.Before), inlineCode(c.After))
	}
	var parts []string
	if c.Added != nil {
		parts = append(parts, "added "+inlineList(*c.Added, noValue))
	}
	if c.Removed != nil {
		parts = append(parts, "removed "+inlineList(*c.Removed, noValue))
	}
	return c.Setting + ": " + strings.Join(parts, "; ")
}

func (l *changeLog) report(subject, link string) string {
	if len(*l) == 0 {
		return "Nothing changed: " + subject + " already had these settings." + linkLine(link)
	}
	return "Changed " + subject + ":\n" + bulletList(l.lines()) + linkLine(link)
}

func (l *changeLog) lines() []string {
	lines := make([]string, len(*l))
	for index, change := range *l {
		lines[index] = change.text()
	}
	return lines
}

func orNone(text string) string {
	if text == "" {
		return noValue
	}
	return text
}

func onOff(enabled bool) string {
	if enabled {
		return "on"
	}
	return "off"
}

func projectLabel(current project.Project) string {
	return fmt.Sprintf("project %s (%s)", inlineCode(current.Name), inlineCode(current.Slug))
}
