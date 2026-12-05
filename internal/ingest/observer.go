package ingest

import (
	"errors"
	"time"
)

// Rejection names why ServeSentry refused an envelope. The set is closed so a
// metrics label built from it stays bounded.
type Rejection string

const (
	RejectionNone      Rejection = ""
	RejectionAuth      Rejection = "auth"
	RejectionOrigin    Rejection = "origin"
	RejectionSize      Rejection = "size"
	RejectionParse     Rejection = "parse"
	RejectionRateLimit Rejection = "rate_limit"
	RejectionSpike     Rejection = "spike_protection"
	RejectionSpillFull Rejection = "spill_full"
	RejectionInternal  Rejection = "internal"
)

// Item types EnvelopeFromSentryItems maps; every other type is dropped.
const (
	ItemTypeEvent       = "event"
	ItemTypeTransaction = "transaction"
	ItemTypeFeedback    = "feedback"
	ItemTypeUserReport  = "user_report"
)

func ItemTypeHandled(itemType string) bool {
	switch itemType {
	case ItemTypeEvent, ItemTypeTransaction, ItemTypeFeedback, ItemTypeUserReport:
		return true
	}
	return false
}

// EnvelopeOutcome is what ServeSentry did with one request. Items and Events
// are set only for an accepted envelope.
type EnvelopeOutcome struct {
	Rejection Rejection
	Items     []SentryItem
	Events    int
	Elapsed   time.Duration
}

type Observer interface {
	EnvelopeServed(EnvelopeOutcome)
}

type noopObserver struct{}

func (noopObserver) EnvelopeServed(EnvelopeOutcome) {}

func decodeRejection(err error) Rejection {
	if errors.Is(err, ErrTooLarge) {
		return RejectionSize
	}
	return RejectionParse
}
