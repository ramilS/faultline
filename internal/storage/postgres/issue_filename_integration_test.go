//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/storage"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

func persistFramedEvent(t *testing.T, ctx context.Context, sink storage.EventSink, projectID int64, fingerprint, culprit, frameFilenames string) {
	t.Helper()
	at := time.Now()
	err := sink.PersistBatch(ctx, storage.Batch{
		ProjectID: projectID,
		Issues: []storage.IssueDelta{{
			Fingerprint: fingerprint, Title: fingerprint[:4], Culprit: culprit, Level: "error", Count: 1,
			FirstSeen: at, LastSeen: at, FrameFilenames: frameFilenames,
		}},
		Events: []storage.EventRow{newEventRow(projectID, fingerprint, at)},
	})
	if err != nil {
		t.Fatalf("persist batch: %v", err)
	}
}

func filenameMatches(t *testing.T, ctx context.Context, pool *pgxpool.Pool, predicate issue.Predicate) []string {
	t.Helper()
	page, err := storagepostgres.NewIssueRepository(pool).List(ctx, issue.ListFilters{
		ProjectSlug: testProjectSlug, Scope: access.Unrestricted(), Predicates: []issue.Predicate{predicate}, Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	titles := make([]string, 0, len(page.Issues))
	for _, listed := range page.Issues {
		titles = append(titles, listed.Title)
	}
	slices.Sort(titles)
	return titles
}

func TestFilenameFilterMatchesFrameFilenamesAndCulprit(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	sink := storagepostgres.NewEventSink(pool)
	persistFramedEvent(t, ctx, sink, projectID, hex64("cart"), "render", "src/Cart.tsx\nnode_modules/react-dom/index.js")
	persistFramedEvent(t, ctx, sink, projectID, hex64("api_"), "fetchUser (api.ts)", "")
	persistFramedEvent(t, ctx, sink, projectID, hex64("othr"), "main", "src/main.go")

	cases := []struct {
		name      string
		predicate issue.Predicate
		want      []string
	}{
		{"frame filename, case-insensitively", issue.Predicate{Field: issue.FieldFilename, Values: []string{"cart.TSX"}}, []string{"cart"}},
		{"culprit", issue.Predicate{Field: issue.FieldFilename, Values: []string{"api.ts"}}, []string{"api_"}},
		{"any of several values", issue.Predicate{Field: issue.FieldFilename, Values: []string{"react-dom", "main.go"}}, []string{"cart", "othr"}},
		{"wildcard", issue.Predicate{Field: issue.FieldFilename, Values: []string{"src/*.go"}}, []string{"othr"}},
		{"not across two filenames", issue.Predicate{Field: issue.FieldFilename, Values: []string{"tsx*node_modules"}}, []string{}},
		{"negated", issue.Predicate{Field: issue.FieldFilename, Negate: true, Values: []string{"src/"}}, []string{"api_"}},
	}
	for _, testCase := range cases {
		if got := filenameMatches(t, ctx, pool, testCase.predicate); !slices.Equal(got, testCase.want) {
			t.Errorf("%s: matched %v, want %v", testCase.name, got, testCase.want)
		}
	}
}

func TestFrameFilenamesFillAnIssueStoredWithoutThemOnItsNextEvent(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	sink := storagepostgres.NewEventSink(pool)
	persistFramedEvent(t, ctx, sink, projectID, hex64("late"), "main", "")
	persistFramedEvent(t, ctx, sink, projectID, hex64("late"), "main", "src/late.js")
	persistFramedEvent(t, ctx, sink, projectID, hex64("late"), "main", "src/other.js")

	if got := filenameMatches(t, ctx, pool, issue.Predicate{Field: issue.FieldFilename, Values: []string{"late.js"}}); len(got) != 1 {
		t.Fatalf("late.js matched %v, want the issue filled by its second event", got)
	}
	if got := filenameMatches(t, ctx, pool, issue.Predicate{Field: issue.FieldFilename, Values: []string{"other.js"}}); len(got) != 0 {
		t.Fatalf("other.js matched %v, want the first stored filenames kept", got)
	}
}
