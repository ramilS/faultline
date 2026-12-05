package issue

import (
	"context"
	"time"
)

const defaultPurgePollEvery = time.Minute

// EventPurgeStore removes the events of deleted issues one bounded slice at a
// time. PurgeNextSlice reports false when no deleted issue has events left.
type EventPurgeStore interface {
	PurgeNextSlice(ctx context.Context) (bool, error)
}

type EventPurgerOptions struct {
	PollEvery   time.Duration
	ReportError func(error)
}

type EventPurger struct {
	store       EventPurgeStore
	pollEvery   time.Duration
	reportError func(error)
}

func NewEventPurger(store EventPurgeStore, options EventPurgerOptions) *EventPurger {
	purger := &EventPurger{store: store, pollEvery: options.PollEvery, reportError: options.ReportError}
	if purger.pollEvery <= 0 {
		purger.pollEvery = defaultPurgePollEvery
	}
	if purger.reportError == nil {
		purger.reportError = func(error) {}
	}
	return purger
}

// Run purges until ctx is cancelled, draining a backlog slice after slice
// and waiting out the poll interval once nothing is left or a slice fails.
func (p *EventPurger) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		purged, err := p.store.PurgeNextSlice(ctx)
		if err != nil && ctx.Err() == nil {
			p.reportError(err)
		}
		if purged && err == nil {
			timer.Reset(0)
		} else {
			timer.Reset(p.pollEvery)
		}
	}
}
