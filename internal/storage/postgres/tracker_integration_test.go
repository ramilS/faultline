//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/outbound"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/tracker"
)

const (
	trackerPendingTTL = time.Minute
	trackerSecret     = "tok-5e1f9c2ab7d4"
)

func trackerInput(name string) tracker.IntegrationInput {
	secret := trackerSecret
	return tracker.IntegrationInput{
		Name: name, Kind: tracker.KindHTTP, Target: "https://next.example/tasks", Secret: &secret, Enabled: true,
		Headers:  []outbound.HeaderInput{},
		Settings: tracker.Settings{Method: "POST", IDPointer: "/id", URLPointer: "/url", Icon: tracker.Icon{Name: "rocket", Color: "#ff8800"}},
	}
}

func createTracker(t *testing.T, ctx context.Context, pool *pgxpool.Pool, projectID int64, input tracker.IntegrationInput) tracker.Integration {
	t.Helper()
	created, err := storagepostgres.NewTrackerIntegrationRepository(pool).Create(ctx, projectID, input)
	if err != nil {
		t.Fatalf("create tracker %s: %v", input.Name, err)
	}
	return created
}

type trackerWorld struct {
	ctx    context.Context
	pool   *pgxpool.Pool
	web    int64
	issue  int64
	other  int64
	user   int64
	links  tracker.LinkRepository
	onSite tracker.Integration
}

func startTrackerWorld(t *testing.T) trackerWorld {
	t.Helper()
	ctx, pool, web := issueTestEnv(t)
	seedIssue(t, ctx, pool, web, "first", nil)
	seedIssue(t, ctx, pool, web, "second", nil)
	world := trackerWorld{
		ctx: ctx, pool: pool, web: web, user: seedUser(t, ctx, pool, "dev@example.com", "Dev"),
		links: storagepostgres.NewTrackerLinkRepository(pool), onSite: createTracker(t, ctx, pool, web, trackerInput("Next")),
	}
	for title, id := range map[string]*int64{"first": &world.issue, "second": &world.other} {
		if err := pool.QueryRow(ctx, `SELECT id FROM issues WHERE title = $1`, title).Scan(id); err != nil {
			t.Fatalf("find issue %s: %v", title, err)
		}
	}
	return world
}

func (w trackerWorld) reserve(t *testing.T, issueID, integrationID int64) tracker.Reservation {
	t.Helper()
	reservation, err := w.links.Reserve(w.ctx, issueID, integrationID, w.user, trackerPendingTTL)
	if err != nil {
		t.Fatalf("Reserve = %v", err)
	}
	return reservation
}

func (w trackerWorld) linked(t *testing.T, issueID int64, url string) tracker.Link {
	t.Helper()
	link, err := w.links.Complete(w.ctx, w.reserve(t, issueID, w.onSite.ID).LinkID, tracker.ExternalRef{ID: url[len(url)-4:], URL: url})
	if err != nil {
		t.Fatalf("Complete = %v", err)
	}
	return link
}

func (w trackerWorld) urls(t *testing.T, issueID int64) []string {
	t.Helper()
	links, err := w.links.Links(w.ctx, issueID, trackerPendingTTL)
	if err != nil {
		t.Fatalf("Links = %v", err)
	}
	urls := []string{}
	for _, link := range links {
		urls = append(urls, link.ExternalURL)
	}
	return urls
}

func (w trackerWorld) age(t *testing.T, linkID int64) {
	t.Helper()
	if _, err := w.pool.Exec(w.ctx, `UPDATE issue_tracker_links SET created_at = now() - interval '2 minutes' WHERE id = $1`, linkID); err != nil {
		t.Fatalf("age link: %v", err)
	}
}

func TestTrackerIntegrationKeepsItsCredentialsAcrossEdits(t *testing.T) {
	ctx, pool, web := issueTestEnv(t)
	repository := storagepostgres.NewTrackerIntegrationRepository(pool)
	input := trackerInput("Next")
	value := "hidden"
	input.Headers = []outbound.HeaderInput{{Name: "X-Key", Value: &value}}
	created := createTracker(t, ctx, pool, web, input)
	if !created.HasSecret || !reflect.DeepEqual(created.HeaderNames, []string{"X-Key"}) || !reflect.DeepEqual(created.Settings, input.Settings) {
		t.Fatalf("created = %+v", created)
	}

	input.Name, input.Secret, input.Headers = "Renamed", nil, nil
	before, after, err := repository.Edit(ctx, web, created.ID, func(tracker.Integration, tracker.Destination) (*tracker.IntegrationInput, error) {
		return &input, nil
	})
	if err != nil || before.Name != "Next" || after.Name != "Renamed" {
		t.Fatalf("Edit = %+v → %+v, %v", before, after, err)
	}
	_, destination, err := repository.Get(ctx, web, created.ID)
	if err != nil || destination.Secret != trackerSecret || !reflect.DeepEqual(destination.Headers, []outbound.Header{{Name: "X-Key", Value: "hidden"}}) {
		t.Fatalf("destination = %+v, %v; want the stored credentials", destination, err)
	}

	refusal := errors.New("refused")
	if _, _, err := repository.Edit(ctx, web, created.ID, func(tracker.Integration, tracker.Destination) (*tracker.IntegrationInput, error) {
		return nil, refusal
	}); !errors.Is(err, refusal) {
		t.Fatalf("refused Edit = %v", err)
	}
}

