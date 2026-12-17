package inboundfilter

import (
	"context"
	"fmt"
)

type Repository interface {
	Get(ctx context.Context, projectID int64) (Config, error)
	// Update stores config and forgets the drop totals of filters it no
	// longer holds.
	Update(ctx context.Context, projectID int64, config Config) error
	// Edit stores what edit makes of the configuration while holding the
	// project's row, with the same cleanup as Update. An error from edit
	// stores nothing and is returned as is.
	Edit(ctx context.Context, projectID int64, edit func(Config) (Config, error)) (before, after Config, err error)
	Drops(ctx context.Context, projectID int64) (map[string]DropStat, error)
}

// Overview holds Drops keyed by PresetKey and RuleKey.
type Overview struct {
	Config Config
	Drops  map[string]DropStat
}

type Service struct {
	repository Repository
}

func NewService(repository Repository) *Service {
	return &Service{repository: repository}
}

func (s *Service) Get(ctx context.Context, projectID int64) (Overview, error) {
	config, err := s.repository.Get(ctx, projectID)
	if err != nil {
		return Overview{}, fmt.Errorf("get inbound filters: %w", err)
	}
	drops, err := s.repository.Drops(ctx, projectID)
	if err != nil {
		return Overview{}, fmt.Errorf("get inbound filter drops: %w", err)
	}
	return Overview{Config: config, Drops: drops}, nil
}

func (s *Service) Update(ctx context.Context, projectID int64, config Config) (Overview, error) {
	normalized, err := Normalize(config)
	if err != nil {
		return Overview{}, err
	}
	if err := s.repository.Update(ctx, projectID, normalized); err != nil {
		return Overview{}, fmt.Errorf("update inbound filters: %w", err)
	}
	return s.Get(ctx, projectID)
}
