//go:build integration

package postgres_test

import (
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/storage"
)

func (env escalationEnv) resolveIn(t *testing.T, issueID int64, release string) {
	t.Helper()
	resolved, err := issue.NewResolvedIn(release)
	if err != nil {
		t.Fatalf("resolved in: %v", err)
	}
	if err := env.repository.ResolveIn(env.ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, issueID, resolved); err != nil {
		t.Fatalf("resolve in %s: %v", release, err)
	}
	clearDeliveries(t, env.ctx, env.pool)
}

func (env escalationEnv) persistReleases(t *testing.T, fingerprints []string, releases ...string) {
	t.Helper()
	at := time.Now().UTC()
	batch := storage.Batch{ProjectID: env.projectID}
	for _, fingerprint := range fingerprints {
		batch.Issues = append(batch.Issues, storage.IssueDelta{
			Fingerprint: fingerprint, Title: "boom", Level: "error", Count: int64(len(releases)), FirstSeen: at, LastSeen: at,
		})
	}
	for index, release := range releases {
		row := newEventRow(env.projectID, fingerprints[index%len(fingerprints)], at)
		if release != "" {
			row.Release = &release
		}
		batch.Events = append(batch.Events, row)
	}
	if err := env.sink.PersistBatch(env.ctx, batch); err != nil {
		t.Fatalf("persist %v: %v", releases, err)
	}
}

func TestIssueResolvedInAVersionReopensOnlyFromIt(t *testing.T) {
	env := newEscalationEnv(t)
	for name, test := range map[string]struct {
		releases      []string
		wantRegressed string
	}{
		"older":                {[]string{"app@0.5.0+17", "app@0.5.1+18"}, ""},
		"older pre-release":    {[]string{"app@0.5.2-beta.1"}, ""},
		"same version":         {[]string{"app@0.5.2+19"}, "app@0.5.2+19"},
		"newer":                {[]string{"app@0.10.0"}, "app@0.10.0"},
		"newer after an older": {[]string{"app@0.5.0+17", "app@0.6.0+20"}, "app@0.6.0+20"},
		"unreadable":           {[]string{"app@0.5.0+17", "a1b2c3d"}, "a1b2c3d"},
	} {
		t.Run(name, func(t *testing.T) {
			fingerprint, issueID := env.seed(t, name, 1, nil)
			env.resolveIn(t, issueID, "0.5.2")

			env.persistReleases(t, []string{fingerprint}, test.releases...)

			detail := detailOf(t, env.ctx, env.repository, issueID)
			if detail.Issue.TimesSeen != int64(1+len(test.releases)) {
				t.Errorf("times seen = %d, want every event counted", detail.Issue.TimesSeen)
			}
			if test.wantRegressed == "" {
				if detail.Issue.Status != issue.StatusResolved || detail.Issue.ResolvedInRelease != "0.5.2" || detail.Regression != nil {
					t.Errorf("issue = %s in %q, regression %v; want resolved in 0.5.2", detail.Issue.Status, detail.Issue.ResolvedInRelease, detail.Regression)
				}
				env.wantNoDeliveries(t)
				return
			}
			if detail.Issue.Status != issue.StatusUnresolved || detail.Issue.ResolvedInRelease != "" {
				t.Errorf("issue = %s in %q, want unresolved", detail.Issue.Status, detail.Issue.ResolvedInRelease)
			}
			if detail.Regression == nil || detail.Regression.Release != test.wantRegressed {
				t.Errorf("regression = %+v, want in %s", detail.Regression, test.wantRegressed)
			}
			want := []queuedDelivery{{env.regressions.ID, issueID, string(notify.TriggerRegression), "production"}}
			if got := queuedDeliveries(t, env.ctx, env.pool); !equalDeliveries(got, want) {
				t.Errorf("deliveries = %+v, want %+v", got, want)
			}
		})
	}
}

func TestIssueResolvedInAVersionReopensOnAnEventWithoutARelease(t *testing.T) {
	env := newEscalationEnv(t)
	fingerprint, issueID := env.seed(t, "no release", 1, nil)
	env.resolveIn(t, issueID, "0.5.2")

	env.persistReleases(t, []string{fingerprint}, "")

	if detail := detailOf(t, env.ctx, env.repository, issueID); detail.Issue.Status != issue.StatusUnresolved || detail.Regression == nil {
		t.Fatalf("issue = %s, regression %v; want a regression", detail.Issue.Status, detail.Regression)
	}
}

