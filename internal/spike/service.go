package spike

import (
	"context"
	"fmt"
	"time"
)

// Record is one spike as stored: EndedAt stays nil until a later drop finds
// it quiet, so Active also checks the last drop.
type Record struct {
	StartedAt       time.Time
	LastDroppedAt   time.Time
	EndedAt         *time.Time
	Dropped         int64
	LimitPerHour    int64
	BaselinePerHour *int64
}

func (r Record) Active(now time.Time) bool {
	return r.EndedAt == nil && now.Sub(r.LastDroppedAt) < QuietPeriod
}

type Repository interface {
	Override(ctx context.Context, projectID int64) (Override, error)
	UpdateOverride(ctx context.Context, projectID int64, override Override) error
	// EditOverride stores what edit makes of the override while holding the
	// project's row, and returns the override it replaced. An error from edit
	// stores nothing and is returned as is.
	EditOverride(ctx context.Context, projectID int64, edit func(Override) (Override, error)) (before Override, err error)
	Spikes(ctx context.Context, projectID int64) ([]Record, error)
	Window(ctx context.Context, projectIDs []int64, since time.Time) (map[int64]int64, error)
	History(ctx context.Context, projectIDs []int64, from, to time.Time) (map[int64]History, error)
}

// Status reports EventsInWindow lagging ingest by up to a Guard flush interval.
type Status struct {
	Override       Override
	Defaults       Settings
	Effective      Settings
	Baseline       Baseline
	LimitPerHour   int64
	EventsInWindow int64
	Spikes         []Record
	CheckedAt      time.Time
}

type Service struct {
	repository Repository
	defaults   Settings
	now        func() time.Time
}

func NewService(repository Repository, defaults Settings, now func() time.Time) *Service {
	return &Service{repository: repository, defaults: defaults, now: now}
}

func (s *Service) Get(ctx context.Context, projectID int64) (Status, error) {
	override, err := s.repository.Override(ctx, projectID)
	if err != nil {
		return Status{}, err
	}
	now := s.now()
	ids := []int64{projectID}
	windows, err := s.repository.Window(ctx, ids, now.Add(-Window))
	if err != nil {
		return Status{}, err
	}
	histories, err := s.repository.History(ctx, ids, now.Add(-HistoryWindow), now.Add(-Window))
	if err != nil {
		return Status{}, err
	}
	spikes, err := s.repository.Spikes(ctx, projectID)
	if err != nil {
		return Status{}, err
	}
	effective := override.Resolve(s.defaults)
	baseline := BaselineOf(histories[projectID], now)
	return Status{
		Override:       override,
		Defaults:       s.defaults,
		Effective:      effective,
		Baseline:       baseline,
		LimitPerHour:   LimitPerHour(effective, baseline),
		EventsInWindow: windows[projectID],
		Spikes:         spikes,
		CheckedAt:      now,
	}, nil
}

func (s *Service) Update(ctx context.Context, projectID int64, override Override) (Status, error) {
	if err := override.Validate(); err != nil {
		return Status{}, err
	}
	if err := s.repository.UpdateOverride(ctx, projectID, override); err != nil {
		return Status{}, fmt.Errorf("update spike protection: %w", err)
	}
	return s.Get(ctx, projectID)
}
