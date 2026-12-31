package api

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ramilS/faultline/internal/markdown"
	"github.com/ramilS/faultline/internal/project"
)

// The limits the dashboard prefills for a new key; see
// web/src/features/settings/rateLimit.ts.
const (
	defaultKeyRateLimitRPS   = 200
	defaultKeyRateLimitBurst = 1000
)

func addProjectTools(server *mcp.Server, tools mcpTools) {
	mcp.AddTool(server, &mcp.Tool{
		Name: toolCreateProject,
		Description: "Create a project with its first DSN key and return the DSN to configure the Sentry SDK with. " +
			"The linked keys page shows the setup snippet for the platform.",
		Annotations: additiveTool(),
	}, tools.createProject)
	mcp.AddTool(server, &mcp.Tool{
		Name: "update_project",
		Description: "Change a project's name, platform, allowed browser domains, event rate limit or source links. " +
			"A field you omit stays as it is, and the call applies entirely or not at all.",
		Annotations: additiveTool(),
	}, tools.updateProject)
	mcp.AddTool(server, &mcp.Tool{
		Name: "manage_dsn_key",
		Description: "Create a DSN key for a project, or revoke one. Revoking is permanent and stops every application still using the key: " +
			"name the key to the user and ask first unless they asked for exactly that.",
		Annotations: destructiveTool(),
	}, tools.manageDSNKey)
}

type mcpKey struct {
	ID             int64  `json:"id"`
	ProjectID      int64  `json:"project_id"`
	PublicKey      string `json:"public_key"`
	DSN            string `json:"dsn,omitempty"`
	RateLimitRPS   int    `json:"rate_limit_rps"`
	RateLimitBurst int    `json:"rate_limit_burst"`
}

func (l dashboardLinks) key(source project.Key) mcpKey {
	return mcpKey{
		ID: source.ID, ProjectID: source.ProjectID, PublicKey: source.PublicKey, DSN: l.dsn(source),
		RateLimitRPS: source.RateLimitRPS, RateLimitBurst: source.RateLimitBurst,
	}
}

// dsn mirrors buildDsn in web/src/lib/dsn.ts.
func (l dashboardLinks) dsn(key project.Key) string {
	parsed, err := url.Parse(l.publicURL)
	if err != nil || parsed.Host == "" {
		return ""
	}
	return fmt.Sprintf("%s://%s@%s/%d", parsed.Scheme, key.PublicKey, parsed.Host, key.ProjectID)
}

func (k mcpKey) text() string {
	if k.DSN != "" {
		return "DSN:\n" + markdown.Block(k.DSN)
	}
	return fmt.Sprintf("Public key %s, project id %d. The DSN's host is missing because FAULTLINE_PUBLIC_URL is not set on the server: "+
		"the DSN is https://<public key>@<Faultline host>/<project id>.", markdown.Inline(k.PublicKey), k.ProjectID)
}

type createProjectInput struct {
	Name     string `json:"name" jsonschema:"the name people see"`
	Slug     string `json:"slug" jsonschema:"the project's address in the dashboard, fixed at creation: 1-64 lowercase letters, digits and hyphens"`
	Platform string `json:"platform" jsonschema:"the SDK platform, for example javascript, nestjs, python-django, go, jvm-spring, android, ios or other"`
}

type createProjectOutput struct {
	Project mcpProject `json:"project"`
	Key     *mcpKey    `json:"key,omitempty"`
	URL     string     `json:"url,omitempty"`
}

func (t mcpTools) createProject(ctx context.Context, _ *mcp.CallToolRequest, input createProjectInput) (*mcp.CallToolResult, createProjectOutput, error) {
	projects := t.handler.dependencies.Projects
	created, err := projects.CreateProject(ctx, project.CreateProject{Name: input.Name, Slug: input.Slug, Platform: input.Platform})
	if err != nil {
		return mcpRefusal[createProjectOutput](t.settingsError("create project", err))
	}
	link := t.links().settings(created.Slug, pageKeys)
	output := createProjectOutput{Project: mcpProject{Slug: created.Slug, Name: created.Name, Platform: created.Platform}, URL: link}
	key, err := t.createKey(ctx, created.ID)
	if err != nil {
		t.handler.reportError(fmt.Errorf("mcp create project key: %w", err))
		return mcpText(fmt.Sprintf("Created %s, but its first DSN key could not be created, so it cannot receive events yet. "+
			"The project exists: do not create it again, call manage_dsn_key with action create.%s", projectLabel(created), linkLine(link))), output, nil
	}
	output.Key = &key
	text := fmt.Sprintf("Created %s with DSN key %d.\n\n%s", projectLabel(created), key.ID, key.text())
	if link != "" {
		text += "\n\nThe setup snippet for " + markdown.Inline(created.Platform) + " is on the keys page: " + link
	}
	return mcpText(text), output, nil
}

