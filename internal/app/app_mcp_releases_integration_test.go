//go:build integration

package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ramilS/faultline/internal/storage"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

func seedReleaseEvents(t *testing.T, pool *pgxpool.Pool, projectID int64, title string, releases ...string) int64 {
	t.Helper()
	fingerprint := paddedFingerprint(title)
	start := time.Now().UTC().Add(-time.Hour)
	for index, release := range releases {
		seen := start.Add(time.Duration(index) * time.Minute)
		if err := storagepostgres.NewEventSink(pool).PersistBatch(t.Context(), storage.Batch{
			ProjectID: projectID,
			Releases:  []string{release},
			Issues: []storage.IssueDelta{{
				Fingerprint: fingerprint, Title: title, Level: "error", Count: 1, FirstSeen: seen, LastSeen: seen,
				Tags: []storage.TagDelta{{Key: "release", Value: release, Count: 1, FirstSeen: seen, LastSeen: seen}},
			}},
			Events: []storage.EventRow{{
				ProjectID: projectID, EventID: uuid.New(), Timestamp: seen, ReceivedAt: seen,
				Level: "error", Message: title, Release: &release, Fingerprint: fingerprint,
				Payload: json.RawMessage(`{}`),
			}},
		}); err != nil {
			t.Fatalf("seed %s of %s: %v", title, release, err)
		}
	}
	var issueID int64
	if err := pool.QueryRow(t.Context(), `SELECT id FROM issues WHERE fingerprint = $1`, fingerprint).Scan(&issueID); err != nil {
		t.Fatalf("read back issue %s: %v", title, err)
	}
	return issueID
}

func connectMobile(t *testing.T) (session *mcp.ClientSession, crash int64) {
	t.Helper()
	server, fixture := startServerForMemberOfWebOnly(t)
	var webID int64
	if err := fixture.pool.QueryRow(t.Context(), `SELECT id FROM projects WHERE slug = 'web'`).Scan(&webID); err != nil {
		t.Fatalf("find web: %v", err)
	}
	seedReleaseEvents(t, fixture.pool, webID, "plain", "0.5.0")
	seedReleaseEvents(t, fixture.pool, webID, "build-only", "0.5.0+9")
	seedReleaseEvents(t, fixture.pool, webID, "no-build", "com.acme.app@0.5.0")
	seedReleaseEvents(t, fixture.pool, webID, "other-version", "com.acme.app@10.5.0+17", "com.acme.app@0.5.01+17")
	crash = seedReleaseEvents(t, fixture.pool, webID, "crash", "com.acme.app@0.5.0+17", "com.acme.app@0.5.1+18")
	return connectMCP(t, server, createAPIToken(t, server, fixture.cookie).raw), crash
}

func TestMCPSearchFindsAVersionInsideAPackageRelease(t *testing.T) {
	session, _ := connectMobile(t)
	for name, test := range map[string]struct {
		release []string
		want    string
	}{
		"version":          {[]string{"0.5.0"}, "crash,no-build,build-only,plain"},
		"version build":    {[]string{"0.5.0+17"}, "crash"},
		"excluded version": {[]string{"!0.5.0"}, "local,other-version"},
		"full release":     {[]string{"com.acme.app@0.5.0"}, "no-build"},
		"escaped bang":     {[]string{`\!com.acme.app@0.5.0+17`, "0.5.1"}, "crash"},
		"wildcard":         {[]string{"*@0.5.1*"}, "crash"},
	} {
		t.Run(name, func(t *testing.T) {
			found, _ := callTool(t, session, "search_issues", map[string]any{"project": "web", "release": test.release})
			got := issueTitles(t, found)
			want := strings.Split(test.want, ",")
			if !sameTitles(got, want) {
				t.Errorf("titles = %v, want %v", got, want)
			}
			if _, hinted := found["hint"]; hinted {
				t.Errorf("a search with results carries a hint: %v", found["hint"])
			}
		})
	}
}

func TestMCPSearchExplainsAnUnknownRelease(t *testing.T) {
	session, _ := connectMobile(t)

	unknown, _ := callTool(t, session, "search_issues", map[string]any{"project": "web", "release": []string{"9.9.9"}})
	if hint, _ := unknown["hint"].(string); !strings.Contains(hint, "list_tag_values") {
		t.Errorf("hint = %q, want a pointer to list_tag_values", hint)
	}
	unfiltered, _ := callTool(t, session, "search_issues", map[string]any{"project": "web", "level": []string{"fatal"}})
	if hint, hinted := unfiltered["hint"]; hinted {
		t.Errorf("a search without a release filter carries the hint %v", hint)
	}
}

func TestMCPReadsAnIssueInOneRelease(t *testing.T) {
	session, crash := connectMobile(t)

	assertAnswers(t, session, "get_issue", map[string]any{"issue_id": crash},
		"releases: com.acme.app@0.5.0+17, com.acme.app@0.5.1+18\n", "release: com.acme.app@0.5.1+18 ·")
	assertAnswers(t, session, "get_issue", map[string]any{"issue_id": crash, "release": "0.5.0"},
		"release: com.acme.app@0.5.0+17 ·")

	events, _ := callTool(t, session, "list_issue_events", map[string]any{"issue_id": crash, "release": "0.5.0"})
	listed, _ := events["events"].([]any)
	if len(listed) != 1 || listed[0].(map[string]any)["release"] != "com.acme.app@0.5.0+17" {
		t.Errorf("events of 0.5.0 = %v, want only the one of build 17", listed)
	}
}

func TestMCPRefusesAnIssueReleaseItCannotRead(t *testing.T) {
	session, crash := connectMobile(t)
	for name, test := range map[string]struct {
		arguments map[string]any
		want      string
	}{
		"no event":   {map[string]any{"issue_id": crash, "release": "9.9.9"}, "com.acme.app@0.5.1+18"},
		"both":       {map[string]any{"issue_id": crash, "release": "0.5.0", "event_id": uuid.NewString()}, "not both"},
		"no issue":   {map[string]any{"issue_id": crash + 1000, "release": "0.5.0"}, "issue not found"},
		"exclusion":  {map[string]any{"issue_id": crash, "release": "!0.5.0"}, "cannot be excluded"},
		"only blank": {map[string]any{"issue_id": crash, "release": " "}, "must not be blank"},
	} {
		t.Run(name, func(t *testing.T) {
			text, isError := callToolText(t, session, "get_issue", test.arguments)
			if !isError || !strings.Contains(text, test.want) {
				t.Errorf("get_issue = %q, error=%v; want a refusal with %q", text, isError, test.want)
			}
		})
	}
}

func sameTitles(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	counts := make(map[string]int, len(want))
	for _, title := range want {
		counts[title]++
	}
	for _, title := range got {
		counts[title]--
		if counts[title] < 0 {
			return false
		}
	}
	return true
}
