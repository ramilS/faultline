package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ramilS/faultline/internal/markdown"
	"github.com/ramilS/faultline/internal/scrub"
)

func addDataScrubbingTools(server *mcp.Server, tools mcpTools) {
	mcp.AddTool(server, &mcp.Tool{
		Name: "preview_data_scrubbing",
		Description: "Show what data scrubbing leaves of a sample text or JSON you pass in, with the saved rules and any draft rules added to them. " +
			"Nothing is saved, and stored events are never read: write the sample yourself with made-up values.",
		Annotations: readOnlyTool(),
	}, tools.previewDataScrubbing)
	mcp.AddTool(server, &mcp.Tool{
		Name: "set_data_scrubbing",
		Description: "Add redaction rules, and for a project extra sensitive field names, so matching values are removed from future events before they are stored. " +
			"Without project the rules apply to every project. Added rules run after the built-in scrubbing, so they see card numbers and secrets already redacted. It only adds: removing a rule, turning scrubbing off or exempting a field is done in the dashboard. " +
			"Check a rule with preview_data_scrubbing first.",
		Annotations: additiveTool(),
	}, tools.setDataScrubbing)
}

type mcpScrubRule struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Pattern     string `json:"pattern" jsonschema:"RE2 regular expression, matched anywhere in a value"`
	Replacement string `json:"replacement,omitempty" jsonschema:"replaces each match; ${1} is the first group; [Filtered] when omitted"`
}

func toScrubRules(rules []mcpScrubRule) []scrub.Rule {
	converted := make([]scrub.Rule, len(rules))
	for index, rule := range rules {
		converted[index] = scrub.Rule{
			Name: rule.Name, Description: rule.Description, Pattern: rule.Pattern, Replacement: rule.Replacement, AfterBuiltIns: true,
		}
	}
	return converted
}

type previewDataScrubbingInput struct {
	Project string         `json:"project,omitempty" jsonschema:"project slug; omit to try the instance-wide rules"`
	Sample  string         `json:"sample" jsonschema:"text or JSON to scrub"`
	Rules   []mcpScrubRule `json:"rules,omitempty" jsonschema:"draft rules to try on top of the saved ones"`
}

type previewDataScrubbingOutput struct {
	Scrubbed string `json:"scrubbed"`
	Redacted bool   `json:"redacted"`
	URL      string `json:"url,omitempty"`
}

func (t mcpTools) previewDataScrubbing(ctx context.Context, _ *mcp.CallToolRequest, input previewDataScrubbingInput) (*mcp.CallToolResult, previewDataScrubbingOutput, error) {
	if input.Sample == "" {
		return mcpRefusal[previewDataScrubbingOutput](errors.New("sample is required: the text or JSON to scrub"))
	}
	preview, note, err := t.scrubSample(ctx, input)
	if err != nil {
		return mcpRefusal[previewDataScrubbingOutput](err)
	}
	link := t.links().settings(input.Project, pageDataScrubbing)
	redacted := preview.Scrubbed != input.Sample && preview.Scrubbed != indentedJSON(input.Sample)
	verdict := "Nothing in the sample is redacted."
	if redacted {
		verdict = "The sample is redacted."
	}
	return mcpText(verdict + note + " Scrubbed:\n" + markdown.Block(preview.Scrubbed) + linkLine(link)), previewDataScrubbingOutput{Scrubbed: preview.Scrubbed, Redacted: redacted, URL: link}, nil
}

// indentedJSON is a JSON sample as the preview prints it when nothing in it is
// redacted, or "" for any other text.
func indentedJSON(sample string) string {
	var indented bytes.Buffer
	if err := json.Indent(&indented, []byte(strings.TrimSpace(sample)), "", "  "); err != nil {
		return ""
	}
	return indented.String()
}

