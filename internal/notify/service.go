package notify

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ramilS/faultline/internal/platform/netguard"
)

const (
	maxNameRunes        = 100
	maxTargetLength     = 2048
	maxSecretLength     = 256
	maxEnvironments     = 20
	maxEnvironmentRunes = 64
)

var (
	// telegramChatID accepts a numeric chat id (negative for groups and
	// channels) or a public @username, the two forms sendMessage takes.
	telegramChatID = regexp.MustCompile(`^(-?\d{1,20}|@[A-Za-z][A-Za-z0-9_]{3,31})$`)
	// telegramToken is the "<bot id>:<secret>" shape BotFather issues.
	telegramToken = regexp.MustCompile(`^\d{6,}:[A-Za-z0-9_-]{30,}$`)
)

// ChannelRepository persists channels. Every method is scoped by projectID,
// so a channel id from another project behaves as not found; InstanceScope
// addresses the instance-wide channels.
type ChannelRepository interface {
	List(ctx context.Context, projectID int64) ([]Channel, error)
	// Get returns the channel with the destination it is sent to, secret
	// included.
	Get(ctx context.Context, projectID, channelID int64) (Channel, Destination, error)
	// Create must enforce MaxChannelsPerProject atomically with the insert,
	// returning ErrTooManyChannels. An instance channel's Projects that name
	// no project give ErrUnknownProject.
	Create(ctx context.Context, projectID int64, input ChannelInput) (Channel, error)
	// Update replaces every field but Kind; a nil Secret keeps the stored
	// one.
	Update(ctx context.Context, projectID, channelID int64, input ChannelInput) (Channel, error)
	// Edit stores what edit makes of the channel while holding its row; a nil
	// input leaves it untouched. An error from edit stores nothing and is
	// returned as is.
	Edit(ctx context.Context, projectID, channelID int64, edit func(Channel, Destination) (*ChannelInput, error)) (before, after Channel, err error)
	Delete(ctx context.Context, projectID, channelID int64) error
	AttemptLog
	// Attempts returns the channel's logged attempts, newest first, or
	// ErrChannelNotFound.
	Attempts(ctx context.Context, projectID, channelID int64) ([]Attempt, error)
	// ProjectMuteRules returns the rules that apply to every channel of the
	// project, or project.ErrNotFound.
	ProjectMuteRules(ctx context.Context, projectID int64) ([]MuteRule, error)
	SetProjectMuteRules(ctx context.Context, projectID int64, rules []MuteRule) error
	// EditProjectMuteRules stores what edit makes of the rules, one edit of a
	// project at a time. An error from edit stores nothing and is returned as is.
	EditProjectMuteRules(ctx context.Context, projectID int64, edit func([]MuteRule) ([]MuteRule, error)) (before, after []MuteRule, err error)
}

// ProjectRef names the project a test message is sent for.
type ProjectRef struct {
	IconEmoji string
	Slug      string
	Name      string
}

type ServiceOptions struct {
	// PublicURL is the dashboard's external base URL, linked from the test
	// message; empty means no link.
	PublicURL string
	// Network must match the Sender's, so a webhook URL the sender would
	// refuse is rejected when it is saved rather than on its first delivery.
	Network netguard.Policy
}

// Service validates and stores channels, and sends test messages.
type Service struct {
	repository ChannelRepository
	transport  Transport
	publicURL  string
	network    netguard.Policy
	now        func() time.Time
}

func NewService(repository ChannelRepository, transport Transport, options ServiceOptions) *Service {
	return &Service{repository: repository, transport: transport, publicURL: options.PublicURL, network: options.Network, now: time.Now}
}

func (s *Service) List(ctx context.Context, projectID int64) ([]Channel, error) {
	channels, err := s.repository.List(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list notification channels: %w", err)
	}
	return channels, nil
}

func (s *Service) Create(ctx context.Context, projectID int64, input ChannelInput) (Channel, error) {
	normalized, err := s.normalizeInput(input, nil)
	if err == nil {
		normalized, err = normalizeScope(projectID, normalized)
	}
	if err != nil {
		return Channel{}, err
	}
	created, err := s.repository.Create(ctx, projectID, normalized)
	if err != nil {
		return Channel{}, fmt.Errorf("create notification channel: %w", err)
	}
	return created, nil
}

