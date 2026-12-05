package notify

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// MaxAttemptBodyBytes bounds the reply kept per logged attempt.
	MaxAttemptBodyBytes = 2 << 10
	// AttemptsKeptPerChannel bounds a channel's delivery log; each new
	// attempt drops the oldest beyond it.
	AttemptsKeptPerChannel = 100
	// minRedactedLength keeps a short value, which a reply could contain by
	// chance, from being blanked everywhere.
	minRedactedLength = 4
	redacted          = "[redacted]"
)

// AttemptOutcome is what became of one logged send.
type AttemptOutcome string

const (
	AttemptSent      AttemptOutcome = "sent"
	AttemptRetried   AttemptOutcome = "retried"
	AttemptAbandoned AttemptOutcome = "abandoned"
	// AttemptTestFailed is a test message the destination refused; a
	// delivered one is AttemptSent.
	AttemptTestFailed AttemptOutcome = "test_failed"
)

// Attempt is one entry of a channel's delivery log. ResponseBody holds no
// secret of the channel: the destination may echo the request back.
type Attempt struct {
	ID           int64
	ChannelID    int64
	IssueID      int64
	Trigger      Trigger
	Number       int
	At           time.Time
	StatusCode   int
	ResponseBody string
	Error        string
	Outcome      AttemptOutcome
}

// AttemptLog keeps each channel's last AttemptsKeptPerChannel attempts.
type AttemptLog interface {
	RecordAttempt(ctx context.Context, attempt Attempt) error
}

// newAttempt logs one send of n to destination: the reply truncated to
// MaxAttemptBodyBytes with every secret of the destination blanked, and the
// SendError message, which never carries one.
func newAttempt(channelID int64, destination Destination, n Notification, reply Reply, sendErr error, outcome AttemptOutcome, number int, at time.Time) Attempt {
	attempt := Attempt{
		ChannelID:    channelID,
		IssueID:      n.IssueID,
		Trigger:      n.Trigger,
		Number:       number,
		At:           at,
		StatusCode:   reply.Status,
		ResponseBody: redactReply(reply.Body, destination),
		Outcome:      outcome,
	}
	if sendErr != nil {
		attempt.Error = sendErrorMessage(sendErr)
	}
	return attempt
}

func sendErrorMessage(err error) string {
	if failure, ok := errors.AsType[*SendError](err); ok {
		return failure.Message
	}
	return truncate(err.Error(), maxErrorRunes)
}

// redactReply blanks the destination's secrets before truncating, so a
// secret cut in half at the limit is not left partly visible.
func redactReply(body []byte, destination Destination) string {
	text := strings.ToValidUTF8(string(body), "�")
	for _, secret := range destinationSecrets(destination) {
		if len(secret) >= minRedactedLength {
			text = strings.ReplaceAll(text, secret, redacted)
		}
	}
	return truncateBytes(text, MaxAttemptBodyBytes)
}

// destinationSecrets lists what a reply must not show: the secret, the
// target (a chat webhook URL is itself the credential), every header value
// and the proxy's password.
func destinationSecrets(destination Destination) []string {
	secrets := []string{destination.Secret, destination.Target}
	if parsed, err := url.Parse(destination.Target); err == nil && parsed.RawQuery != "" {
		secrets = append(secrets, parsed.RawQuery, parsed.Path)
	}
	for _, header := range destination.Headers {
		secrets = append(secrets, header.Value)
	}
	if parsed, err := url.Parse(destination.Proxy); err == nil && parsed.User != nil {
		if password, ok := parsed.User.Password(); ok {
			secrets = append(secrets, password)
		}
	}
	return secrets
}

func truncateBytes(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}