func (t mcpTools) createKey(ctx context.Context, projectID int64) (mcpKey, error) {
	key, _, err := t.handler.dependencies.Projects.CreateKey(ctx, projectID, project.CreateKey{
		RateLimitRPS: defaultKeyRateLimitRPS, RateLimitBurst: defaultKeyRateLimitBurst,
	})
	if err != nil {
		return mcpKey{}, err
	}
	return t.links().key(key), nil
}

type mcpTextListEdit struct {
	Add    []string `json:"add,omitempty"`
	Remove []string `json:"remove,omitempty"`
}

func (e *mcpTextListEdit) lists() (add, remove []string) {
	if e == nil {
		return nil, nil
	}
	return e.Add, e.Remove
}

type mcpSourceLinksEdit struct {
	Template   *string `json:"template,omitempty" jsonschema:"URL of a source file with {path} in it, as in https://github.com/org/repo/blob/main/{path}#L{line}; empty turns links off"`
	StackRoot  *string `json:"stack_root,omitempty" jsonschema:"prefix of a stack frame's path to replace"`
	SourceRoot *string `json:"source_root,omitempty" jsonschema:"what replaces stack_root in the repository"`
}

type updateProjectInput struct {
	Project                 string              `json:"project" jsonschema:"project slug from list_projects"`
	Name                    *string             `json:"name,omitempty"`
	Platform                *string             `json:"platform,omitempty"`
	AllowedDomains          *mcpTextListEdit    `json:"allowed_domains,omitempty" jsonschema:"browser hosts allowed to send events, such as example.com or *.example.com; an empty list accepts every origin"`
	EventRateLimitPerMinute *int                `json:"event_rate_limit_per_minute,omitempty" jsonschema:"events the whole project accepts per minute; 0 removes the limit"`
	SourceLinks             *mcpSourceLinksEdit `json:"source_links,omitempty"`
}

type mcpProjectChangeOutput struct {
	Project string      `json:"project"`
	Changes []mcpChange `json:"changes"`
	URL     string      `json:"url,omitempty"`
}

func (t mcpTools) updateProject(ctx context.Context, _ *mcp.CallToolRequest, input updateProjectInput) (*mcp.CallToolResult, mcpProjectChangeOutput, error) {
	edit := project.ProjectEdit{Name: input.Name, Platform: input.Platform, EventRateLimitPerMinute: input.EventRateLimitPerMinute}
	edit.AddAllowedDomains, edit.RemoveAllowedDomains = input.AllowedDomains.lists()
	if links := input.SourceLinks; links != nil {
		edit.SourceLinkTemplate, edit.SourceStackRoot, edit.SourceRoot = links.Template, links.StackRoot, links.SourceRoot
	}
	if edit.Empty() {
		return mcpRefusal[mcpProjectChangeOutput](errors.New("nothing to update: set name, platform, allowed_domains, event_rate_limit_per_minute or source_links"))
	}
	if _, err := t.findProject(ctx, input.Project); err != nil {
		return mcpRefusal[mcpProjectChangeOutput](err)
	}
	before, after, err := t.handler.dependencies.Projects.EditProject(ctx, input.Project, edit)
	if err != nil {
		return mcpRefusal[mcpProjectChangeOutput](t.settingsError("update project", err))
	}
	var general, admission changeLog
	general.value("name", before.Name, after.Name)
	general.value("platform", before.Platform, after.Platform)
	general.value("source link template", before.SourceLinks.Template, after.SourceLinks.Template)
	general.value("source link stack root", before.SourceLinks.StackRoot, after.SourceLinks.StackRoot)
	general.value("source link source root", before.SourceLinks.SourceRoot, after.SourceLinks.SourceRoot)
	admission.list("allowed domains", before.AllowedDomains, after.AllowedDomains)
	admission.value("event rate limit per minute", rateLimitText(before.EventRateLimitPerMinute), rateLimitText(after.EventRateLimitPerMinute))
	page := pageGeneral
	if len(general) == 0 && len(admission) > 0 {
		page = pageFilters
	}
	changes := slices.Concat(general, admission)
	link := t.links().settings(after.Slug, page)
	return mcpText(changes.report(projectLabel(after), link)), mcpProjectChangeOutput{Project: after.Slug, Changes: changes.orEmpty(), URL: link}, nil
}

