package inboundfilter

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

type recordingDropStore struct {
	batches   [][]Drop
	err       error
	duringAdd func()
}

func (s *recordingDropStore) AddDrops(_ context.Context, drops []Drop) error {
	if s.duringAdd != nil {
		s.duringAdd()
	}
	if s.err != nil {
		return s.err
	}
	s.batches = append(s.batches, drops)
	return nil
}

func sortedDrops(drops []Drop) []Drop {
	sorted := slices.Clone(drops)
	slices.SortFunc(sorted, func(a, b Drop) int {
		if a.ProjectID != b.ProjectID {
			return int(a.ProjectID - b.ProjectID)
		}
		if a.FilterKey < b.FilterKey {
			return -1
		}
		return 1
	})
	return sorted
}

func TestDropCounterFlushAggregatesPerProjectAndFilter(t *testing.T) {
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	counter := NewDropCounter(func() time.Time { return at })
	counter.Record(1, "preset:crawlers")
	counter.Record(1, "preset:crawlers")
	counter.Record(1, "rule:0123456789abcdef")
	counter.Record(2, "preset:crawlers")

	store := &recordingDropStore{}
	if err := counter.Flush(t.Context(), store); err != nil {
		t.Fatal(err)
	}
	got := sortedDrops(store.batches[0])
	want := []Drop{
		{ProjectID: 1, FilterKey: "preset:crawlers", Count: 2, LastDroppedAt: at},
		{ProjectID: 1, FilterKey: "rule:0123456789abcdef", Count: 1, LastDroppedAt: at},
		{ProjectID: 2, FilterKey: "preset:crawlers", Count: 1, LastDroppedAt: at},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("drops = %+v, want %+v", got, want)
	}
	if err := counter.Flush(t.Context(), store); err != nil || len(store.batches) != 1 {
		t.Fatalf("an empty flush wrote a batch: %v, %d", err, len(store.batches))
	}
}

func TestDropCounterKeepsCountsAFailedFlushDidNotStore(t *testing.T) {
	first := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	now := first
	counter := NewDropCounter(func() time.Time { return now })
	counter.Record(1, "preset:crawlers")

	store := &recordingDropStore{err: errors.New("database down"), duringAdd: func() {
		now = first.Add(time.Minute)
		counter.Record(1, "preset:crawlers")
	}}
	if err := counter.Flush(t.Context(), store); err == nil {
		t.Fatal("Flush hid the store error")
	}

	store.err, store.duringAdd = nil, nil
	if err := counter.Flush(t.Context(), store); err != nil {
		t.Fatal(err)
	}
	want := []Drop{{ProjectID: 1, FilterKey: "preset:crawlers", Count: 2, LastDroppedAt: now}}
	if !slices.Equal(store.batches[0], want) {
		t.Fatalf("drops = %+v, want %+v", store.batches[0], want)
	}
}

func TestDropCounterRunFlushesOnStop(t *testing.T) {
	counter := NewDropCounter(time.Now)
	counter.Record(7, "preset:script_error")
	store := &recordingDropStore{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	counter.Run(ctx, store, time.Hour, time.Second, func(err error) { t.Error(err) })
	if len(store.batches) != 1 || store.batches[0][0].Count != 1 {
		t.Fatalf("batches = %+v", store.batches)
	}
}
