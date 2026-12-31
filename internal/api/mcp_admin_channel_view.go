package api

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/ramilS/faultline/internal/markdown"
	"github.com/ramilS/faultline/internal/notify"
)

type mcpChannel struct {
	ID              int64                       `json:"id"`
	Name            string                      `json:"name"`
	Kind            string                      `json:"kind"`
	Target          string                      `json:"target"`
	HasSecret       bool                        `json:"has_secret"`
	Proxy           string                      `json:"proxy,omitempty"`
	HasBodyTemplate bool                        `json:"has_body_template"`
	HeaderNames     []string                    `json:"header_names"`
	Zulip           notificationChannelSettings `json:"zulip"`
	Enabled         bool                        `json:"enabled"`
	Events          []string                    `json:"events"`
	Threshold       *notificationThreshold      `json:"threshold,omitempty"`
	Environments    []string                    `json:"environments"`
	MinLevel        string                      `json:"min_level"`
	TelegramButtons bool                        `json:"telegram_buttons"`
	MuteRules       []notificationMuteRule      `json:"mute_rules"`
	TagFilters      []notificationTagFilter     `json:"tag_filters"`
	AllProjects     bool                        `json:"all_projects"`
	Projects        mcpItems[string]            `json:"projects"`
	LastSuccessAt   *time.Time                  `json:"last_success_at,omitempty"`
	Failing         bool                        `json:"failing"`
	LastError       string                      `json:"last_error,omitempty"`
	LastErrorAt     *time.Time                  `json:"last_error_at,omitempty"`
}

func toMCPChannel(channel notify.Channel, lastError string) mcpChannel {
	return mcpChannel{
		ID:              channel.ID,
		Name:            channel.Name,
		Kind:            string(channel.Kind),
		Target:          maskedTarget(channel.Kind, channel.Target),
		HasSecret:       channel.HasSecret,
		Proxy:           urlHost(channel.Proxy),
		HasBodyTemplate: channel.BodyTemplate != "",
		HeaderNames:     append([]string{}, channel.HeaderNames...),
		Zulip:           notificationChannelSettings(channel.Settings),
		Enabled:         channel.Enabled,
		Events:          channelEvents(channel),
		Threshold:       (*notificationThreshold)(channel.Threshold),
		Environments:    append([]string{}, channel.Environments...),
		MinLevel:        channel.MinLevel,
		TelegramButtons: channel.TelegramButtons,
		MuteRules:       toMuteRules(channel.MuteRules),
		TagFilters:      toTagFilters(channel.TagFilters),
		AllProjects:     channel.AllProjects,
		Projects:        wholeList(channel.Projects),
		LastSuccessAt:   channel.LastSuccessAt,
		Failing:         channelFailing(channel),
		LastError:       lastError,
		LastErrorAt:     channel.LastErrorAt,
	}
}

func (c mcpChannel) withCutProjects() mcpChannel {
	c.Projects = c.Projects.cut()
	return c
}

func channelFailing(channel notify.Channel) bool {
	if channel.LastError == "" || channel.LastErrorAt == nil {
		return false
	}
	return channel.LastSuccessAt == nil || channel.LastErrorAt.After(*channel.LastSuccessAt)
}

const maskedTail = 4

// maskedTarget leaves a Telegram chat id as it is: it is not a secret.
func maskedTarget(kind notify.Kind, target string) string {
	if kind == notify.KindTelegram {
		return target
	}
	return maskedURL(target)
}

// maskedURL shows a URL as scheme, host and its last four characters: the URL
// of a webhook is itself the credential.
func maskedURL(target string) string {
	host := urlHost(target)
	_, rest, _ := strings.Cut(target, "://")
	if slash := strings.IndexAny(rest, "/?#"); slash < 0 || len(rest[slash:]) == 1 {
		return host
	}
	tail := []rune(rest[strings.IndexAny(rest, "/?#"):])
	if len(tail) <= maskedTail {
		return host + "/…"
	}
	return host + "/…" + string(tail[len(tail)-maskedTail:])
}

func urlHost(raw string) string {
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "(hidden)"
	}
	return parsed.Scheme + "://" + parsed.Host
}

func channelEvents(channel notify.Channel) []string {
	events := make([]string, 0, 7)
	for _, event := range []struct {
		name string
		on   bool
	}{
		{"new", channel.NotifyNew},
		{"regression", channel.NotifyRegression},
		{"resolved", channel.NotifyResolved},
		{"ignored", channel.NotifyIgnored},
		{"unresolved", channel.NotifyUnresolved},
		{"release", channel.NotifyRelease},
		{"spike", channel.NotifySpike},
	} {
		if event.on {
			events = append(events, event.name)
		}
	}
	return events
}