func (t mcpTools) scrubSample(ctx context.Context, input previewDataScrubbingInput) (preview scrub.Preview, note string, err error) {
	const operation = "preview data scrubbing"
	drafts := toScrubRules(input.Rules)
	if input.Project == "" {
		service := t.handler.dependencies.GlobalDataScrubbing
		saved, err := service.GetGlobal(ctx)
		if err != nil {
			return scrub.Preview{}, "", t.settingsError(operation, err)
		}
		preview, err := service.PreviewGlobal(slices.Concat(saved, drafts), input.Sample)
		if err != nil {
			return scrub.Preview{}, "", t.settingsError(operation, err)
		}
		return preview, "", nil
	}
	current, err := t.findProject(ctx, input.Project)
	if err != nil {
		return scrub.Preview{}, "", err
	}
	service := t.handler.dependencies.DataScrubbing
	draft, err := service.Get(ctx, current.ID)
	if err != nil {
		return scrub.Preview{}, "", t.settingsError(operation, err)
	}
	if !draft.Enabled {
		note = " " + scrubbingOffNote
	}
	draft.Rules = slices.Concat(draft.Rules, drafts)
	preview, err = service.PreviewProject(ctx, current.ID, scrub.ProjectPreviewInput{Draft: draft, Sample: input.Sample})
	if err != nil {
		return scrub.Preview{}, "", t.settingsError(operation, err)
	}
	return preview, note, nil
}

const scrubbingOffNote = "Data scrubbing is off for this project, so only the instance-wide rules apply; an owner turns it on in the dashboard."

type setDataScrubbingInput struct {
	Project        string         `json:"project,omitempty" jsonschema:"project slug; omit to add rules for every project"`
	AddRules       []mcpScrubRule `json:"add_rules,omitempty"`
	AddExtraFields []string       `json:"add_extra_fields,omitempty" jsonschema:"field names whose values are redacted, matched as a case-insensitive part of the name; needs project"`
}

type setDataScrubbingOutput struct {
	Project string      `json:"project,omitempty"`
	Changes []mcpChange `json:"changes"`
	URL     string      `json:"url,omitempty"`
}

func (t mcpTools) setDataScrubbing(ctx context.Context, _ *mcp.CallToolRequest, input setDataScrubbingInput) (*mcp.CallToolResult, setDataScrubbingOutput, error) {
	if len(input.AddRules)+len(input.AddExtraFields) == 0 {
		return mcpRefusal[setDataScrubbingOutput](errors.New("nothing to add: set add_rules, add_extra_fields or both"))
	}
	const operation = "set data scrubbing"
	link := t.links().settings(input.Project, pageDataScrubbing)
	var changes changeLog
	if input.Project == "" {
		if len(input.AddExtraFields) > 0 {
			return mcpRefusal[setDataScrubbingOutput](errors.New("add_extra_fields needs a project: instance-wide scrubbing has only rules"))
		}
		before, after, err := t.handler.dependencies.GlobalDataScrubbing.AddGlobal(ctx, toScrubRules(input.AddRules))
		if err != nil {
			return mcpRefusal[setDataScrubbingOutput](t.settingsError(operation, err))
		}
		changes.list("rules", scrubRuleNames(before), scrubRuleNames(after))
		return mcpText(changes.report("instance-wide data scrubbing, which applies to every project", link)), setDataScrubbingOutput{Changes: changes.orEmpty(), URL: link}, nil
	}
	current, err := t.findProject(ctx, input.Project)
	if err != nil {
		return mcpRefusal[setDataScrubbingOutput](err)
	}
	before, after, err := t.handler.dependencies.DataScrubbing.Add(ctx, current.ID, scrub.Additions{Rules: toScrubRules(input.AddRules), ExtraFields: input.AddExtraFields})
	if err != nil {
		return mcpRefusal[setDataScrubbingOutput](t.settingsError(operation, err))
	}
	changes.list("rules", scrubRuleNames(before.Rules), scrubRuleNames(after.Rules))
	changes.list("extra fields", before.ExtraFields, after.ExtraFields)
	text := changes.report("data scrubbing of "+projectLabel(current), link)
	if !after.Enabled {
		text += "\n\n" + scrubbingOffNote
	}
	return mcpText(text), setDataScrubbingOutput{Project: current.Slug, Changes: changes.orEmpty(), URL: link}, nil
}

func scrubRuleNames(rules []scrub.Rule) []string {
	names := make([]string, len(rules))
	for index, rule := range rules {
		replacement := rule.Replacement
		if replacement == "" {
			replacement = scrub.Filtered
		}
		names[index] = rule.Name + ": " + rule.Pattern + " => " + replacement
	}
	return names
}
