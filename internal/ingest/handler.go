package ingest

import (
	"time"

	"github.com/ramilS/faultline/internal/pipeline"
	"github.com/ramilS/faultline/internal/spike"
	"github.com/ramilS/faultline/internal/storage"
)

// Dispatcher hands an accepted event to the persistence pipeline. The hint is
// the shard-affinity key; projectID scopes the event.
type Dispatcher func(fingerprintHint string, projectID int64, item pipeline.Item)

// SpanDispatcher hands an accepted envelope's spans to the persistence
// pipeline. projectID scopes the spans; the slice is non-empty.
type SpanDispatcher func(projectID int64, spans []storage.SpanRow)

// FeedbackDispatcher hands an accepted envelope's user feedback to the
// persistence pipeline. The hint is the shard-affinity key; the slice is
// non-empty.
type FeedbackDispatcher func(shardHint string, projectID int64, feedback []storage.FeedbackRow)

// Handler admits Sentry ingestion envelopes over POST
// /api/{project_id}/envelope/ (ServeSentry, in sentry_handler.go) and single
// events over the legacy POST /api/{project_id}/store/ (ServeStore). It
// authenticates with the project id path segment plus a Sentry public key —
// from X-Sentry-Auth or the sentry_key query parameter — and no session; the
// project's allowed domains then gate a browser's Origin. Order is lookup → decode → charge → deduplicate, so an
// oversize or invalid envelope is rejected before it can consume a key's rate
// budget. Accepted, non-duplicate events are fingerprinted and dispatched to
// the pipeline before the response.
type Handler struct {
	keys             *KeyLookup
	limiter          *Limiter
	spikes           *spike.Guard
	dedup            *Deduplicator
	now              Clock
	reportError      func(error)
	dispatch         Dispatcher
	dispatchSpans    SpanDispatcher
	dispatchFeedback FeedbackDispatcher
	spiller          Spiller
	durable          bool
	rules            RuleLookup
	settings         SettingsLookup
	symbols          NativeSymbolLookup
	observer         Observer
	drops            DropRecorder
}

// Spiller durably appends an accepted envelope before the response. spill.Store
// implements it via a thin adapter in command wiring.
type Spiller interface {
	Append(projectID int64, receivedAt time.Time, envelope []byte) error
}

// HandlerOptions configures Handler construction. Durable opts the handler
// into the spill-before-ack path (Spiller.Append before the response); the
// flag-off default (Durable: false) preserves Phase-1 behavior byte-for-byte.
type HandlerOptions struct {
	Store         KeyStore
	Now           Clock
	ReportError   func(error)
	Dispatch      Dispatcher
	DispatchSpans SpanDispatcher
	// DispatchFeedback is optional; without it feedback items are accepted
	// and discarded.
	DispatchFeedback FeedbackDispatcher
	Dedup            *Deduplicator
	Spiller          Spiller
	Durable          bool
	Rules            RuleLookup
	// Settings resolves an event's project settings: the ip-identity opt-in
	// and data scrubbing (see SettingsLookup, DispatchEnvelope).
	// Only read on the non-durable dispatch path — see the comment at this
	// field's call site in command wiring for why the durable branch omits
	// it, mirroring Rules.
	Settings SettingsLookup
	// Symbols names native grouping frames; like Rules, only read on the
	// non-durable dispatch path.
	Symbols NativeSymbolLookup
	Spikes  *spike.Guard
	// Observer receives every request's outcome; nil observes nothing.
	Observer Observer
	// Drops counts events inbound filters drop; like Rules, only read on the
	// non-durable dispatch path.
	Drops DropRecorder
}

func NewHandler(store KeyStore, now Clock, reportError func(error), dispatch Dispatcher, dispatchSpans SpanDispatcher) *Handler {
	return NewHandlerWithOptions(HandlerOptions{
		Store:         store,
		Now:           now,
		ReportError:   reportError,
		Dispatch:      dispatch,
		DispatchSpans: dispatchSpans,
	})
}

func NewHandlerWithOptions(opts HandlerOptions) *Handler {
	reportError := opts.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	dispatch := opts.Dispatch
	if dispatch == nil {
		dispatch = func(string, int64, pipeline.Item) {}
	}
	dispatchSpans := opts.DispatchSpans
	if dispatchSpans == nil {
		dispatchSpans = func(int64, []storage.SpanRow) {}
	}
	dedup := opts.Dedup
	if dedup == nil {
		dedup = NewDeduplicator()
	}
	var observer Observer = noopObserver{}
	if opts.Observer != nil {
		observer = opts.Observer
	}
	return &Handler{
		keys:             NewKeyLookup(opts.Store, opts.Now),
		limiter:          NewLimiter(),
		spikes:           opts.Spikes,
		dedup:            dedup,
		now:              opts.Now,
		reportError:      reportError,
		dispatch:         dispatch,
		dispatchSpans:    dispatchSpans,
		dispatchFeedback: opts.DispatchFeedback,
		spiller:          opts.Spiller,
		durable:          opts.Durable,
		rules:            opts.Rules,
		settings:         opts.Settings,
		symbols:          opts.Symbols,
		observer:         observer,
		drops:            opts.Drops,
	}
}
