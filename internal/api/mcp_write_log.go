package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	toolUpdateIssue = "update_issue"
	toolMergeIssues = "merge_issues"
)

var issueWriteTools = []string{toolUpdateIssue, toolMergeIssues, toolCreateIssueTask}

func (h *MCPHandler) logUnsuccessfulWrites(caller mcpCaller) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, request mcp.Request) (mcp.Result, error) {
			result, err := next(ctx, method, request)
			call, ok := request.(*mcp.CallToolRequest)
			if !ok || !mcp.HasParams(request) || !slices.Contains(issueWriteTools, call.Params.Name) {
				return result, err
			}
			if outcome := unsuccessfulOutcome(result, err); outcome != "" {
				h.audit(fmt.Sprintf("mcp tool %q %s for user %d with %s%s",
					call.Params.Name, outcome, caller.user.ID, caller.connection.credential, calledIssue(call.Params.Arguments)))
			}
			return result, err
		}
	}
}

func unsuccessfulOutcome(result mcp.Result, err error) string {
	if answer, ok := result.(*mcp.CallToolResult); ok && err == nil && answer != nil {
		if !answer.IsError {
			return ""
		}
		err = answer.GetError()
	}
	if errors.Is(err, errMCPInternal) {
		return "failed"
	}
	return "refused"
}

func calledIssue(arguments json.RawMessage) string {
	var named struct {
		IssueID       int64 `json:"issue_id"`
		SourceIssueID int64 `json:"source_issue_id"`
		TargetIssueID int64 `json:"target_issue_id"`
	}
	if err := json.Unmarshal(arguments, &named); err != nil {
		return ""
	}
	switch {
	case named.IssueID > 0:
		return fmt.Sprintf(" on issue %d", named.IssueID)
	case named.SourceIssueID > 0 && named.TargetIssueID > 0:
		return fmt.Sprintf(" on issues %d and %d", named.SourceIssueID, named.TargetIssueID)
	default:
		return ""
	}
}
