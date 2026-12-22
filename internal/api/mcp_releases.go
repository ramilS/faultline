package api

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ramilS/faultline/internal/issue"
)

const (
	releaseFilterHint = "No issue matches. The version may be written differently in this project: " +
		"list_tag_values with key release, or app.version for a mobile app, names the values it sends."
	mcpNamedReleases = 10
)

// releasePatterns widens a bare version to the forms Sentry SDKs build a release from:
// package@version+build, with the package or the build left out.
func releasePatterns(release string) []string {
	if strings.ContainsAny(release, "@*") {
		return []string{release}
	}
	return []string{release, release + "+*", "*@" + release, "*@" + release + "+*"}
}

func releaseFilter(values []string) []string {
	widened := make([]string, 0, len(values))
	for _, raw := range values {
		value, negated := splitNegation(raw)
		if value == "" || strings.HasPrefix(value, "!") {
			widened = append(widened, raw)
			continue
		}
		for _, pattern := range releasePatterns(value) {
			if negated {
				pattern = "!" + pattern
			}
			widened = append(widened, pattern)
		}
	}
	return widened
}

func eventReleases(release string) ([]string, error) {
	if release == "" {
		return nil, nil
	}
	if strings.TrimSpace(release) == "" {
		return nil, errors.New("invalid release: it must not be blank")
	}
	if _, negated := splitNegation(release); negated {
		return nil, errors.New("invalid release: name the one to read, a release cannot be excluded here")
	}
	return releasePatterns(release), nil
}

func (t mcpTools) latestEventOfRelease(ctx context.Context, issueID int64, release string) (string, error) {
	patterns, err := eventReleases(release)
	if err != nil {
		return "", err
	}
	issues := t.handler.dependencies.Issues
	page, err := issues.IssueEvents(ctx, t.caller.scope, issue.EventQuery{IssueID: issueID, Limit: 1, Releases: patterns})
	if err != nil {
		return "", t.triageError("find event of release", err)
	}
	if len(page.Events) > 0 {
		return page.Events[0].EventID.String(), nil
	}
	detail, err := issues.IssueDetail(ctx, t.caller.scope, issueID)
	if err != nil {
		return "", t.triageError("load issue", err)
	}
	if target := detail.Issue.MergedIntoID; target != nil {
		return "", fmt.Errorf("issue %d was merged into issue %d; read that one", issueID, *target)
	}
	if len(detail.Releases) == 0 {
		return "", fmt.Errorf("issue %d has no release: its events name none", issueID)
	}
	named := detail.Releases[:min(len(detail.Releases), mcpNamedReleases)]
	return "", fmt.Errorf("issue %d has no stored event of release %q; it was seen in %s", issueID, release, strings.Join(named, ", "))
}