func TestTrackerIntegrationsStayInTheirScope(t *testing.T) {
	ctx, pool, web := issueTestEnv(t)
	repository := storagepostgres.NewTrackerIntegrationRepository(pool)
	own := createTracker(t, ctx, pool, web, trackerInput("Next"))
	shared := trackerInput("Next")
	shared.Projects = []string{"web"}
	instance := createTracker(t, ctx, pool, tracker.InstanceScope, shared)

	if _, err := repository.Create(ctx, web, trackerInput("Next")); !errors.Is(err, tracker.ErrDuplicateIntegration) {
		t.Fatalf("duplicate name = %v", err)
	}
	ghost := trackerInput("Ghost")
	ghost.Projects = []string{"web", "nope"}
	if _, err := repository.Create(ctx, tracker.InstanceScope, ghost); !errors.Is(err, tracker.ErrUnknownProject) {
		t.Fatalf("unknown project = %v", err)
	}
	for scope, foreign := range map[int64]int64{web: instance.ID, tracker.InstanceScope: own.ID, web + 100: own.ID} {
		if _, _, err := repository.Get(ctx, scope, foreign); !errors.Is(err, tracker.ErrIntegrationNotFound) {
			t.Errorf("Get(%d, %d) = %v, want not found", scope, foreign, err)
		}
		if err := repository.Delete(ctx, scope, foreign); !errors.Is(err, tracker.ErrIntegrationNotFound) {
			t.Errorf("Delete(%d, %d) = %v, want not found", scope, foreign, err)
		}
	}
	listed, err := repository.List(ctx, tracker.InstanceScope)
	if err != nil || len(listed) != 1 || !reflect.DeepEqual(listed[0].Projects, []string{"web"}) {
		t.Fatalf("instance integrations = %+v, %v", listed, err)
	}
}

func TestTrackerIntegrationsAreLimited(t *testing.T) {
	ctx, pool, web := issueTestEnv(t)
	for index := range tracker.MaxIntegrations {
		createTracker(t, ctx, pool, web, trackerInput(fmt.Sprintf("Next %d", index)))
	}
	if _, err := storagepostgres.NewTrackerIntegrationRepository(pool).Create(ctx, web, trackerInput("One more")); !errors.Is(err, tracker.ErrTooManyIntegrations) {
		t.Fatalf("Create past the limit = %v", err)
	}
}

func TestAnIssueIsOfferedTheTrackersServingItsProject(t *testing.T) {
	world := startTrackerWorld(t)
	var api int64
	if err := world.pool.QueryRow(world.ctx, `INSERT INTO projects (slug, name, platform) VALUES ('api','API','go') RETURNING id`).Scan(&api); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	everywhere, listed, elsewhere, disabled := trackerInput("Everywhere"), trackerInput("Listed"), trackerInput("Elsewhere"), trackerInput("Disabled")
	everywhere.AllProjects, listed.Projects, elsewhere.Projects, disabled.Enabled = true, []string{"web"}, []string{"api"}, false
	for _, input := range []tracker.IntegrationInput{everywhere, listed, elsewhere} {
		createTracker(t, world.ctx, world.pool, tracker.InstanceScope, input)
	}
	foreign := createTracker(t, world.ctx, world.pool, api, trackerInput("API only"))
	off := createTracker(t, world.ctx, world.pool, world.web, disabled)

	choices, err := world.links.Choices(world.ctx, world.issue)
	names := []string{}
	for _, choice := range choices {
		names = append(names, fmt.Sprintf("%s/%t", choice.Name, choice.Instance))
	}
	if want := []string{"Next/false", "Everywhere/true", "Listed/true"}; err != nil || !reflect.DeepEqual(names, want) {
		t.Fatalf("choices = %v, %v; want %v", names, err, want)
	}
	if choices[0].Icon != (tracker.Icon{Name: "rocket", Color: "#ff8800"}) {
		t.Errorf("icon = %+v", choices[0].Icon)
	}
	for _, unavailable := range []int64{foreign.ID, off.ID} {
		if _, err := world.links.Reserve(world.ctx, world.issue, unavailable, world.user, trackerPendingTTL); !errors.Is(err, tracker.ErrIntegrationNotFound) {
			t.Errorf("Reserve with %d = %v, want not found", unavailable, err)
		}
		if _, err := world.links.Attach(world.ctx, world.issue, unavailable, world.user, "https://next.example/1", trackerPendingTTL); !errors.Is(err, tracker.ErrIntegrationNotFound) {
			t.Errorf("Attach to %d = %v, want not found", unavailable, err)
		}
	}
}

