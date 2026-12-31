package spike

import (
	"context"
	"errors"
	"fmt"
)

var ErrResetWithSettings = errors.New("spike protection: reset returns every setting to the default for all projects; send it alone")

type Edit struct {
	Reset        bool
	Enabled      *bool
	Multiplier   *int
	FloorPerHour *int
}

type Change struct {
	Before   Override
	After    Override
	Defaults Settings
}

func (s *Service) Edit(ctx context.Context, projectID int64, edit Edit) (Change, error) {
	var after Override
	before, err := s.repository.EditOverride(ctx, projectID, func(current Override) (Override, error) {
		var err error
		after, err = edit.applyTo(current)
		return after, err
	})
	if err != nil {
		return Change{}, fmt.Errorf("edit spike protection: %w", err)
	}
	return Change{Before: before, After: after, Defaults: s.defaults}, nil
}

func (e Edit) applyTo(current Override) (Override, error) {
	named := Override{Enabled: e.Enabled, Multiplier: e.Multiplier, FloorPerHour: e.FloorPerHour}
	if e.Reset {
		if named != (Override{}) {
			return Override{}, ErrResetWithSettings
		}
		return Override{}, nil
	}
	edited := current
	if e.Enabled != nil {
		edited.Enabled = e.Enabled
	}
	if e.Multiplier != nil {
		edited.Multiplier = e.Multiplier
	}
	if e.FloorPerHour != nil {
		edited.FloorPerHour = e.FloorPerHour
	}
	return edited, edited.Validate()
}
