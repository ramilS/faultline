package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/project"
)

const notificationChannelBodyLimit = 32 << 10

// NotificationService is the channel behavior required by the HTTP layer;
// *notify.Service satisfies it.
type NotificationService interface {
	List(ctx context.Context, projectID int64) ([]notify.Channel, error)
	Create(ctx context.Context, projectID int64, input notify.ChannelInput) (notify.Channel, error)
	Update(ctx context.Context, projectID, channelID int64, input notify.ChannelInput) (notify.Channel, error)
	EditChannel(ctx context.Context, projectID, channelID int64, edit notify.ChannelEdit) (before, after notify.Channel, err error)
	Delete(ctx context.Context, projectID, channelID int64) error
	SendTest(ctx context.Context, projectID, channelID int64, project notify.ProjectRef) error
	Attempts(ctx context.Context, projectID, channelID int64) ([]notify.Attempt, error)
	ProjectMuteRules(ctx context.Context, projectID int64) ([]notify.MuteRule, error)
	SetProjectMuteRules(ctx context.Context, projectID int64, rules []notify.MuteRule) ([]notify.MuteRule, error)
	EditProjectMuteRules(ctx context.Context, projectID int64, add, remove []notify.MuteRule) (before, after []notify.MuteRule, err error)
}

// NotificationHandler serves a project's notification channels, or the
// instance-wide ones. Every route is owner-only: a webhook URL can itself be
// a credential, so even listing channels is not for members.
type NotificationHandler struct {
	service     NotificationService
	projects    ProjectResolver
	instance    bool
	reportError func(error)
}

func NewNotificationHandler(service NotificationService, projects ProjectResolver, options Options) *NotificationHandler {
	return &NotificationHandler{service: service, projects: projects, reportError: reportErrorOrDiscard(options)}
}

func NewInstanceNotificationHandler(service NotificationService, options Options) *NotificationHandler {
	return &NotificationHandler{service: service, instance: true, reportError: reportErrorOrDiscard(options)}
}

func reportErrorOrDiscard(options Options) func(error) {
	if options.ReportError == nil {
		return func(error) {}
	}
	return options.ReportError
}

type channelScope struct {
	projectID int64
	project   notify.ProjectRef
}

func (h *NotificationHandler) resolveScope(w http.ResponseWriter, r *http.Request) (channelScope, bool) {
	if h.instance {
		return instanceChannelScope, true
	}
	resolved, ok := h.resolveProject(w, r)
	if !ok {
		return channelScope{}, false
	}
	return projectChannelScope(resolved), true
}

func projectChannelScope(current project.Project) channelScope {
	return channelScope{projectID: current.ID, project: notify.ProjectRef{Slug: current.Slug, Name: current.Name, IconEmoji: current.IconEmoji}}
}

var instanceChannelScope = channelScope{projectID: notify.InstanceScope, project: notify.ProjectRef{Name: productName}}

type notificationChannelResponse struct {
	ID               int64                       `json:"id"`
	Name             string                      `json:"name"`
	Kind             string                      `json:"kind"`
	Target           string                      `json:"target"`
	HasSecret        bool                        `json:"has_secret"`
	Proxy            *string                     `json:"proxy"`
	BodyTemplate     string                      `json:"body_template"`
	Headers          []string                    `json:"header_names"`
	Settings         notificationChannelSettings `json:"settings"`
	Enabled          bool                        `json:"enabled"`
	NotifyNew        bool                        `json:"notify_new"`
	NotifyRegression bool                        `json:"notify_regression"`
	NotifyResolved   bool                        `json:"notify_resolved"`
	NotifyIgnored    bool                        `json:"notify_ignored"`
	NotifyUnresolved bool                        `json:"notify_unresolved"`
	NotifyRelease    bool                        `json:"notify_release"`
	NotifySpike      bool                        `json:"notify_spike"`
	Threshold        *notificationThreshold      `json:"threshold"`
	Environments     []string                    `json:"environments"`
	MinLevel         string                      `json:"min_level"`
	TelegramButtons  bool                        `json:"telegram_buttons"`
	MuteRules        []notificationMuteRule      `json:"mute_rules"`
	TagFilters       []notificationTagFilter     `json:"tag_filters"`
	AllProjects      bool                        `json:"all_projects"`
	Projects         []string                    `json:"projects"`
	LastSuccessAt    *time.Time                  `json:"last_success_at"`
	LastError        *string                     `json:"last_error"`
	LastErrorAt      *time.Time                  `json:"last_error_at"`
	CreatedAt        time.Time                   `json:"created_at"`
}

