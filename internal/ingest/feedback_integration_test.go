//go:build integration

package ingest_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/ingest"
	"github.com/ramilS/faultline/internal/pipeline"
	migrate "github.com/ramilS/faultline/internal/platform/migrate"
	"github.com/ramilS/faultline/internal/project"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

type feedbackIngest struct {
	pool      *pgxpool.Pool
	projectID int64
	handler   *ingest.Handler
	pipeline  *pipeline.Pipeline
}

func newFeedbackIngest(t *testing.T, ctx context.Context) feedbackIngest {
	t.Helper()
	databaseURL := testdatabase.StartTimescale(t)
	if err := migrate.Run(databaseURL, migrate.Up, &bytes.Buffer{}); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close)
	repositories := storagepostgres.NewProjectRepository(pool)
	owner, err := repositories.Projects.Create(ctx, project.CreateProject{Slug: "shop", Name: "Shop", Platform: project.PlatformOther})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	if _, err := repositories.Keys.Create(ctx, project.CreateKey{ProjectID: owner.ID, PublicKey: "feedback-key", RateLimitRPS: 1000, RateLimitBurst: 1000}); err != nil {
		t.Fatalf("create ingest key: %v", err)
	}
	persistence := pipeline.New(storagepostgres.NewEventSink(pool), 2, time.Now, func(err error) { t.Errorf("persistence error: %v", err) })
	persistence.Start()
	t.Cleanup(func() { _ = persistence.Stop(context.Background()) })
	handler := ingest.NewHandlerWithOptions(ingest.HandlerOptions{
		Store:            storagepostgres.NewIngestKeyStore(pool),
		Now:              time.Now,
		ReportError:      func(err error) { t.Errorf("ingest error: %v", err) },
		Dispatch:         persistence.Dispatch,
		DispatchSpans:    persistence.DispatchSpans,
		DispatchFeedback: persistence.DispatchFeedback,
	})
	return feedbackIngest{pool: pool, projectID: owner.ID, handler: handler, pipeline: persistence}
}

func (env feedbackIngest) send(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	projectID := strconv.FormatInt(env.projectID, 10)
	request := httptest.NewRequest(http.MethodPost, "/api/"+projectID+"/envelope/?sentry_key=feedback-key", strings.NewReader(body))
	request.SetPathValue("project_id", projectID)
	recorder := httptest.NewRecorder()
	env.handler.ServeSentry(recorder, request)
	if err := env.pipeline.Flush(t.Context()); err != nil {
		t.Fatalf("flush: %v", err)
	}
	return recorder
}

func readFeedbackFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "feedback", name))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return string(data)
}

func TestFeedbackEnvelopesAreStoredOnTheIssueOfTheirEvent(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	env := newFeedbackIngest(t, ctx)

	for _, fixture := range []string{"user_report.envelope", "feedback.envelope"} {
		if recorder := env.send(t, readFeedbackFixture(t, fixture)); recorder.Code != http.StatusOK {
			t.Fatalf("%s: status = %d (body %s)", fixture, recorder.Code, recorder.Body.String())
		}
	}

	var issueID int64
	if err := env.pool.QueryRow(ctx, `SELECT id FROM issues WHERE project_id = $1`, env.projectID).Scan(&issueID); err != nil {
		t.Fatalf("read issue: %v", err)
	}
	page, err := storagepostgres.NewFeedbackRepository(env.pool).IssueFeedback(ctx, access.Unrestricted(), issueID, 50)
	if err != nil {
		t.Fatalf("IssueFeedback: %v", err)
	}
	if page.Total != 2 || len(page.Items) != 2 {
		t.Fatalf("issue feedback = %+v, want the user report and the feedback", page)
	}
	bySource := map[string]string{}
	for _, item := range page.Items {
		bySource[item.Source] = item.Message
	}
	if bySource["user_report"] != "It broke." || bySource["feedback"] != "The checkout button does nothing. password=[Filtered]" {
		t.Fatalf("stored messages = %v", bySource)
	}
}

func TestFeedbackEnvelopeWithAnOverLongMessageIsRejected(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	env := newFeedbackIngest(t, ctx)
	body := "{}\n{\"type\":\"feedback\"}\n" +
		`{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc","contexts":{"feedback":{"message":"` +
		strings.Repeat("x", ingest.MaxFeedbackMessageRunes+1) + `"}}}` + "\n"

	if recorder := env.send(t, body); recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %s)", recorder.Code, recorder.Body.String())
	}
	var stored int64
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM user_feedback WHERE project_id = $1`, env.projectID).Scan(&stored); err != nil {
		t.Fatalf("count feedback: %v", err)
	}
	if stored != 0 {
		t.Fatalf("stored feedback = %d, want 0", stored)
	}
}
