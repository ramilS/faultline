// Package spike drops a project's error events above a limit derived from its
// usual rate, so one runaway release cannot flood storage and notifications.
package spike

import (
	"fmt"
	"math"
	"time"
)

const (
	MinMultiplier       = 2
	MaxMultiplier       = 1000
	MinFloorPerHour     = 1
	MaxFloorPerHour     = 10_000_000
	DefaultMultiplier   = 10
	DefaultFloorPerHour = 1000

	Window        = time.Hour
	HistoryWindow = 7 * 24 * time.Hour
	MinHistory    = 24 * time.Hour
	QuietPeriod   = time.Hour
	RetryAfter    = time.Minute
)

var ErrInvalidSettings = fmt.Errorf("spike protection: multiplier must be between %d and %d and floor_per_hour between %d and %d",
	MinMultiplier, MaxMultiplier, MinFloorPerHour, MaxFloorPerHour)

type Settings struct {
	Enabled      bool
	Multiplier   int
	FloorPerHour int
}

type Override struct {
	Enabled      *bool
	Multiplier   *int
	FloorPerHour *int
}

func (o Override) Validate() error {
	if o.Multiplier != nil && !validMultiplier(*o.Multiplier) {
		return ErrInvalidSettings
	}
	if o.FloorPerHour != nil && !validFloor(*o.FloorPerHour) {
		return ErrInvalidSettings
	}
	return nil
}

func (o Override) Resolve(defaults Settings) Settings {
	resolved := defaults
	if o.Enabled != nil {
		resolved.Enabled = *o.Enabled
	}
	if o.Multiplier != nil {
		resolved.Multiplier = *o.Multiplier
	}
	if o.FloorPerHour != nil {
		resolved.FloorPerHour = *o.FloorPerHour
	}
	return resolved
}

func validMultiplier(value int) bool { return value >= MinMultiplier && value <= MaxMultiplier }

func validFloor(value int) bool { return value >= MinFloorPerHour && value <= MaxFloorPerHour }

type History struct {
	Events int64
	Since  time.Time
}

type Baseline struct {
	PerHour float64
	Known   bool
}

func BaselineOf(history History, now time.Time) Baseline {
	if history.Since.IsZero() {
		return Baseline{}
	}
	span := now.Add(-Window).Sub(history.Since)
	if span < MinHistory {
		return Baseline{}
	}
	return Baseline{PerHour: float64(history.Events) / span.Hours(), Known: true}
}

func LimitPerHour(settings Settings, baseline Baseline) int64 {
	floor := int64(settings.FloorPerHour)
	if !baseline.Known {
		return floor
	}
	return max(floor, int64(math.Ceil(float64(settings.Multiplier)*baseline.PerHour)))
}

func (b Baseline) RoundedPerHour() *int64 {
	if !b.Known {
		return nil
	}
	rounded := int64(math.Round(b.PerHour))
	return &rounded
}
