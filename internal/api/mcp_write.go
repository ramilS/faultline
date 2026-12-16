package api

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/issue"
)

const updateIssueDescription = "Change one issue's triage state, as the dashboard's Resolve, Ignore, Reopen and Assign actions do, " +
	"and return the issue as it is afterwards. Set any of status and assignee; a field you omit stays as it is. " +
	"status resolved marks the issue fixed (a new event reopens it as a regression); unresolved reopens it; " +
	"ignored hides it, forever unless ignore_until names exactly one condition that brings it back. " +
	"Requires a token or connection with read and write access; ask the user before changing an issue they did not ask you to change."

const readOnlyRefusal = "this connection is read-only: update_issue needs a personal API token with read and write access, " +
	"or an OAuth connection approved with write access (Account → AI assistants in Faultline)"

const (
	assigneeMe   = "me"
	assigneeNone = "none"
)

type MCPAssignableUsers interface {
	ListAssignable(ctx context.Context, scope auth.ProjectScope, projectSlug string) ([]auth.User, error)
}

type updateIssueInput struct {
	IssueID     int64           `json:"issue_id" jsonschema:"the issue id from search_issues"`
	Status      string          `json:"status,omitempty" jsonschema:"resolved, unresolved or ignored; omit to keep the status"`
	IgnoreUntil *mcpIgnoreUntil `json:"ignore_until,omitempty" jsonschema:"only with status ignored: the one condition that ends the ignore; omit to ignore until changed by hand"`
	Assignee    *string         `json:"assignee,omitempty" jsonschema:"me to assign yourself, none to unassign, or the email of a user who can read the issue's project; omit to keep the assignee"`
}

type mcpIgnoreUntil struct {
	Duration *string `json:"duration,omitempty" jsonschema:"for 1h, 24h, 7d or 30d"`
	Events   *int64  `json:"events,omitempty" jsonschema:"until 10, 100 or 1000 more events"`
	Users    *int64  `json:"users,omitempty" jsonschema:"until 10, 100 or 1000 more affected users"`
}

type updateIssueOutput struct {
	Issue issueResponse `json:"issue"`
}

func (t mcpTools) updateIssue(ctx context.Context, _ *mcp.CallToolRequest, input updateIssueInput) (*mcp.CallToolResult, any, error) {
	if !t.caller.connection.canWrite {
		return nil, nil, errors.New(readOnlyRefusal)
	}
	if input.IssueID <= 0 {
		return nil, nil, errors.New("invalid issue id")
	}
	if input.Status == "" && input.Assignee == nil {
		return nil, nil, errors.New("nothing to update: set status, assignee or both")
	}
	status := issue.Status(input.Status)
	if input.Status != "" && !issue.ValidateStatus(status) {
		return nil, nil, errors.New("invalid status: must be resolved, unresolved or ignored")
	}
	condition, err := input.ignoreCondition(status)
	if err != nil {
		return nil, nil, err
	}
	issues := t.handler.dependencies.Issues
	scope := t.caller.scope
	current, err := t.writableIssue(ctx, input.IssueID)
	if err != nil {
		return nil, nil, err
	}
	var assigneeID *int64
	if input.Assignee != nil {
		assigneeID, err = t.resolveAssignee(ctx, current, *input.Assignee)
		if err != nil {
			return nil, nil, err
		}
	}
	switch {
	case condition != nil:
		err = issues.Ignore(ctx, scope, input.IssueID, *condition)
	case input.Status != "":
		err = issues.SetStatus(ctx, scope, input.IssueID, status)
	}
	if err != nil {
		return nil, nil, t.triageError("update issue status", err)
	}
	if input.Assignee != nil {
		if err := issues.SetAssignee(ctx, scope, input.IssueID, assigneeID, t.caller.user.ID); err != nil {
			return nil, nil, t.triageError("update issue assignee", err)
		}
	}
	updated, err := issues.IssueDetail(ctx, scope, input.IssueID)
	if err != nil {
		return nil, nil, t.triageError("reload issue", err)
	}
	return nil, updateIssueOutput{Issue: toIssueResponse(updated.Issue)}, nil
}

func (input updateIssueInput) ignoreCondition(status issue.Status) (*issue.IgnoreCondition, error) {
	if input.IgnoreUntil == nil {
		return nil, nil
	}
	if status != issue.StatusIgnored {
		return nil, errors.New(`invalid ignore_until: allowed only with status "ignored"`)
	}
	until := input.IgnoreUntil
	condition, err := issue.NewIgnoreCondition(until.Duration, until.Events, until.Users)
	if conditionError, ok := errors.AsType[*issue.IgnoreConditionError](err); ok {
		return nil, errors.New(ignoreConditionMessage(conditionError))
	}
	if err != nil {
		return nil, err
	}
	return &condition, nil
}

func (t mcpTools) writableIssue(ctx context.Context, id int64) (issue.Issue, error) {
	detail, err := t.handler.dependencies.Issues.IssueDetail(ctx, t.caller.scope, id)
	if err != nil {
		return issue.Issue{}, t.triageError("load issue", err)
	}
	if detail.Issue.MergedIntoID != nil {
		return issue.Issue{}, fmt.Errorf("issue %d was merged into issue %d; update that one", id, *detail.Issue.MergedIntoID)
	}
	return detail.Issue, nil
}

func (t mcpTools) resolveAssignee(ctx context.Context, target issue.Issue, assignee string) (*int64, error) {
	assignee = strings.TrimSpace(assignee)
	switch assignee {
	case assigneeNone:
		return nil, nil
	case assigneeMe:
		id := t.caller.user.ID
		return &id, nil
	case "":
		return nil, errors.New("invalid assignee: use me, none or a user's email")
	}
	users, err := t.handler.dependencies.Users.ListAssignable(ctx, t.caller.scope, target.ProjectSlug)
	if errors.Is(err, auth.ErrNotFound) {
		return nil, errors.New("issue not found")
	}
	if err != nil {
		return nil, t.internal("list assignable users", err)
	}
	for _, user := range users {
		if strings.EqualFold(user.Email, assignee) {
			id := user.ID
			return &id, nil
		}
	}
	return nil, fmt.Errorf("no active user with email %q can read project %s", assignee, target.ProjectSlug)
}

func (t mcpTools) triageError(operation string, err error) error {
	if conditionError, ok := errors.AsType[*issue.IgnoreConditionError](err); ok {
		return errors.New(ignoreConditionMessage(conditionError))
	}
	switch {
	case errors.Is(err, issue.ErrNotFound):
		return errors.New("issue not found")
	case errors.Is(err, issue.ErrInvalidAssignee):
		return errors.New("invalid assignee: the user cannot be assigned this issue")
	case isInvalidTriageInput(err):
		return errors.New("invalid issue update")
	default:
		return t.internal(operation, err)
	}
}
