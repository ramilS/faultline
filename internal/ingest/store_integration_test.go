//go:build integration

package ingest_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/inboundfilter"
	"github.com/ramilS/faultline/internal/ingest"
	"github.com/ramilS/faultline/internal/pipeline"
	migrate "github.com/ramilS/faultline/internal/platform/migrate"
	"github.com/ramilS/faultline/internal/project"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

func TestStoreEndpointAppliesTheProjectsIngestProtection(t *testing.T) {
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
	owner, err := repositories.Projects.Create(ctx, project.CreateProject{Slug: "legacy", Name: "Legacy", Platform: project.PlatformJavaScript})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	const publicKey = "store-public-key"
	if _, err := repositories.Keys.Create(ctx, project.CreateKey{ProjectID: owner.ID, PublicKey: publicKey, RateLimitRPS: 1000, RateLimitBurst: 1000}); err != nil {
		t.Fatalf("create ingest key: %v", err)
	}
	if _, err := repositories.Projects.UpdateAllowedDomains(ctx, "legacy", []string{"app.example.com"}); err != nil {
		t.Fatalf("set allowed domains: %v", err)
	}
	perMinute := 3
	if _, err := repositories.Projects.UpdateEventRateLimit(ctx, "legacy", &perMinute); err != nil {
		t.Fatalf("set project rate limit: %v", err)
	}
	filters := storagepostgres.NewInboundFilterStore(pool)
	if _, err := inboundfilter.NewService(filters).Update(ctx, owner.ID, inboundfilter.Config{
		Presets: []inboundfilter.PresetID{},
		Rules:   []inboundfilter.Rule{{Kind: inboundfilter.KindEnvironment, Mode: inboundfilter.ModeGlob, Pattern: "*-preview"}},
	}); err != nil {
		t.Fatalf("update filters: %v", err)
	}

	persistence := pipeline.New(storagepostgres.NewEventSink(pool), 1, time.Now, func(err error) {
		t.Errorf("persistence error: %v", err)
	})
	persistence.Start()
	handler := ingest.NewHandlerWithOptions(ingest.HandlerOptions{
		Store:         storagepostgres.NewIngestKeyStore(pool),
		Now:           time.Now,
		ReportError:   func(err error) { t.Errorf("ingest error: %v", err) },
		Dispatch:      persistence.Dispatch,
		DispatchSpans: persistence.DispatchSpans,
		Settings:      ingest.NewProjectSettingsCache(storagepostgres.NewProjectSettingsStore(pool), time.Now).Lookup,
		Drops:         inboundfilter.NewDropCounter(time.Now).Record,
	})

	projectID := strconv.FormatInt(owner.ID, 10)
	store := func(origin, event string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "/api/"+projectID+"/store/", strings.NewReader(event))
		request.SetPathValue("project_id", projectID)
		request.Header.Set("X-Sentry-Auth", "Sentry sentry_version=7, sentry_key="+publicKey)
		request.Header.Set("Origin", origin)
		recorder := httptest.NewRecorder()
		handler.ServeStore(recorder, request)
		return recorder
	}

	if refused := store("https://copied-dsn.test", `{"message":"from elsewhere"}`); refused.Code != http.StatusForbidden {
		t.Fatalf("unlisted origin: status = %d, want 403: %s", refused.Code, refused.Body)
	}
	for _, event := range []string{
		`{"event_id":"b0000000000040008000000000000001","message":"kept","environment":"production"}`,
		`{"event_id":"b0000000000040008000000000000002","message":"filtered","environment":"pr-7-preview"}`,
		`{"event_id":"b0000000000040008000000000000003","message":"from a server SDK"}`,
	} {
		origin := "https://app.example.com"
		if strings.Contains(event, "server SDK") {
			origin = ""
		}
		if accepted := store(origin, event); accepted.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200: %s", event, accepted.Code, accepted.Body)
		}
	}
	limited := store("https://app.example.com", `{"message":"over the project limit"}`)
	if limited.Code != http.StatusTooManyRequests || !strings.HasSuffix(limited.Header().Get("X-Sentry-Rate-Limits"), "::project") {
		t.Fatalf("fourth event: status = %d, X-Sentry-Rate-Limits = %q, want a project 429", limited.Code, limited.Header().Get("X-Sentry-Rate-Limits"))
	}

	if err := persistence.Stop(ctx); err != nil {
		t.Fatalf("stop pipeline: %v", err)
	}
	var messages []string
	rows, err := pool.Query(ctx, `SELECT message FROM events WHERE project_id = $1 ORDER BY message`, owner.ID)
	if err != nil {
		t.Fatalf("query events: %v", err)
	}
	for rows.Next() {
		var message string
		if err := rows.Scan(&message); err != nil {
			t.Fatalf("scan event: %v", err)
		}
		messages = append(messages, message)
	}
	rows.Close()
	if strings.Join(messages, "|") != "from a server SDK|kept" {
		t.Fatalf("stored events = %v, want the listed-origin and server SDK events only", messages)
	}
}