// Update applies input to an existing channel. The channel's kind cannot
// change: a Telegram token and a webhook signing key are different secrets,
// and switching kind while keeping the stored one would misuse it.
func (s *Service) Update(ctx context.Context, projectID, channelID int64, input ChannelInput) (Channel, error) {
	existing, stored, err := s.repository.Get(ctx, projectID, channelID)
	if err != nil {
		return Channel{}, fmt.Errorf("update notification channel: %w", err)
	}
	if input.Kind != "" && input.Kind != existing.Kind {
		return Channel{}, invalid("kind cannot be changed")
	}
	input.Kind = existing.Kind
	normalized, err := s.normalizeInput(input, &stored)
	if err == nil {
		normalized, err = normalizeScope(projectID, normalized)
	}
	if err != nil {
		return Channel{}, err
	}
	updated, err := s.repository.Update(ctx, projectID, channelID, normalized)
	if err != nil {
		return Channel{}, fmt.Errorf("update notification channel: %w", err)
	}
	return updated, nil
}

func (s *Service) ProjectMuteRules(ctx context.Context, projectID int64) ([]MuteRule, error) {
	rules, err := s.repository.ProjectMuteRules(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list project mute rules: %w", err)
	}
	return rules, nil
}

// SetProjectMuteRules replaces the project's mute rules, which silence every
// channel of the project, and returns them as stored.
func (s *Service) SetProjectMuteRules(ctx context.Context, projectID int64, rules []MuteRule) ([]MuteRule, error) {
	normalized, err := NormalizeMuteRules(rules)
	if err != nil {
		return nil, err
	}
	if err := s.repository.SetProjectMuteRules(ctx, projectID, normalized); err != nil {
		return nil, fmt.Errorf("set project mute rules: %w", err)
	}
	return normalized, nil
}

func (s *Service) Delete(ctx context.Context, projectID, channelID int64) error {
	if err := s.repository.Delete(ctx, projectID, channelID); err != nil {
		return fmt.Errorf("delete notification channel: %w", err)
	}
	return nil
}

// Attempts is the channel's delivery log, newest first. An error logged by an
// older version can hold a secret of the channel, so it is blanked here.
func (s *Service) Attempts(ctx context.Context, projectID, channelID int64) ([]Attempt, error) {
	attempts, err := s.repository.Attempts(ctx, projectID, channelID)
	if err != nil {
		return nil, fmt.Errorf("list notification delivery attempts: %w", err)
	}
	_, destination, err := s.repository.Get(ctx, projectID, channelID)
	if err != nil {
		return nil, fmt.Errorf("list notification delivery attempts: %w", err)
	}
	redactedAttempts := slices.Clone(attempts)
	for index := range redactedAttempts {
		redactedAttempts[index].Error = blankSecrets(redactedAttempts[index].Error, destination)
	}
	return redactedAttempts, nil
}

// SendTest sends a sample message to the channel right away, bypassing the
// queue, so the dashboard can show whether the configuration works, and logs
// it like a delivery. A delivery failure comes back as *SendError.
func (s *Service) SendTest(ctx context.Context, projectID, channelID int64, project ProjectRef) error {
	_, destination, err := s.repository.Get(ctx, projectID, channelID)
	if err != nil {
		return fmt.Errorf("send test notification: %w", err)
	}
	notification := Notification{
		Trigger:      TriggerTest,
		ProjectSlug:  project.Slug,
		ProjectName:  project.Name,
		ProjectEmoji: project.IconEmoji,
		Title:        "This is a test notification from Faultline",
		Level:        levelInfo,
		IssueURL:     s.projectURL(project.Slug),
	}
	reply, sendErr := s.transport.Send(ctx, destination, notification, 0)
	outcome := AttemptSent
	if sendErr != nil {
		outcome = AttemptTestFailed
	}
	attempt := newAttempt(channelID, destination, notification, reply, sendErr, outcome, 1, s.now())
	if err := s.repository.RecordAttempt(ctx, attempt); err != nil {
		return errors.Join(sendErr, &AttemptLogError{err: err})
	}
	return sendErr
}

func (s *Service) projectURL(slug string) string {
	if s.publicURL == "" || slug == "" {
		return ""
	}
	return strings.TrimRight(s.publicURL, "/") + "/" + url.PathEscape(slug) + "/issues"
}

