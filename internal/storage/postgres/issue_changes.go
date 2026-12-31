package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/issue"
)

// recordedStates builds, from an issues row, the JSON that issueState reads.
var recordedStates = map[issue.ChangeKind]string{
	issue.ChangeOfStatus: `jsonb_strip_nulls(jsonb_build_object(
		'status', status,
		'resolved_in_release', CASE WHEN status = 'resolved' THEN resolved_in_release END,
		'ignored_until', ignored_until,
		'ignore_until_times_seen', ignore_until_times_seen,
		'ignore_until_users_seen', ignore_until_users_seen,
		'ignore_threshold', ignore_threshold))`,
	issue.ChangeOfTitle:    `jsonb_build_object('title', custom_title)`,
	issue.ChangeOfAssignee: `jsonb_strip_nulls(jsonb_build_object('assignee_id', assignee_id))`,
}

type issueState struct {
	Status               issue.Status `json:"status"`
	ResolvedInRelease    string       `json:"resolved_in_release"`
	IgnoredUntil         *time.Time   `json:"ignored_until"`
	IgnoreUntilTimesSeen *int64       `json:"ignore_until_times_seen"`
	IgnoreUntilUsersSeen *int64       `json:"ignore_until_users_seen"`
	IgnoreThreshold      *int64       `json:"ignore_threshold"`
	Title                string       `json:"title"`
	MergedIssueID        int64        `json:"merged_issue_id"`
}

func (s issueState) change(assignee *issue.ChangePerson) issue.ChangeState {
	ignore := ignoreColumns{until: s.IgnoredUntil, timesSeenTarget: s.IgnoreUntilTimesSeen, usersSeenTarget: s.IgnoreUntilUsersSeen, threshold: s.IgnoreThreshold}.active(0, 0)
	if ignore != nil {
		ignore.SoFar = 0
	}
	return issue.ChangeState{
		Status: s.Status, ResolvedInRelease: s.ResolvedInRelease, IgnoreUntil: ignore,
		Title: s.Title, Assignee: assignee, MergedIssueID: s.MergedIssueID,
	}
}

// recordIssueChange runs change and records what it did to the issue, unless
// the issue is as it was. The caller holds the lock of the issue's row.
func recordIssueChange(ctx context.Context, tx pgx.Tx, actor issue.Actor, issueID int64, kind issue.ChangeKind, change func() error) error {
	state := recordedStates[kind]
	var before json.RawMessage
	if err := tx.QueryRow(ctx, `SELECT `+state+` FROM issues WHERE id = $1`, issueID).Scan(&before); err != nil {
		return translateIssueError("read issue before its change", err)
	}
	if err := change(); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO issue_changes (issue_id, actor_id, source, api_token_id, oauth_grant_id, kind, before, after)
		SELECT id, NULLIF($2::bigint, 0), $3, NULLIF($4::bigint, 0), NULLIF($5::bigint, 0), $6, $7::jsonb, `+state+`
		FROM issues WHERE id = $1 AND `+state+` <> $7::jsonb
	`, issueID, actor.UserID, string(actor.Source), actor.APITokenID, actor.OAuthGrantID, string(kind), before); err != nil {
		return fmt.Errorf("record issue change: %w", err)
	}
	return nil
}

func recordIssueMerge(ctx context.Context, tx pgx.Tx, actor issue.Actor, sourceID, targetID int64) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO issue_changes (issue_id, actor_id, source, api_token_id, oauth_grant_id, kind, before, after)
		VALUES ($1, NULLIF($2::bigint, 0), $3, NULLIF($4::bigint, 0), NULLIF($5::bigint, 0), $6, '{}', jsonb_build_object('merged_issue_id', $7::bigint))
	`, targetID, actor.UserID, string(actor.Source), actor.APITokenID, actor.OAuthGrantID, string(issue.ChangeByMerge), sourceID); err != nil {
		return fmt.Errorf("record issue merge: %w", err)
	}
	return nil
}

func (repository *issueRepository) Changes(ctx context.Context, scope access.Scope, issueID, before int64, limit int) (issue.ChangePage, error) {
	predicate, scopeArgs := scopePredicate(scope, "project_id", 2)
	var reachable bool
	if err := repository.pool.QueryRow(ctx, `SELECT true FROM issues WHERE id = $1`+predicate, append([]any{issueID}, scopeArgs...)...).Scan(&reachable); err != nil {
		return issue.ChangePage{}, translateIssueError("issue changes", err)
	}
	rows, err := repository.pool.Query(ctx, `
		SELECT c.id, c.issue_id, c.source, c.api_token_id, c.oauth_grant_id, c.kind, c.before, c.after, c.created_at,
		       actor.id, COALESCE(NULLIF(actor.name, ''), actor.email), actor.kind,
		       previous.id, COALESCE(NULLIF(previous.name, ''), previous.email), previous.kind,
		       next.id, COALESCE(NULLIF(next.name, ''), next.email), next.kind
		FROM issue_changes c
		LEFT JOIN users actor ON actor.id = c.actor_id
		LEFT JOIN users previous ON previous.id = (c.before->>'assignee_id')::bigint
		LEFT JOIN users next ON next.id = (c.after->>'assignee_id')::bigint
		WHERE (c.issue_id = $1 OR c.issue_id IN (SELECT id FROM issues WHERE merged_into_id = $1)) AND ($2::bigint = 0 OR c.id < $2)
		ORDER BY c.id DESC
		LIMIT $3
	`, issueID, before, limit+1)
	if err != nil {
		return issue.ChangePage{}, translateIssueError("issue changes", err)
	}
	changes, err := pgx.CollectRows(rows, scanIssueChange)
	if err != nil {
		return issue.ChangePage{}, translateIssueError("issue changes", err)
	}
	page := issue.ChangePage{Changes: changes}
	if len(changes) > limit {
		page.Changes = changes[:limit]
		page.NextBefore = changes[limit-1].ID
	}
	return page, nil
}

type personColumns struct {
	id   *int64
	name *string
	kind *auth.Kind
}

func (c personColumns) person() *issue.ChangePerson {
	if c.id == nil {
		return nil
	}
	return &issue.ChangePerson{ID: *c.id, Name: deref(c.name), Kind: deref(c.kind)}
}

func scanIssueChange(row pgx.CollectableRow) (issue.Change, error) {
	var (
		change                  issue.Change
		before, after           issueState
		author, previous, given personColumns
	)
	if err := row.Scan(&change.ID, &change.IssueID, &change.Source, &change.APITokenID, &change.OAuthGrantID, &change.Kind, &before, &after, &change.At,
		&author.id, &author.name, &author.kind, &previous.id, &previous.name, &previous.kind, &given.id, &given.name, &given.kind); err != nil {
		return issue.Change{}, err
	}
	change.At = change.At.UTC()
	change.Author = author.person()
	change.Before, change.After = before.change(previous.person()), after.change(given.person())
	return change, nil
}
