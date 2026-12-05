// Package notify sends a project's new, regressed and escalated issues to the
// destinations (Telegram chats, webhooks, chat and push services) its owner
// configured.
package notify

import (
	"errors"
	"time"
)

var (
	ErrChannelNotFound = errors.New("notification channel not found")
	// ErrInvalidChannel wraps every validation failure; its message is safe
	// to return to the caller as-is.
	ErrInvalidChannel = errors.New("invalid notification channel")
	// ErrTooManyChannels reports a project already at MaxChannelsPerProject.
	ErrTooManyChannels = errors.New("too many notification channels")
	ErrUnknownProject  = errors.New("unknown project")
)

// MaxChannelsPerProject bounds how many channels a project may hold, so one
// issue cannot fan out into an unbounded number of deliveries.
const MaxChannelsPerProject = 20

// InstanceScope is the projectID that addresses the instance-wide channels,
// which belong to no project and are managed by the owner.
const InstanceScope int64 = 0

const MaxChannelProjects = 200

type Kind string

const (
	KindTelegram   Kind = "telegram"
	KindWebhook    Kind = "webhook"
	KindSlack      Kind = "slack"
	KindDiscord    Kind = "discord"
	KindTeams      Kind = "teams"
	KindGoogleChat Kind = "googlechat"
	KindNtfy       Kind = "ntfy"
	KindGotify     Kind = "gotify"
	KindZulip      Kind = "zulip"
)

var Kinds = []Kind{KindTelegram, KindWebhook, KindSlack, KindDiscord, KindTeams, KindGoogleChat, KindNtfy, KindGotify, KindZulip}

// Header is a custom webhook request header. Its value is stored like a
// secret and never leaves storage through Channel.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// HeaderInput is a header as saved from the dashboard. A nil Value on update
// keeps the value stored under the same name.
type HeaderInput struct {
	Name  string
	Value *string
}

// Settings holds a kind's fields beyond target and secret; only Zulip has
// any.
type Settings struct {
	BotEmail string `json:"bot_email,omitempty"`
	Stream   string `json:"stream,omitempty"`
	Topic    string `json:"topic,omitempty"`
}

// Trigger is the issue transition a notification reports.
type Trigger string

const (
	TriggerNew        Trigger = "new"
	TriggerRegression Trigger = "regression"
	TriggerEscalation Trigger = "escalation"
	// TriggerThreshold reports an issue that received a channel's
	// Threshold.Count events within its window.
	TriggerThreshold Trigger = "threshold"
	// TriggerTest marks the message the dashboard's "send test" button sends.
	// It is never queued.
	TriggerTest Trigger = "test"
	// TriggerAssigned is a personal Telegram message to the user an issue was
	// assigned to. No channel receives it.
	TriggerAssigned Trigger = "assigned"
	// TriggerResolved, TriggerIgnored and TriggerUnresolved report a status
	// someone set on the issue, from the dashboard, MCP or a Telegram button.
	TriggerResolved   Trigger = "resolved"
	TriggerIgnored    Trigger = "ignored"
	TriggerUnresolved Trigger = "unresolved"
	// TriggerRelease reports the first event of a release new to the
	// project; the issue is the one that event landed on.
	TriggerRelease Trigger = "release"
	TriggerSpike   Trigger = "spike"
)

const (
	MaxThresholdCount         = 100000
	MaxThresholdWindowMinutes = 1440
)

// Threshold is a frequency alert: Count events of one issue within
// WindowMinutes. After it fires, the same issue does not fire it again on the
// same channel for WindowMinutes.
type Threshold struct {
	Count         int
	WindowMinutes int
}