func TestOnlyOneOfManyClicksCreatesATask(t *testing.T) {
	world := startTrackerWorld(t)
	const clicks = 8
	results := make([]error, clicks)
	var group sync.WaitGroup
	for index := range clicks {
		group.Go(func() {
			_, results[index] = world.links.Reserve(world.ctx, world.issue, world.onSite.ID, world.user, trackerPendingTTL)
		})
	}
	group.Wait()
	won := 0
	for _, err := range results {
		existing, refused := errors.AsType[*tracker.LinkExistsError](err)
		switch {
		case err == nil:
			won++
		case !refused || existing.Link.State != tracker.LinkPending || existing.Link.Stale:
			t.Errorf("Reserve = %v, want the pending link", err)
		}
	}
	if won != 1 {
		t.Fatalf("%d reservations, want 1", won)
	}
}

func TestAReservationBecomesALinkOrGoesAway(t *testing.T) {
	world := startTrackerWorld(t)
	reservation := world.reserve(t, world.issue, world.onSite.ID)
	if reservation.ProjectName != "Web" || reservation.Destination.Secret != trackerSecret || reservation.Destination.Target != "https://next.example/tasks" {
		t.Fatalf("reservation = %+v", reservation)
	}
	if err := world.links.Unlink(world.ctx, world.issue, reservation.LinkID, trackerPendingTTL); !errors.Is(err, tracker.ErrLinkPending) {
		t.Fatalf("Unlink while creating = %v", err)
	}
	if err := world.links.Release(world.ctx, reservation.LinkID); err != nil {
		t.Fatalf("Release = %v", err)
	}
	link := world.linked(t, world.issue, "https://next.example/NT-1")
	if link.State != tracker.LinkLinked || link.ExternalID != "NT-1" || link.IntegrationName != "Next" || link.Kind != tracker.KindHTTP {
		t.Fatalf("link = %+v", link)
	}
	if err := world.links.Release(world.ctx, link.ID); err != nil || len(world.urls(t, world.issue)) != 1 {
		t.Fatalf("Release of a finished link = %v, want it kept", err)
	}
	if err := world.links.Unlink(world.ctx, world.other, link.ID, trackerPendingTTL); !errors.Is(err, tracker.ErrLinkNotFound) {
		t.Fatalf("Unlink through another issue = %v", err)
	}
	if err := world.links.Unlink(world.ctx, world.issue, link.ID, trackerPendingTTL); err != nil || len(world.urls(t, world.issue)) != 0 {
		t.Fatalf("Unlink = %v", err)
	}
}

func TestAnInterruptedCreationGivesWay(t *testing.T) {
	world := startTrackerWorld(t)
	abandoned := world.reserve(t, world.issue, world.onSite.ID)
	world.age(t, abandoned.LinkID)
	links, err := world.links.Links(world.ctx, world.issue, trackerPendingTTL)
	if err != nil || len(links) != 1 || !links[0].Stale {
		t.Fatalf("links = %+v, %v; want one stale", links, err)
	}
	if next := world.reserve(t, world.issue, world.onSite.ID); next.LinkID == abandoned.LinkID {
		t.Fatalf("the stale reservation was reused")
	}
	if _, err := world.links.Complete(world.ctx, abandoned.LinkID, tracker.ExternalRef{ID: "late"}); !errors.Is(err, tracker.ErrLinkNotFound) {
		t.Fatalf("Complete of a replaced reservation = %v", err)
	}

	stale := world.reserve(t, world.other, world.onSite.ID)
	world.age(t, stale.LinkID)
	if err := world.links.Unlink(world.ctx, world.other, stale.LinkID, trackerPendingTTL); err != nil {
		t.Fatalf("Unlink of a stale reservation = %v", err)
	}
}

