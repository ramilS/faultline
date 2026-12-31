//go:build integration

package postgres_test

import (
	"errors"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/notify"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

func TestRenameOverridesTheDisplayTitleUntilReset(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	repository := storagepostgres.NewIssueRepository(pool)
	issueID := seedBareIssue(t, pool, projectID, hex64("rename"), "bu4: Source error")
	if err := repository.RefreshDisplayLabels(ctx, issueID, issue.Labels{Title: "SourceException: Source error"}); err != nil {
		t.Fatal(err)
	}
	listed := func(text string) []issue.Issue {
		t.Helper()
		page, err := repository.List(ctx, issue.ListFilters{ProjectSlug: testProjectSlug, Scope: access.Unrestricted(), Text: text, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		return page.Issues
	}

	if err := repository.Rename(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, issueID, "Checkout fails"); err != nil {
		t.Fatal(err)
	}
	if err := repository.RefreshDisplayLabels(ctx, issueID, issue.Labels{Title: "SourceException: Other"}); err != nil {
		t.Fatal(err)
	}

	detail, err := repository.Detail(ctx, access.Unrestricted(), issueID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Issue.DisplayTitle != "Checkout fails" || detail.Issue.CustomTitle != "Checkout fails" {
		t.Fatalf("detail display/custom = %q / %q, want the custom title", detail.Issue.DisplayTitle, detail.Issue.CustomTitle)
	}
	if issues := listed(""); len(issues) != 1 || issues[0].DisplayTitle != "Checkout fails" {
		t.Fatalf("list = %+v, want the custom title", issues)
	}
	for _, text := range []string{"checkout", "bu4", "SourceException"} {
		if issues := listed(text); len(issues) != 1 {
			t.Fatalf("search %q found %d issues, want the renamed one", text, len(issues))
		}
	}

	if err := repository.Rename(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, issueID, ""); err != nil {
		t.Fatal(err)
	}
	detail, err = repository.Detail(ctx, access.Unrestricted(), issueID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Issue.DisplayTitle != "SourceException: Other" || detail.Issue.CustomTitle != "" {
		t.Fatalf("after reset display/custom = %q / %q, want the symbolicated title back", detail.Issue.DisplayTitle, detail.Issue.CustomTitle)
	}
}

func TestRenameRefusesAnIssueOutsideTheScope(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	repository := storagepostgres.NewIssueRepository(pool)
	issueID := seedBareIssue(t, pool, projectID, hex64("rename-scope"), "boom")

	err := repository.Rename(ctx, access.Limited(nil), issue.Actor{Source: issue.SourceDashboard}, issueID, "mine now")

	if !errors.Is(err, issue.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestNotificationsCarryTheCustomTitle(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "hook", Enabled: true, NotifyNew: true})
	persistEvent(t, ctx, storagepostgres.NewEventSink(pool), projectID, hex64("notify-rename"), "error", "production", time.Now())
	issueID := issueIDFor(t, ctx, pool, projectID, hex64("notify-rename"))
	if err := storagepostgres.NewIssueRepository(pool).Rename(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, issueID, "Checkout fails"); err != nil {
		t.Fatal(err)
	}

	claimed, err := storagepostgres.NewNotificationQueue(pool).Claim(ctx, time.Now(), 10, time.Minute)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("Claim = %+v, %v; want one delivery", claimed, err)
	}
	if n := claimed[0].Notification; n.Title != "boom" || n.DisplayTitle != "Checkout fails" {
		t.Fatalf("notification = %+v, want the raw title and the custom one as display title", n)
	}
}

func TestStatusChangeNotificationsCarryTheCustomTitle(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	createChannel(t, ctx, channels, projectID, notify.ChannelInput{Name: "statuses", Enabled: true, NotifyResolved: true})
	fingerprint := hex64("notify-rename-resolved")
	persistEvent(t, ctx, storagepostgres.NewEventSink(pool), projectID, fingerprint, "error", "production", time.Now())
	issueID := issueIDFor(t, ctx, pool, projectID, fingerprint)
	clearDeliveries(t, ctx, pool)
	repository := storagepostgres.NewIssueRepository(pool)
	if err := repository.Rename(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, issueID, "Checkout fails"); err != nil {
		t.Fatal(err)
	}

	if err := repository.UpdateStatus(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, issueID, issue.StatusResolved); err != nil {
		t.Fatal(err)
	}

	claimed, err := storagepostgres.NewNotificationQueue(pool).Claim(ctx, time.Now(), 10, time.Minute)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("Claim = %+v, %v; want the resolved delivery", claimed, err)
	}
	if n := claimed[0].Notification; n.Trigger != notify.TriggerResolved || n.DisplayTitle != "Checkout fails" {
		t.Fatalf("notification = %+v, want issue.resolved with the custom title", n)
	}
}
