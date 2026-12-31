//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

type changesWorld struct {
	ctx        context.Context
	pool       *pgxpool.Pool
	repository issue.Repository
	web        int64
	issueID    int64
	person     int64
	agent      int64
}

func newChangesWorld(t *testing.T) changesWorld {
	t.Helper()
	world := changesWorld{ctx: t.Context(), pool: testdatabase.Migrated(t)}
	world.repository = postgres.NewIssueRepository(world.pool)
	world.web, _ = seedTwoProjectsWithAnIssueEach(t, world.pool)
	world.issueID = seedBareIssue(t, world.pool, world.web, strings.Repeat("c", 64), "Checkout")
	world.person = seedViewer(t, world.pool, "alice@example.com")
	mustScanRow(t, world.pool, []any{&world.agent}, `
		INSERT INTO users (email, name, role, kind) VALUES ('agent-1@agents.invalid', 'Nightly triage', 'member', 'agent') RETURNING id
	`)
	return world
}

func (w changesWorld) changes(t *testing.T, issueID int64) []issue.Change {
	t.Helper()
	page, err := w.repository.Changes(w.ctx, access.Limited([]int64{w.web}), issueID, 0, 50)
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	return page.Changes
}

func TestEveryChangeOfAnIssueIsRecordedOnce(t *testing.T) {
	world := newChangesWorld(t)
	ctx, scope, id := world.ctx, access.Unrestricted(), world.issueID
	source := seedBareIssue(t, world.pool, world.web, strings.Repeat("d", 64), "Checkout again")
	alice := &issue.ChangePerson{ID: world.person, Name: "alice@example.com", Kind: auth.KindHuman}
	bot := &issue.ChangePerson{ID: world.agent, Name: "Nightly triage", Kind: auth.KindAgent}
	dashboard := issue.Actor{UserID: world.person, Source: issue.SourceDashboard}
	viaToken := issue.Actor{UserID: world.agent, Source: issue.SourceMCP, APITokenID: 41}
	resolved, err := issue.NewResolvedIn("0.5.2")
	if err != nil {
		t.Fatal(err)
	}

	unresolvedState := issue.ChangeState{Status: issue.StatusUnresolved}
	forTenEvents := issue.ChangeState{Status: issue.StatusIgnored, IgnoreUntil: &issue.ActiveIgnore{Kind: issue.IgnoreForEvents, Count: 10}}
	inRelease := issue.ChangeState{Status: issue.StatusResolved, ResolvedInRelease: "0.5.2"}
	steps := []struct {
		name          string
		kind          issue.ChangeKind
		actor         issue.Actor
		author        *issue.ChangePerson
		change        func(actor issue.Actor) error
		before, after issue.ChangeState
	}{
		{"ignore", issue.ChangeOfStatus, viaToken, bot, func(actor issue.Actor) error {
			return world.repository.Ignore(ctx, scope, actor, id, issue.IgnoreCondition{Kind: issue.IgnoreForEvents, Count: 10})
		}, unresolvedState, forTenEvents},
		{"resolve in a release", issue.ChangeOfStatus, issue.Actor{UserID: world.person, Source: issue.SourceMCP, OAuthGrantID: 7}, alice, func(actor issue.Actor) error {
			return world.repository.ResolveIn(ctx, scope, actor, id, resolved)
		}, forTenEvents, inRelease},
		{"reopen", issue.ChangeOfStatus, issue.Actor{UserID: world.person, Source: issue.SourceTelegram}, alice, func(actor issue.Actor) error {
			return world.repository.UpdateStatus(ctx, scope, actor, id, issue.StatusUnresolved)
		}, inRelease, unresolvedState},
		{"rename", issue.ChangeOfTitle, dashboard, alice, func(actor issue.Actor) error {
			return world.repository.Rename(ctx, scope, actor, id, "Checkout fails")
		}, issue.ChangeState{}, issue.ChangeState{Title: "Checkout fails"}},
		{"assign", issue.ChangeOfAssignee, dashboard, alice, func(actor issue.Actor) error {
			return world.repository.Assign(ctx, scope, actor, id, &world.agent)
		}, issue.ChangeState{}, issue.ChangeState{Assignee: bot}},
		{"merge", issue.ChangeByMerge, dashboard, alice, func(actor issue.Actor) error {
			_, err := world.repository.MergeIssue(ctx, scope, actor, source, id)
			return err
		}, issue.ChangeState{}, issue.ChangeState{MergedIssueID: source}},
	}

	for index, step := range steps {
		if err := step.change(step.actor); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if step.kind != issue.ChangeByMerge {
			if err := step.change(step.actor); err != nil {
				t.Fatalf("%s again: %v", step.name, err)
			}
		}
		changes := world.changes(t, id)
		if len(changes) != index+1 {
			t.Fatalf("after %s and the same again: %d changes, want %d", step.name, len(changes), index+1)
		}
		got := changes[0]
		if got.Kind != step.kind || got.Source != step.actor.Source || deref(got.APITokenID) != step.actor.APITokenID || deref(got.OAuthGrantID) != step.actor.OAuthGrantID {
			t.Errorf("%s: recorded %+v, want kind %s by %+v", step.name, got, step.kind, step.actor)
		}
		if !reflect.DeepEqual(got.Author, step.author) {
			t.Errorf("%s: author = %+v, want %+v", step.name, got.Author, step.author)
		}
		if !reflect.DeepEqual(got.Before, step.before) || !reflect.DeepEqual(got.After, step.after) {
			t.Errorf("%s: %+v → %+v, want %+v → %+v", step.name, got.Before, got.After, step.before, step.after)
		}
	}
}

