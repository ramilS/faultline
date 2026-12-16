//go:build integration

package ingest_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/api"
	"github.com/ramilS/faultline/internal/ingest"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/pipeline"
	migrate "github.com/ramilS/faultline/internal/platform/migrate"
	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/scrub"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

func TestIssuesFilterByEventContextFieldsButNotByScrubbedOnes(t *testing.T) {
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

	const slug = "mobile"
	repositories := storagepostgres.NewProjectRepository(pool)
	owner, err := repositories.Projects.Create(ctx, project.CreateProject{Slug: slug, Name: "Mobile", Platform: project.PlatformOther})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	const publicKey = "context-filters-key"
	if _, err := repositories.Keys.Create(ctx, project.CreateKey{ProjectID: owner.ID, PublicKey: publicKey, RateLimitRPS: 1000, RateLimitBurst: 1000}); err != nil {
		t.Fatalf("create ingest key: %v", err)
	}

	scrubbing := scrub.DefaultConfig()
	scrubbing.ExtraFields = []string{"app_identifier"}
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
		Settings: func(context.Context, int64) (ingest.ProjectSettings, error) {
			return ingest.ProjectSettings{Scrub: scrubbing}, nil
		},
	})

	projectID := strconv.FormatInt(owner.ID, 10)
	for _, event := range []string{
		`{"event_id":"a0000000000040008000000000000001","message":"samsung crash","contexts":{"device":{"manufacturer":"samsung","battery_level":81},"app":{"app_version":"2.4.0","app_identifier":"com.acme.shop"}}}`,
		`{"event_id":"a0000000000040008000000000000002","message":"pixel crash","contexts":{"device":{"manufacturer":"Google"},"app":{"app_version":"2.4.0"}}}`,
	} {
		request := httptest.NewRequest(http.MethodPost, "/api/"+projectID+"/envelope/?sentry_key="+publicKey, strings.NewReader("{}\n{\"type\":\"event\"}\n"+event+"\n"))
		request.SetPathValue("project_id", projectID)
		recorder := httptest.NewRecorder()
		handler.ServeSentry(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("ingest status = %d: %s", recorder.Code, recorder.Body.String())
		}
	}
	if err := persistence.Stop(ctx); err != nil {
		t.Fatalf("stop pipeline: %v", err)
	}

	service := issue.NewService(storagepostgres.NewIssueRepository(pool))
	get := func(serve http.HandlerFunc, query string, into any) {
		t.Helper()
		request := withUnrestrictedScope(httptest.NewRequest(http.MethodGet, "/?"+query, http.NoBody))
		request.SetPathValue("slug", slug)
		recorder := httptest.NewRecorder()
		serve(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d: %s", query, recorder.Code, recorder.Body.String())
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), into); err != nil {
			t.Fatalf("decode %s: %v", query, err)
		}
	}

	for _, tc := range []struct {
		tag  string
		want []string
	}{
		{"device.manufacturer:samsung", []string{"samsung crash"}},
		{"app.version:2.4.0", []string{"pixel crash", "samsung crash"}},
		{"device.manufacturer:Xiaomi", nil},
		{"app.identifier:com.acme.shop", nil},
	} {
		var page struct {
			Issues []struct {
				Title string `json:"title"`
			} `json:"issues"`
		}
		get(api.NewIssueHandler(service, api.Options{}).ListIssues, "tag="+url.QueryEscape(tc.tag), &page)
		var titles []string
		for _, listed := range page.Issues {
			titles = append(titles, listed.Title)
		}
		slices.Sort(titles)
		if !slices.Equal(titles, tc.want) {
			t.Errorf("tag=%s issues = %v, want %v", tc.tag, titles, tc.want)
		}
	}

	var vocabulary struct {
		Tags []struct {
			Key string `json:"key"`
		} `json:"tags"`
	}
	get(api.NewFacetHandler(service, api.Options{}).TagKeys, "", &vocabulary)
	var keys []string
	for _, tag := range vocabulary.Tags {
		keys = append(keys, tag.Key)
	}
	slices.Sort(keys)
	if want := []string{"app.version", "device.manufacturer"}; !slices.Equal(keys, want) {
		t.Errorf("filterable keys = %v, want %v", keys, want)
	}
}
