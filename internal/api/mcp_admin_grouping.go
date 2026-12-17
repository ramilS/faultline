package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ramilS/faultline/internal/grouping"
	"github.com/ramilS/faultline/internal/project"
)

func addGroupingRuleTool(server *mcp.Server, tools mcpTools) {
	mcp.AddTool(server, &mcp.Tool{
		Name: "manage_grouping_rule",
		Description: "Create, update, move or delete a rule that decides which of a project's future events share an issue. " +
			"Rules are tried in order and the first whose matcher fits wins; fingerprint rules, which merging issues also creates, are tried after the rest. A change can split or join issues from then on; " +
			"it does not regroup stored events.",
		Annotations: destructiveTool(),
	}, tools.manageGroupingRule)
}

type manageGroupingRuleInput struct {
	Project   string  `json:"project" jsonschema:"project slug from list_projects"`
	Action    string  `json:"action" jsonschema:"create, update, move or delete"`
	RuleID    int64   `json:"rule_id,omitempty" jsonschema:"the rule to update, move or delete, from get_project_settings"`
	Matcher   *string `json:"matcher,omitempty" jsonschema:"<field>:<pattern>, as in error.type:TimeoutError or message:\"connection to *\"; fields are error.type, message, logger, tags.<key> and fingerprint"`
	Template  *string `json:"template,omitempty" jsonschema:"comma-separated parts that form the group, each a literal or {error.type}, {message}, {logger} or {tags.<key>}"`
	Direction string  `json:"direction,omitempty" jsonschema:"for move: up or down by one place"`
}

type manageGroupingRuleOutput struct {
	Project string                `json:"project"`
	Rule    *groupingRuleResponse `json:"rule,omitempty"`
	Changes []mcpChange           `json:"changes"`
	URL     string                `json:"url,omitempty"`
}

func (input manageGroupingRuleInput) validate() error {
	names := input.Matcher != nil || input.Template != nil
	switch input.Action {
	case actionCreate:
		if input.Matcher == nil || input.Template == nil || input.RuleID != 0 || input.Direction != "" {
			return errors.New("create takes matcher and template, both required, and nothing else")
		}
		return nil
	case actionUpdate:
		if !names || input.Direction != "" {
			return errors.New("update takes rule_id with matcher, template or both")
		}
	case actionMove:
		if names || (input.Direction != string(grouping.MoveUp) && input.Direction != string(grouping.MoveDown)) {
			return errors.New("move takes rule_id and direction, up or down")
		}
	case actionDelete:
		if names || input.Direction != "" {
			return errors.New("delete takes only rule_id")
		}
	default:
		return errors.New("invalid action: must be create, update, move or delete")
	}
	if input.RuleID <= 0 {
		return errors.New("rule_id is required; get_project_settings lists the rules with their ids")
	}
	return nil
}

func (t mcpTools) manageGroupingRule(ctx context.Context, _ *mcp.CallToolRequest, input manageGroupingRuleInput) (*mcp.CallToolResult, manageGroupingRuleOutput, error) {
	if err := input.validate(); err != nil {
		return mcpRefusal[manageGroupingRuleOutput](err)
	}
	current, err := t.findProject(ctx, input.Project)
	if err != nil {
		return mcpRefusal[manageGroupingRuleOutput](err)
	}
	rule, changes, err := t.applyGroupingRule(ctx, current, input)
	if err != nil {
		return mcpRefusal[manageGroupingRuleOutput](t.settingsError(input.Action+" grouping rule", err))
	}
	link := t.links().settings(current.Slug, pageGrouping)
	output := manageGroupingRuleOutput{Project: current.Slug, Changes: changes.orEmpty(), URL: link}
	subject := fmt.Sprintf("grouping rules of %s", projectLabel(current))
	if rule != nil {
		output.Rule = new(toGroupingRuleResponse(*rule))
		if input.Action != actionCreate {
			subject = fmt.Sprintf("grouping rule %d of %s", rule.ID, projectLabel(current))
		}
	}
	if input.Action == actionMove && len(changes) == 0 {
		end := "first"
		if input.Direction == string(grouping.MoveDown) {
			end = "last"
		}
		return mcpText(fmt.Sprintf("Nothing changed: %s is already the %s one.%s", subject, end, linkLine(link))), output, nil
	}
	return mcpText(changes.report(subject, link)), output, nil
}

func (t mcpTools) applyGroupingRule(ctx context.Context, current project.Project, input manageGroupingRuleInput) (*grouping.Rule, changeLog, error) {
	service := t.handler.dependencies.GroupingRules
	var changes changeLog
	switch input.Action {
	case actionCreate:
		created, err := service.CreateRule(ctx, current.ID, *input.Matcher, *input.Template)
		if err != nil {
			return nil, nil, err
		}
		changes.list("rules", nil, []string{groupingRuleName(created)})
		return &created, changes, nil
	case actionUpdate:
		before, after, err := service.EditRule(ctx, current.ID, input.RuleID, input.Matcher, input.Template)
		if err != nil {
			return nil, nil, err
		}
		changes.value("matcher", before.Matcher, after.Matcher)
		changes.value("template", before.Template, after.Template)
		return &after, changes, nil
	case actionMove:
		before, after, err := service.MoveRule(ctx, current.ID, input.RuleID, grouping.MoveDirection(input.Direction))
		if err != nil {
			return nil, nil, err
		}
		changes.value("position", strconv.Itoa(before.Position), strconv.Itoa(after.Position))
		return &after, changes, nil
	}
	rules, err := service.ListRules(ctx, current.Slug)
	if err != nil {
		return nil, nil, err
	}
	index := slices.IndexFunc(rules, func(rule grouping.Rule) bool { return rule.ID == input.RuleID })
	if index < 0 {
		return nil, nil, grouping.ErrRuleNotFound
	}
	if err := service.DeleteRule(ctx, current.ID, input.RuleID); err != nil {
		return nil, nil, err
	}
	changes.list("rules", []string{groupingRuleName(rules[index])}, nil)
	return nil, changes, nil
}

func groupingRuleName(rule grouping.Rule) string {
	return fmt.Sprintf("%s => %s (id %d)", rule.Matcher, rule.Template, rule.ID)
}
