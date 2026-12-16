package notify

import (
	"context"
	"errors"
	"net/url"
	"slices"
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
	// ProjectSlug is the project of IssueID, read with the log and never stored.
	ProjectSlug string
}

// AttemptLog keeps each channel's last AttemptsKeptPerChannel attempts.
type AttemptLog interface {
	RecordAttempt(ctx context.Context, attempt Attempt) error
}

type AttemptLogError struct{ err error }

func (e *AttemptLogError) Error() string { return "log test notification: " + e.err.Error() }

func (e *AttemptLogError) Unwrap() error { return e.err }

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
	return truncateBytes(blankSecrets(strings.ToValidUTF8(string(body), "�"), destination), MaxAttemptBodyBytes)
}

func blankSecrets(text string, destination Destination) string {
	for _, secret := range destinationSecrets(destination) {
		if len(secret) >= minRedactedLength {
			text = strings.ReplaceAll(text, secret, redacted)
		}
	}
	return text
}

// destinationSecrets lists what a reply must not show: the secret, the
// target (a chat webhook URL is itself the credential), every header value
// and the proxy's password. A service can also quote one part of its URL, so
// for every kind but a webhook the parts that look like a token count too.
// Longer ones come first, so that blanking one never leaves the rest of another.
func destinationSecrets(destination Destination) []string {
	secrets := []string{destination.Secret, destination.Target}
	if parsed, err := url.Parse(destination.Target); err == nil && (parsed.RawQuery != "" || destination.Kind != KindWebhook) {
		secrets = append(secrets, parsed.RawQuery, parsed.Path)
		if destination.Kind != KindWebhook {
			secrets = append(secrets, parsed.EscapedPath())
			secrets = append(secrets, urlTokens(parsed)...)
		}
	}
	for _, header := range destination.Headers {
		secrets = append(secrets, header.Value)
	}
	if parsed, err := url.Parse(destination.Proxy); err == nil && parsed.User != nil {
		if password, ok := parsed.User.Password(); ok {
			secrets = append(secrets, password)
		}
	}
	slices.SortStableFunc(secrets, func(one, other string) int { return len(other) - len(one) })
	return secrets
}

func urlTokens(target *url.URL) []string {
	parts := strings.Split(target.EscapedPath(), "/")
	for _, segment := range slices.Clone(parts) {
		if plain, err := url.PathUnescape(segment); err == nil {
			parts = append(parts, plain)
		}
	}
	for pair := range strings.SplitSeq(target.RawQuery, "&") {
		_, value, _ := strings.Cut(pair, "=")
		parts = append(parts, value)
	}
	for _, values := range target.Query() {
		parts = append(parts, values...)
	}
	return slices.DeleteFunc(parts, func(part string) bool { return !looksLikeToken(part) })
}

const (
	minTokenLength          = 16
	minTokenLengthWithDigit = 8
)

func looksLikeToken(part string) bool {
	return len(part) >= minTokenLength || len(part) >= minTokenLengthWithDigit && strings.ContainsAny(part, "0123456789")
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
