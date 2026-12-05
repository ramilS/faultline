//go:build integration

package ingest_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

func TestInboundFiltersDropEventsBeforeStorageAndCountThem(t *testing.T) {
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
	owner, err := repositories.Projects.Create(ctx, project.CreateProject{Slug: "web", Name: "Web", Platform: project.PlatformOther})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	const publicKey = "filters-public-key"
	if _, err := repositories.Keys.Create(ctx, project.CreateKey{ProjectID: owner.ID, PublicKey: publicKey, RateLimitRPS: 1000, RateLimitBurst: 1000}); err != nil {
		t.Fatalf("create ingest key: %v", err)
	}

	filters := storagepostgres.NewInboundFilterStore(pool)
	service := inboundfilter.NewService(filters)
	invalid := inboundfilter.Config{Presets: []inboundfilter.PresetID{}, Rules: []inboundfilter.Rule{{Kind: inboundfilter.KindMessage, Mode: inboundfilter.ModeRegex, Pattern: "("}}}
	if _, err := service.Update(ctx, owner.ID, invalid); !errors.Is(err, inboundfilter.ErrInvalidConfig) {
		t.Fatalf("invalid update error = %v, want ErrInvalidConfig", err)
	}
	overview, err := service.Update(ctx, owner.ID, inboundfilter.Config{
		Presets: []inboundfilter.PresetID{inboundfilter.PresetScriptError, inboundfilter.PresetCrawlers},
		Rules:   []inboundfilter.Rule{{Kind: inboundfilter.KindEnvironment, Mode: inboundfilter.ModeGlob, Pattern: "*-preview"}},
	})
	if err != nil {
		t.Fatalf("update filters: %v", err)
	}
	ruleKey := inboundfilter.RuleKey(overview.Config.Rules[0].ID)

	persistence := pipeline.New(storagepostgres.NewEventSink(pool), 1, time.Now, func(err error) {
		t.Errorf("persistence error: %v", err)
	})
	persistence.Start()
	counter := inboundfilter.NewDropCounter(time.Now)
	handler := ingest.NewHandlerWithOptions(ingest.HandlerOptions{
		Store:         storagepostgres.NewIngestKeyStore(pool),
		Now:           time.Now,
		ReportError:   func(err error) { t.Errorf("ingest error: %v", err) },
		Dispatch:      persistence.Dispatch,
		DispatchSpans: persistence.DispatchSpans,
		Settings:      ingest.NewProjectSettingsCache(storagepostgres.NewProjectSettingsStore(pool), time.Now).Lookup,
		Drops:         counter.Record,
	})

	projectID := strconv.FormatInt(owner.ID, 10)
	send := func(eventID, event string) {
		t.Helper()
		body := "{}\n{\"type\":\"event\"}\n{\"event_id\":\"" + eventID + "\"," + event + "}\n"
		request := httptest.NewRequest(http.MethodPost, "/api/"+projectID+"/envelope/?sentry_key="+publicKey, strings.NewReader(body))
		request.SetPathValue("project_id", projectID)
		recorder := httptest.NewRecorder()
		handler.ServeSentry(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 like an accepted event: %s", recorder.Code, recorder.Body.String())
		}
		var accepted struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &accepted); err != nil || accepted.ID != eventID {
			t.Fatalf("response = %s, want the event id", recorder.Body.String())
		}
	}
	send("a0000000000040008000000000000001", `"message":"Script error.","exception":{"values":[{"type":"Error","value":"Script error."}]}`)
	send("a0000000000040008000000000000002", `"message":"boom","request":{"headers":{"User-Agent":"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"}}`)
	send("a0000000000040008000000000000003", `"message":"boom","environment":"pr-7-preview"`)
	send("a0000000000040008000000000000004", `"message":"kept","environment":"production"`)

	if err := persistence.Stop(ctx); err != nil {
		t.Fatalf("stop pipeline: %v", err)
	}
	if err := counter.Flush(ctx, filters); err != nil {
		t.Fatalf("flush drops: %v", err)
	}

	var messages []string
	rows, err := pool.Query(ctx, `SELECT message FROM events WHERE project_id = $1`, owner.ID)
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
	if len(messages) != 1 || messages[0] != "kept" {
		t.Fatalf("stored events = %v, want only the unfiltered one", messages)
	}
	var issues int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM issues WHERE project_id = $1`, owner.ID).Scan(&issues); err != nil || issues != 1 {
		t.Fatalf("issues = %d, %v; want 1", issues, err)
	}

	stored, err := service.Get(ctx, owner.ID)
	if err != nil {
		t.Fatalf("get filters: %v", err)
	}
	for _, key := range []string{"preset:script_error", "preset:crawlers", ruleKey} {
		if stored.Drops[key].Dropped != 1 {
			t.Errorf("%s dropped = %d, want 1", key, stored.Drops[key].Dropped)
		}
	}

	counter.Record(owner.ID, "preset:crawlers")
	if err := counter.Flush(ctx, filters); err != nil {
		t.Fatalf("flush drops: %v", err)
	}
	if _, err := service.Update(ctx, owner.ID, inboundfilter.Config{Presets: []inboundfilter.PresetID{inboundfilter.PresetCrawlers}, Rules: []inboundfilter.Rule{}}); err != nil {
		t.Fatalf("remove filters: %v", err)
	}
	pruned, err := service.Get(ctx, owner.ID)
	if err != nil {
		t.Fatalf("get filters: %v", err)
	}
	if len(pruned.Drops) != 1 || pruned.Drops["preset:crawlers"].Dropped != 2 {
		t.Fatalf("drops after a second flush and removing filters = %+v, want the kept preset's two", pruned.Drops)
	}
}
