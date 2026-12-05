package ingest

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/ramilS/faultline/internal/platform/httpjson"
	"github.com/ramilS/faultline/internal/spike"
	"github.com/ramilS/faultline/internal/spill"
)

type sentryAcceptedResponse struct {
	ID string `json:"id"`
}

// ServeSentry admits Sentry envelopes over POST /api/{project_id}/envelope/.
// Order is credentials → decode → charge → dispatch, so an oversize or
// malformed envelope is rejected before it can consume a key's rate budget.
// A request without a query or header key is decoded first, under the same
// size caps, because its only credential is the envelope header's dsn.
func (h *Handler) ServeSentry(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	outcome := h.admitSentry(w, r)
	outcome.Elapsed = time.Since(started)
	h.observer.EnvelopeServed(outcome)
}

func (h *Handler) admitSentry(w http.ResponseWriter, r *http.Request) EnvelopeOutcome {
	projectID, ok := ProjectIDFromPath(r.PathValue("project_id"))
	if !ok {
		writeSentryError(w, http.StatusUnauthorized, "invalid credentials")
		return EnvelopeOutcome{Rejection: RejectionAuth}
	}
	publicKey := SentryKeyFromRequest(r)
	var info KeyInfo
	if publicKey != "" {
		var rejection Rejection
		if info, rejection, ok = h.admitSentryKey(w, r, publicKey, projectID); !ok {
			return EnvelopeOutcome{Rejection: rejection}
		}
	}

	body := http.MaxBytesReader(w, r.Body, MaxCompressedBytes)
	envelope, captured, err := DecodeSentryEnvelope(body, RequestOptions{Gzip: r.Header.Get("Content-Encoding") == "gzip"})
	if err != nil {
		writeSentryDecodeError(w, err)
		return EnvelopeOutcome{Rejection: decodeRejection(err)}
	}

	if publicKey == "" {
		publicKey, ok = SentryKeyFromDSN(envelope.DSN, projectID)
		if !ok {
			writeSentryError(w, http.StatusUnauthorized, "invalid credentials")
			return EnvelopeOutcome{Rejection: RejectionAuth}
		}
		var rejection Rejection
		if info, rejection, ok = h.admitSentryKey(w, r, publicKey, projectID); !ok {
			return EnvelopeOutcome{Rejection: rejection}
		}
	}

	return h.acceptSentryEnvelope(w, r, info, envelope, captured)
}

// acceptSentryEnvelope maps, charges and dispatches a decoded envelope from an
// authorized key, then answers with its event id. captured is what the durable
// path spills; the feeder decodes it as an envelope.
func (h *Handler) acceptSentryEnvelope(w http.ResponseWriter, r *http.Request, info KeyInfo, envelope SentryEnvelope, captured []byte) EnvelopeOutcome {
	parsed, err := EnvelopeFromSentryItems(envelope, h.now())
	if err != nil {
		writeSentryDecodeError(w, err)
		return EnvelopeOutcome{Rejection: decodeRejection(err)}
	}

	// At least 1, even for zero events: a transaction-only or session envelope
	// still costs the network round trip, decode work, and (in durable mode) a
	// spill write, and charging 0 would let those requests bypass the limiter
	// entirely — rate.Limiter.ReserveN(now, 0) always succeeds with no delay.
	eventUnits := max(1, len(parsed.Events)+len(parsed.Feedback))
	if !h.chargeSentryRateLimit(w, info, eventUnits) {
		return EnvelopeOutcome{Rejection: RejectionRateLimit}
	}
	if h.spikes != nil && !h.spikes.Admit(info.ProjectID, info.Spike, len(parsed.Events)) {
		writeSentrySpikeLimit(w)
		return EnvelopeOutcome{Rejection: RejectionSpike}
	}

	// A zero-item envelope (bare header, no event/transaction/session/... lines)
	// carries nothing to spill or dispatch, so writing a durable WAL record for
	// it — and paying its fsync — would be pure waste.
	if len(envelope.Items) > 0 {
		receivedAt := h.now()
		if h.durable {
			if err := h.spiller.Append(info.ProjectID, receivedAt, captured); err != nil {
				return EnvelopeOutcome{Rejection: h.writeSpillFailure(w, err)}
			}
		} else {
			DispatchEnvelope(r.Context(), parsed, info.ProjectID, receivedAt, h.dedup, h.rules, h.settings, h.symbols, h.drops, h.dispatch, h.dispatchSpans, h.dispatchFeedback, h.reportError)
		}
	}

	httpjson.Write(w, http.StatusOK, sentryAcceptedResponse{ID: responseEventID(envelope, parsed)})
	return EnvelopeOutcome{Items: envelope.Items, Events: len(parsed.Events)}
}