// normalizeInput trims and validates input. stored is nil on create; on
// update it is the channel as saved, whose secret and header values a nil
// input keeps.
func (s *Service) normalizeInput(input ChannelInput, stored *Destination) (ChannelInput, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Target = strings.TrimSpace(input.Target)
	input.BodyTemplate = strings.TrimSpace(input.BodyTemplate)
	input.Settings = Settings{
		BotEmail: strings.TrimSpace(input.Settings.BotEmail),
		Stream:   strings.TrimSpace(input.Settings.Stream),
		Topic:    strings.TrimSpace(input.Settings.Topic),
	}
	if input.Name == "" || utf8.RuneCountInString(input.Name) > maxNameRunes {
		return ChannelInput{}, invalid(fmt.Sprintf("name must be 1 to %d characters", maxNameRunes))
	}
	if !input.wantsAnything() {
		return ChannelInput{}, invalid("choose at least one of new issues, regressions, a frequency threshold, status changes and new releases")
	}
	if err := validateThreshold(input.Threshold); err != nil {
		return ChannelInput{}, err
	}
	if !validLevel(input.MinLevel) {
		return ChannelInput{}, invalid("min_level must be one of debug, info, warning, error, fatal")
	}
	environments, err := normalizeEnvironments(input.Environments)
	if err != nil {
		return ChannelInput{}, err
	}
	input.Environments = environments
	if input.MuteRules, err = NormalizeMuteRules(input.MuteRules); err != nil {
		return ChannelInput{}, err
	}
	if input.TagFilters, err = NormalizeTagFilters(input.TagFilters); err != nil {
		return ChannelInput{}, err
	}
	if input.Secret != nil {
		trimmed := strings.TrimSpace(*input.Secret)
		input.Secret = &trimmed
		if len(trimmed) > maxSecretLength {
			return ChannelInput{}, invalid(fmt.Sprintf("secret must be at most %d characters", maxSecretLength))
		}
	}
	if input.Proxy != nil {
		trimmed := strings.TrimSpace(*input.Proxy)
		input.Proxy = &trimmed
	}
	if err := refuseFieldsOfOtherKinds(input); err != nil {
		return ChannelInput{}, err
	}
	switch input.Kind {
	case KindTelegram:
		err = validateTelegram(input, stored == nil, s.network)
	case KindWebhook:
		input, err = s.normalizeWebhook(input, stored)
	case KindSlack, KindDiscord, KindTeams, KindGoogleChat:
		err = validateChatWebhook(input, s.network)
	case KindNtfy:
		err = s.validateNtfy(input, stored)
	case KindGotify:
		err = s.validateGotify(input, stored)
	case KindZulip:
		err = s.validateZulip(input, stored)
	default:
		err = invalid("kind must be one of " + kindList())
	}
	if err != nil {
		return ChannelInput{}, err
	}
	return input, nil
}

func kindList() string {
	names := make([]string, len(Kinds))
	for index, kind := range Kinds {
		names[index] = string(kind)
	}
	return strings.Join(names, ", ")
}

func refuseFieldsOfOtherKinds(input ChannelInput) error {
	if input.Kind != KindTelegram && input.Proxy != nil && *input.Proxy != "" {
		return invalid("a proxy can only be set on a Telegram channel")
	}
	if input.Kind != KindTelegram && input.TelegramButtons {
		return invalid("buttons can only be set on a Telegram channel")
	}
	if input.Kind != KindWebhook && input.BodyTemplate != "" {
		return invalid("a body template can only be set on a webhook channel")
	}
	if input.Kind != KindWebhook && len(input.Headers) > 0 {
		return invalid("custom headers can only be set on a webhook channel")
	}
	if input.Kind != KindZulip && input.Settings != (Settings{}) {
		return invalid("bot email, stream and topic can only be set on a Zulip channel")
	}
	return nil
}

func validateTelegram(input ChannelInput, creating bool, network netguard.Policy) error {
	if !telegramChatID.MatchString(input.Target) {
		return invalid("chat id must be a number such as -1001234567890 or a @channel_username")
	}
	if input.Proxy != nil && *input.Proxy != "" {
		if err := validateProxy(*input.Proxy, network); err != nil {
			return err
		}
	}
	if input.Secret == nil {
		if creating {
			return invalid("bot token is required")
		}
		return nil
	}
	if !telegramToken.MatchString(*input.Secret) {
		return invalid("bot token must look like 123456789:AA... as issued by @BotFather")
	}
	return nil
}

// validateURL refuses, up front, a URL whose host is plainly an address the
// sender's dial guard would refuse. It is early feedback only: a hostname is
// checked against what it resolves to at send time, not here.
func validateURL(field, raw string, network netguard.Policy) (*url.URL, error) {
	if len(raw) > maxTargetLength {
		return nil, invalid(fmt.Sprintf("%s must be at most %d characters", field, maxTargetLength))
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return nil, invalid(field + " must be an absolute http or https URL")
	}
	if err := refuseInsideHost(field, parsed.Hostname(), network); err != nil {
		return nil, err
	}
	return parsed, nil
}

