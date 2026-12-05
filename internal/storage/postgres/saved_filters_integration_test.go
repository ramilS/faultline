//go:build integration

package postgres_test

import (
	"errors"
	"testing"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/savedfilter"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

func savedFilterNames(filters []savedfilter.Filter) []string {
	names := make([]string, 0, len(filters))
	for _, filter := range filters {
		names = append(names, filter.Name)
	}
	return names
}

func TestSavedFiltersListOwnAndSharedOnesPerProject(t *testing.T) {
	ctx, pool, _ := issueTestEnv(t)
	store := storagepostgres.NewSavedFilterStore(pool)
	ada := seedViewer(t, pool, "ada@example.com")
	bob := seedViewer(t, pool, "bob@example.com")
	everything := access.Unrestricted()

	for _, step := range []struct {
		user  int64
		input savedfilter.Input
	}{
		{ada, savedfilter.Input{ProjectSlug: testProjectSlug, Name: "mine", Query: "assigned=me"}},
		{ada, savedfilter.Input{Name: "every project", Query: "level=fatal"}},
		{bob, savedfilter.Input{ProjectSlug: testProjectSlug, Name: "Bob's private", Query: "q=x"}},
		{bob, savedfilter.Input{ProjectSlug: testProjectSlug, Name: "Team triage", Query: "status=unresolved", Shared: true}},
	} {
		if _, err := store.Create(ctx, everything, step.user, step.input); err != nil {
			t.Fatalf("create %q: %v", step.input.Name, err)
		}
	}

	project, err := store.List(ctx, everything, ada, testProjectSlug)
	if err != nil {
		t.Fatal(err)
	}
	if got := savedFilterNames(project); len(got) != 2 || got[0] != "mine" || got[1] != "Team triage" {
		t.Fatalf("ada's project filters = %v, want her own first, then the shared one", got)
	}
	if shared := project[1]; !shared.Shared || shared.AuthorID != bob || shared.AuthorName != "bob@example.com" || shared.ProjectSlug != testProjectSlug {
		t.Fatalf("shared filter = %+v", shared)
	}
	all, err := store.List(ctx, everything, ada, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := savedFilterNames(all); len(got) != 1 || got[0] != "every project" || all[0].ProjectSlug != "" {
		t.Fatalf("ada's every-project filters = %+v", all)
	}
}

func TestSavedFiltersRefuseADuplicateNamePerUserAndList(t *testing.T) {
	ctx, pool, _ := issueTestEnv(t)
	store := storagepostgres.NewSavedFilterStore(pool)
	ada := seedViewer(t, pool, "ada@example.com")
	bob := seedViewer(t, pool, "bob@example.com")
	everything := access.Unrestricted()
	create := func(user int64, slug, name string) error {
		_, err := store.Create(ctx, everything, user, savedfilter.Input{ProjectSlug: slug, Name: name, Query: "q=x"})
		return err
	}

	if err := create(ada, "", "Mine"); err != nil {
		t.Fatal(err)
	}
	if err := create(ada, "", "mine"); !errors.Is(err, savedfilter.ErrDuplicateName) {
		t.Fatalf("same name in the every-project list: err = %v, want ErrDuplicateName", err)
	}
	if err := create(ada, testProjectSlug, "mine"); err != nil {
		t.Fatalf("same name in a project: %v", err)
	}
	if err := create(bob, "", "mine"); err != nil {
		t.Fatalf("same name by another user: %v", err)
	}
}

func TestSavedFiltersHideAProjectOutsideTheScope(t *testing.T) {
	ctx, pool, _ := issueTestEnv(t)
	store := storagepostgres.NewSavedFilterStore(pool)
	ada := seedViewer(t, pool, "ada@example.com")
	nothing := access.Limited(nil)

	if _, err := store.List(ctx, nothing, ada, testProjectSlug); !errors.Is(err, savedfilter.ErrNotFound) {
		t.Fatalf("list: err = %v, want ErrNotFound", err)
	}
	if _, err := store.Create(ctx, nothing, ada, savedfilter.Input{ProjectSlug: testProjectSlug, Name: "x"}); !errors.Is(err, savedfilter.ErrNotFound) {
		t.Fatalf("create: err = %v, want ErrNotFound", err)
	}
}

func TestSavedFiltersAreDeletedOnlyByTheirAuthor(t *testing.T) {
	ctx, pool, _ := issueTestEnv(t)
	store := storagepostgres.NewSavedFilterStore(pool)
	ada := seedViewer(t, pool, "ada@example.com")
	bob := seedViewer(t, pool, "bob@example.com")
	shared, err := store.Create(ctx, access.Unrestricted(), ada, savedfilter.Input{ProjectSlug: testProjectSlug, Name: "team", Query: "q=x", Shared: true})
	if err != nil {
		t.Fatal(err)
	}

	if err := store.Delete(ctx, bob, shared.ID); !errors.Is(err, savedfilter.ErrNotFound) {
		t.Fatalf("delete by another user: err = %v, want ErrNotFound", err)
	}
	if err := store.Delete(ctx, ada, shared.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, ada, shared.ID); !errors.Is(err, savedfilter.ErrNotFound) {
		t.Fatalf("second delete: err = %v, want ErrNotFound", err)
	}
}
