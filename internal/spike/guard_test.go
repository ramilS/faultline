package spike

import (
	"context"
	"errors"
	"testing"
	"time"
)

var guardBase = time.Date(2026, 12, 5, 12, 0, 30, 0, time.UTC)

type memoryStore struct {
	counts    map[countKey]int64
	drops     []Drop
	failWrite bool
}

func newMemoryStore() *memoryStore {
	return &memoryStore{counts: make(map[countKey]int64)}
}

func (s *memoryStore) Record(_ context.Context, counts []Count, drops []Drop) error {
	if s.failWrite {
		return errors.New("database down")
	}
	for _, count := range counts {
		s.counts[countKey{projectID: count.ProjectID, minute: count.Minute}] += count.Accepted
	}
	s.drops = append(s.drops, drops...)
	return nil
}

func (s *memoryStore) Window(_ context.Context, projectIDs []int64, since time.Time) (map[int64]int64, error) {
	windows := make(map[int64]int64)
	for key, accepted := range s.counts {
		if key.minute.After(since) {
			windows[key.projectID] += accepted
		}
	}
	return windows, nil
}

func (s *memoryStore) History(_ context.Context, projectIDs []int64, from, to time.Time) (map[int64]History, error) {
	histories := make(map[int64]History)
	for key, accepted := range s.counts {
		if key.minute.Before(from) || key.minute.After(to) {
			continue
		}
		history := histories[key.projectID]
		history.Events += accepted
		if history.Since.IsZero() || key.minute.Before(history.Since) {
			history.Since = key.minute
		}
		histories[key.projectID] = history
	}
	return histories, nil
}

func (s *memoryStore) Prune(context.Context, time.Time, time.Time) error { return nil }

// seedHours spreads perHour events over each of the hours before the window.
func (s *memoryStore) seedHours(projectID int64, hours int, perHour int64) {
	for hour := 2; hour <= hours+1; hour++ {
		minute := guardBase.Add(-time.Duration(hour) * time.Hour).Truncate(time.Minute)
		s.counts[countKey{projectID: projectID, minute: minute}] += perHour
	}
}

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

var enabled = Settings{Enabled: true, Multiplier: 10, FloorPerHour: 100}

func admitAll(t *testing.T, guard *Guard, override Override, batches, perBatch int) int {
	t.Helper()
	admitted := 0
	for range batches {
		if guard.Admit(1, override, perBatch) {
			admitted++
		}
	}
	return admitted
}

