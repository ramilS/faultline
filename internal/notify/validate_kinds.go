package notify

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ramilS/faultline/internal/outbound"
)

const (
	maxZulipNameRunes = 60
	maxEmailLength    = 254
)

var ntfyTopicName = regexp.MustCompile(`^[-_A-Za-z0-9]{1,64}$`)

func (s *Service) normalizeWebhook(input ChannelInput, stored *Destination) (ChannelInput, error) {
	if _, err := validateURL("url", input.Target, s.network); err != nil {
		return ChannelInput{}, err
	}
	targetChanged := stored != nil && stored.Target != input.Target
	var storedHeaders []Header
	if stored != nil {
		storedHeaders = stored.Headers
	}
	resolved, effective, err := outbound.ResolveHeaders(input.Headers, storedHeaders, targetChanged)
	if err != nil {
		return ChannelInput{}, invalid(err.Error())
	}
	input.Headers = resolved
	if input.BodyTemplate != "" {
		if err := validateBodyTemplate(input.BodyTemplate, outbound.SendsJSON(effective)); err != nil {
			return ChannelInput{}, err
		}
	}
	return input, nil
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
	parsed, err := validateURL("topic URL", input.Target, s.network)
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
	parsed, err := validateURL("server URL", input.Target, s.network)
	if err != nil {
		return err
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return invalid("server URL must have no query, as in https://gotify.example.com")
	}
	return requireSecret(input, stored, "application token")
}

func (s *Service) validateZulip(input ChannelInput, stored *Destination) error {
	parsed, err := validateURL("server URL", input.Target, s.network)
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