type notificationChannelSettings struct {
	BotEmail string `json:"bot_email,omitempty"`
	Stream   string `json:"stream,omitempty"`
	Topic    string `json:"topic,omitempty"`
}

// notificationThreshold is a frequency alert; null turns it off.
type notificationThreshold struct {
	Count         int `json:"count"`
	WindowMinutes int `json:"window_minutes"`
}

// notificationMuteRule silences notifications about issues whose field
// (title, culprit or exception_type) matches the RE2 pattern.
type notificationMuteRule struct {
	Field   string `json:"field"`
	Pattern string `json:"pattern"`
}

// notificationTagFilter accepts an event whose tag key has a value matching
// value, where * stands for any run of characters.
type notificationTagFilter struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// notificationAttemptResponse is one entry of a channel's delivery log.
// response_body is at most notify.MaxAttemptBodyBytes, with the channel's
// secrets blanked.
type notificationAttemptResponse struct {
	ID           int64     `json:"id"`
	AttemptedAt  time.Time `json:"attempted_at"`
	Event        string    `json:"event"`
	IssueID      *int64    `json:"issue_id"`
	Attempt      int       `json:"attempt"`
	StatusCode   *int      `json:"status_code"`
	ResponseBody string    `json:"response_body"`
	Error        *string   `json:"error"`
	Outcome      string    `json:"outcome"`
}

type notificationAttemptsResponse struct {
	Attempts []notificationAttemptResponse `json:"attempts"`
}

type notificationMuteRulesBody struct {
	Rules []notificationMuteRule `json:"rules"`
}

// notificationHeaderRequest is a webhook header; a null value keeps the value
// stored under the same name.
type notificationHeaderRequest struct {
	Name  string  `json:"name"`
	Value *string `json:"value"`
}

type notificationChannelsResponse struct {
	Channels []notificationChannelResponse `json:"channels"`
}

// notificationChannelRequest serves create and update. Pointers and a
// nil-able slice make an omitted field distinguishable from false or empty,
// so a partial body is refused instead of switching a filter off. Secret,
// Proxy and Headers stay optional: on update, omitting one keeps the stored
// value, and an empty proxy removes it. Threshold is optional too, but
// omitting it means no threshold, as for clients written before it existed;
// the status and release events likewise default to off, and all_projects
// and projects matter only to an instance channel.
type notificationChannelRequest struct {
	Name             string                      `json:"name"`
	Kind             string                      `json:"kind"`
	Target           string                      `json:"target"`
	Secret           *string                     `json:"secret"`
	Proxy            *string                     `json:"proxy"`
	BodyTemplate     string                      `json:"body_template"`
	Headers          []notificationHeaderRequest `json:"headers"`
	Settings         notificationChannelSettings `json:"settings"`
	Enabled          *bool                       `json:"enabled"`
	NotifyNew        *bool                       `json:"notify_new"`
	NotifyRegression *bool                       `json:"notify_regression"`
	NotifyResolved   bool                        `json:"notify_resolved"`
	NotifyIgnored    bool                        `json:"notify_ignored"`
	NotifyUnresolved bool                        `json:"notify_unresolved"`
	NotifyRelease    bool                        `json:"notify_release"`
	NotifySpike      *bool                       `json:"notify_spike"`
	Threshold        *notificationThreshold      `json:"threshold"`
	Environments     []string                    `json:"environments"`
	MinLevel         string                      `json:"min_level"`
	TelegramButtons  bool                        `json:"telegram_buttons"`
	MuteRules        []notificationMuteRule      `json:"mute_rules"`
	TagFilters       []notificationTagFilter     `json:"tag_filters"`
	AllProjects      bool                        `json:"all_projects"`
	Projects         []string                    `json:"projects"`
}

