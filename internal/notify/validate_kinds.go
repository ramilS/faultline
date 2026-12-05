package notify

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxHeaders          = 10
	maxHeaderValueBytes = 1024
	maxZulipNameRunes   = 60
	maxEmailLength      = 254
)

var (
	headerName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]{1,64}$")
	// reservedHeaders are set by the HTTP client or by Faultline itself.
	reservedHeaders = []string{"host", "content-length", "transfer-encoding", "connection", "keep-alive", "upgrade", "te", "trailer", "user-agent", "proxy-authorization", "proxy-connection"}
	ntfyTopicName   = regexp.MustCompile(`^[-_A-Za-z0-9]{1,64}$`)
)

func (s *Service) normalizeWebhook(input ChannelInput, stored *Destination) (ChannelInput, error) {
	if _, err := validateURL("url", input.Target, s.allowPrivate); err != nil {
		return ChannelInput{}, err
	}
	targetChanged := stored != nil && stored.Target != input.Target
	resolved, effective, err := resolveHeaders(input.Headers, stored, targetChanged)
	if err != nil {
		return ChannelInput{}, err
	}
	input.Headers = resolved
	if input.BodyTemplate != "" {
		if err := validateBodyTemplate(input.BodyTemplate, sendsJSON(effective)); err != nil {
			return ChannelInput{}, err
		}
	}
	return input, nil
}

func sendsJSON(headers []Header) bool {
	for _, header := range headers {
		if strings.EqualFold(header.Name, "Content-Type") {
			return strings.Contains(strings.ToLower(header.Value), "json")
		}
	}
	return true
}

// resolveHeaders fills each header saved without a value from the stored
// header of the same name, and returns the headers the channel will send.
// A stored value is never carried to a new URL: it may be a credential for
// the old one.
func resolveHeaders(inputs []HeaderInput, stored *Destination, targetChanged bool) ([]HeaderInput, []Header, error) {
	var storedHeaders []Header
	if stored != nil {
		storedHeaders = stored.Headers
	}
	if inputs == nil {
		if targetChanged && len(storedHeaders) > 0 {
			return nil, nil, invalid("enter the header values again when changing the URL")
		}
		return nil, storedHeaders, nil
	}
	if len(inputs) > maxHeaders {
		return nil, nil, invalid(fmt.Sprintf("at most %d headers", maxHeaders))
	}
	resolved := make([]HeaderInput, 0, len(inputs))
	effective := make([]Header, 0, len(inputs))
	for _, header := range inputs {
		name := strings.TrimSpace(header.Name)
		if err := validateHeaderName(name, effective); err != nil {
			return nil, nil, err
		}
		value, err := headerValue(name, header.Value, storedHeaders, targetChanged)
		if err != nil {
			return nil, nil, err
		}
		resolved = append(resolved, HeaderInput{Name: name, Value: &value})
		effective = append(effective, Header{Name: name, Value: value})
	}
	return resolved, effective, nil
}

func validateHeaderName(name string, earlier []Header) error {
	if !headerName.MatchString(name) {
		return invalid(fmt.Sprintf("header name %q is not a valid HTTP header name", name))
	}
	lower := strings.ToLower(name)
	if slices.Contains(reservedHeaders, lower) || strings.HasPrefix(lower, "x-faultline-") {
		return invalid(fmt.Sprintf("header %s is set by Faultline and cannot be overridden", name))
	}
	for _, header := range earlier {
		if strings.EqualFold(header.Name, name) {
			return invalid(fmt.Sprintf("header %s is listed twice", name))
		}
	}
	return nil
}

func headerValue(name string, value *string, stored []Header, targetChanged bool) (string, error) {
	if value != nil {
		trimmed := strings.TrimSpace(*value)
		if len(trimmed) > maxHeaderValueBytes {
			return "", invalid(fmt.Sprintf("header %s must be at most %d bytes", name, maxHeaderValueBytes))
		}
		if strings.ContainsFunc(trimmed, func(r rune) bool { return (r < 0x20 && r != '\t') || r == 0x7f }) {
			return "", invalid(fmt.Sprintf("header %s must not contain control characters", name))
		}
		return trimmed, nil
	}
	if targetChanged {
		return "", invalid(fmt.Sprintf("enter the value of header %s again when changing the URL", name))
	}
	for _, header := range stored {
		if strings.EqualFold(header.Name, name) {
			return header.Value, nil
		}
	}
	return "", invalid(fmt.Sprintf("header %s needs a value", name))
}

// requireSecretForNewTarget refuses to keep a stored token while the URL it
// is sent to changes: whoever edits the channel would otherwise receive a
// token they were never shown.
func requireSecretForNewTarget(input ChannelInput, stored *Destination, what string) error {
	if stored == nil || input.Secret != nil || stored.Secret == "" || stored.Target == input.Target {
		return nil
	}
	return invalid(fmt.Sprintf("enter the %s again when changing the URL", what))
}

func requireSecret(input ChannelInput, stored *Destination, what string) error {
	if input.Secret == nil && stored != nil {
		return requireSecretForNewTarget(input, stored, what)
	}
	if input.Secret == nil || *input.Secret == "" {
		return invalid(what + " is required")
	}
	return nil
}

func (s *Service) validateNtfy(input ChannelInput, stored *Destination) error {
	parsed, err := validateURL("topic URL", input.Target, s.allowPrivate)
	if err != nil {
		return err
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return invalid("topic URL must have no query, as in https://ntfy.sh/my-alerts")
	}
	_, topic, err := ntfyTopic(input.Target)
	if err != nil || !ntfyTopicName.MatchString(topic) {
		return invalid("topic URL must end in the topic name (letters, digits, - and _), as in https://ntfy.sh/my-alerts")
	}
	return requireSecretForNewTarget(input, stored, "access token")
}

func (s *Service) validateGotify(input ChannelInput, stored *Destination) error {
	parsed, err := validateURL("server URL", input.Target, s.allowPrivate)
	if err != nil {
		return err
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return invalid("server URL must have no query, as in https://gotify.example.com")
	}
	return requireSecret(input, stored, "application token")
}

func (s *Service) validateZulip(input ChannelInput, stored *Destination) error {
	parsed, err := validateURL("server URL", input.Target, s.allowPrivate)
	if err != nil {
		return err
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return invalid("server URL must have no query, as in https://example.zulipchat.com")
	}
	settings := input.Settings
	if len(settings.BotEmail) > maxEmailLength || !strings.Contains(settings.BotEmail, "@") || strings.ContainsFunc(settings.BotEmail, unicode.IsSpace) {
		return invalid("bot email must be the bot's email address, as in alerts-bot@example.zulipchat.com")
	}
	if settings.Stream == "" || utf8.RuneCountInString(settings.Stream) > maxZulipNameRunes {
		return invalid(fmt.Sprintf("stream must be 1 to %d characters", maxZulipNameRunes))
	}
	if settings.Topic == "" || utf8.RuneCountInString(settings.Topic) > maxZulipNameRunes {
		return invalid(fmt.Sprintf("topic must be 1 to %d characters", maxZulipNameRunes))
	}
	return requireSecret(input, stored, "API key")
}
