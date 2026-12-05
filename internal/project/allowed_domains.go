package project

import (
	"context"
	"fmt"

	"github.com/ramilS/faultline/internal/alloweddomains"
)

func (s *Service) UpdateAllowedDomains(ctx context.Context, slug string, domains []string) (Project, error) {
	normalized, err := alloweddomains.Normalize(domains)
	if err != nil {
		return Project{}, err
	}
	updated, err := s.projects.UpdateAllowedDomains(ctx, slug, normalized)
	if err != nil {
		return Project{}, fmt.Errorf("update allowed domains: %w", err)
	}
	return updated, nil
}