func TestAMergedIssueBringsItsHistoryAlong(t *testing.T) {
	world := newChangesWorld(t)
	actor := issue.Actor{UserID: world.person, Source: issue.SourceDashboard}
	source := seedBareIssue(t, world.pool, world.web, strings.Repeat("d", 64), "Checkout again")
	if err := world.repository.Rename(world.ctx, access.Unrestricted(), actor, source, "Before the merge"); err != nil {
		t.Fatal(err)
	}

	if _, err := world.repository.MergeIssue(world.ctx, access.Unrestricted(), actor, source, world.issueID); err != nil {
		t.Fatal(err)
	}

	changes := world.changes(t, world.issueID)
	if len(changes) != 2 || changes[0].IssueID != world.issueID || changes[1].IssueID != source || changes[1].After.Title != "Before the merge" {
		t.Errorf("changes = %+v, want the merge, then the rename of issue %d", changes, source)
	}
}

func deref(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}

func TestIgnoringForATimeRecordsUntilWhen(t *testing.T) {
	world := newChangesWorld(t)

	actor := issue.Actor{UserID: world.person, Source: issue.SourceDashboard}
	if err := world.repository.Ignore(world.ctx, access.Unrestricted(), actor, world.issueID, issue.IgnoreCondition{Kind: issue.IgnoreForDuration, Duration: time.Hour}); err != nil {
		t.Fatal(err)
	}

	changes := world.changes(t, world.issueID)
	if len(changes) != 1 || changes[0].After.IgnoreUntil == nil {
		t.Fatalf("changes = %+v", changes)
	}
	if left := time.Until(changes[0].After.IgnoreUntil.Until); left < 50*time.Minute || left > 70*time.Minute {
		t.Errorf("ignored for %s, want an hour", left)
	}
}