// EnvelopeFromSentryItems maps the item types we understand and silently
// discards the rest. The specification requires servers to skip unknown item
// types, and an SDK that gets an error for a session envelope retries it
// indefinitely. receivedAt stamps events whose payload omits a timestamp; the
// durable feeder passes the spilled record's own timestamp so a replayed
// envelope keeps its original receipt time instead of the replay time.
func EnvelopeFromSentryItems(envelope SentryEnvelope, receivedAt time.Time) (Envelope, error) {
	parsed := Envelope{Events: []Event{}, Spans: []Span{}, Feedback: []Feedback{}}
	fallbackEventID := ""
	if countEventItems(envelope.Items) == 1 {
		fallbackEventID = envelope.EventID
	}
	for _, item := range envelope.Items {
		switch item.Type {
		case ItemTypeEvent:
			if len(parsed.Events) >= MaxEvents {
				return Envelope{}, fmt.Errorf("%w: more than %d events", ErrTooLarge, MaxEvents)
			}
			event, err := mapSentryEventInEnvelope(item.Payload, fallbackEventID, receivedAt)
			if err != nil {
				return Envelope{}, err
			}
			parsed.Events = append(parsed.Events, event)
		case ItemTypeTransaction:
			spans, err := MapSentryTransaction(item.Payload)
			if err != nil {
				return Envelope{}, err
			}
			if len(parsed.Spans)+len(spans) > MaxSpans {
				return Envelope{}, fmt.Errorf("%w: more than %d spans", ErrTooLarge, MaxSpans)
			}
			parsed.Spans = append(parsed.Spans, spans...)
		case ItemTypeFeedback, ItemTypeUserReport:
			if len(parsed.Feedback) >= MaxEvents {
				return Envelope{}, fmt.Errorf("%w: more than %d feedback items", ErrTooLarge, MaxEvents)
			}
			feedback, ok, err := mapSentryFeedbackItem(item, envelope.EventID)
			if err != nil {
				return Envelope{}, err
			}
			if ok {
				parsed.Feedback = append(parsed.Feedback, feedback)
			}
		}
	}
	return parsed, nil
}

func mapSentryFeedbackItem(item SentryItem, envelopeEventID string) (Feedback, bool, error) {
	if item.Type == ItemTypeUserReport {
		return mapSentryUserReport(item.Payload, envelopeEventID)
	}
	return mapSentryFeedback(item.Payload, envelopeEventID)
}

// countEventItems counts the event items. The envelope header's id may stand in
// for a missing payload id only when it is unambiguous: with several events it
// would give them all one id and dedup would silently drop all but the first.
func countEventItems(items []SentryItem) int {
	count := 0
	for _, item := range items {
		if item.Type == ItemTypeEvent {
			count++
		}
	}
	return count
}

// responseEventID prefers the envelope header's id, which is what an SDK
// correlates against, and falls back to the first mapped event. The header id
// is echoed verbatim into the response body, and unlike an item's event_id
// (parsed with uuid.Parse) it is never format-checked at decode time — so it
// is only safe to echo once confirmed to be the bounded 32-hex-char form Sentry
// actually sends, not whatever a crafted header line happened to contain.
func responseEventID(envelope SentryEnvelope, parsed Envelope) string {
	if isHexEventID(envelope.EventID) {
		return envelope.EventID
	}
	if len(parsed.Events) > 0 {
		return hexEventID(parsed.Events[0])
	}
	return ""
}

