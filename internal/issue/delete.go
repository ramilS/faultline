package issue

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/ramilS/faultline/internal/access"
)

const (
	MaxDeleteIDs      = MaxLimit
	MaxDeleteMatching = 1000
)

var ErrInvalidSelection = errors.New("invalid issue selection")

type DeleteResult struct {
	Deleted int
	HasMore bool
}

func (s *Service) DeleteIssue(ctx context.Context, scope access.Scope, id int64) error {
	deleted, err := s.repository.DeleteIssues(ctx, scope, []int64{id})
	if err != nil {
		return fmt.Errorf("delete issue: %w", err)
	}
	if deleted == 0 {
		return fmt.Errorf("delete issue: %w", ErrNotFound)
	}
	return nil
}

func (s *Service) DeleteIssues(ctx context.Context, scope access.Scope, ids []int64) (int, error) {
	unique := slices.Compact(slices.Sorted(slices.Values(ids)))
	if len(unique) == 0 || len(unique) > MaxDeleteIDs || unique[0] <= 0 {
		return 0, fmt.Errorf("delete issues: %w", ErrInvalidSelection)
	}
	deleted, err := s.repository.DeleteIssues(ctx, scope, unique)
	if err != nil {
		return 0, fmt.Errorf("delete issues: %w", err)
	}
	return deleted, nil
}

func (s *Service) DeleteMatching(ctx context.Context, filters ListFilters) (DeleteResult, error) {
	if filters.ProjectSlug == "" || filters.Cursor != nil {
		return DeleteResult{}, fmt.Errorf("delete matching issues: %w", ErrInvalidSelection)
	}
	if err := filters.Window.Validate(); err != nil {
		return DeleteResult{}, fmt.Errorf("delete matching issues: %w: %w", ErrInvalidWindow, err)
	}
	result, err := s.repository.DeleteMatching(ctx, filters, MaxDeleteMatching)
	if err != nil {
		return DeleteResult{}, fmt.Errorf("delete matching issues: %w", err)
	}
	return result, nil
}