func thresholdText(threshold *notify.Threshold) string {
	if threshold == nil {
		return onOff(false)
	}
	return fmt.Sprintf("%d events in %d minutes", threshold.Count, threshold.WindowMinutes)
}

func channelLabel(channel notify.Channel) string {
	return fmt.Sprintf("channel %s (id %d, %s to %s)", markdown.Inline(channel.Name), channel.ID, channel.Kind, markdown.Inline(maskedTarget(channel.Kind, channel.Target)))
}

func (c mcpChannel) text() string {
	parts := []string{fmt.Sprintf("%s (id %d): %s to %s, %s", markdown.Inline(c.Name), c.ID, c.Kind, markdown.Inline(c.Target), onOff(c.Enabled))}
	parts = append(parts, "events "+inlineList(wholeList(c.Events), noValue), "level "+c.MinLevel+" and above")
	if c.Threshold != nil {
		parts = append(parts, "alert at "+thresholdText((*notify.Threshold)(c.Threshold)))
	}
	if len(c.Environments) > 0 {
		parts = append(parts, "environments "+inlineList(wholeList(c.Environments), noValue))
	}
	if len(c.TagFilters) > 0 {
		parts = append(parts, "tag filters "+inlineList(wholeList(tagFilterNames(fromTagFilters(c.TagFilters))), noValue))
	}
	if len(c.MuteRules) > 0 {
		parts = append(parts, "mute rules "+inlineList(wholeList(muteRuleNames(fromMuteRules(c.MuteRules))), noValue))
	}
	if c.AllProjects {
		parts = append(parts, "serves every project")
	} else if c.Projects.Total > 0 {
		parts = append(parts, "serves "+inlineList(c.Projects, noValue))
	}
	return strings.Join(parts, "; ")
}

// deliveryErrorText is what an admin connection may see of a failed delivery.
// A destination's reply can quote the event it refused, and the stored text
// quotes the reply, so it is shown only for a test message or when the
// destination never answered.
func deliveryErrorText(attempt notify.Attempt) string {
	if attempt.Error == "" {
		return ""
	}
	if attempt.Trigger == notify.TriggerTest {
		return attempt.Error
	}
	if attempt.StatusCode == 0 {
		if quotesUnparsedReply(attempt.Error) {
			return "the destination did not answer with valid HTTP"
		}
		return attempt.Error
	}
	return fmt.Sprintf("HTTP %d, %s", attempt.StatusCode, outcomeText(attempt.Outcome))
}

// quotesUnparsedReply recognises what net/http says about a reply it cannot
// parse. Versions before notify.transportReason logged that text as it was.
func quotesUnparsedReply(text string) bool {
	return strings.Contains(text, "malformed ") || strings.Contains(text, "transport connection broken")
}

func outcomeText(outcome notify.AttemptOutcome) string {
	switch outcome {
	case notify.AttemptSent:
		return "delivered"
	case notify.AttemptRetried:
		return "will be retried"
	case notify.AttemptAbandoned:
		return "given up"
	case notify.AttemptTestFailed:
		return "test failed"
	default:
		return string(outcome)
	}
}

const unexplainedDeliveryError = "the last delivery failed; its details are in the dashboard"

// channelLastError finds the delivery a channel's last error came from,
// because the stored text alone does not say whether it quotes a reply.
func (t mcpTools) channelLastError(ctx context.Context, scopeID int64, channel notify.Channel) (string, error) {
	if channel.LastError == "" {
		return "", nil
	}
	attempts, err := t.handler.dependencies.Notifications.Attempts(ctx, scopeID, channel.ID)
	if errors.Is(err, notify.ErrChannelNotFound) {
		return unexplainedDeliveryError, nil
	}
	if err != nil {
		return "", err
	}
	index := slices.IndexFunc(attempts, func(attempt notify.Attempt) bool {
		return attempt.Trigger != notify.TriggerTest && attempt.Error == channel.LastError
	})
	if index < 0 {
		return unexplainedDeliveryError, nil
	}
	return deliveryErrorText(attempts[index]), nil
}

func (t mcpTools) channelViews(ctx context.Context, scopeID int64) ([]mcpChannel, error) {
	channels, err := t.handler.dependencies.Notifications.List(ctx, scopeID)
	if err != nil {
		return nil, err
	}
	views := make([]mcpChannel, 0, len(channels))
	for _, channel := range channels {
		lastError, err := t.channelLastError(ctx, scopeID, channel)
		if err != nil {
			return nil, err
		}
		views = append(views, toMCPChannel(channel, lastError))
	}
	return views, nil
}