// isHexEventID reports whether id is Sentry's wire form for an event id: 32
// lowercase hex characters, no dashes.
func isHexEventID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for i := range len(id) {
		c := id[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func hexEventID(event Event) string {
	return hex.EncodeToString(event.EventID[:])
}

// admitSentryKey authorizes the key and then the request's browser origin
// against its project's allowed domains.
func (h *Handler) admitSentryKey(w http.ResponseWriter, r *http.Request, publicKey string, projectID int64) (KeyInfo, Rejection, bool) {
	info, rejection, ok := h.authorizeSentryKey(w, r, publicKey, projectID)
	if !ok {
		return KeyInfo{}, rejection, false
	}
	if !info.AllowedDomains.AllowsRequest(r.Header.Get("Origin"), r.Header.Get("Referer")) {
		writeSentryError(w, http.StatusForbidden, "origin not allowed")
		return KeyInfo{}, RejectionOrigin, false
	}
	return info, RejectionNone, true
}

// RefusesOrigin reports whether a CORS preflight comes from an origin the
// project of its sentry_key does not allow. A preflight carries no
// X-Sentry-Auth header, and one whose key cannot be resolved is not refused
// here: the request that follows meets the full admission.
func (h *Handler) RefusesOrigin(r *http.Request) bool {
	projectID, ok := ProjectIDFromPath(r.PathValue("project_id"))
	publicKey := SentryKeyFromRequest(r)
	if !ok || publicKey == "" {
		return false
	}
	info, err := h.keys.Lookup(r.Context(), publicKey)
	if err != nil || info.ProjectID != projectID {
		return false
	}
	return !info.AllowedDomains.AllowsRequest(r.Header.Get("Origin"), r.Header.Get("Referer"))
}

func (h *Handler) authorizeSentryKey(w http.ResponseWriter, r *http.Request, publicKey string, projectID int64) (KeyInfo, Rejection, bool) {
	info, err := h.keys.Lookup(r.Context(), publicKey)
	if errors.Is(err, ErrKeyNotFound) || (err == nil && info.ProjectID != projectID) {
		writeSentryError(w, http.StatusUnauthorized, "invalid credentials")
		return KeyInfo{}, RejectionAuth, false
	}
	if err != nil {
		h.reportError(fmt.Errorf("ingest key lookup: %w", err))
		writeSentryError(w, http.StatusInternalServerError, "internal server error")
		return KeyInfo{}, RejectionInternal, false
	}
	return info, RejectionNone, true
}

func (h *Handler) writeSpillFailure(w http.ResponseWriter, err error) Rejection {
	if errors.Is(err, spill.ErrSpillFull) {
		writeSentryRateLimit(w, 30, LimitScopeKey, "spill full")
		return RejectionSpillFull
	}
	h.reportError(fmt.Errorf("spill append: %w", err))
	writeSentryError(w, http.StatusServiceUnavailable, "durability unavailable")
	return RejectionInternal
}

func (h *Handler) chargeSentryRateLimit(w http.ResponseWriter, info KeyInfo, eventCount int) bool {
	retryAfter, scope, ok := h.limiter.Allow(info, eventCount, h.now())
	if ok {
		return true
	}
	seconds := max(int(math.Ceil(retryAfter.Seconds())), 1)
	writeSentryRateLimit(w, seconds, scope, "rate limit exceeded")
	return false
}

// writeSentryRateLimit sends both headers. Retry-After alone is a valid
// fallback, but the structured header lets a compliant SDK back off per data
// category instead of globally; its empty category field means the limit
// applies to every data type.
func writeSentryRateLimit(w http.ResponseWriter, seconds int, scope LimitScope, detail string) {
	value := strconv.Itoa(seconds)
	w.Header().Set("Retry-After", value)
	w.Header().Set("X-Sentry-Rate-Limits", value+"::"+string(scope))
	writeSentryError(w, http.StatusTooManyRequests, detail)
}

// SDKs ignore the reason_code field and keep sending the categories the
// header does not name.
func writeSentrySpikeLimit(w http.ResponseWriter) {
	value := strconv.Itoa(int(spike.RetryAfter.Seconds()))
	w.Header().Set("Retry-After", value)
	w.Header().Set("X-Sentry-Rate-Limits", value+":error;default:project:spike_protection")
	writeSentryError(w, http.StatusTooManyRequests, "spike protection: project event spike")
}

func writeSentryDecodeError(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrTooLarge) {
		writeSentryError(w, http.StatusRequestEntityTooLarge, "envelope too large")
		return
	}
	writeSentryError(w, http.StatusBadRequest, err.Error())
}

// sentryErrorResponse pins the rejection wire shape the Sentry SDKs read. It
// is a struct rather than a map so the encoder cannot fail on it, which is
// what makes the discard inside httpjson.Write sound here.
type sentryErrorResponse struct {
	Detail string `json:"detail"`
}

func writeSentryError(w http.ResponseWriter, status int, detail string) {
	httpjson.Write(w, status, sentryErrorResponse{Detail: detail})
}
