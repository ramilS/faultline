package ingest

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
)

// ServeStore admits a single event over the legacy POST /api/{project_id}/store/
// that SDKs older than envelopes post to. The JSON body becomes a one-item
// envelope, so admission, limits, filters, durability and the response are the
// envelope endpoint's. The key must come from X-Sentry-Auth or sentry_key: a
// store body carries no dsn.
func (h *Handler) ServeStore(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	outcome := h.admitStore(w, r)
	outcome.Elapsed = time.Since(started)
	h.observer.EnvelopeServed(outcome)
}

func (h *Handler) admitStore(w http.ResponseWriter, r *http.Request) EnvelopeOutcome {
	projectID, ok := ProjectIDFromPath(r.PathValue("project_id"))
	publicKey := SentryKeyFromRequest(r)
	if !ok || publicKey == "" {
		writeSentryError(w, http.StatusUnauthorized, "invalid credentials")
		return EnvelopeOutcome{Rejection: RejectionAuth}
	}
	info, rejection, ok := h.admitSentryKey(w, r, publicKey, projectID)
	if !ok {
		return EnvelopeOutcome{Rejection: rejection}
	}

	options, ok := storeRequestOptions(r.Header.Get("Content-Encoding"))
	if !ok {
		writeSentryError(w, http.StatusUnsupportedMediaType, "unsupported content encoding")
		return EnvelopeOutcome{Rejection: RejectionParse}
	}
	body := http.MaxBytesReader(w, r.Body, MaxCompressedBytes)
	envelope, captured, err := DecodeSentryStoreEvent(body, options)
	if err != nil {
		writeSentryDecodeError(w, err)
		return EnvelopeOutcome{Rejection: decodeRejection(err)}
	}
	return h.acceptSentryEnvelope(w, r, info, envelope, captured)
}

func storeRequestOptions(contentEncoding string) (RequestOptions, bool) {
	switch contentEncoding {
	case "", "identity":
		return RequestOptions{}, true
	case "gzip":
		return RequestOptions{Gzip: true}, true
	case "deflate":
		return RequestOptions{Deflate: true}, true
	}
	return RequestOptions{}, false
}

type storeEventHeader struct {
	EventID string `json:"event_id"`
	Type    string `json:"type"`
}

// DecodeSentryStoreEvent reads a store request's JSON event under the envelope
// size caps and wraps it in an envelope: an event item, or a transaction item
// when the event's type says so. An event without an event_id gets a random
// one, as Sentry assigns it. It returns the envelope and its serialized form.
func DecodeSentryStoreEvent(body io.Reader, options RequestOptions) (SentryEnvelope, []byte, error) {
	payload, err := readRequestBody(body, options)
	if err != nil {
		return SentryEnvelope{}, nil, err
	}
	payload = bytes.TrimSpace(payload)
	var header storeEventHeader
	if len(payload) == 0 || payload[0] != '{' {
		return SentryEnvelope{}, nil, fmt.Errorf("%w: store body must be a JSON object", ErrInvalidEnvelope)
	}
	if err := json.Unmarshal(payload, &header); err != nil {
		return SentryEnvelope{}, nil, fmt.Errorf("%w: event: %w", ErrInvalidEnvelope, err)
	}
	eventID := uuid.New()
	if header.EventID != "" {
		if eventID, err = uuid.Parse(header.EventID); err != nil {
			return SentryEnvelope{}, nil, fmt.Errorf("%w: event_id", ErrInvalidEnvelope)
		}
	}
	itemType := ItemTypeEvent
	if header.Type == ItemTypeTransaction {
		itemType = ItemTypeTransaction
	}
	captured := storeEnvelopeBytes(hex.EncodeToString(eventID[:]), itemType, payload)
	envelope, err := parseSentryEnvelope(captured)
	if err != nil {
		return SentryEnvelope{}, nil, err
	}
	return envelope, captured, nil
}

func storeEnvelopeBytes(eventID, itemType string, payload []byte) []byte {
	var buffer bytes.Buffer
	buffer.WriteString(`{"event_id":"` + eventID + `"}` + "\n")
	buffer.WriteString(`{"type":"` + itemType + `","length":` + strconv.Itoa(len(payload)) + "}\n")
	buffer.Write(payload)
	buffer.WriteByte('\n')
	return buffer.Bytes()
}
