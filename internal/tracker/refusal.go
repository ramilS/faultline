package tracker

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/ramilS/faultline/internal/outbound"
	"github.com/ramilS/faultline/internal/platform/netguard"
)

func (d Destination) secrets() []string {
	secrets := []string{d.Secret}
	if d.Kind == KindJira && d.Secret != "" {
		secrets = append(secrets, jiraCredentials(d))
	}
	for _, header := range d.Headers {
		secrets = append(secrets, header.Value)
	}
	if d.Kind != KindHTTP {
		return secrets
	}
	secrets = append(secrets, d.Target)
	if parsed, err := url.Parse(d.Target); err == nil {
		secrets = append(secrets, outbound.URLTokens(parsed)...)
	}
	return secrets
}

func blank(text string, destination Destination) string {
	return outbound.BlankSecrets(text, destination.secrets())
}

func excerpt(reply []byte, destination Destination) string {
	return outbound.Excerpt(reply, destination.secrets(), maxReplyExcerptBytes)
}

func shownReason(text string, destination Destination) string {
	return outbound.Truncate(outbound.OneLine(blank(text, destination)), maxReasonRunes)
}

// refusalReason reads the message out of the error bodies of the known
// trackers: a string, a list, or an object of messages by field.
func refusalReason(reply []byte, destination Destination) string {
	var parsed map[string]any
	if json.Unmarshal(reply, &parsed) != nil {
		return ""
	}
	var reasons []string
	for _, key := range []string{"message", "error", "error_description", "errorMessages", "errors"} {
		reasons = append(reasons, messagesIn(parsed[key])...)
	}
	return shownReason(strings.Join(reasons, "; "), destination)
}

func messagesIn(value any) []string {
	switch typed := value.(type) {
	case string:
		return []string{typed}
	case []any:
		var messages []string
		for _, item := range typed {
			messages = append(messages, messagesIn(item)...)
		}
		return messages
	case map[string]any:
		if message, ok := typed["message"].(string); ok {
			return []string{message}
		}
		var messages []string
		for field, item := range typed {
			for _, message := range messagesIn(item) {
				messages = append(messages, field+": "+message)
			}
		}
		slices.Sort(messages)
		return messages
	default:
		return nil
	}
}

// unwrapURLError strips the wrapper whose message repeats the request URL.
func unwrapURLError(err error) error {
	if wrapped, ok := errors.AsType[*url.Error](err); ok {
		return wrapped.Err
	}
	return err
}

func neverSent(err error) bool {
	if _, refused := errors.AsType[*netguard.RefusedDestinationError](err); refused {
		return true
	}
	if _, unresolved := errors.AsType[*net.DNSError](err); unresolved {
		return true
	}
	failure, ok := errors.AsType[*net.OpError](err)
	return ok && failure.Op == "dial"
}

func certainlyNotCreated(err error) error {
	failure, ok := errors.AsType[*CreateError](err)
	if !ok {
		return err
	}
	known := *failure
	known.MayExist = false
	return &known
}