func (r notificationChannelRequest) complete() bool {
	return r.Enabled != nil && r.NotifyNew != nil && r.NotifyRegression != nil && r.Environments != nil
}

func (r notificationChannelRequest) input() notify.ChannelInput {
	var headers []notify.HeaderInput
	if r.Headers != nil {
		headers = make([]notify.HeaderInput, 0, len(r.Headers))
		for _, header := range r.Headers {
			headers = append(headers, notify.HeaderInput{Name: header.Name, Value: header.Value})
		}
	}
	return notify.ChannelInput{
		Name:             r.Name,
		Kind:             notify.Kind(r.Kind),
		Target:           r.Target,
		Secret:           r.Secret,
		Proxy:            r.Proxy,
		BodyTemplate:     r.BodyTemplate,
		Headers:          headers,
		Settings:         notify.Settings(r.Settings),
		Enabled:          *r.Enabled,
		NotifyNew:        *r.NotifyNew,
		NotifyRegression: *r.NotifyRegression,
		NotifyResolved:   r.NotifyResolved,
		NotifyIgnored:    r.NotifyIgnored,
		NotifyUnresolved: r.NotifyUnresolved,
		NotifyRelease:    r.NotifyRelease,
		NotifySpike:      r.NotifySpike == nil || *r.NotifySpike,
		Threshold:        (*notify.Threshold)(r.Threshold),
		Environments:     r.Environments,
		MinLevel:         r.MinLevel,
		TelegramButtons:  r.TelegramButtons,
		MuteRules:        fromMuteRules(r.MuteRules),
		TagFilters:       fromTagFilters(r.TagFilters),
		AllProjects:      r.AllProjects,
		Projects:         r.Projects,
	}
}

func fromTagFilters(filters []notificationTagFilter) []notify.TagFilter {
	converted := make([]notify.TagFilter, 0, len(filters))
	for _, filter := range filters {
		converted = append(converted, notify.TagFilter(filter))
	}
	return converted
}

func toTagFilters(filters []notify.TagFilter) []notificationTagFilter {
	converted := make([]notificationTagFilter, 0, len(filters))
	for _, filter := range filters {
		converted = append(converted, notificationTagFilter(filter))
	}
	return converted
}

func fromMuteRules(rules []notificationMuteRule) []notify.MuteRule {
	converted := make([]notify.MuteRule, 0, len(rules))
	for _, rule := range rules {
		converted = append(converted, notify.MuteRule{Field: notify.MuteField(rule.Field), Pattern: rule.Pattern})
	}
	return converted
}

func toMuteRules(rules []notify.MuteRule) []notificationMuteRule {
	converted := make([]notificationMuteRule, 0, len(rules))
	for _, rule := range rules {
		converted = append(converted, notificationMuteRule{Field: string(rule.Field), Pattern: rule.Pattern})
	}
	return converted
}

