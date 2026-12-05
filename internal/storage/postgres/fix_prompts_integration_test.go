//go:build integration

package postgres_test

import (
	"errors"
	"testing"

	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

func TestFixPromptStore(t *testing.T) {
	pool := testdatabase.Migrated(t)
	ctx := t.Context()
	projects := postgres.NewProjectRepository(pool).Projects
	store := postgres.NewFixPromptStore(pool)
	web := createProject(t, ctx, projects, "fix-prompt-web")
	other := createProject(t, ctx, projects, "fix-prompt-other")

	t.Run("a new project has no custom template", func(t *testing.T) {
		got, err := store.Template(ctx, web.ID)
		if err != nil || got != nil {
			t.Fatalf("template = %v, err = %v", got, err)
		}
	})

	t.Run("a saved template is read back for its project only", func(t *testing.T) {
		template := "Fix {{title}}"
		if err := store.SetTemplate(ctx, web.ID, &template); err != nil {
			t.Fatalf("set: %v", err)
		}
		got, err := store.Template(ctx, web.ID)
		if err != nil || got == nil || *got != template {
			t.Fatalf("template = %v, err = %v", got, err)
		}
		if foreign, _ := store.Template(ctx, other.ID); foreign != nil {
			t.Fatalf("other project's template = %q", *foreign)
		}
	})

	t.Run("nil resets to the default", func(t *testing.T) {
		if err := store.SetTemplate(ctx, web.ID, nil); err != nil {
			t.Fatalf("reset: %v", err)
		}
		if got, err := store.Template(ctx, web.ID); err != nil || got != nil {
			t.Fatalf("template = %v, err = %v", got, err)
		}
	})

	t.Run("an unknown project is not found", func(t *testing.T) {
		template := "Fix {{title}}"
		if err := store.SetTemplate(ctx, -1, &template); !errors.Is(err, project.ErrNotFound) {
			t.Fatalf("set err = %v, want ErrNotFound", err)
		}
		if _, err := store.Template(ctx, -1); !errors.Is(err, project.ErrNotFound) {
			t.Fatalf("get err = %v, want ErrNotFound", err)
		}
	})
}
