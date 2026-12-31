//go:build integration

package postgres_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/issue"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

func TestProjectCountsCountOnlyWhatTheListShows(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	now := time.Now()
	seed := func(letter, status string, firstSeen, lastSeen time.Time) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, `
			INSERT INTO issues (project_id, fingerprint, title, status, first_seen, last_seen)
			VALUES ($1, $2, 'boom', $3, $4, $5) RETURNING id
		`, projectID, strings.Repeat(letter, 64), status, firstSeen, lastSeen).Scan(&id); err != nil {
			t.Fatalf("seed issue %s: %v", letter, err)
		}
		return id
	}
	week, month := now.Add(-7*24*time.Hour), now.Add(-30*24*time.Hour)
	target := seed("a", "unresolved", week, now)
	seed("b", "unresolved", now, now)
	seed("c", "unresolved", month, month)
	seed("d", "resolved", now, now)
	merged := seed("e", "unresolved", now, now)
	if _, err := pool.Exec(ctx, `UPDATE issues SET merged_into_id = $1 WHERE id = $2`, target, merged); err != nil {
		t.Fatalf("merge: %v", err)
	}
	repository := storagepostgres.NewIssueRepository(pool)

	for name, test := range map[string]struct {
		scope access.Scope
		want  []issue.ProjectCounts
	}{
		"every project":   {access.Unrestricted(), []issue.ProjectCounts{{ProjectSlug: testProjectSlug, Unresolved: 2, New: 1}}},
		"another project": {access.Limited([]int64{projectID + 1}), nil},
	} {
		got, err := repository.ProjectCounts(ctx, test.scope, now.Add(-14*24*time.Hour), now.Add(-24*time.Hour))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: counts = %+v, want %+v", name, got, test.want)
		}
	}
}
