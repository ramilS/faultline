package issue

import (
	"context"
	"fmt"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/auth"
)

type ChangeSource string

const (
	SourceDashboard ChangeSource = "dashboard"
	SourceMCP       ChangeSource = "mcp"
	SourceTelegram  ChangeSource = "telegram"
)

// Actor is who changes an issue and through what. Exactly one of APITokenID
// and OAuthGrantID is set when Source is SourceMCP, and neither otherwise.
type Actor struct {
	UserID       int64
	Source       ChangeSource
	APITokenID   int64
	OAuthGrantID int64
}

type ChangeKind string

const (
	ChangeOfStatus   ChangeKind = "status"
	ChangeOfTitle    ChangeKind = "title"
	ChangeOfAssignee ChangeKind = "assignee"
	ChangeByMerge    ChangeKind = "merge"
)

type ChangePerson struct {
	ID   int64
	Name string
	Kind auth.Kind
}

// ChangeState holds the fields its change's Kind is about; the others are zero.
type ChangeState struct {
	Status            Status
	ResolvedInRelease string
	// IgnoreUntil leaves SoFar zero.
	IgnoreUntil *ActiveIgnore
	// Title is "" for the computed title.
	Title         string
	Assignee      *ChangePerson
	MergedIssueID int64
}

type Change struct {
	ID int64
	// IssueID is the issue the change was made to: the listed one, or one merged
	// into it.
	IssueID int64
	// Author is nil once the account is gone.
	Author       *ChangePerson
	Source       ChangeSource
	APITokenID   *int64
	OAuthGrantID *int64
	Kind         ChangeKind
	Before       ChangeState
	After        ChangeState
	At           time.Time
}

// ChangePage is newest first. NextBefore is 0 on the last page.
type ChangePage struct {
	Changes    []Change
	NextBefore int64
}

// Changes lists what people and assistants changed on the issue and on those
// merged into it, older than the change
// before, or from the newest when before is 0.
func (s *Service) Changes(ctx context.Context, scope access.Scope, id, before int64) (ChangePage, error) {
	page, err := s.repository.Changes(ctx, scope, id, before, DefaultLimit)
	if err != nil {
		return ChangePage{}, fmt.Errorf("issue changes: %w", err)
	}
	return page, nil
}
