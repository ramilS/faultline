//go:build integration

package ingest_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/ingest"
	"github.com/ramilS/faultline/internal/pipeline"
	migrate "github.com/ramilS/faultline/internal/platform/migrate"
	"github.com/ramilS/faultline/internal/project"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

func TestSecurityEndpointStoresCSPViolationsAsGroupedIssues(t *testing.T) {
	databaseURL := testdatabase.StartTimescale(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	if err := migrate.Run(databaseURL, migrate.Up, &bytes.Buffer{}); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	defer pool.Close()

	repositories := storagepostgres.NewProjectRepository(pool)
	owner, err := repositories.Projects.Create(ctx, project.CreateProject{Slug: "shop", Name: "Shop", Platform: project.PlatformJavaScript})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	const publicKey = "security-public-key"
	if _, err := repositories.Keys.Create(ctx, project.CreateKey{ProjectID: owner.ID, PublicKey: publicKey, RateLimitRPS: 1000, RateLimitBurst: 1000}); err != nil {
		t.Fatalf("create ingest key: %v", err)
	}

	persistence := pipeline.New(storagepostgres.NewEventSink(pool), 1, time.Now, func(err error) {
		t.Errorf("persistence error: %v", err)
	})
	persistence.Start()
	handler := ingest.NewHandlerWithOptions(ingest.HandlerOptions{
		Store:       storagepostgres.NewIngestKeyStore(pool),
		Now:         time.Now,
		ReportError: func(err error) { t.Errorf("ingest error: %v", err) },
		Dispatch:    persistence.Dispatch,
		Settings:    ingest.NewProjectSettingsCache(storagepostgres.NewProjectSettingsStore(pool), time.Now).Lookup,
	})

	projectID := strconv.FormatInt(owner.ID, 10)
	report := func(key, contentType, body string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "/api/"+projectID+"/security/?sentry_key="+key, strings.NewReader(body))
		request.SetPathValue("project_id", projectID)
		request.Header.Set("Content-Type", contentType)
		recorder := httptest.NewRecorder()
		handler.ServeSecurity(recorder, request)
		return recorder
	}
	legacy := func(blocked, document string) string {
		return fmt.Sprintf(`{"csp-report":{"effective-directive":"script-src-elem","violated-directive":"script-src-elem","blocked-uri":%q,"document-uri":%q,"line-number":4}}`, blocked, document)
	}

	if refused := report("not-a-key", "application/csp-report", legacy("https://evil.example.net/a.js", "https://shop.example.com/")); refused.Code != http.StatusUnauthorized {
		t.Fatalf("unknown key: status = %d, want 401: %s", refused.Code, refused.Body)
	}
	for _, body := range []string{
		legacy("https://evil.example.net/a.js", "https://shop.example.com/"),
		legacy("https://evil.example.net/b.js", "https://shop.example.com/cart"),
		legacy("chrome-extension", "https://shop.example.com/"),
	} {
		if accepted := report(publicKey, "application/csp-report", body); accepted.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200: %s", body, accepted.Code, accepted.Body)
		}
	}
	batch := `[{"type":"csp-violation","url":"https://shop.example.com/","body":{"blockedURL":"https://cdn.example.org/lib.js","effectiveDirective":"script-src-elem"}}]`
	if accepted := report(publicKey, "application/reports+json", batch); accepted.Code != http.StatusOK {
		t.Fatalf("reporting api batch: status = %d, want 200: %s", accepted.Code, accepted.Body)
	}

	if err := persistence.Stop(ctx); err != nil {
		t.Fatalf("stop pipeline: %v", err)
	}
	rows, err := pool.Query(ctx, `SELECT title, times_seen FROM issues WHERE project_id = $1 ORDER BY title`, owner.ID)
	if err != nil {
		t.Fatalf("query issues: %v", err)
	}
	var issues []string
	for rows.Next() {
		var title string
		var seen int64
		if err := rows.Scan(&title, &seen); err != nil {
			t.Fatalf("scan issue: %v", err)
		}
		issues = append(issues, fmt.Sprintf("%s x%d", title, seen))
	}
	rows.Close()
	if got := strings.Join(issues, " | "); got != "Blocked 'script' from 'cdn.example.org' x1 | Blocked 'script' from 'evil.example.net' x2" {
		t.Fatalf("issues = %s, want one issue per blocked host and the extension report dropped", got)
	}
	var directive, line string
	if err := pool.QueryRow(ctx, `SELECT payload->'csp'->>'effective_directive', payload->'csp'->>'line_number' FROM events
		WHERE project_id = $1 AND payload->'request'->>'url' = 'https://shop.example.com/cart'`, owner.ID).Scan(&directive, &line); err != nil {
		t.Fatalf("query stored report: %v", err)
	}
	if directive != "script-src-elem" || line != "4" {
		t.Fatalf("stored csp = %q line %q, want script-src-elem line 4", directive, line)
	}
}
