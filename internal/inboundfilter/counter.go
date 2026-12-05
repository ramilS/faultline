package inboundfilter

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type Drop struct {
	ProjectID     int64
	FilterKey     string
	Count         int64
	LastDroppedAt time.Time
}

type DropStat struct {
	Dropped       int64     `json:"dropped"`
	LastDroppedAt time.Time `json:"last_dropped_at"`
}

type DropStore interface {
	AddDrops(ctx context.Context, drops []Drop) error
}

type dropKey struct {
	projectID int64
	filterKey string
}

type DropCounter struct {
	now func() time.Time

	mu      sync.Mutex
	pending map[dropKey]Drop
}

func NewDropCounter(now func() time.Time) *DropCounter {
	return &DropCounter{now: now, pending: make(map[dropKey]Drop)}
}

func (c *DropCounter) Record(projectID int64, filterKey string) {
	at := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	key := dropKey{projectID: projectID, filterKey: filterKey}
	drop := c.pending[key]
	c.pending[key] = Drop{ProjectID: projectID, FilterKey: filterKey, Count: drop.Count + 1, LastDroppedAt: at}
}

func (c *DropCounter) drain() []Drop {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.pending) == 0 {
		return nil
	}
	drops := make([]Drop, 0, len(c.pending))
	for _, drop := range c.pending {
		drops = append(drops, drop)
	}
	c.pending = make(map[dropKey]Drop)
	return drops
}

func (c *DropCounter) restore(drops []Drop) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, drop := range drops {
		key := dropKey{projectID: drop.ProjectID, filterKey: drop.FilterKey}
		if newer, ok := c.pending[key]; ok {
			drop.Count += newer.Count
			drop.LastDroppedAt = newer.LastDroppedAt
		}
		c.pending[key] = drop
	}
}

func (c *DropCounter) Flush(ctx context.Context, store DropStore) error {
	drops := c.drain()
	if len(drops) == 0 {
		return nil
	}
	if err := store.AddDrops(ctx, drops); err != nil {
		c.restore(drops)
		return fmt.Errorf("store inbound filter drops: %w", err)
	}
	return nil
}

func (c *DropCounter) Run(ctx context.Context, store DropStore, interval, finalTimeout time.Duration, reportError func(error)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if err := c.Flush(ctx, store); err != nil {
				reportError(err)
			}
		case <-ctx.Done():
			c.finalFlush(context.WithoutCancel(ctx), store, finalTimeout, reportError)
			return
		}
	}
}

func (c *DropCounter) finalFlush(ctx context.Context, store DropStore, timeout time.Duration, reportError func(error)) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := c.Flush(ctx, store); err != nil {
		reportError(err)
	}
}