func loadedGuard(t *testing.T, store *memoryStore, settings Settings, now *clock) *Guard {
	t.Helper()
	guard := NewGuard(settings, now.Now)
	if !guard.Admit(1, Override{}, 1) {
		t.Fatal("first event refused before the project's rate was read")
	}
	if err := guard.Flush(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	return guard
}

func TestGuardAdmitsATrafficUnderTheMultipleOfItsUsualRate(t *testing.T) {
	store := newMemoryStore()
	store.seedHours(1, 48, 50)
	now := &clock{now: guardBase}
	guard := loadedGuard(t, store, enabled, now)

	if admitted := admitAll(t, guard, Override{}, 49, 10); admitted != 49 {
		t.Fatalf("admitted %d of 49 batches, want all under the 500-an-hour limit", admitted)
	}
	if len(store.drops) != 0 {
		t.Fatalf("drops = %v, want none", store.drops)
	}
}

func TestGuardDropsEventsAboveTheMultipleOfTheUsualRate(t *testing.T) {
	store := newMemoryStore()
	store.seedHours(1, 48, 50)
	now := &clock{now: guardBase}
	guard := loadedGuard(t, store, enabled, now)

	admitted := admitAll(t, guard, Override{}, 60, 10)
	if admitted != 49 {
		t.Fatalf("admitted %d batches, want 49: the limit is 10 x 50 = 500 and 1 event was already counted", admitted)
	}
	if err := guard.Flush(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	if len(store.drops) != 1 {
		t.Fatalf("drops = %+v, want one record for the project", store.drops)
	}
	drop := store.drops[0]
	if drop.Dropped != 110 || drop.LimitPerHour != 500 || !drop.Baseline.Known {
		t.Fatalf("drop = %+v, want 110 dropped at a known limit of 500", drop)
	}
}

func TestGuardAppliesTheFloorUntilADayOfHistory(t *testing.T) {
	store := newMemoryStore()
	store.seedHours(1, 12, 1000)
	now := &clock{now: guardBase}
	guard := loadedGuard(t, store, enabled, now)

	if admitted := admitAll(t, guard, Override{}, 20, 10); admitted != 9 {
		t.Fatalf("admitted %d batches, want 9 under the floor of 100 with half a day of history", admitted)
	}
}

func TestGuardFloorRaisesALimitBelowIt(t *testing.T) {
	store := newMemoryStore()
	store.seedHours(1, 48, 1)
	now := &clock{now: guardBase}
	guard := loadedGuard(t, store, enabled, now)

	if admitted := admitAll(t, guard, Override{}, 20, 10); admitted != 9 {
		t.Fatalf("admitted %d batches, want 9: 10 x 1 is below the floor of 100", admitted)
	}
}

func TestGuardAdmitsEverythingWhenTheProjectTurnsItOff(t *testing.T) {
	store := newMemoryStore()
	now := &clock{now: guardBase}
	guard := loadedGuard(t, store, enabled, now)
	off := false

	if admitted := admitAll(t, guard, Override{Enabled: &off}, 100, 10); admitted != 100 {
		t.Fatalf("admitted %d of 100 batches with protection off", admitted)
	}
}

func TestGuardFollowsTheProjectOverride(t *testing.T) {
	store := newMemoryStore()
	now := &clock{now: guardBase}
	guard := loadedGuard(t, store, Settings{Enabled: false, Multiplier: 10, FloorPerHour: 100}, now)
	on, floor := true, 50

	if admitted := admitAll(t, guard, Override{Enabled: &on, FloorPerHour: &floor}, 10, 10); admitted != 4 {
		t.Fatalf("admitted %d batches, want 4 under the project's own floor of 50", admitted)
	}
}

func TestGuardAdmitsAProjectWhoseRateItHasNotReadYet(t *testing.T) {
	guard := NewGuard(enabled, (&clock{now: guardBase}).Now)

	if admitted := admitAll(t, guard, Override{}, 100, 10); admitted != 100 {
		t.Fatalf("admitted %d of 100 batches before the first read", admitted)
	}
}

func TestGuardCountsEventsOtherInstancesAdmitted(t *testing.T) {
	store := newMemoryStore()
	now := &clock{now: guardBase}
	first := loadedGuard(t, store, enabled, now)
	second := loadedGuard(t, store, enabled, now)

	if admitted := admitAll(t, first, Override{}, 9, 10); admitted != 9 {
		t.Fatalf("first instance admitted %d of 9 batches", admitted)
	}
	if err := first.Flush(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	if err := second.Flush(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	if second.Admit(1, Override{}, 10) {
		t.Fatal("second instance admitted a batch past the limit the first one filled")
	}
}

func TestGuardKeepsCountsAStoreFailedToWrite(t *testing.T) {
	store := newMemoryStore()
	now := &clock{now: guardBase}
	guard := loadedGuard(t, store, enabled, now)
	admitAll(t, guard, Override{}, 3, 10)

	store.failWrite = true
	if err := guard.Flush(context.Background(), store); err == nil {
		t.Fatal("flush error = nil, want the store's")
	}
	store.failWrite = false
	if err := guard.Flush(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	windows, _ := store.Window(context.Background(), []int64{1}, guardBase.Add(-Window))
	if windows[1] != 31 {
		t.Fatalf("stored window = %d, want 31 (1 + 3 x 10) after the retry, counted once", windows[1])
	}
}

func TestGuardWindowSlidesPastOldMinutes(t *testing.T) {
	store := newMemoryStore()
	now := &clock{now: guardBase}
	guard := loadedGuard(t, store, enabled, now)
	if admitted := admitAll(t, guard, Override{}, 15, 10); admitted != 9 {
		t.Fatalf("admitted %d batches, want 9", admitted)
	}
	if err := guard.Flush(context.Background(), store); err != nil {
		t.Fatal(err)
	}

	now.now = guardBase.Add(Window + time.Minute)
	if err := guard.Flush(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	if !guard.Admit(1, Override{}, 10) {
		t.Fatal("refused a batch an hour after the window filled")
	}
}
