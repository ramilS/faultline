package project

import (
	"context"
	"fmt"
)

const MaxEventRateLimitPerMinute = 1_000_000

var ErrInvalidEventRateLimit = fmt.Errorf("event_rate_limit_per_minute must be between 1 and %d, or null for no limit", MaxEventRateLimitPerMinute)

func (s *Service) UpdateEventRateLimit(ctx context.Context, slug string, perMinute *int) (Project, error) {
	if err := validateEventRateLimit(perMinute); err != nil {
		return Project{}, err
	}
	updated, err := s.projects.UpdateEventRateLimit(ctx, slug, perMinute)
	if err != nil {
		return Project{}, fmt.Errorf("update event rate limit: %w", err)
	}
	return updated, nil
}

func validateEventRateLimit(perMinute *int) error {
	if perMinute != nil && (*perMinute < 1 || *perMinute > MaxEventRateLimitPerMinute) {
		return ErrInvalidEventRateLimit
	}
	return nil
}