// Channel is a configured destination as the dashboard sees it. The secret
// itself never leaves storage through this type; HasSecret only says whether
// one is set, Proxy is the Telegram proxy URL with its password masked, and
// HeaderNames names the webhook's custom headers without their values.
type Channel struct {
	ID               int64
	ProjectID        int64
	Name             string
	Kind             Kind
	Target           string
	HasSecret        bool
	Proxy            string
	BodyTemplate     string
	HeaderNames      []string
	Settings         Settings
	Enabled          bool
	NotifyNew        bool
	NotifyRegression bool
	NotifyResolved   bool
	NotifyIgnored    bool
	NotifyUnresolved bool
	NotifyRelease    bool
	NotifySpike      bool
	Threshold        *Threshold
	Environments     []string
	MinLevel         string
	TelegramButtons  bool
	MuteRules        []MuteRule
	TagFilters       []TagFilter
	AllProjects      bool
	Projects         []string
	LastSuccessAt    *time.Time
	LastError        string
	LastErrorAt      *time.Time
	CreatedAt        time.Time
}

// ChannelInput is a create or full update of a channel. A nil Secret, Proxy
// or Headers on update keeps the stored one, so the dashboard can save other
// fields without ever having read the secret back; an empty Proxy removes the
// proxy. Once the Service has validated it, every header Value is set.
type ChannelInput struct {
	Name             string
	Kind             Kind
	Target           string
	Secret           *string
	Proxy            *string
	BodyTemplate     string
	Headers          []HeaderInput
	Settings         Settings
	Enabled          bool
	NotifyNew        bool
	NotifyRegression bool
	NotifyResolved   bool
	NotifyIgnored    bool
	NotifyUnresolved bool
	NotifyRelease    bool
	NotifySpike      bool
	Threshold        *Threshold
	Environments     []string
	MinLevel         string
	TelegramButtons  bool
	MuteRules        []MuteRule
	TagFilters       []TagFilter
	AllProjects      bool
	Projects         []string
}

func (input ChannelInput) wantsAnything() bool {
	return input.NotifyNew || input.NotifyRegression || input.Threshold != nil ||
		input.NotifyResolved || input.NotifyIgnored || input.NotifyUnresolved || input.NotifyRelease || input.NotifySpike
}

// Destination is everything a Sender needs to reach a channel, including the
// secret. It exists only between storage and the sender.
type Destination struct {
	Kind         Kind
	Target       string
	Secret       string
	Proxy        string
	BodyTemplate string
	Headers      []Header
	Settings     Settings
	// TelegramButtons puts Resolve and Ignore buttons under a Telegram
	// message about an issue.
	TelegramButtons bool
}

// Notification is the rendered-independent content of one message.
// IssueURL is empty when the instance has no public URL configured.
type Notification struct {
	Trigger        Trigger
	ProjectSlug    string
	ProjectName    string
	ProjectEmoji   string
	IssueID        int64
	Title          string
	Culprit        string
	DisplayTitle   string
	DisplayCulprit string
	Level          string
	Environment    string
	// EventID is the event that caused the notification, or "" for one
	// queued before deliveries recorded it.
	EventID  string
	IssueURL string
	// AssignedBy names who assigned the issue, for TriggerAssigned; empty
	// when unknown.
	AssignedBy string
	// Threshold is the rule a TriggerThreshold notification crossed; nil for
	// every other trigger.
	Threshold *Threshold
	// Release is the new release a TriggerRelease notification announces;
	// empty for every other trigger.
	Release string
	Spike   *Spike
}

type Spike struct {
	LimitPerHour int64
	// BaselinePerHour is the project's usual rate, or nil while it has too
	// little history for one.
	BaselinePerHour *int64
}

// levelRanks orders the levels ingest accepts (see ingest.validLevel).
const (
	levelInfo    = "info"
	levelWarning = "warning"
	levelError   = "error"
	levelFatal   = "fatal"
)

var levelRanks = map[string]int{"debug": 0, levelInfo: 1, levelWarning: 2, levelError: 3, levelFatal: 4}

func validLevel(level string) bool {
	_, ok := levelRanks[level]
	return ok
}

// levelAtLeast reports whether level meets minimum. An unknown issue level
// is ranked as error: ingest rejects unknown levels, so one reaching here is
// a bug, and dropping its notification silently would hide it.
func levelAtLeast(level, minimum string) bool {
	rank, ok := levelRanks[level]
	if !ok {
		rank = levelRanks[levelError]
	}
	return rank >= levelRanks[minimum]
}
