package spike

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"time"
)

const (
	baselineRefreshInterval = 5 * time.Minute
	pruneInterval           = time.Hour
	countRetention          = HistoryWindow + 24*time.Hour
	spikeRetention          = 30 * 24 * time.Hour
)

type Count struct {
	ProjectID int64
	Minute    time.Time
	Accepted  int64
}

type Drop struct {
	ProjectID      int64
	Dropped        int64
	FirstDroppedAt time.Time
	LastDroppedAt  time.Time
	LimitPerHour   int64
	Baseline       Baseline
}

type Store interface {
	// Record adds counts and drops; a drop that starts a spike queues its
	// notifications in the same transaction.
	Record(ctx context.Context, counts []Count, drops []Drop) error
	Window(ctx context.Context, projectIDs []int64, since time.Time) (map[int64]int64, error)
	History(ctx context.Context, projectIDs []int64, from, to time.Time) (map[int64]History, error)
	Prune(ctx context.Context, countsBefore, spikesBefore time.Time) error
}

type countKey struct {
	projectID int64
	minute    time.Time
}

type projectState struct {
	loaded       bool
	window       int64
	sinceRefresh int64
	baseline     Baseline
	baselineAt   time.Time
	lastSeen     time.Time
}

// Guard admits by the window total all instances flushed plus what this
// instance admitted since it last read that total, and admits everything of
// a project it has not read yet.
type Guard struct {
	now      func() time.Time
	defaults Settings

	mu       sync.Mutex
	projects map[int64]*projectState
	counts   map[countKey]int64
	drops    map[int64]Drop
	prunedAt time.Time
}

func NewGuard(defaults Settings, now func() time.Time) *Guard {
	return &Guard{
		now:      now,
		defaults: defaults,
		projects: make(map[int64]*projectState),
		counts:   make(map[countKey]int64),
		drops:    make(map[int64]Drop),
	}
}

func (g *Guard) Admit(projectID int64, override Override, events int) bool {
	if events <= 0 {
		return true
	}
	settings := override.Resolve(g.defaults)
	now := g.now()
	amount := int64(events)

	g.mu.Lock()
	defer g.mu.Unlock()
	state := g.state(projectID, now)
	if settings.Enabled && state.loaded {
		limit := LimitPerHour(settings, state.baseline)
		if state.window+state.sinceRefresh+amount > limit {
			g.recordDrop(projectID, amount, limit, state.baseline, now)
			return false
		}
	}
	g.counts[countKey{projectID: projectID, minute: now.UTC().Truncate(time.Minute)}] += amount
	state.sinceRefresh += amount
	return true
}

func (g *Guard) state(projectID int64, now time.Time) *projectState {
	state, ok := g.projects[projectID]
	if !ok {
		state = &projectState{}
		g.projects[projectID] = state
	}
	state.lastSeen = now
	return state
}

func (g *Guard) recordDrop(projectID, amount, limit int64, baseline Baseline, now time.Time) {
	drop, ok := g.drops[projectID]
	if !ok {
		drop = Drop{ProjectID: projectID, FirstDroppedAt: now}
	}
	drop.Dropped += amount
	drop.LastDroppedAt = now
	drop.LimitPerHour = limit
	drop.Baseline = baseline
	g.drops[projectID] = drop
}

func (g *Guard) Flush(ctx context.Context, store Store) error {
	counts, drops, refreshing := g.drain()
	if err := store.Record(ctx, counts, drops); err != nil {
		g.restore(counts, drops)
		return fmt.Errorf("record spike protection counts: %w", err)
	}
	now := g.now()
	projectIDs := make([]int64, 0, len(refreshing))
	for projectID := range refreshing {
		projectIDs = append(projectIDs, projectID)
	}
	if len(projectIDs) == 0 {
		return g.prune(ctx, store, now)
	}
	slices.Sort(projectIDs)
	windows, err := store.Window(ctx, projectIDs, now.Add(-Window))
	if err != nil {
		return fmt.Errorf("read spike protection windows: %w", err)
	}
	due := g.baselinesDue(projectIDs, now)
	var histories map[int64]History
	if len(due) > 0 {
		histories, err = store.History(ctx, due, now.Add(-HistoryWindow), now.Add(-Window))
		if err != nil {
			return fmt.Errorf("read spike protection history: %w", err)
		}
	}
	g.apply(refreshing, windows, due, histories, now)
	return g.prune(ctx, store, now)
}

