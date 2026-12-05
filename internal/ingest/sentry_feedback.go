package ingest

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	FeedbackSourceFeedback   = "feedback"
	FeedbackSourceUserReport = "user_report"

	// MaxFeedbackMessageRunes is the limit the Sentry feedback spec sets on
	// contexts.feedback.message, counted in code points; user_report's
	// comments share it.
	MaxFeedbackMessageRunes = 4096
	// MaxFeedbackFieldBytes bounds name, contact email and URL; a longer value
	// is dropped and the feedback kept.
	MaxFeedbackFieldBytes = 2048
)

// userReportNamespace derives a user_report's id from the event it reports
// on: the item has no id of its own, Sentry allows one report per event, and a
// stable id lets a retried or replayed envelope deduplicate.
var userReportNamespace = uuid.MustParse("6f0c3c1e-9f4b-4c55-9a0e-6c1f0b7d2a41")

// Feedback is a validated user feedback submission: a `feedback` item (the
// User Feedback API) or a legacy `user_report` item.
type Feedback struct {
	FeedbackID        uuid.UUID
	AssociatedEventID *uuid.UUID
	Source            string
	Name              *string
	ContactEmail      *string
	Message           string
	URL               *string
	Environment       *string
	Release           *string
}

type sentryFeedbackEvent struct {
	EventID     string  `json:"event_id"`
	Environment string  `json:"environment"`
	Release     *string `json:"release"`
	User        *struct {
		Email    string `json:"email"`
		Username string `json:"username"`
		Name     string `json:"name"`
	} `json:"user"`
	Contexts struct {
		Feedback *struct {
			Message           string `json:"message"`
			ContactEmail      string `json:"contact_email"`
			Name              string `json:"name"`
			URL               string `json:"url"`
			AssociatedEventID string `json:"associated_event_id"`
		} `json:"feedback"`
	} `json:"contexts"`
}

type sentryUserReport struct {
	EventID  string `json:"event_id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Comments string `json:"comments"`
}

// mapSentryFeedback reads a `feedback` item. ok is false for a feedback whose
// message is blank, which carries nothing to show and is dropped without
// failing the envelope. Like an event, a payload id falls back to the envelope
// header's. Contact email and name fall back to the user context, as Sentry
// fills them.
func mapSentryFeedback(payload []byte, envelopeEventID string) (Feedback, bool, error) {
	var raw sentryFeedbackEvent
	if err := json.Unmarshal(payload, &raw); err != nil {
		return Feedback{}, false, fmt.Errorf("%w: feedback: %w", ErrInvalidEnvelope, err)
	}
	eventID := raw.EventID
	if eventID == "" {
		eventID = envelopeEventID
	}
	id, err := uuid.Parse(eventID)
	if err != nil {
		return Feedback{}, false, fmt.Errorf("%w: feedback event_id", ErrInvalidEnvelope)
	}
	fields := raw.Contexts.Feedback
	if fields == nil {
		return Feedback{}, false, nil
	}
	message, ok, err := feedbackMessage(fields.Message)
	if !ok || err != nil {
		return Feedback{}, false, err
	}
	email, name := fields.ContactEmail, fields.Name
	if raw.User != nil {
		email = firstNonBlank(email, raw.User.Email)
		name = firstNonBlank(name, raw.User.Name, raw.User.Username)
	}
	environment := raw.Environment
	if environment == "" {
		environment = DefaultEnvironment
	}
	return Feedback{
		FeedbackID:        id,
		AssociatedEventID: optionalEventID(fields.AssociatedEventID),
		Source:            FeedbackSourceFeedback,
		Name:              boundedField(name),
		ContactEmail:      boundedField(email),
		Message:           message,
		URL:               boundedField(fields.URL),
		Environment:       &environment,
		Release:           raw.Release,
	}, true, nil
}

// mapSentryUserReport reads a legacy `user_report` item. The envelope
// header's event_id wins over the payload's, as the spec requires.
func mapSentryUserReport(payload []byte, envelopeEventID string) (Feedback, bool, error) {
	var raw sentryUserReport
	if err := json.Unmarshal(payload, &raw); err != nil {
		return Feedback{}, false, fmt.Errorf("%w: user_report: %w", ErrInvalidEnvelope, err)
	}
	eventID, err := uuid.Parse(envelopeEventID)
	if err != nil {
		eventID, err = uuid.Parse(raw.EventID)
	}
	if err != nil {
		return Feedback{}, false, fmt.Errorf("%w: user_report event_id", ErrInvalidEnvelope)
	}
	message, ok, err := feedbackMessage(raw.Comments)
	if !ok || err != nil {
		return Feedback{}, false, err
	}
	return Feedback{
		FeedbackID:        uuid.NewSHA1(userReportNamespace, eventID[:]),
		AssociatedEventID: &eventID,
		Source:            FeedbackSourceUserReport,
		Name:              boundedField(raw.Name),
		ContactEmail:      boundedField(raw.Email),
		Message:           message,
	}, true, nil
}

func feedbackMessage(message string) (string, bool, error) {
	if strings.TrimSpace(message) == "" {
		return "", false, nil
	}
	if utf8.RuneCountInString(message) > MaxFeedbackMessageRunes {
		return "", false, fmt.Errorf("%w: feedback message exceeds %d characters", ErrInvalidEnvelope, MaxFeedbackMessageRunes)
	}
	return message, true, nil
}

func optionalEventID(raw string) *uuid.UUID {
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil
	}
	return &id
}

func boundedField(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > MaxFeedbackFieldBytes {
		return nil
	}
	return &value
}

func firstNonBlank(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