func TestAChangeThatFailsLeavesNoRecord(t *testing.T) {
	world := newChangesWorld(t)
	actor := issue.Actor{UserID: world.person, Source: issue.SourceDashboard}
	mustExec(t, world.pool, `UPDATE issues SET users_seen = 1000000 WHERE id = $1`, world.issueID)

	var refused *issue.IgnoreConditionError
	if err := world.repository.Ignore(world.ctx, access.Unrestricted(), actor, world.issueID, issue.IgnoreCondition{Kind: issue.IgnoreForUsers, Count: 10}); !errors.As(err, &refused) {
		t.Fatalf("Ignore = %v, want a refused condition", err)
	}

	if changes := world.changes(t, world.issueID); len(changes) != 0 {
		t.Errorf("a rolled back change left %+v", changes)
	}
}

func TestAChangeThatCannotBeRecordedIsNotMade(t *testing.T) {
	world := newChangesWorld(t)

	err := world.repository.UpdateStatus(world.ctx, access.Unrestricted(), issue.Actor{UserID: world.person, Source: "unknown"}, world.issueID, issue.StatusResolved)
	if err == nil {
		t.Fatal("a change from an unknown source was accepted")
	}

	detail, err := world.repository.Detail(world.ctx, access.Unrestricted(), world.issueID)
	if err != nil || detail.Issue.Status != issue.StatusUnresolved {
		t.Errorf("status = %s, %v; want unresolved", detail.Issue.Status, err)
	}
}

func TestChangesArePagedAndStayInsideTheScope(t *testing.T) {
	world := newChangesWorld(t)
	actor := issue.Actor{UserID: world.person, Source: issue.SourceDashboard}
	for _, title := range []string{"one", "two", "three"} {
		if err := world.repository.Rename(world.ctx, access.Unrestricted(), actor, world.issueID, title); err != nil {
			t.Fatal(err)
		}
	}
	scope := access.Limited([]int64{world.web})

	first, err := world.repository.Changes(world.ctx, scope, world.issueID, 0, 2)
	if err != nil || len(first.Changes) != 2 || first.Changes[0].After.Title != "three" || first.NextBefore != first.Changes[1].ID {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	last, err := world.repository.Changes(world.ctx, scope, world.issueID, first.NextBefore, 2)
	if err != nil || len(last.Changes) != 1 || last.Changes[0].After.Title != "one" || last.NextBefore != 0 {
		t.Fatalf("last page = %+v, %v", last, err)
	}
	if _, err := world.repository.Changes(world.ctx, access.Limited([]int64{world.web + 1000}), world.issueID, 0, 2); !errors.Is(err, issue.ErrNotFound) {
		t.Errorf("an issue out of scope answered %v, want not found", err)
	}
}

func TestAMergedIssueCannotBeChanged(t *testing.T) {
	world := newChangesWorld(t)
	ctx, scope := world.ctx, access.Unrestricted()
	actor := issue.Actor{UserID: world.person, Source: issue.SourceDashboard}
	merged := seedBareIssue(t, world.pool, world.web, strings.Repeat("d", 64), "Checkout again")
	if _, err := world.repository.MergeIssue(ctx, scope, actor, merged, world.issueID); err != nil {
		t.Fatal(err)
	}

	for name, change := range map[string]func() error{
		"status": func() error {
			return world.repository.UpdateStatus(ctx, scope, actor, merged, issue.StatusResolved)
		},
		"release": func() error {
			return world.repository.ResolveIn(ctx, scope, actor, merged, issue.ResolvedIn{Release: "0.5.2"})
		},
		"ignore": func() error {
			return world.repository.Ignore(ctx, scope, actor, merged, issue.IgnoreCondition{Kind: issue.IgnoreForEvents, Count: 10})
		},
		"assignee": func() error { return world.repository.Assign(ctx, scope, actor, merged, &world.person) },
		"title":    func() error { return world.repository.Rename(ctx, scope, actor, merged, "Renamed") },
	} {
		if err := change(); !errors.Is(err, issue.ErrNotFound) {
			t.Errorf("changing the %s of a merged issue = %v, want not found", name, err)
		}
	}
	if changes := world.changes(t, world.issueID); len(changes) != 1 {
		t.Errorf("history = %+v, want only the merge", changes)
	}
}
