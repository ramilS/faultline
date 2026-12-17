// Package metrics exposes Faultline's operational metrics in the Prometheus
// format. No metric carries a project, issue or key label: every label value
// comes from a closed set, so cardinality is fixed and nothing tenant-specific
// is published.
package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"

	"github.com/ramilS/faultline/internal/ingest"
	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/tracker"
)

const (
	namespace        = "faultline"
	ingestSubsystem  = "ingest"
	trackerSubsystem = "tracker"
	outcomeLabel     = "outcome"
	kindLabel        = "kind"
)

const (
	outcomeAccepted = "accepted"
	outcomeRejected = "rejected"
	itemStored      = "stored"
	itemDropped     = "dropped"
	itemTypeOther   = "other"
)

var rejections = []ingest.Rejection{
	ingest.RejectionAuth, ingest.RejectionOrigin, ingest.RejectionSize, ingest.RejectionParse,
	ingest.RejectionRateLimit, ingest.RejectionSpike, ingest.RejectionSpillFull, ingest.RejectionInternal,
}

var deliveryOutcomes = []notify.DeliveryOutcome{notify.DeliverySent, notify.DeliveryRetried, notify.DeliveryAbandoned, notify.DeliveryMuted}

// knownItemTypes are the Sentry envelope item types reported under their own
// label; any other declared type is counted as "other", since the type string
// comes from the client.
var knownItemTypes = map[string]struct{}{
	"event": {}, "transaction": {}, "attachment": {}, "session": {}, "sessions": {},
	"user_report": {}, "feedback": {}, "client_report": {}, "replay_event": {},
	"replay_recording": {}, "replay_video": {}, "check_in": {}, "profile": {},
	"profile_chunk": {}, "statsd": {}, "metric_meta": {}, "span": {}, "otel_span": {},
	"log": {}, "otel_log": {}, "trace_metric": {}, "raw_security": {}, "nel": {},
}

var latencyBuckets = []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10}

type Registry struct {
	registry          *prometheus.Registry
	envelopesAccepted prometheus.Counter
	envelopesRejected *prometheus.CounterVec
	eventsAccepted    prometheus.Counter
	envelopeItems     *prometheus.CounterVec
	ingestDuration    *prometheus.HistogramVec
	deliveries        *prometheus.CounterVec
	trackerTasks      *prometheus.CounterVec
	trackerDuration   *prometheus.HistogramVec
}

func New() *Registry {
	registry := &Registry{
		registry: prometheus.NewRegistry(),
		envelopesAccepted: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: namespace, Subsystem: ingestSubsystem, Name: "envelopes_accepted_total",
			Help: "Envelopes accepted by the ingest endpoint.",
		}),
		envelopesRejected: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Subsystem: ingestSubsystem, Name: "envelopes_rejected_total",
			Help: "Envelopes the ingest endpoint refused, by reason.",
		}, []string{"reason"}),
		eventsAccepted: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: namespace, Subsystem: ingestSubsystem, Name: "events_accepted_total",
			Help: "Error events in accepted envelopes, before deduplication.",
		}),
		envelopeItems: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Subsystem: ingestSubsystem, Name: "envelope_items_total",
			Help: "Items in accepted envelopes, by item type and whether Faultline stores or drops that type.",
		}, []string{"type", outcomeLabel}),
		ingestDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: namespace, Subsystem: ingestSubsystem, Name: "request_duration_seconds",
			Help:    "Time the ingest endpoint spent on an envelope request, by outcome.",
			Buckets: latencyBuckets,
		}, []string{outcomeLabel}),
		deliveries: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Subsystem: "notification", Name: "deliveries_total",
			Help: "Notification send attempts, by outcome.",
		}, []string{outcomeLabel}),
		trackerTasks: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Subsystem: trackerSubsystem, Name: "create_total",
			Help: "Tasks requested from external issue trackers, by tracker kind and outcome.",
		}, []string{kindLabel, outcomeLabel}),
		trackerDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: namespace, Subsystem: trackerSubsystem, Name: "create_duration_seconds",
			Help:    "Time spent creating a task in an external issue tracker, by tracker kind.",
			Buckets: latencyBuckets,
		}, []string{kindLabel}),
	}
	for _, rejection := range rejections {
		registry.envelopesRejected.WithLabelValues(string(rejection))
	}
	for _, outcome := range deliveryOutcomes {
		registry.deliveries.WithLabelValues(string(outcome))
	}
	for _, kind := range tracker.Kinds {
		for _, outcome := range tracker.Outcomes {
			registry.trackerTasks.WithLabelValues(string(kind), string(outcome))
		}
	}
	registry.registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		registry.envelopesAccepted,
		registry.envelopesRejected,
		registry.eventsAccepted,
		registry.envelopeItems,
		registry.ingestDuration,
		registry.deliveries,
		registry.trackerTasks,
		registry.trackerDuration,
	)
	return registry
}

// EnvelopeServed implements ingest.Observer.
func (r *Registry) EnvelopeServed(outcome ingest.EnvelopeOutcome) {
	if outcome.Rejection != ingest.RejectionNone {
		r.envelopesRejected.WithLabelValues(string(outcome.Rejection)).Inc()
		r.ingestDuration.WithLabelValues(outcomeRejected).Observe(outcome.Elapsed.Seconds())
		return
	}
	r.envelopesAccepted.Inc()
	r.eventsAccepted.Add(float64(outcome.Events))
	for _, item := range outcome.Items {
		r.envelopeItems.WithLabelValues(itemTypeLabel(item.Type), itemOutcomeLabel(item.Type)).Inc()
	}
	r.ingestDuration.WithLabelValues(outcomeAccepted).Observe(outcome.Elapsed.Seconds())
}

// DeliveryObserved is a notify.WorkerOptions.ObserveDelivery.
func (r *Registry) DeliveryObserved(outcome notify.DeliveryOutcome) {
	r.deliveries.WithLabelValues(string(outcome)).Inc()
}

// TaskCreated is a tracker.Options.Observe.
func (r *Registry) TaskCreated(kind tracker.Kind, outcome tracker.Outcome, elapsed time.Duration) {
	r.trackerTasks.WithLabelValues(string(kind), string(outcome)).Inc()
	if outcome != tracker.OutcomeConflict {
		r.trackerDuration.WithLabelValues(string(kind)).Observe(elapsed.Seconds())
	}
}

func (r *Registry) Register(additional ...prometheus.Collector) {
	r.registry.MustRegister(additional...)
}

func itemTypeLabel(itemType string) string {
	if _, ok := knownItemTypes[itemType]; ok {
		return itemType
	}
	return itemTypeOther
}

func itemOutcomeLabel(itemType string) string {
	if ingest.ItemTypeHandled(itemType) {
		return itemStored
	}
	return itemDropped
}