func (g *Guard) drain() ([]Count, []Drop, map[int64]int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	counts := make([]Count, 0, len(g.counts))
	for key, accepted := range g.counts {
		counts = append(counts, Count{ProjectID: key.projectID, Minute: key.minute, Accepted: accepted})
	}
	slices.SortFunc(counts, func(a, b Count) int {
		return cmp.Or(cmp.Compare(a.ProjectID, b.ProjectID), a.Minute.Compare(b.Minute))
	})
	drops := make([]Drop, 0, len(g.drops))
	for _, drop := range g.drops {
		drops = append(drops, drop)
	}
	slices.SortFunc(drops, func(a, b Drop) int { return cmp.Compare(a.ProjectID, b.ProjectID) })
	g.counts = make(map[countKey]int64)
	g.drops = make(map[int64]Drop)
	refreshing := make(map[int64]int64, len(g.projects))
	for projectID, state := range g.projects {
		refreshing[projectID] = state.sinceRefresh
	}
	return counts, drops, refreshing
}

func (g *Guard) restore(counts []Count, drops []Drop) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, count := range counts {
		g.counts[countKey{projectID: count.ProjectID, minute: count.Minute}] += count.Accepted
	}
	for _, drop := range drops {
		newer, ok := g.drops[drop.ProjectID]
		if ok {
			drop.Dropped += newer.Dropped
			drop.LastDroppedAt = newer.LastDroppedAt
			drop.LimitPerHour = newer.LimitPerHour
			drop.Baseline = newer.Baseline
		}
		g.drops[drop.ProjectID] = drop
	}
}

func (g *Guard) baselinesDue(projectIDs []int64, now time.Time) []int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	var due []int64
	for _, projectID := range projectIDs {
		state, ok := g.projects[projectID]
		if ok && (state.baselineAt.IsZero() || now.Sub(state.baselineAt) >= baselineRefreshInterval) {
			due = append(due, projectID)
		}
	}
	return due
}

// apply replaces each window with the total just read, which includes the
// events counted before the drain, and keeps those counted since.
func (g *Guard) apply(refreshing, windows map[int64]int64, due []int64, histories map[int64]History, now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, projectID := range due {
		if state, ok := g.projects[projectID]; ok {
			state.baseline = BaselineOf(histories[projectID], now)
			state.baselineAt = now
		}
	}
	for projectID, flushed := range refreshing {
		state, ok := g.projects[projectID]
		if !ok {
			continue
		}
		state.window = windows[projectID]
		state.sinceRefresh -= flushed
		state.loaded = !state.baselineAt.IsZero()
		if state.sinceRefresh == 0 && now.Sub(state.lastSeen) > Window {
			delete(g.projects, projectID)
		}
	}
}

func (g *Guard) prune(ctx context.Context, store Store, now time.Time) error {
	if !g.prunedAt.IsZero() && now.Sub(g.prunedAt) < pruneInterval {
		return nil
	}
	if err := store.Prune(ctx, now.Add(-countRetention), now.Add(-spikeRetention)); err != nil {
		return fmt.Errorf("prune spike protection counts: %w", err)
	}
	g.prunedAt = now
	return nil
}

func (g *Guard) Run(ctx context.Context, store Store, interval, finalTimeout time.Duration, reportError func(error)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if err := g.Flush(ctx, store); err != nil {
				reportError(err)
			}
		case <-ctx.Done():
			g.finalFlush(context.WithoutCancel(ctx), store, finalTimeout, reportError)
			return
		}
	}
}

func (g *Guard) finalFlush(ctx context.Context, store Store, timeout time.Duration, reportError func(error)) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := g.Flush(ctx, store); err != nil {
		reportError(err)
	}
}
