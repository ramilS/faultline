package project

import (
	"errors"
	"testing"
)

func TestUpdateEventRateLimitStoresALimitOrNone(t *testing.T) {
	limit := 600
	for _, perMinute := range []*int{&limit, nil} {
		repo := &fakeProjects{}

		updated, err := NewService(repo, &fakeKeys{}).UpdateEventRateLimit(t.Context(), "shop", perMinute)

		if err != nil || repo.updatedSlug != "shop" || len(repo.rateLimits) != 1 || repo.rateLimits[0] != perMinute || updated.EventRateLimitPerMinute != perMinute {
			t.Fatalf("limit %v: updated = %+v, err = %v, repository calls = %v", perMinute, updated, err, repo.rateLimits)
		}
	}
}

func TestUpdateEventRateLimitKeepsAnOutOfRangeLimitAwayFromTheRepository(t *testing.T) {
	for _, value := range []int{0, -1, MaxEventRateLimitPerMinute + 1} {
		repo := &fakeProjects{}

		_, err := NewService(repo, &fakeKeys{}).UpdateEventRateLimit(t.Context(), "shop", &value)

		if !errors.Is(err, ErrInvalidEventRateLimit) || len(repo.rateLimits) != 0 {
			t.Fatalf("limit %d: error = %v, repository calls = %v", value, err, repo.rateLimits)
		}
	}
}

func TestUpdateEventRateLimitPreservesNotFound(t *testing.T) {
	_, err := NewService(&fakeProjects{updateErr: ErrNotFound}, &fakeKeys{}).UpdateEventRateLimit(t.Context(), "gone", nil)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateEventRateLimit() error = %v, want ErrNotFound", err)
	}
}