func validateChatWebhook(input ChannelInput, network netguard.Policy) error {
	if input.Secret != nil && *input.Secret != "" {
		return invalid("this channel type takes no secret; the webhook URL is the credential")
	}
	_, err := validateURL("url", input.Target, network)
	return err
}

// refuseInsideHost refuses, up front, a host that is plainly an address the
// sender's dial guard would refuse. It is early feedback only: a hostname is
// checked against what it resolves to at send time, not here.
func refuseInsideHost(field, host string, network netguard.Policy) error {
	host = strings.ToLower(host)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		if network.Allows(netip.IPv6Loopback()) || network.Allows(netip.AddrFrom4([4]byte{127, 0, 0, 1})) {
			return nil
		}
		return invalid(field + " must not point at this server (localhost) unless FAULTLINE_NOTIFY_ALLOWED_NETWORKS lists its loopback address")
	}
	address, parseErr := netip.ParseAddr(host)
	isLiteralAddress := parseErr == nil
	if !isLiteralAddress || network.Allows(address) {
		return nil
	}
	if (netguard.Policy{AllowPrivate: true}).Allows(address) {
		return invalid(field + " points at a private network address; set FAULTLINE_NOTIFY_ALLOW_PRIVATE=true or list its network in FAULTLINE_NOTIFY_ALLOWED_NETWORKS on the server to allow it")
	}
	if netguard.Listable(address) {
		return invalid(field + " must not point at a loopback or link-local address unless FAULTLINE_NOTIFY_ALLOWED_NETWORKS on the server lists it")
	}
	return invalid(field + " must not point at a cloud metadata, multicast or unspecified address")
}

func normalizeScope(projectID int64, input ChannelInput) (ChannelInput, error) {
	if projectID != InstanceScope {
		if input.AllProjects || len(input.Projects) > 0 {
			return ChannelInput{}, invalid("only an instance channel can serve other projects")
		}
		return input, nil
	}
	projects := make([]string, 0, len(input.Projects))
	for _, slug := range input.Projects {
		slug = strings.TrimSpace(slug)
		if slug == "" {
			return ChannelInput{}, invalid("project slugs must not be empty")
		}
		if !slices.Contains(projects, slug) {
			projects = append(projects, slug)
		}
	}
	if input.AllProjects && len(projects) > 0 {
		return ChannelInput{}, invalid("choose either all projects or a list of projects")
	}
	if !input.AllProjects && len(projects) == 0 {
		return ChannelInput{}, invalid("choose all projects or at least one project")
	}
	if len(projects) > MaxChannelProjects {
		return ChannelInput{}, invalid(fmt.Sprintf("at most %d projects", MaxChannelProjects))
	}
	input.Projects = projects
	return input, nil
}

func validateThreshold(threshold *Threshold) error {
	if threshold == nil {
		return nil
	}
	if threshold.Count < 1 || threshold.Count > MaxThresholdCount {
		return invalid(fmt.Sprintf("threshold count must be 1 to %d events", MaxThresholdCount))
	}
	if threshold.WindowMinutes < 1 || threshold.WindowMinutes > MaxThresholdWindowMinutes {
		return invalid(fmt.Sprintf("threshold window must be 1 to %d minutes", MaxThresholdWindowMinutes))
	}
	return nil
}

func normalizeEnvironments(environments []string) ([]string, error) {
	normalized := make([]string, 0, len(environments))
	for _, environment := range environments {
		environment = strings.TrimSpace(environment)
		if environment == "" || utf8.RuneCountInString(environment) > maxEnvironmentRunes {
			return nil, invalid(fmt.Sprintf("each environment must be 1 to %d characters", maxEnvironmentRunes))
		}
		if !slices.Contains(normalized, environment) {
			normalized = append(normalized, environment)
		}
	}
	if len(normalized) > maxEnvironments {
		return nil, invalid(fmt.Sprintf("at most %d environments", maxEnvironments))
	}
	return normalized, nil
}

func invalid(message string) error {
	return &ValidationError{Message: message}
}

// ValidationError is a rejected channel configuration. Message is written
// for the person filling the form and is safe to return as-is; the error
// matches ErrInvalidChannel under errors.Is.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return "invalid notification channel: " + e.Message }

func (e *ValidationError) Unwrap() error { return ErrInvalidChannel }