func TestTheSameTaskIsLinkedOnce(t *testing.T) {
	world := startTrackerWorld(t)
	const url = "https://next.example/NT-1"
	attached, err := world.links.Attach(world.ctx, world.issue, 0, world.user, url, trackerPendingTTL)
	if err != nil || attached.IntegrationID != 0 || attached.State != tracker.LinkLinked {
		t.Fatalf("Attach = %+v, %v", attached, err)
	}
	_, err = world.links.Attach(world.ctx, world.issue, 0, world.user, url, trackerPendingTTL)
	if existing, ok := errors.AsType[*tracker.LinkExistsError](err); !ok || existing.Link.ID != attached.ID {
		t.Fatalf("second Attach = %v", err)
	}
	completed, err := world.links.Complete(world.ctx, world.reserve(t, world.issue, world.onSite.ID).LinkID, tracker.ExternalRef{ID: "NT-1", URL: url})
	if err != nil || completed.ID != attached.ID || !reflect.DeepEqual(world.urls(t, world.issue), []string{url}) {
		t.Fatalf("Complete with a linked URL = %+v, %v; links %v", completed, err, world.urls(t, world.issue))
	}
}

func TestMergingMovesTheTasksToTheTarget(t *testing.T) {
	world := startTrackerWorld(t)
	const shared = "https://next.example/NT-9"
	world.linked(t, world.issue, "https://next.example/NT-1")
	own := world.linked(t, world.other, "https://next.example/NT-2")
	for _, issueID := range []int64{world.issue, world.other} {
		if _, err := world.links.Attach(world.ctx, issueID, 0, world.user, shared, trackerPendingTTL); err != nil {
			t.Fatalf("Attach = %v", err)
		}
	}
	if _, err := storagepostgres.NewIssueRepository(world.pool).MergeIssue(world.ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, world.issue, world.other); err != nil {
		t.Fatalf("MergeIssue = %v", err)
	}
	if got, want := world.urls(t, world.other), []string{"https://next.example/NT-1", "https://next.example/NT-2", shared}; !reflect.DeepEqual(got, want) {
		t.Fatalf("links of the target = %v, want %v", got, want)
	}
	links, err := world.links.Links(world.ctx, world.other, trackerPendingTTL)
	if err != nil || !links[0].Merged || links[1].Merged {
		t.Fatalf("links of the target = %+v, %v; want only the source's marked as merged", links, err)
	}
	if got := world.urls(t, world.issue); len(got) != 0 {
		t.Fatalf("links of the source = %v", got)
	}
	choices, err := world.links.Choices(world.ctx, world.issue)
	if err != nil || len(choices) != 0 {
		t.Fatalf("choices of a merged issue = %+v, %v", choices, err)
	}
	if _, err := world.links.Reserve(world.ctx, world.issue, world.onSite.ID, world.user, trackerPendingTTL); !errors.Is(err, tracker.ErrIssueNotFound) {
		t.Fatalf("Reserve on a merged issue = %v", err)
	}
	if _, err := world.links.Attach(world.ctx, world.issue, 0, world.user, "https://next.example/NT-3", trackerPendingTTL); !errors.Is(err, tracker.ErrIssueNotFound) {
		t.Fatalf("Attach on a merged issue = %v", err)
	}
	if err := world.links.Unlink(world.ctx, world.other, own.ID, trackerPendingTTL); err != nil {
		t.Fatalf("Unlink = %v", err)
	}
	world.linked(t, world.other, "https://next.example/NT-4")
}

func TestATaskBeingCreatedFollowsTheMerge(t *testing.T) {
	world := startTrackerWorld(t)
	reservation := world.reserve(t, world.issue, world.onSite.ID)
	if _, err := storagepostgres.NewIssueRepository(world.pool).MergeIssue(world.ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, world.issue, world.other); err != nil {
		t.Fatalf("MergeIssue = %v", err)
	}
	if _, err := world.links.Complete(world.ctx, reservation.LinkID, tracker.ExternalRef{ID: "NT-1", URL: "https://next.example/NT-1"}); err != nil {
		t.Fatalf("Complete = %v", err)
	}
	if got := world.urls(t, world.other); !reflect.DeepEqual(got, []string{"https://next.example/NT-1"}) {
		t.Fatalf("links of the target = %v", got)
	}
}

func TestDeletingAnIntegrationKeepsItsTasks(t *testing.T) {
	world := startTrackerWorld(t)
	world.linked(t, world.issue, "https://next.example/NT-1")
	if err := storagepostgres.NewTrackerIntegrationRepository(world.pool).Delete(world.ctx, world.web, world.onSite.ID); err != nil {
		t.Fatalf("Delete = %v", err)
	}
	links, err := world.links.Links(world.ctx, world.issue, trackerPendingTTL)
	if err != nil || len(links) != 1 || links[0].IntegrationID != 0 || links[0].ExternalURL != "https://next.example/NT-1" {
		t.Fatalf("links = %+v, %v", links, err)
	}
}
