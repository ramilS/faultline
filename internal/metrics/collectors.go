package metrics

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ramilS/faultline/internal/spill"
)

const backlogQueryTimeout = 2 * time.Second

func describe(subsystem, name, help string) *prometheus.Desc {
	return prometheus.NewDesc(prometheus.BuildFQName(namespace, subsystem, name), help, nil, nil)
}

type poolCollector struct {
	stat              func() *pgxpool.Stat
	acquired          *prometheus.Desc
	idle              *prometheus.Desc
	constructing      *prometheus.Desc
	total             *prometheus.Desc
	max               *prometheus.Desc
	acquires          *prometheus.Desc
	emptyAcquires     *prometheus.Desc
	canceledAcquires  *prometheus.Desc
	acquireDuration   *prometheus.Desc
	emptyAcquireWait  *prometheus.Desc
	lifetimeDestroyed *prometheus.Desc
	idleTimeDestroyed *prometheus.Desc
}

func PoolCollector(stat func() *pgxpool.Stat) prometheus.Collector {
	return &poolCollector{
		stat:              stat,
		acquired:          describe("db_pool", "acquired_connections", "Connections currently in use."),
		idle:              describe("db_pool", "idle_connections", "Idle connections in the pool."),
		constructing:      describe("db_pool", "constructing_connections", "Connections being opened."),
		total:             describe("db_pool", "connections", "Connections in the pool, in any state."),
		max:               describe("db_pool", "max_connections", "The pool's connection limit."),
		acquires:          describe("db_pool", "acquires_total", "Successful connection acquires."),
		emptyAcquires:     describe("db_pool", "empty_acquires_total", "Acquires that had to wait for a connection."),
		canceledAcquires:  describe("db_pool", "canceled_acquires_total", "Acquires cancelled by their context while waiting."),
		acquireDuration:   describe("db_pool", "acquire_duration_seconds_total", "Total time spent acquiring connections."),
		emptyAcquireWait:  describe("db_pool", "empty_acquire_wait_seconds_total", "Total time acquires spent waiting for a connection."),
		lifetimeDestroyed: describe("db_pool", "max_lifetime_destroyed_total", "Connections closed for exceeding DATABASE_MAX_CONN_LIFETIME."),
		idleTimeDestroyed: describe("db_pool", "max_idle_destroyed_total", "Connections closed for exceeding DATABASE_MAX_CONN_IDLE_TIME."),
	}
}

func (c *poolCollector) Describe(descs chan<- *prometheus.Desc) {
	for _, desc := range []*prometheus.Desc{
		c.acquired, c.idle, c.constructing, c.total, c.max, c.acquires, c.emptyAcquires,
		c.canceledAcquires, c.acquireDuration, c.emptyAcquireWait, c.lifetimeDestroyed, c.idleTimeDestroyed,
	} {
		descs <- desc
	}
}

func (c *poolCollector) Collect(metrics chan<- prometheus.Metric) {
	stat := c.stat()
	gauge := func(desc *prometheus.Desc, value float64) {
		metrics <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, value)
	}
	counter := func(desc *prometheus.Desc, value float64) {
		metrics <- prometheus.MustNewConstMetric(desc, prometheus.CounterValue, value)
	}
	gauge(c.acquired, float64(stat.AcquiredConns()))
	gauge(c.idle, float64(stat.IdleConns()))
	gauge(c.constructing, float64(stat.ConstructingConns()))
	gauge(c.total, float64(stat.TotalConns()))
	gauge(c.max, float64(stat.MaxConns()))
	counter(c.acquires, float64(stat.AcquireCount()))
	counter(c.emptyAcquires, float64(stat.EmptyAcquireCount()))
	counter(c.canceledAcquires, float64(stat.CanceledAcquireCount()))
	counter(c.acquireDuration, stat.AcquireDuration().Seconds())
	counter(c.emptyAcquireWait, stat.EmptyAcquireWaitTime().Seconds())
	counter(c.lifetimeDestroyed, float64(stat.MaxLifetimeDestroyCount()))
	counter(c.idleTimeDestroyed, float64(stat.MaxIdleDestroyCount()))
}

type spillCollector struct {
	stats    func() spill.Stats
	segments *prometheus.Desc
	bytes    *prometheus.Desc
	maxBytes *prometheus.Desc
}

func SpillCollector(stats func() spill.Stats) prometheus.Collector {
	return &spillCollector{
		stats:    stats,
		segments: describe("spill", "sealed_segments", "Sealed spill segments not yet replayed into the database."),
		bytes:    describe("spill", "bytes", "Bytes held by the spill log, the active segment included."),
		maxBytes: describe("spill", "max_bytes", "FAULTLINE_SPILL_MAX_BYTES; ingest answers 429 once bytes would exceed it."),
	}
}

func (c *spillCollector) Describe(descs chan<- *prometheus.Desc) {
	descs <- c.segments
	descs <- c.bytes
	descs <- c.maxBytes
}

func (c *spillCollector) Collect(metrics chan<- prometheus.Metric) {
	stats := c.stats()
	metrics <- prometheus.MustNewConstMetric(c.segments, prometheus.GaugeValue, float64(stats.SealedSegments))
	metrics <- prometheus.MustNewConstMetric(c.bytes, prometheus.GaugeValue, float64(stats.Bytes))
	metrics <- prometheus.MustNewConstMetric(c.maxBytes, prometheus.GaugeValue, float64(stats.MaxBytes))
}

type backlogCollector struct {
	pending func(context.Context) (int64, error)
	desc    *prometheus.Desc
}

// NotificationBacklogCollector reports the notification outbox size, read
// from the database on every scrape.
func NotificationBacklogCollector(pending func(context.Context) (int64, error)) prometheus.Collector {
	return &backlogCollector{
		pending: pending,
		desc:    describe("notification", "deliveries_pending", "Notification deliveries waiting in the outbox, leased and retrying ones included."),
	}
}

func (c *backlogCollector) Describe(descs chan<- *prometheus.Desc) {
	descs <- c.desc
}

func (c *backlogCollector) Collect(metrics chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), backlogQueryTimeout)
	defer cancel()
	pending, err := c.pending(ctx)
	if err != nil {
		metrics <- prometheus.NewInvalidMetric(c.desc, err)
		return
	}
	metrics <- prometheus.MustNewConstMetric(c.desc, prometheus.GaugeValue, float64(pending))
}
