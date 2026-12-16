//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/grouping"
	"github.com/ramilS/faultline/internal/inboundfilter"
	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/scrub"
	"github.com/ramilS/faultline/internal/spike"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

// overlap runs second while first is between its read and its write, and lets
// first go on once second waits for the row lock. Without the lock second
// finishes at once and first overwrites it.
func overlap(t *testing.T, pool *pgxpool.Pool, first func(midway func()) error, second func() error) {
	t.Helper()
	secondDone := make(chan error, 1)
	finished := make(chan struct{})
	firstErr := first(func() {
		go func() {
			secondDone <- second()
			close(finished)
		}()
		waitUntilBlocked(t, pool, finished)
	})
	if firstErr != nil {
		t.Fatalf("first edit: %v", firstErr)
	}
	select {
	case err := <-secondDone:
		if err != nil {
			t.Fatalf("second edit: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the second edit never finished")
	}
}

func waitUntilBlocked(t *testing.T, pool *pgxpool.Pool, finished <-chan struct{}) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case <-finished:
			return
		case <-deadline:
			t.Fatal("the second edit neither finished nor waited for a lock")
		case <-time.After(20 * time.Millisecond):
		}
		var waiting bool
		if err := pool.QueryRow(t.Context(),
			`SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
			t.Fatalf("find waiting sessions: %v", err)
		}
		if waiting {
			return
		}
	}
}

func TestOverlappingSettingsEditsAreBothKept(t *testing.T) {
	pool := testdatabase.Migrated(t)
	ctx := t.Context()
	repositories := storagepostgres.NewProjectRepository(pool)
	web, err := repositories.Projects.Create(ctx, project.CreateProject{Slug: "web", Name: "Web", Platform: project.PlatformOther})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	other, err := repositories.Projects.Create(ctx, project.CreateProject{Slug: "other", Name: "Other", Platform: project.PlatformOther})
	if err != nil {
		t.Fatalf("create other project: %v", err)
	}

	t.Run("allowed domains", func(t *testing.T) {
		add := func(domain string, midway func()) error {
			_, _, err := repositories.Projects.Edit(ctx, "web", func(current project.Project) (project.Project, error) {
				midway()
				current.AllowedDomains = append(slices.Clone(current.AllowedDomains), domain)
				return current, nil
			})
			return err
		}
		overlap(t, pool, func(midway func()) error { return add("a.example", midway) }, func() error { return add("b.example", func() {}) })
		stored, err := repositories.Projects.FindBySlug(ctx, access.Unrestricted(), "web")
		if err != nil || !slices.Equal(stored.AllowedDomains, []string{"a.example", "b.example"}) {
			t.Fatalf("domains = %v, %v; want both", stored.AllowedDomains, err)
		}
	})

	t.Run("inbound filters", func(t *testing.T) {
		store := storagepostgres.NewInboundFilterStore(pool)
		enable := func(preset inboundfilter.PresetID, midway func()) error {
			_, _, err := store.Edit(ctx, web.ID, func(current inboundfilter.Config) (inboundfilter.Config, error) {
				midway()
				return inboundfilter.Config{Presets: append(slices.Clone(current.Presets), preset), Rules: []inboundfilter.Rule{}}, nil
			})
			return err
		}
		overlap(t, pool, func(midway func()) error { return enable(inboundfilter.PresetCrawlers, midway) },
			func() error { return enable(inboundfilter.PresetScriptError, func() {}) })
		stored, err := store.Get(ctx, web.ID)
		if err != nil || len(stored.Presets) != 2 {
			t.Fatalf("presets = %v, %v; want both", stored.Presets, err)
		}
	})

	t.Run("spike protection", func(t *testing.T) {
		store := storagepostgres.NewSpikeStore(pool)
		multiplier, floor := 20, 5000
		overlap(t, pool, func(midway func()) error {
			_, err := store.EditOverride(ctx, web.ID, func(current spike.Override) (spike.Override, error) {
				midway()
				current.Multiplier = &multiplier
				return current, nil
			})
			return err
		}, func() error {
			_, err := store.EditOverride(ctx, web.ID, func(current spike.Override) (spike.Override, error) {
				current.FloorPerHour = &floor
				return current, nil
			})
			return err
		})
		stored, err := store.Override(ctx, web.ID)
		if err != nil || stored.Multiplier == nil || stored.FloorPerHour == nil {
			t.Fatalf("override = %+v, %v; want both settings", stored, err)
		}
	})

	t.Run("grouping rule", func(t *testing.T) {
		repository := storagepostgres.NewGroupingRuleRepository(pool)
		rule, err := repository.Create(ctx, web.ID, "logger:a", "a")
		if err != nil {
			t.Fatalf("create rule: %v", err)
		}
		overlap(t, pool, func(midway func()) error {
			_, _, err := repository.Edit(ctx, web.ID, rule.ID, func(current grouping.Rule) (grouping.Rule, error) {
				midway()
				current.Matcher = "logger:b"
				return current, nil
			})
			return err
		}, func() error {
			_, _, err := repository.Edit(ctx, web.ID, rule.ID, func(current grouping.Rule) (grouping.Rule, error) {
				current.Template = "b"
				return current, nil
			})
			return err
		})
		stored, err := repository.ListByProjectID(ctx, web.ID)
		if err != nil || len(stored) != 1 || stored[0].Matcher != "logger:b" || stored[0].Template != "b" {
			t.Fatalf("rules = %+v, %v; want both edits", stored, err)
		}
	})

	t.Run("data scrubbing", func(t *testing.T) {
		store := storagepostgres.NewProjectSettingsStore(pool)
		addField := func(field string, midway func()) error {
			_, _, err := store.Edit(ctx, web.ID, func(current scrub.Config) (scrub.Config, error) {
				midway()
				current.ExtraFields = append(slices.Clone(current.ExtraFields), field)
				return current, nil
			})
			return err
		}
		overlap(t, pool, func(midway func()) error { return addField("iban", midway) }, func() error { return addField("passport", func() {}) })
		stored, err := store.Get(ctx, web.ID)
		if err != nil || !slices.Equal(stored.ExtraFields, []string{"iban", "passport"}) {
			t.Fatalf("extra fields = %v, %v; want both", stored.ExtraFields, err)
		}
		addRule := func(name string, midway func()) error {
			_, _, err := store.EditGlobalRules(ctx, func(current []scrub.Rule) ([]scrub.Rule, error) {
				midway()
				return append(slices.Clone(current), scrub.Rule{Name: name, Pattern: name}), nil
			})
			return err
		}
		overlap(t, pool, func(midway func()) error { return addRule("one", midway) }, func() error { return addRule("two", func() {}) })
		if rules, err := store.GlobalRules(ctx); err != nil || len(rules) != 2 {
			t.Fatalf("global rules = %+v, %v; want both", rules, err)
		}
	})

	channels := storagepostgres.NewNotificationChannelRepository(pool)

	t.Run("project mute rules, the first of them included", func(t *testing.T) {
		add := func(pattern string, midway func()) error {
			_, _, err := channels.EditProjectMuteRules(ctx, web.ID, func(current []notify.MuteRule) ([]notify.MuteRule, error) {
				midway()
				return append(slices.Clone(current), notify.MuteRule{Field: notify.MuteTitle, Pattern: pattern}), nil
			})
			return err
		}
		overlap(t, pool, func(midway func()) error { return add("one", midway) }, func() error { return add("two", func() {}) })
		if rules, err := channels.ProjectMuteRules(ctx, web.ID); err != nil || len(rules) != 2 {
			t.Fatalf("mute rules = %v, %v; want both", rules, err)
		}
	})

	t.Run("instance channel projects", func(t *testing.T) {
		third, err := repositories.Projects.Create(ctx, project.CreateProject{Slug: "third", Name: "Third", Platform: project.PlatformOther})
		if err != nil {
			t.Fatalf("create third project: %v", err)
		}
		channel := createChannel(t, ctx, channels, notify.InstanceScope, notify.ChannelInput{Name: "ops", NotifyNew: true, Projects: []string{web.Slug}})
		serve := func(slug string, midway func()) error {
			_, _, err := channels.Edit(ctx, notify.InstanceScope, channel.ID, func(current notify.Channel, _ notify.Destination) (*notify.ChannelInput, error) {
				midway()
				return &notify.ChannelInput{
					Name: current.Name, Kind: current.Kind, Target: current.Target, NotifyNew: true, MinLevel: current.MinLevel,
					Environments: current.Environments, Projects: append(slices.Clone(current.Projects), slug),
				}, nil
			})
			return err
		}
		overlap(t, pool, func(midway func()) error { return serve(other.Slug, midway) }, func() error { return serve(third.Slug, func() {}) })
		stored, _, err := channels.Get(ctx, notify.InstanceScope, channel.ID)
		if err != nil || !slices.Equal(stored.Projects, []string{"other", "third", "web"}) {
			t.Fatalf("projects = %v, %v; want all three", stored.Projects, err)
		}
	})
}

func TestARefusedSettingsEditStoresNothing(t *testing.T) {
	pool := testdatabase.Migrated(t)
	ctx := t.Context()
	repositories := storagepostgres.NewProjectRepository(pool)
	web, err := repositories.Projects.Create(ctx, project.CreateProject{Slug: "web", Name: "Web", Platform: project.PlatformOther})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	refusal := errors.New("refused")

	_, _, projectErr := repositories.Projects.Edit(ctx, "web", func(current project.Project) (project.Project, error) {
		current.Name = "Renamed"
		return current, refusal
	})
	_, _, missingErr := repositories.Projects.Edit(ctx, "nope", func(current project.Project) (project.Project, error) { return current, nil })
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	channel := createChannel(t, ctx, channels, web.ID, notify.ChannelInput{Name: "hook", NotifyNew: true, Environments: []string{}})
	recordLastError(t, ctx, pool, channel.ID)
	_, untouched, channelErr := channels.Edit(ctx, web.ID, channel.ID, func(notify.Channel, notify.Destination) (*notify.ChannelInput, error) { return nil, nil })
	_, _, foreignErr := channels.Edit(ctx, notify.InstanceScope, channel.ID, func(notify.Channel, notify.Destination) (*notify.ChannelInput, error) { return nil, nil })

	if !errors.Is(projectErr, refusal) || !errors.Is(missingErr, project.ErrNotFound) || !errors.Is(foreignErr, notify.ErrChannelNotFound) {
		t.Fatalf("errors = %v, %v, %v", projectErr, missingErr, foreignErr)
	}
	if stored, err := repositories.Projects.FindBySlug(ctx, access.Unrestricted(), "web"); err != nil || stored.Name != "Web" {
		t.Fatalf("name = %q, %v; want it kept", stored.Name, err)
	}
	if channelErr != nil || untouched.LastError != "webhook: HTTP 500" {
		t.Fatalf("last error after an edit that writes nothing = %q, %v; want it kept", untouched.LastError, channelErr)
	}
}

func recordLastError(t *testing.T, ctx context.Context, pool *pgxpool.Pool, channelID int64) {
	t.Helper()
	if _, err := pool.Exec(ctx, `UPDATE notification_channels SET last_error = 'webhook: HTTP 500', last_error_at = now() WHERE id = $1`, channelID); err != nil {
		t.Fatalf("record last error: %v", err)
	}
}
