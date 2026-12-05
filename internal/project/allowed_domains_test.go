package project

import (
	"errors"
	"slices"
	"testing"

	"github.com/ramilS/faultline/internal/alloweddomains"
)

func TestUpdateAllowedDomainsNormalizesAndDelegatesBySlug(t *testing.T) {
	repo := &fakeProjects{}

	updated, err := NewService(repo, &fakeKeys{}).UpdateAllowedDomains(t.Context(), "shop", []string{" Shop.Example.com", "*.example.org", "shop.example.com"})

	if err != nil {
		t.Fatalf("UpdateAllowedDomains() error = %v", err)
	}
	want := []string{"shop.example.com", "*.example.org"}
	if repo.updatedSlug != "shop" || len(repo.domains) != 1 || !slices.Equal(repo.domains[0], want) {
		t.Fatalf("repository slug = %q, domains = %v", repo.updatedSlug, repo.domains)
	}
	if !slices.Equal(updated.AllowedDomains, want) {
		t.Fatalf("updated = %+v", updated)
	}
}

func TestUpdateAllowedDomainsKeepsAnInvalidDomainAwayFromTheRepository(t *testing.T) {
	repo := &fakeProjects{}

	_, err := NewService(repo, &fakeKeys{}).UpdateAllowedDomains(t.Context(), "shop", []string{"*"})

	if !errors.Is(err, alloweddomains.ErrInvalid) || len(repo.domains) != 0 {
		t.Fatalf("error = %v, repository calls = %v", err, repo.domains)
	}
}

func TestUpdateAllowedDomainsPreservesNotFound(t *testing.T) {
	_, err := NewService(&fakeProjects{updateErr: ErrNotFound}, &fakeKeys{}).UpdateAllowedDomains(t.Context(), "gone", nil)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateAllowedDomains() error = %v, want ErrNotFound", err)
	}
}
