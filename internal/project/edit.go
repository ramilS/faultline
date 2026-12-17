package project

import (
	"context"
	"fmt"
	"strings"

	"github.com/ramilS/faultline/internal/alloweddomains"
	"github.com/ramilS/faultline/internal/listedit"
)

// NoEventRateLimit in ProjectEdit.EventRateLimitPerMinute removes the limit.
const NoEventRateLimit = 0

type ProjectEdit struct {
	Name                    *string
	Platform                *string
	AddAllowedDomains       []string
	RemoveAllowedDomains    []string
	EventRateLimitPerMinute *int
	SourceLinkTemplate      *string
	SourceStackRoot         *string
	SourceRoot              *string
}

func (s *Service) EditProject(ctx context.Context, slug string, edit ProjectEdit) (before, after Project, err error) {
	before, after, err = s.projects.Edit(ctx, slug, edit.applyTo)
	if err != nil {
		return Project{}, Project{}, fmt.Errorf("edit project: %w", err)
	}
	return before, after, nil
}

func (e ProjectEdit) applyTo(current Project) (Project, error) {
	edited := current
	if e.Name != nil || e.Platform != nil {
		edited.Name = strings.TrimSpace(valueOr(e.Name, current.Name))
		edited.Platform = valueOr(e.Platform, current.Platform)
		if err := validateNameAndPlatform(edited.Name, edited.Platform); err != nil {
			return Project{}, err
		}
	}
	if len(e.AddAllowedDomains)+len(e.RemoveAllowedDomains) > 0 {
		domains, err := editDomains(current.AllowedDomains, e.AddAllowedDomains, e.RemoveAllowedDomains)
		if err != nil {
			return Project{}, err
		}
		edited.AllowedDomains = domains
	}
	if e.EventRateLimitPerMinute != nil {
		edited.EventRateLimitPerMinute = e.EventRateLimitPerMinute
		if *e.EventRateLimitPerMinute == NoEventRateLimit {
			edited.EventRateLimitPerMinute = nil
		}
		if err := validateEventRateLimit(edited.EventRateLimitPerMinute); err != nil {
			return Project{}, err
		}
	}
	if e.SourceLinkTemplate != nil || e.SourceStackRoot != nil || e.SourceRoot != nil {
		edited.SourceLinks = normalizeSourceLinks(SourceLinks{
			Template:   valueOr(e.SourceLinkTemplate, current.SourceLinks.Template),
			StackRoot:  valueOr(e.SourceStackRoot, current.SourceLinks.StackRoot),
			SourceRoot: valueOr(e.SourceRoot, current.SourceLinks.SourceRoot),
		})
		if err := ValidateSourceLinks(edited.SourceLinks); err != nil {
			return Project{}, err
		}
	}
	return edited, nil
}

func editDomains(current, add, remove []string) ([]string, error) {
	added, err := alloweddomains.Normalize(add)
	if err != nil {
		return nil, err
	}
	removed, err := alloweddomains.Normalize(remove)
	if err != nil {
		return nil, err
	}
	edited, err := listedit.Apply(current, added, removed)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", alloweddomains.ErrInvalid, err)
	}
	return alloweddomains.Normalize(edited)
}

func valueOr[T any](value *T, fallback T) T {
	if value == nil {
		return fallback
	}
	return *value
}

func (e ProjectEdit) Empty() bool {
	return e.Name == nil && e.Platform == nil && len(e.AddAllowedDomains)+len(e.RemoveAllowedDomains) == 0 &&
		e.EventRateLimitPerMinute == nil && e.SourceLinkTemplate == nil && e.SourceStackRoot == nil && e.SourceRoot == nil
}