func (h *NotificationHandler) List(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.resolveScope(w, r)
	if !ok {
		return
	}
	channels, err := h.service.List(r.Context(), scope.projectID)
	if err != nil {
		h.reportError(fmt.Errorf("list notification channels: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	items := make([]notificationChannelResponse, 0, len(channels))
	for _, channel := range channels {
		items = append(items, toNotificationChannelResponse(channel))
	}
	writeJSON(w, http.StatusOK, notificationChannelsResponse{Channels: items})
}

func (h *NotificationHandler) Create(w http.ResponseWriter, r *http.Request) {
	input, ok := decodeNotificationChannel(w, r)
	if !ok {
		return
	}
	scope, ok := h.resolveScope(w, r)
	if !ok {
		return
	}
	created, err := h.service.Create(r.Context(), scope.projectID, input)
	if !h.applyError(w, "create notification channel", err) {
		return
	}
	writeJSON(w, http.StatusCreated, toNotificationChannelResponse(created))
}

func (h *NotificationHandler) Update(w http.ResponseWriter, r *http.Request) {
	channelID, ok := notificationChannelIDFromPath(w, r)
	if !ok {
		return
	}
	input, ok := decodeNotificationChannel(w, r)
	if !ok {
		return
	}
	scope, ok := h.resolveScope(w, r)
	if !ok {
		return
	}
	updated, err := h.service.Update(r.Context(), scope.projectID, channelID, input)
	if !h.applyError(w, "update notification channel", err) {
		return
	}
	writeJSON(w, http.StatusOK, toNotificationChannelResponse(updated))
}

func (h *NotificationHandler) Delete(w http.ResponseWriter, r *http.Request) {
	channelID, ok := notificationChannelIDFromPath(w, r)
	if !ok {
		return
	}
	scope, ok := h.resolveScope(w, r)
	if !ok {
		return
	}
	if !h.applyError(w, "delete notification channel", h.service.Delete(r.Context(), scope.projectID, channelID)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SendTest answers 502 with the destination's own error when the test
// message is not accepted: the request itself was fine, the upstream refused
// it, and the owner needs that reason to fix the configuration.
func (h *NotificationHandler) SendTest(w http.ResponseWriter, r *http.Request) {
	channelID, ok := notificationChannelIDFromPath(w, r)
	if !ok {
		return
	}
	scope, ok := h.resolveScope(w, r)
	if !ok {
		return
	}
	err := h.service.SendTest(r.Context(), scope.projectID, channelID, scope.project)
	if failure, ok := refusedTest(err, h.reportError); ok {
		writeError(w, http.StatusBadGateway, failure.Message)
		return
	}
	if !h.applyError(w, "send test notification", err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func refusedTest(err error, reportError func(error)) (*notify.SendError, bool) {
	failure, ok := errors.AsType[*notify.SendError](err)
	if !ok {
		return nil, false
	}
	if unlogged, ok := errors.AsType[*notify.AttemptLogError](err); ok {
		reportError(unlogged)
	}
	return failure, true
}

func (h *NotificationHandler) ProjectMuteRules(w http.ResponseWriter, r *http.Request) {
	resolved, ok := h.resolveProject(w, r)
	if !ok {
		return
	}
	rules, err := h.service.ProjectMuteRules(r.Context(), resolved.ID)
	if !h.applyError(w, "list project mute rules", err) {
		return
	}
	writeJSON(w, http.StatusOK, notificationMuteRulesBody{Rules: toMuteRules(rules)})
}

// SetProjectMuteRules replaces the project's rules, which mute every one of
// its channels, instance-wide channels included.
func (h *NotificationHandler) SetProjectMuteRules(w http.ResponseWriter, r *http.Request) {
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	var request notificationMuteRulesBody
	if err := decodeSingleJSON(w, r, notificationChannelBodyLimit, &request); err != nil || request.Rules == nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	resolved, ok := h.resolveProject(w, r)
	if !ok {
		return
	}
	rules, err := h.service.SetProjectMuteRules(r.Context(), resolved.ID, fromMuteRules(request.Rules))
	if !h.applyError(w, "set project mute rules", err) {
		return
	}
	writeJSON(w, http.StatusOK, notificationMuteRulesBody{Rules: toMuteRules(rules)})
}

// Attempts serves the channel's delivery log, newest first.
func (h *NotificationHandler) Attempts(w http.ResponseWriter, r *http.Request) {
	channelID, ok := notificationChannelIDFromPath(w, r)
	if !ok {
		return
	}
	scope, ok := h.resolveScope(w, r)
	if !ok {
		return
	}
	attempts, err := h.service.Attempts(r.Context(), scope.projectID, channelID)
	if !h.applyError(w, "list notification delivery attempts", err) {
		return
	}
	items := make([]notificationAttemptResponse, 0, len(attempts))
	for _, attempt := range attempts {
		items = append(items, toNotificationAttemptResponse(attempt))
	}
	writeJSON(w, http.StatusOK, notificationAttemptsResponse{Attempts: items})
}

func toNotificationAttemptResponse(attempt notify.Attempt) notificationAttemptResponse {
	response := notificationAttemptResponse{
		ID:           attempt.ID,
		AttemptedAt:  attempt.At,
		Event:        notify.WebhookEvent(attempt.Trigger),
		Attempt:      attempt.Number,
		ResponseBody: attempt.ResponseBody,
		Outcome:      string(attempt.Outcome),
	}
	if attempt.IssueID != 0 {
		response.IssueID = &attempt.IssueID
	}
	if attempt.StatusCode != 0 {
		response.StatusCode = &attempt.StatusCode
	}
	if attempt.Error != "" {
		response.Error = &attempt.Error
	}
	return response
}

// applyError maps a service error to a response and reports whether the
// caller may still write its success body.
func (h *NotificationHandler) applyError(w http.ResponseWriter, operation string, err error) bool {
	var invalid *notify.ValidationError
	switch {
	case err == nil:
		return true
	case errors.As(err, &invalid):
		writeError(w, http.StatusBadRequest, invalid.Message)
	case errors.Is(err, notify.ErrTooManyChannels) && h.instance:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("there can be at most %d notification channels for all projects", notify.MaxChannelsPerProject))
	case errors.Is(err, notify.ErrTooManyChannels):
		writeError(w, http.StatusBadRequest, fmt.Sprintf("a project can have at most %d notification channels", notify.MaxChannelsPerProject))
	case errors.Is(err, notify.ErrUnknownProject):
		writeError(w, http.StatusBadRequest, "projects lists a project that does not exist")
	case errors.Is(err, notify.ErrChannelNotFound):
		writeError(w, http.StatusNotFound, "notification channel not found")
	case errors.Is(err, project.ErrNotFound):
		writeError(w, http.StatusNotFound, "project not found")
	default:
		h.reportError(fmt.Errorf("%s: %w", operation, err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
	return false
}

func (h *NotificationHandler) resolveProject(w http.ResponseWriter, r *http.Request) (project.Project, bool) {
	return resolveProjectInScope(w, r, access.Unrestricted(), r.PathValue("slug"), h.projects, h.reportError)
}

func decodeNotificationChannel(w http.ResponseWriter, r *http.Request) (notify.ChannelInput, bool) {
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return notify.ChannelInput{}, false
	}
	var request notificationChannelRequest
	if err := decodeSingleJSON(w, r, notificationChannelBodyLimit, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return notify.ChannelInput{}, false
	}
	if !request.complete() {
		writeError(w, http.StatusBadRequest, "enabled, notify_new, notify_regression and environments are all required")
		return notify.ChannelInput{}, false
	}
	return request.input(), true
}

func notificationChannelIDFromPath(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid notification channel id")
		return 0, false
	}
	return id, true
}

func toNotificationChannelResponse(channel notify.Channel) notificationChannelResponse {
	response := notificationChannelResponse{
		ID:               channel.ID,
		Name:             channel.Name,
		Kind:             string(channel.Kind),
		Target:           channel.Target,
		HasSecret:        channel.HasSecret,
		BodyTemplate:     channel.BodyTemplate,
		Headers:          channel.HeaderNames,
		Settings:         notificationChannelSettings(channel.Settings),
		Enabled:          channel.Enabled,
		NotifyNew:        channel.NotifyNew,
		NotifyRegression: channel.NotifyRegression,
		NotifyResolved:   channel.NotifyResolved,
		NotifyIgnored:    channel.NotifyIgnored,
		NotifyUnresolved: channel.NotifyUnresolved,
		NotifyRelease:    channel.NotifyRelease,
		NotifySpike:      channel.NotifySpike,
		Threshold:        (*notificationThreshold)(channel.Threshold),
		Environments:     channel.Environments,
		MinLevel:         channel.MinLevel,
		TelegramButtons:  channel.TelegramButtons,
		MuteRules:        toMuteRules(channel.MuteRules),
		TagFilters:       toTagFilters(channel.TagFilters),
		AllProjects:      channel.AllProjects,
		Projects:         channel.Projects,
		LastSuccessAt:    channel.LastSuccessAt,
		LastErrorAt:      channel.LastErrorAt,
		CreatedAt:        channel.CreatedAt,
	}
	if channel.LastError != "" {
		response.LastError = &channel.LastError
	}
	if channel.Proxy != "" {
		response.Proxy = &channel.Proxy
	}
	if response.Environments == nil {
		response.Environments = []string{}
	}
	if response.Headers == nil {
		response.Headers = []string{}
	}
	if response.Projects == nil {
		response.Projects = []string{}
	}
	return response
}