func rateLimitText(perMinute *int) string {
	if perMinute == nil {
		return "no limit"
	}
	return strconv.Itoa(*perMinute)
}

type manageDSNKeyInput struct {
	Project string `json:"project" jsonschema:"project slug from list_projects"`
	Action  string `json:"action" jsonschema:"create or revoke"`
	KeyID   int64  `json:"key_id,omitempty" jsonschema:"the key to revoke, from get_project_settings"`
}

type manageDSNKeyOutput struct {
	Project      string  `json:"project"`
	CreatedKey   *mcpKey `json:"created_key,omitempty"`
	RevokedKeyID int64   `json:"revoked_key_id,omitempty"`
	Changed      bool    `json:"changed"`
	URL          string  `json:"url,omitempty"`
}

func (t mcpTools) manageDSNKey(ctx context.Context, _ *mcp.CallToolRequest, input manageDSNKeyInput) (*mcp.CallToolResult, manageDSNKeyOutput, error) {
	switch {
	case input.Action == actionCreate && input.KeyID != 0:
		return mcpRefusal[manageDSNKeyOutput](errors.New("key_id is only for action revoke"))
	case input.Action == actionRevoke && input.KeyID <= 0:
		return mcpRefusal[manageDSNKeyOutput](errors.New("key_id is required to revoke a key; get_project_settings lists the keys"))
	case input.Action != actionCreate && input.Action != actionRevoke:
		return mcpRefusal[manageDSNKeyOutput](errors.New("invalid action: must be create or revoke"))
	}
	current, err := t.findProject(ctx, input.Project)
	if err != nil {
		return mcpRefusal[manageDSNKeyOutput](err)
	}
	link := t.links().settings(current.Slug, pageKeys)
	if input.Action == actionRevoke {
		return t.revokeKey(ctx, current, input.KeyID, link)
	}
	key, err := t.createKey(ctx, current.ID)
	if err != nil {
		return mcpRefusal[manageDSNKeyOutput](t.settingsError("create dsn key", err))
	}
	text := fmt.Sprintf("Created DSN key %d for %s.\n\n%s%s", key.ID, projectLabel(current), key.text(), linkLine(link))
	return mcpText(text), manageDSNKeyOutput{Project: current.Slug, CreatedKey: &key, Changed: true, URL: link}, nil
}

func (t mcpTools) revokeKey(ctx context.Context, current project.Project, keyID int64, link string) (*mcp.CallToolResult, manageDSNKeyOutput, error) {
	projects := t.handler.dependencies.Projects
	keys, err := projects.ListKeys(ctx, t.caller.scope, current.Slug)
	if err != nil {
		return mcpRefusal[manageDSNKeyOutput](t.settingsError("list dsn keys", err))
	}
	index := slices.IndexFunc(keys, func(key project.Key) bool { return key.ID == keyID })
	if index < 0 {
		return mcpRefusal[manageDSNKeyOutput](fmt.Errorf("project %s has no DSN key %d; get_project_settings lists its keys", current.Slug, keyID))
	}
	output := manageDSNKeyOutput{Project: current.Slug, RevokedKeyID: keyID, URL: link}
	if revokedAt := keys[index].RevokedAt; revokedAt != nil {
		return mcpText(fmt.Sprintf("Nothing changed: DSN key %d was already revoked on %s.%s", keyID, dateText(*revokedAt), linkLine(link))), output, nil
	}
	if err := projects.RevokeKey(ctx, t.caller.scope, current.Slug, keyID); err != nil {
		return mcpRefusal[manageDSNKeyOutput](t.settingsError("revoke dsn key", err))
	}
	output.Changed = true
	text := fmt.Sprintf("Revoked DSN key %d (%s) of %s. Applications still using it can no longer send events.%s",
		keyID, markdown.Inline(maskPublicKey(keys[index].PublicKey)), projectLabel(current), linkLine(link))
	return mcpText(text), output, nil
}