func TestRegressionNotificationLinksTheEventThatReopened(t *testing.T) {
	env := newEscalationEnv(t)
	fingerprint, issueID := env.seed(t, "linked", 1, nil)
	env.resolveIn(t, issueID, "0.5.2")

	env.persistReleases(t, []string{fingerprint}, "app@0.5.0+17", "app@0.5.2+19")

	var release string
	mustScanRow(t, env.pool, []any{&release}, `
		SELECT e.release FROM notification_deliveries d JOIN events e ON e.event_id = d.event_id WHERE d.issue_id = $1`, issueID)
	if release != "app@0.5.2+19" {
		t.Fatalf("the notification links an event of %s, want the one that reopened the issue", release)
	}
}

func TestMergedIssueKeepsTheVersionOfItsTarget(t *testing.T) {
	env := newEscalationEnv(t)
	source, sourceID := env.seed(t, "merge source", 1, nil)
	_, targetID := env.seed(t, "merge target", 1, nil)
	if _, err := env.repository.MergeIssue(env.ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, sourceID, targetID); err != nil {
		t.Fatalf("merge: %v", err)
	}
	env.resolveIn(t, targetID, "0.5.2")

	env.persistReleases(t, []string{source}, "app@0.5.0+17")
	if detail := detailOf(t, env.ctx, env.repository, targetID); detail.Issue.Status != issue.StatusResolved || detail.Issue.TimesSeen != 3 {
		t.Fatalf("after an older event, target = %s seen %d, want resolved and counted", detail.Issue.Status, detail.Issue.TimesSeen)
	}

	env.persistReleases(t, []string{source}, "app@0.5.2+19")
	if detail := detailOf(t, env.ctx, env.repository, targetID); detail.Issue.Status != issue.StatusUnresolved || detail.Regression == nil {
		t.Fatalf("after an event of 0.5.2, target = %s, regression %v; want a regression", detail.Issue.Status, detail.Regression)
	}
}

func TestMergedFingerprintsReopenOnTheNewestOfThem(t *testing.T) {
	env := newEscalationEnv(t)
	first, firstID := env.seed(t, "first source", 1, nil)
	second, secondID := env.seed(t, "second source", 1, nil)
	_, targetID := env.seed(t, "shared target", 1, nil)
	for _, sourceID := range []int64{firstID, secondID} {
		if _, err := env.repository.MergeIssue(env.ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, sourceID, targetID); err != nil {
			t.Fatalf("merge: %v", err)
		}
	}
	env.resolveIn(t, targetID, "0.5.2")

	env.persistReleases(t, []string{first, second}, "app@0.6.0", "app@0.5.0")

	if detail := detailOf(t, env.ctx, env.repository, targetID); detail.Issue.Status != issue.StatusUnresolved {
		t.Fatalf("target = %s, want reopened by the newer of two merged fingerprints", detail.Issue.Status)
	}
}

func TestResolvingAgainWithoutAVersionReopensOnAnyEvent(t *testing.T) {
	env := newEscalationEnv(t)
	fingerprint, issueID := env.seed(t, "plain again", 1, nil)
	env.resolveIn(t, issueID, "0.5.2")
	if err := env.repository.UpdateStatus(env.ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, issueID, issue.StatusResolved); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if detail := detailOf(t, env.ctx, env.repository, issueID); detail.Issue.ResolvedInRelease != "" {
		t.Fatalf("resolved in = %q, want none", detail.Issue.ResolvedInRelease)
	}

	env.persistReleases(t, []string{fingerprint}, "app@0.5.0")

	if detail := detailOf(t, env.ctx, env.repository, issueID); detail.Issue.Status != issue.StatusUnresolved {
		t.Fatalf("issue = %s, want unresolved", detail.Issue.Status)
	}
}

func TestIssueListNamesTheResolvedVersion(t *testing.T) {
	env := newEscalationEnv(t)
	_, issueID := env.seed(t, "listed", 1, nil)
	env.resolveIn(t, issueID, "0.5.2")

	page, err := env.repository.List(env.ctx, issue.ListFilters{Scope: access.Unrestricted(), Limit: 10})
	if err != nil || len(page.Issues) != 1 || page.Issues[0].ResolvedInRelease != "0.5.2" {
		t.Fatalf("list = %+v (%v), want one issue resolved in 0.5.2", page.Issues, err)
	}
}
